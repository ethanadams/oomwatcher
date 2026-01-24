# OOM Watcher - Developer Documentation

Technical documentation for developers and maintainers of OOM Watcher.

## Architecture Overview

OOM Watcher consists of three main components:

```
┌─────────────────────────────────────┐
│ Pod                                 │
│  ┌──────────┐    ┌──────────────┐   │
│  │  Go App  │    │ OOM Watcher  │   │
│  │  :5999   │◄───│  (sidecar)   │   │
│  │  pprof   │    │              │   │
│  └──────────┘    └──────┬───────┘   │
└─────────────────────────┼───────────┘
                          │ HTTP POST
                          ▼
               ┌────────────────────┐
               │    Dump Server     │
               │  ┌──────────────┐  │
               │  │   SQLite DB  │  │
               │  └──────────────┘  │
               │  ┌──────────────┐  │
               │  │ PVC Storage  │  │
               │  └──────────────┘  │
               └────────────────────┘
```

### Component Responsibilities

**OOM Watcher Sidecar:**
- Monitors pod memory via cgroups (v1 and v2)
- Fetches heap profiles from app's pprof endpoint
- Uploads dumps with rich metadata to dump server
- No persistent state

**Dump Server:**
- Centralized storage and management of heap dumps
- SQLite database for metadata and search
- File storage for actual `.pb.gz` dumps
- Web UI for browsing, filtering, and analysis
- Interactive pprof visualization
- REST API for uploads and management

**Storage Layer:**
- SQLite for structured metadata (queries, filtering, stats) stored in `/data/db/`
- Filesystem for binary dumps (UUID-based naming) stored in `/data/dumps/`
- Automatic database migrations

### Directory Structure

The dump server uses the following directory structure:

```
/data/                          # Base data directory (DATA_DIR env var)
├── dumps/                      # Heap dump files (.pb.gz)
│   ├── 550e8400-e29b-41d4-a716-446655440000.pb.gz
│   ├── 6ba7b810-9dad-11d1-80b4-00c04fd430c8.pb.gz
│   └── ...
└── db/                         # Database directory
    └── metadata.db             # SQLite database
```

**Benefits:**
- Clean separation between data and metadata
- Easy to backup separately (dumps vs. database)
- Avoids mixing binary files with database
- Simplifies storage management

## Database Schema

### dumps table

```sql
CREATE TABLE dumps (
    id TEXT PRIMARY KEY,
    filename TEXT NOT NULL,
    namespace TEXT NOT NULL,
    pod_name TEXT NOT NULL,
    deployment_name TEXT,
    container_name TEXT,
    node_name TEXT,
    restart_count INTEGER,
    memory_percent REAL NOT NULL,
    memory_usage_bytes INTEGER,
    memory_limit_bytes INTEGER,
    file_size INTEGER NOT NULL,
    file_path TEXT NOT NULL,
    captured_at TIMESTAMP NOT NULL,
    uploaded_at TIMESTAMP NOT NULL,
    k8s_labels TEXT,
    annotations TEXT,
    git_commit TEXT,
    git_branch TEXT,
    app_version TEXT
);

CREATE INDEX idx_dumps_namespace ON dumps(namespace);
CREATE INDEX idx_dumps_pod_name ON dumps(pod_name);
CREATE INDEX idx_dumps_deployment ON dumps(deployment_name);
CREATE INDEX idx_dumps_captured_at ON dumps(captured_at);
CREATE INDEX idx_dumps_restart_count ON dumps(restart_count);
```

### schema_migrations table

```sql
CREATE TABLE schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMP NOT NULL
);
```

### Design Decisions

**Why SQLite?**
- Zero configuration and maintenance
- Excellent for read-heavy workloads
- Strong durability guarantees
- Built-in full-text search capability
- Perfect for single-writer scenarios (dump server)
- Small footprint (library, not separate service)

**UUID-based file storage:**
- Avoids filename collisions
- Allows renaming without moving files
- Enables user-friendly filenames in UI
- Separates user-facing names from storage

**Restart count tracking:**
- Enables identification of dumps before OOM kills
- Automatic via Kubernetes API (when RBAC configured)
- Stored as nullable integer (handles legacy dumps)
- Visual boundaries in UI

## Database Migrations

### Migration System

The dump server includes an automatic migration system that runs on startup:

1. Check for `schema_migrations` table
2. Compare applied migrations vs. available migrations
3. Run pending migrations in order
4. Record successful migrations

### Adding a New Migration

Create a new migration in `pkg/storage/db.go`:

```go
migrations := []migration{
    // ... existing migrations ...
    {
        version: "002_add_new_column",
        up: func(tx *sql.Tx) error {
            // Check if column already exists (idempotent)
            var count int
            err := tx.QueryRow(`
                SELECT COUNT(*)
                FROM pragma_table_info('dumps')
                WHERE name='new_column'
            `).Scan(&count)
            if err != nil {
                return err
            }

            if count == 0 {
                _, err := tx.Exec(`ALTER TABLE dumps ADD COLUMN new_column TEXT`)
                return err
            }
            return nil
        },
    },
}
```

### Migration Guidelines

**Idempotency:**
- Migrations must be idempotent (safe to run multiple times)
- Always check if changes already exist before applying
- Use `pragma_table_info` to check for columns
- Use `sqlite_master` to check for indexes/tables

**Transaction Safety:**
- Each migration runs in a transaction
- Failed migrations are rolled back automatically
- Database is never left in partial state

**Backward Compatibility:**
- Add columns as nullable
- Don't remove columns (mark as deprecated)
- Handle missing data gracefully in queries
- Old dumps should still work with new schema

### Troubleshooting Migrations

**Migration failed to apply:**
```bash
# Check migration status
sqlite3 /data/db/metadata.db "SELECT * FROM schema_migrations"

# Manually mark migration as applied (if it actually succeeded)
sqlite3 /data/db/metadata.db "INSERT INTO schema_migrations (version, applied_at) VALUES ('001_add_restart_count', datetime('now'))"
```

**Duplicate column error:**
The migration tried to add a column that already exists. This is usually safe - the idempotency check should have prevented this. Verify the column exists:

```bash
sqlite3 /data/db/metadata.db "PRAGMA table_info(dumps)"
```

## UI Features

The dump server web UI includes several features for monitoring and managing heap dumps:

### Auto-Refresh

**Implementation:** `cmd/dumpserver/index.html` (lines 89-97, 300-316)

Automatically reloads the page at configurable intervals for real-time monitoring:

**Features:**
- Dropdown selector with intervals: Off, 30 seconds, 1 minute, 2 minutes, 5 minutes
- Default: 1 minute
- Persists user preference to browser localStorage
- Simple page reload (clears any unsaved filter state)

**JavaScript API:**
```javascript
function setupAutoRefresh() {
    const interval = parseInt(document.getElementById('auto-refresh').value, 10);
    localStorage.setItem('autoRefresh', interval);
    if (interval > 0) {
        refreshTimer = setInterval(() => location.reload(), interval * 1000);
    }
}
```

**Use Cases:**
- Real-time monitoring dashboards
- Automated dump collection during load tests
- Continuous memory leak observation

### Memory Trend Time Range Selector

**Implementation:** `cmd/dumpserver/index.html` (lines 106-113, 320-330)

Configurable time range for the Memory Trend chart:

**Options:**
- 15 minutes (default)
- 1 hour
- 6 hours
- 12 hours
- 24 hours
- 7 days
- 30 days

**Features:**
- Dynamic chart title (e.g., "Memory Trend (15 Minutes)")
- Saved to browser localStorage
- Queries `/api/stats?hours=<value>` endpoint
- Smart grouping: hourly for < 24 hours, daily for ≥ 24 hours

**Backend Logic:** `pkg/storage/queries.go` (lines 263-292)

For short time ranges (< 24 hours), data is grouped by hour using SQLite `substr()`:
```sql
SELECT
    substr(captured_at, 1, 13) || ':00' as date,
    AVG(memory_percent) as avg_memory,
    MAX(memory_percent) as max_memory,
    COUNT(*) as dump_count
FROM dumps
WHERE captured_at >= ?
GROUP BY substr(captured_at, 1, 13)
ORDER BY date ASC
```

For longer ranges (≥ 24 hours), data is grouped by day:
```sql
SELECT
    substr(captured_at, 1, 10) as date,
    AVG(memory_percent) as avg_memory,
    MAX(memory_percent) as max_memory,
    COUNT(*) as dump_count
FROM dumps
WHERE captured_at >= ?
GROUP BY substr(captured_at, 1, 10)
ORDER BY date ASC
```

**Note:** Uses `substr()` instead of `strftime()` for reliable timestamp parsing with ISO 8601 format.

### Browser LocalStorage

The UI persists several user preferences using browser localStorage:

| Key | Value | Purpose |
|-----|-------|---------|
| `autoRefresh` | Integer (seconds) | Auto-refresh interval |
| `trendInterval` | Float (hours) | Memory Trend time range |

**Clearing preferences:**
```javascript
// In browser console
localStorage.removeItem('autoRefresh');
localStorage.removeItem('trendInterval');
location.reload();
```

## API Implementation Details

### Stats Endpoint

**Implementation:** `cmd/dumpserver/main.go` (lines 711-726), `pkg/storage/queries.go` (line 210)

The stats endpoint returns aggregate statistics and timeline data for the Memory Trend chart.

**API Signature:**
```bash
GET /api/stats?hours=<N>
```

**Parameters:**
- `hours` (float, default: 0.25): Number of hours to look back
  - Supports fractional hours (e.g., `0.25` for 15 minutes)
  - Examples: `0.25` (15m), `1` (1h), `24` (24h), `168` (7d)
- `days` (integer, legacy): Number of days to look back
  - Converted to hours internally (`days * 24`)
  - Still supported for backward compatibility

**Response:**
```json
{
  "total_dumps": 109,
  "total_namespaces": 2,
  "total_pods": 5,
  "avg_memory_pct": 78.3,
  "dumps_by_namespace": {
    "default": 95,
    "production": 14
  },
  "memory_timeline": [
    {
      "date": "2026-01-23 15:00",
      "avg_memory": 76.5,
      "max_memory": 89.2,
      "dump_count": 12
    }
  ]
}
```

**Time Grouping Logic:**

For short time ranges (< 24 hours): Groups by hour
```go
if hours < 24 {
    // Use substr to extract hour: "2026-01-23 15:00"
    // Groups: 15:00-15:59, 16:00-16:59, etc.
}
```

For longer time ranges (≥ 24 hours): Groups by day
```go
else {
    // Use substr to extract date: "2026-01-23"
    // Groups: entire days
}
```

**Examples:**
```bash
# Last 15 minutes (default)
GET /api/stats?hours=0.25

# Last 7 days
GET /api/stats?hours=168

# Legacy format (still supported)
GET /api/stats?days=7  # Converted to hours=168
```

**Breaking Change Note:**
If you have external scripts calling `/api/stats?days=X`, they will continue to work but should be updated to use the `hours` parameter for consistency.

### Upload Endpoint

The dump server supports two upload formats:

**New format (multipart/form-data with metadata):**
```bash
curl -X POST http://dumpserver:8080/api/upload \
  -F "metadata={\"namespace\":\"default\",\"pod_name\":\"myapp-123\",\"memory_percent\":85}" \
  -F "file=@heap.pb.gz"
```

**Legacy format (filename in query param):**
```bash
curl -X POST "http://dumpserver:8080/api/upload?filename=heap-default-myapp-20240115-120000-85pct.pb.gz" \
  --data-binary @heap.pb.gz
```

The server automatically detects which format based on `Content-Type` header.

### Prune Algorithm

The prune endpoint intelligently removes old dumps while preserving restart boundaries:

```
1. Group dumps by pod_name
2. For each pod:
   a. Sort dumps chronologically by captured_at
   b. Group dumps by restart_count
   c. For each restart group (except current):
      - If group has more than N dumps:
        * Keep the last N dumps (closest to restart)
        * Mark older dumps for deletion
   d. If prune_current=true:
      - Apply same logic to current restart group
3. Delete marked dumps (files + DB records)
```

**Example:**
```
Restart 0: [dump1...dump30]  → Keep [dump28, dump29, dump30] (N=3)
           ↓ Pod restarts (OOM)
Restart 1: [dump31...dump50]  → Keep [dump48, dump49, dump50] (N=3)
           ↓ Pod restarts (OOM)
Restart 2: [dump51...dump100] → Keep all (current restart, no boundary yet)
                                 Unless prune_current=true, then keep [dump98, dump99, dump100]
```

**Safety mechanisms:**
- Requires `confirm=true` parameter
- Never deletes dumps from current restart (unless `prune_current=true`)
- Handles null restart_count conservatively
- Returns detailed statistics about deletions
- Partial success support (continues on errors)

### Prune Nonexistent Pods

**Implementation:** `cmd/dumpserver/main.go` (lines 231-293)

The prune endpoint can optionally delete all dumps for pods that no longer exist in Kubernetes:

**How it works:**
1. Extract all unique namespaces from dump records
2. For each namespace, query Kubernetes API for existing pods
3. Build map of existing pods: `namespace/pod-name → true`
4. For each pod in dump database:
   - If not in existing pods map: delete all dumps for that pod
   - Remove from further processing (won't be subject to restart-based pruning)

**Requirements:**
- Kubernetes client must be initialized (in-cluster config)
- RBAC permissions to list pods in relevant namespaces (same as restart tracking)
- 30-second timeout per namespace query

**Error Handling:**
- Continues on per-namespace failures (partial success)
- Errors appended to `deleteErrors` array in response
- Returns error message if k8sClient is nil

**API Usage:**
```bash
# Prune dumps for all nonexistent pods
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&prune_nonexistent=true"

# Combine with other prune options
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=3&prune_current=true&prune_nonexistent=true"
```

**UI Integration:** `cmd/dumpserver/index.html` (lines 178-184)
- Checkbox in Data Management modal
- Unchecked by default (opt-in for safety)
- Combined with other prune options in confirmation dialog

**Use Cases:**
- Clean up after deleting deployments
- Remove dumps from scaled-down pods
- Maintenance after cluster migrations
- Automatic garbage collection

### Flush Implementation

The flush endpoint performs complete data deletion:

**What gets deleted:**
- All `.pb.gz` files in `/data/dumps/` directory
- All rows from `dumps` table
- All rows from `tags` table (if exists)
- All rows from `annotations` table (if exists)
- All rows from `schema_migrations` table

**What is preserved:**
- Database schema (table structure)
- Database file itself (`/data/db/metadata.db`)
- Directory structure (`/data/`, `/data/dumps/`, `/data/db/`)

**Safety mechanisms:**
- Requires `confirm=true` parameter
- No selective deletion (all-or-nothing)
- Returns count of deleted files
- Partial success support

## Auto-Pruner Implementation

**Implementation:** `pkg/pruner/pruner.go`, `cmd/dumpserver/main.go`

The auto-pruner runs in the background at configured intervals to automatically clean up old dumps based on configurable retention policies.

## Nonexistent Pod Cleanup Implementation

**Implementation:** `pkg/pruner/cleanup.go`, `cmd/dumpserver/main.go`

The nonexistent pod cleaner runs as a separate background process to automatically remove dumps for pods that have been deleted from Kubernetes. This is independent from the retention-based auto-pruner and has its own configuration and schedule.

### Architecture

```
Startup → Initialize AutoPruner → Start background goroutine
                                   ↓
                            ┌──────────────┐
                            │   Ticker     │
                            └──────┬───────┘
                                   │
                            Every N minutes
                                   │
                                   ↓
                         Execute configured strategy
                                   │
                      ┌────────────┴────────────┐
                      │                         │
                  Count-based              Age-based
                  (per restart)         (max age days)
                      │                         │
                      └────────────┬────────────┘
                                   │
                              Size-based
                           (max total MB)
                                   │
                                   ↓
                          Update prune_config
                         (last_run, deleted count)
```

### Configuration

The auto-pruner is configured via the `prune_config` table (single row, id=1):

```sql
CREATE TABLE prune_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT 0,
    interval_minutes INTEGER NOT NULL DEFAULT 60,
    keep_before_restart INTEGER NOT NULL DEFAULT 3,
    prune_current_restart BOOLEAN NOT NULL DEFAULT 1,
    prune_nonexistent_pods BOOLEAN NOT NULL DEFAULT 0,
    max_age_days INTEGER,
    max_total_size_mb INTEGER,
    namespace_filter TEXT,
    pod_filter TEXT,
    min_dumps_per_pod INTEGER NOT NULL DEFAULT 1,
    dry_run BOOLEAN NOT NULL DEFAULT 0,
    last_run_at TIMESTAMP,
    last_deleted_count INTEGER NOT NULL DEFAULT 0,
    last_deleted_bytes INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    retention_strategy TEXT NOT NULL DEFAULT 'hybrid',
    max_deletes_per_run INTEGER,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
```

### Retention Strategies

**Hybrid (default):** Applies all enabled strategies in sequence
- Count-based pruning (keep N before each restart)
- Age-based pruning (delete older than N days)
- Size-based pruning (keep total under N MB)
- Nonexistent pod pruning (if enabled)

**Count-based:** Keep only N dumps before each restart boundary
- Same algorithm as manual prune endpoint
- Respects `keep_before_restart` setting
- Optionally prunes current restart with `prune_current_restart`

**Age-based:** Delete dumps older than `max_age_days`
- Simple time-based cleanup
- Ignores restart boundaries
- Respects `min_dumps_per_pod` safety limit

**Size-based:** Delete oldest dumps until total size is under `max_total_size_mb`
- Sorts all dumps by `captured_at` ASC
- Deletes oldest first until under limit
- Respects `min_dumps_per_pod` safety limit

### API Endpoints

**GET /api/prune/config** - Retrieve current configuration
```bash
curl http://dumpserver:8080/api/prune/config
```

Response:
```json
{
  "id": 1,
  "enabled": true,
  "interval_minutes": 60,
  "keep_before_restart": 3,
  "prune_current_restart": true,
  "prune_nonexistent_pods": false,
  "max_age_days": 30,
  "max_total_size_mb": 10240,
  "min_dumps_per_pod": 1,
  "dry_run": false,
  "retention_strategy": "hybrid",
  "last_run_at": "2026-01-23T15:00:00Z",
  "last_deleted_count": 42,
  "last_deleted_bytes": 1048576,
  "last_error": null
}
```

**PUT /api/prune/config** - Update configuration and restart auto-pruner
```bash
curl -X PUT http://dumpserver:8080/api/prune/config \
  -H "Content-Type: application/json" \
  -d '{
    "enabled": true,
    "interval_minutes": 120,
    "retention_strategy": "hybrid",
    "keep_before_restart": 5,
    "max_age_days": 30
  }'
```

**POST /api/prune/run** - Trigger immediate prune run
```bash
# Dry run (shows what would be deleted)
curl -X POST http://dumpserver:8080/api/prune/run?dry_run=true

# Actual run
curl -X POST http://dumpserver:8080/api/prune/run
```

Response:
```json
{
  "status": "success",
  "deleted_dumps": 15,
  "deleted_bytes": 524288,
  "dry_run": true,
  "message": "Dry run completed - no files were actually deleted"
}
```

### Lifecycle Management

**Startup:**
```go
autoPruner = pruner.New(db, k8sClient, dumpsDir)
if err := autoPruner.Start(); err != nil {
    // Log error but continue
}
```

**Configuration update:**
- Calls `autoPruner.Restart()` automatically
- Stops current goroutine
- Reloads config from database
- Starts new goroutine with new interval

**Shutdown:**
- Handled by graceful shutdown signal (SIGTERM, SIGINT)
- Stops ticker and cancels context
- Waits for current run to complete (if any)
- Closes stopCh channel

### Safety Mechanisms

**Dry run mode:**
- Set `dry_run: true` to log actions without deleting
- Useful for testing configuration
- Updates `last_run_at` but not deletion counts

**Min dumps per pod:**
- Never delete if pod would have fewer than `min_dumps_per_pod`
- Prevents accidentally deleting all dumps
- Default: 1 (always keep at least one)

**Max deletes per run:**
- Optional limit on deletions per execution
- Prevents runaway deletion
- Useful with aggressive size/age policies

**Filters:**
- `namespace_filter`: Comma-separated list (e.g., "default,production")
- `pod_filter`: Comma-separated patterns (e.g., "myapp-*,worker-*")
- Only prunes dumps matching filters
- Empty = all namespaces/pods

**Error handling:**
- Continues on per-dump failures (partial success)
- Records `last_error` in database
- Logs detailed errors for debugging
- Does not stop auto-pruner on errors

### UI Integration

**Location:** Data Management modal → Auto-Pruner Configuration section

**Features:**
- Enable/disable toggle
- Interval slider (1-10080 minutes)
- Strategy dropdown (hybrid, count, age, size)
- All configuration fields with validation
- Status display (last run, deleted count, errors)
- Test button (dry run)
- Save button (updates config and restarts pruner)

**Workflow:**
1. User opens Data Management modal
2. JavaScript calls `GET /api/prune/config`
3. Form populated with current settings
4. User modifies settings
5. Click "Test Configuration" for dry run
6. Click "Save Configuration" to apply
7. Server restarts auto-pruner with new settings
8. Status updates on next run

### Logging

All auto-pruner operations are logged to stdout:

```
Auto-pruner initialized
Starting auto-pruner (interval: 60 minutes)
Auto-prune: Starting (strategy=hybrid, dry_run=false)
Auto-prune: Completed in 1.2s (deleted 15 dumps, 0.5 MB)
Manual prune triggered (dry_run=true)
Manual prune: DRY RUN completed in 0.8s (would delete 20 dumps, 1.2 MB)
Auto-pruner stopped
```

### Best Practices

**Development/Testing:**
- Use `dry_run: true` initially
- Set short interval (5 minutes) for testing
- Monitor logs for unexpected deletions
- Use `max_deletes_per_run` as safety limit

**Production:**
- Start with conservative settings (keep_before_restart: 5-10)
- Enable `prune_current_restart` after verification
- Set `max_age_days` based on debugging needs (30-90 days)
- Use `max_total_size_mb` to prevent disk filling
- Enable `prune_nonexistent_pods` for automatic cleanup

**Hybrid strategy recommended:**
- Combines benefits of all strategies
- Count-based keeps pre-restart context
- Age-based prevents indefinite accumulation
- Size-based prevents disk exhaustion

### Nonexistent Pod Cleanup

**Why separate from auto-pruner?**

Nonexistent pod cleanup has fundamentally different concerns than retention-based pruning:

- **Different scheduling needs**: You might check for deleted pods once per day, but prune by restart count every hour
- **Different purpose**: Garbage collection vs. storage management
- **Independent operation**: Can enable one without the other
- **Simpler configuration**: Only needs enable/disable, interval, and filters

**Architecture:**

```
Startup → Initialize NonexistentPodCleaner → Start background goroutine
                                              ↓
                                        ┌──────────────┐
                                        │   Ticker     │
                                        └──────┬───────┘
                                               │
                                        Every N minutes
                                               │
                                               ↓
                                    Query K8s for existing pods
                                               │
                                    ┌──────────┴──────────┐
                                    │                     │
                             Compare with dumps      Find orphans
                                    │                     │
                                    └──────────┬──────────┘
                                               │
                                        Delete orphaned dumps
                                               │
                                               ↓
                                    Update cleanup_config
                                  (last_run, deleted count)
```

**Configuration:**

```sql
CREATE TABLE cleanup_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT 0,
    interval_minutes INTEGER NOT NULL DEFAULT 1440,
    namespace_filter TEXT,
    pod_filter TEXT,
    dry_run BOOLEAN NOT NULL DEFAULT 0,
    last_run_at TIMESTAMP,
    last_deleted_count INTEGER NOT NULL DEFAULT 0,
    last_deleted_bytes INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
```

**API Endpoints:**

**GET /api/cleanup/config** - Retrieve cleanup configuration
```bash
curl http://dumpserver:8080/api/cleanup/config
```

Response:
```json
{
  "id": 1,
  "enabled": true,
  "interval_minutes": 1440,
  "namespace_filter": "default,production",
  "pod_filter": "myapp-*",
  "dry_run": false,
  "last_run_at": "2026-01-23T15:00:00Z",
  "last_deleted_count": 5,
  "last_deleted_bytes": 524288,
  "last_error": null
}
```

**PUT /api/cleanup/config** - Update configuration and restart cleaner
```bash
curl -X PUT http://dumpserver:8080/api/cleanup/config \
  -H "Content-Type: application/json" \
  -d '{
    "enabled": true,
    "interval_minutes": 1440,
    "namespace_filter": "default,production"
  }'
```

**POST /api/cleanup/run** - Trigger immediate cleanup run
```bash
# Dry run (shows what would be deleted)
curl -X POST http://dumpserver:8080/api/cleanup/run?dry_run=true

# Actual run
curl -X POST http://dumpserver:8080/api/cleanup/run
```

**Algorithm:**

1. Query all dumps from database
2. Apply namespace and pod filters (if configured)
3. Group dumps by pod name
4. For each unique namespace in dumps, query Kubernetes API for existing pods
5. Build map of existing pods: `namespace/pod-name → true`
6. For each pod in dump database:
   - If not in existing pods map: delete all dumps for that pod
7. Update status and return deleted counts

**Requirements:**

- Kubernetes client must be initialized (in-cluster config)
- RBAC permissions to list pods in relevant namespaces
- 30-second timeout per namespace query

**Safety Mechanisms:**

- Dry run mode for testing
- Filters to limit scope (namespace, pod patterns)
- Continues on per-namespace failures (partial success)
- Records errors in database
- Independent from retention pruning (won't accidentally delete too much)

**UI Integration:**

- Separate "Nonexistent Pod Cleanup" section in Data Management modal
- Green theme to distinguish from auto-pruner (blue) and flush (red)
- Enable/disable toggle
- Interval configuration (default: 1440 minutes = 24 hours)
- Namespace and pod filters
- Dry run toggle
- Status display (last run, deleted count, errors)
- Test button (dry run)
- Save button (updates config and restarts cleaner)

**Best Practices:**

**Development/Testing:**
- Use `dry_run: true` initially
- Set moderate interval (60 minutes) for testing
- Use namespace filter to limit scope
- Monitor logs for unexpected deletions

**Production:**
- Longer interval than auto-pruner (1440 minutes = daily)
- Use filters to target specific namespaces if needed
- Enable after verifying RBAC permissions work
- Combine with auto-pruner for complete storage management

**Common Patterns:**

```bash
# Daily cleanup of all namespaces
interval_minutes: 1440
namespace_filter: ""

# Hourly cleanup of specific namespace
interval_minutes: 60
namespace_filter: "staging"

# Weekly cleanup of test pods only
interval_minutes: 10080
pod_filter: "test-*"
```

**Logging:**

```
Nonexistent pod cleaner initialized
Starting nonexistent pod cleanup (interval: 1440 minutes)
Nonexistent pod cleanup: Starting (dry_run=false)
Pod myapp-abc123 no longer exists, deleting 15 dumps (dry_run=false)
Nonexistent pod cleanup: Completed in 2.5s (deleted 15 dumps, 2.1 MB)
Manual nonexistent pod cleanup triggered (dry_run=true)
Manual nonexistent pod cleanup: DRY RUN completed in 1.2s (would delete 5 dumps, 0.8 MB)
Nonexistent pod cleanup stopped
```

## Restart Tracking Implementation

### How It Works

1. **Automatic Detection:**
   - Dump server queries Kubernetes API on upload
   - Gets pod status from `metadata.namespace` and `metadata.name`
   - Extracts restart count from container status
   - Skips oomwatcher sidecar container

2. **RBAC Requirements:**
```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: oomwatcher-dumpserver
rules:
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["get", "list"]
```

3. **Database Storage:**
- Stored in `restart_count` column (nullable integer)
- NULL means restart count unknown (legacy dumps)
- Indexed for efficient queries

4. **UI Implementation:**
- Groups dumps by pod when grouping is enabled
- Detects restart boundaries (change in restart_count)
- Inserts visual divider between restarts
- Shows transition: "🔄 Pod Restart (0 → 1)"

### Container Selection Logic

```go
func getRestartCount(namespace, podName string) *int {
    // Query Kubernetes API
    pod, err := clientset.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})

    // Skip oomwatcher sidecar, get main app container
    for _, container := range pod.Status.ContainerStatuses {
        if container.Name == "oomwatcher" {
            continue
        }
        count := int(container.RestartCount)
        return &count
    }

    // Fallback to first container if no non-sidecar found
    // ...
}
```

## Pprof Integration

### Architecture

The dump server embeds `pprof` and serves heap dumps interactively:

```
User → Web UI → /pprof/{id}/ → Go pprof HTTP handler → Subprocess
                                                           ↓
                                              pprof -http=:0 dump.pb.gz
```

**Implementation:**
- Spawns `go tool pprof -http=:0` subprocess per dump
- Proxies requests to subprocess
- Automatic cleanup on connection close
- Single-use subprocess (security)

**Container Size Impact:**
- Base image: ~15MB
- With Go toolchain: ~550MB
- Trade-off: Convenience vs. image size

### Subprocess Management

```go
// Start pprof subprocess
cmd := exec.Command("go", "tool", "pprof", "-http=:"+port, dumpPath)
cmd.Start()

// Track for cleanup
pprofServers[dumpID] = &pprofServer{
    cmd:  cmd,
    port: port,
    url:  fmt.Sprintf("http://localhost:%d", port),
}

// Cleanup on connection close
defer func() {
    if ps.cmd != nil && ps.cmd.Process != nil {
        ps.cmd.Process.Kill()
    }
    delete(pprofServers, dumpID)
}()
```

**Security considerations:**
- One subprocess per dump (no shared state)
- Automatic cleanup prevents resource leaks
- No persistent network listeners
- Subprocess runs with server's permissions

## Heap Dump Diff View Implementation

### Overview

The diff view allows users to compare two heap dumps to identify memory growth patterns and leak sources. This is implemented by extending the pprof server to support `go tool pprof -base` comparison mode.

### Architecture

```
User → Web UI (select 2 dumps) → /pprof-diff/{base}/{compare}/ → pprof subprocess
                                                                        ↓
                                                      pprof -http=:0 -base={older} {newer}
```

### Frontend Implementation

**Multi-select UI:**
```javascript
// Track selected dumps
let selectedDumps = new Set();

// Selection toggle
function toggleDumpSelection(dumpId) {
    if (selectedDumps.has(dumpId)) {
        selectedDumps.delete(dumpId);
    } else {
        selectedDumps.add(dumpId);
    }
    updateCompareButton();
    renderDumps(); // Re-render for highlighting
}

// Comparison logic
function compareDumps() {
    const [dumpId1, dumpId2] = Array.from(selectedDumps);

    // Get dump objects
    const dump1 = dumps.find(d => d.id === dumpId1);
    const dump2 = dumps.find(d => d.id === dumpId2);

    // Determine chronological order (older as base)
    const date1 = new Date(dump1.captured_at);
    const date2 = new Date(dump2.captured_at);

    let baseFile, compareFile;
    if (date1 < date2) {
        baseFile = dump1.file_path;
        compareFile = dump2.file_path;
    } else {
        baseFile = dump2.file_path;
        compareFile = dump1.file_path;
    }

    // Open diff view
    window.open(`/pprof-diff/${baseFile}/${compareFile}/`, '_blank');
}
```

**UI Elements:**
- Checkbox column on each table row
- "Select all" checkbox in header
- Floating "Compare Selected (2)" button (appears when exactly 2 selected)
- Blue highlighting on selected rows
- Helpful instruction text: "💡 Select 2 dumps to compare..."

### Backend Implementation

**New endpoint handler:**
```go
// cmd/dumpserver/main.go
http.HandleFunc("/pprof-diff/", pprofServer.ServeDiffHTTP)
```

**Diff server logic:**
```go
// pkg/pprof/server.go
func (s *Server) ServeDiffHTTP(w http.ResponseWriter, r *http.Request) {
    // Extract filenames: /pprof-diff/{baseFilename}/{compareFilename}/...
    path := strings.TrimPrefix(r.URL.Path, "/pprof-diff/")
    parts := strings.SplitN(path, "/", 3)

    baseFilename := filepath.Base(parts[0])
    compareFilename := filepath.Base(parts[1])

    // Verify both files exist
    basePath := filepath.Join(s.dumpsDir, baseFilename)
    comparePath := filepath.Join(s.dumpsDir, compareFilename)

    // Get or create diff instance
    inst, err := s.getOrCreateDiff(baseFilename, compareFilename, basePath, comparePath)

    // Proxy request
    inst.proxy.ServeHTTP(w, r)
}

func (s *Server) startPprofDiff(key, basePath, comparePath string) (*instance, error) {
    port := s.nextPort
    s.nextPort++

    addr := fmt.Sprintf("127.0.0.1:%d", port)

    // Spawn pprof with -base flag
    cmd := exec.Command("go", "tool", "pprof",
        "-http="+addr,
        "-no_browser",
        "-base="+basePath,  // Older dump
        comparePath)         // Newer dump

    cmd.Start()

    // Wait for ready, create proxy, return instance
    // ...
}
```

**Instance tracking:**
- Diff instances tracked with composite key: `"base_vs_compare"`
- Same cleanup mechanism as single-dump instances
- Idle timeout: 30 minutes

### How It Works

1. **User selects 2 dumps** - Checkboxes track selection in `Set`
2. **Chronological ordering** - Frontend determines which dump is older
3. **URL construction** - `/pprof-diff/{older-file}/{newer-file}/`
4. **Subprocess spawn** - Backend spawns: `go tool pprof -base={older} {newer}`
5. **Interactive view** - User sees allocation deltas in pprof UI

### Diff View Features

**What pprof shows with -base flag:**
- **Positive values (red)**: Allocations that increased
- **Negative values (green)**: Allocations that decreased
- **Flamegraph**: Focused on growth areas
- **Top view**: Functions ranked by delta
- **Call graph**: Shows growing allocation paths

**Use cases:**
- Compare first vs. last dump in a sequence (leak detection)
- Compare before vs. after restart (identify pre-OOM state)
- Compare same pod across different time periods
- Track down which functions are growing monotonically

### Design Decisions

**Why chronological ordering:**
- Older dump as base is more intuitive for leak analysis
- Shows "what grew FROM this state TO that state"
- User doesn't have to think about ordering

**Why use filenames in URL:**
- Simple, stateless URL structure
- Easy to bookmark and share
- Files already have unique UUIDs

**Why separate endpoint:**
- `/pprof/{file}/` for single dump
- `/pprof-diff/{base}/{compare}/` for comparison
- Clear separation of concerns
- Different subprocess management

**Alternative considered:**
- Query parameter: `/pprof/{file}/?base={other-file}`
- Rejected: Less clear, harder to parse, awkward URL structure

## Automatic Leak Detection Implementation

### Overview

The automatic leak detection system analyzes two heap dumps to identify memory leaks using pattern recognition, heuristics, and growth analysis. It provides confidence-scored findings with actionable suggestions, making debugging significantly faster.

### Architecture

```
User → UI (select 2) → "Analyze" → POST /api/analyze-diff
                                           ↓
                                    analyzer.LeakDetector
                                           ↓
                         Parse pprof profiles (google/pprof library)
                                           ↓
                         Calculate deltas per function
                                           ↓
                         Apply 8 leak detection heuristics
                                           ↓
                         Score & rank by severity/confidence
                                           ↓
                    Return LeakAnalysis JSON → Display in modal
```

### Data Model

**Core Types** (`pkg/analyzer/types.go`):

```go
type LeakAnalysis struct {
    BaseID, CompareID         string
    BaseCapturedAt, CompareCapturedAt time.Time
    TimeDelta                 float64  // hours

    // Memory metrics
    BaseMemoryBytes, CompareMemoryBytes int64
    GrowthBytes               int64
    GrowthPercent             float64
    GrowthRateMBPerHour       float64

    // Findings
    LeakCandidates            []LeakCandidate
    Summary                   string
    Recommendation            string
}

type LeakCandidate struct {
    Function                  string
    SourceFile                string
    Line                      int

    // Growth metrics
    BaseBytes, CompareBytes   int64
    GrowthBytes               int64
    GrowthPercent             float64

    // Scoring
    Confidence                ConfidenceLevel  // HIGH/MEDIUM/LOW
    Severity                  SeverityLevel    // CRITICAL/HIGH/MEDIUM/LOW
    Score                     float64          // 0-100

    // Analysis
    Category                  LeakCategory
    Reason                    string
    Suggestion                string
    Evidence                  []string
}
```

**Leak Categories**:
- `GOROUTINE_LEAK` - Stack growth, goroutines that never exit
- `CONNECTION_LEAK` - HTTP/database connections not closed
- `CACHE_GROWTH` - Unbounded cache with no eviction
- `BUFFER_GROWTH` - bytes.Buffer or strings.Builder accumulation
- `STRING_CONCATENATION` - Inefficient string concatenation in loops
- `SLICE_GROWTH` - Unbounded slice append
- `MAP_GROWTH` - Unbounded map with no cleanup
- `CLOSURE_LEAK` - Closures capturing variables that prevent GC
- `UNKNOWN` - Generic growth pattern

### Detection Algorithm

**Phase 1: Parse Profiles**
```go
// Use github.com/google/pprof/profile library
baseProfile, _ := profile.Parse(baseDumpBytes)
compareProfile, _ := profile.Parse(compareDumpBytes)

// Extract "inuse_space" sample type (current memory usage)
// Aggregate allocations by function name
```

**Phase 2: Calculate Deltas**
```go
// For each function in compare profile:
delta := AllocationDelta{
    Function:      funcName,
    BaseBytes:     baseAlloc.Bytes,
    CompareBytes:  compareAlloc.Bytes,
    GrowthBytes:   compareAlloc.Bytes - baseAlloc.Bytes,
    GrowthPercent: (growth / base) * 100,
}

// Filter: growth >= 1MB AND growth% >= 10%
```

**Phase 3: Apply Heuristics** (`pkg/analyzer/heuristics.go`)

Each heuristic checks function names and source paths for patterns:

1. **Goroutine Leak Detection**
   - Pattern: `runtime.newstack`, `runtime.morestack`, `runtime.newproc`
   - Evidence: Estimate goroutine count (growth MB / 0.002 MB per stack)
   - Confidence: HIGH (runtime patterns are definitive)
   - Suggestion: "Check for goroutines that never exit. Look for missing channel closes or context cancellations."

2. **Connection Leak Detection**
   - Pattern: `net/http.(*persistconn)`, `database/sql.(*db)`, `bufio.newreader`
   - Evidence: Network layer growth
   - Confidence: HIGH for HTTP/DB patterns
   - Suggestion: "Ensure response bodies are closed (defer resp.Body.Close()). Check connection pool configuration."

3. **Cache Growth Detection**
   - Pattern: function/path contains "cache", "lru", "ttl", "memoize"
   - Evidence: Growth percentage (e.g., "Cache doubled in size")
   - Confidence: HIGH when pattern matches
   - Suggestion: "Add size limit to cache (max entries or max bytes). Implement LRU or TTL-based eviction."

4. **Buffer Growth Detection**
   - Pattern: `bytes.buffer`, `strings.builder`, `bufio`
   - Confidence: MEDIUM
   - Suggestion: "Reset or reuse buffers. Consider pooling with sync.Pool."

5. **String Concatenation Detection**
   - Pattern: function contains "string" + "concat", or high string growth
   - Confidence: MEDIUM
   - Suggestion: "Use strings.Builder or bytes.Buffer instead of += for string concatenation"

6. **Slice Growth Detection**
   - Pattern: `makeslice`, `growslice`, `append` with >20MB growth
   - Confidence: MEDIUM
   - Suggestion: "Add capacity limits to slices. Clear old entries periodically. Consider ring buffer."

7. **Map Growth Detection**
   - Pattern: `makemap`, `mapassign`, `mapaccess` with >20MB growth
   - Evidence: Estimate entry count (growth / avg entry size)
   - Confidence: MEDIUM
   - Suggestion: "Add size limits to maps. Implement periodic cleanup or TTL-based map."

8. **Closure Leak Detection**
   - Pattern: function contains ".func" or "closure" with >5MB growth
   - Confidence: MEDIUM
   - Suggestion: "Check for captured variables in closures that prevent GC. Avoid creating closures in loops."

**Phase 4: Confidence Upgrade**
```go
// Upgrade confidence based on growth characteristics:
- Growth > 50MB → upgrade LOW to MEDIUM
- Growth % > 500% → upgrade to HIGH
- Growth rate > 50 MB/hour → upgrade to MEDIUM
```

**Phase 5: Calculate Score**
```go
score := 0.0

// Base score on magnitude (2 points per MB)
score += (growthMB * 2)

// Bonus for high percentage growth
if growthPercent > 200: score += 30
if growthPercent > 100: score += 20
if growthPercent > 50:  score += 10

// Bonus for confidence level
if HIGH:   score *= 1.5
if MEDIUM: score *= 1.2

// Bonus for known pattern
if category != UNKNOWN: score += 15

// Cap at 100
```

**Phase 6: Severity Classification**
```go
if growth >= 100MB: CRITICAL
if growth >= 50MB:  HIGH
if growth >= 10MB:  MEDIUM
if growth < 10MB:   LOW
```

**Phase 7: Generate Summary**
```go
"N high-confidence leaks detected, growing at X.X MB/hour (total growth: Y.Y MB)"
```

### API Implementation

**Endpoint**: `POST /api/analyze-diff`

**Request**:
```json
{
  "base_id": "abc-123",
  "compare_id": "def-456"
}
```

**Response**:
```json
{
  "base_id": "abc-123",
  "compare_id": "def-456",
  "base_captured_at": "2026-01-24T10:00:00Z",
  "compare_captured_at": "2026-01-24T12:00:00Z",
  "time_delta_hours": 2.0,
  "base_memory_bytes": 104857600,
  "compare_memory_bytes": 157286400,
  "growth_bytes": 52428800,
  "growth_percent": 50.0,
  "growth_rate_mb_per_hour": 25.0,
  "summary": "2 high-confidence leaks detected, growing at 25.0 MB/hour",
  "recommendation": "URGENT: Investigate main.(*Cache).Set immediately...",
  "leak_candidates": [
    {
      "function": "main.(*Cache).Set",
      "source_file": "/app/cache/cache.go",
      "line": 42,
      "base_bytes": 16777216,
      "compare_bytes": 58720256,
      "growth_bytes": 41943040,
      "growth_percent": 250.0,
      "confidence": "HIGH",
      "severity": "CRITICAL",
      "score": 95.5,
      "category": "CACHE_GROWTH",
      "reason": "Unbounded cache growth detected",
      "suggestion": "Add size limit to cache (max entries or max bytes). Implement LRU or TTL-based eviction policy.",
      "evidence": [
        "Cache-related function detected",
        "Cache doubled in size (250% growth)"
      ]
    }
  ]
}
```

**Handler** (`cmd/dumpserver/main.go`):
```go
func handleAnalyzeDiff(w http.ResponseWriter, r *http.Request) {
    // Parse request (base_id, compare_id)
    // Fetch dump metadata from database
    // Get file paths
    // Run analysis
    detector := analyzer.NewLeakDetector()
    analysis, err := detector.AnalyzeDumps(
        basePath, comparePath,
        baseDump.CapturedAt, compareDump.CapturedAt,
    )
    // Return JSON
}
```

### UI Implementation

**Dual Button Interface**:
- When 2 dumps selected:
  - **"Compare (2)"** button (blue) - Opens interactive diff view
  - **"🔍 Analyze"** button (red gradient) - Runs leak detection

**Modal Layout**:
```
┌─────────────────────────────────────┐
│  🔍 Leak Analysis Results       [×] │
├─────────────────────────────────────┤
│ [Loading spinner + "Analyzing..."]  │  ← While fetching
│                                     │
│ Summary: "2 high-confidence leaks" │  ← After analysis
│ Recommendation: "URGENT: ..."      │
│                                     │
│ Stats: [Growth] [Rate] [Time]      │
│                                     │
│ Leak Candidates:                    │
│ ┌─────────────────────────────────┐ │
│ │ #1 main.(*Cache).Set   [HIGH]  │ │
│ │    [CRITICAL] [Score: 95]       │ │
│ │    Category: CACHE_GROWTH       │ │
│ │    Issue: Unbounded cache...    │ │
│ │    💡 Add size limit to cache   │ │
│ │    Evidence:                    │ │
│ │    • Cache doubled (250%)       │ │
│ └─────────────────────────────────┘ │
└─────────────────────────────────────┘
```

**Color Coding**:
- **CRITICAL**: Red border/background
- **HIGH**: Orange border/background
- **MEDIUM**: Yellow border/background
- **LOW**: Green border/background

**Confidence Badges**:
- **HIGH**: Red badge
- **MEDIUM**: Yellow badge
- **LOW**: Green badge

**JavaScript** (`index.html`):
```javascript
function analyzeDumps() {
    // Determine older (base) vs newer (compare)
    // Show modal with loading state

    fetch('/api/analyze-diff', {
        method: 'POST',
        body: JSON.stringify({ base_id, compare_id })
    })
    .then(response => response.json())
    .then(analysis => displayAnalysisResults(analysis))
}

function displayAnalysisResults(analysis) {
    // Render summary, recommendation, stats
    // Render each leak candidate as a card
    // Color-code by severity
    // Show badges for confidence/severity/score
}
```

### Design Decisions

**Why pattern-based heuristics instead of ML?**
- Deterministic and explainable (users can understand WHY)
- No training data required
- Fast (sub-second analysis)
- High precision for known patterns
- Can be tuned and extended easily

**Why pprof library instead of command-line parsing?**
- Programmatic access to allocation data
- Type-safe data structures
- Better error handling
- More efficient (no subprocess overhead)
- Access to detailed function/source location info

**Why dual button UI?**
- "Compare" for visual inspection (human-driven)
- "Analyze" for automated diagnosis (AI-driven)
- Users can choose workflow based on need
- Both workflows complement each other

**Why confidence scoring?**
- Reduces false positives
- Helps users prioritize (HIGH confidence first)
- Transparently communicates certainty
- Allows filtering in future enhancements

**Why evidence trail?**
- Builds trust in findings
- Helps users verify detection logic
- Useful for debugging detector itself
- Educational for users learning leak patterns

### Thresholds and Tuning

**Default Thresholds** (configurable):
```go
MinGrowthBytes:      1 MB   // Ignore smaller changes
MinGrowthPercent:    10%    // Ignore small % changes
HighConfidenceBytes: 50 MB  // Threshold for HIGH confidence
CriticalBytes:       100 MB // Threshold for CRITICAL severity
```

**Tuning Recommendations**:
- For low-memory services (<512MB): Lower thresholds (0.5MB, 5%)
- For high-memory services (>4GB): Raise thresholds (10MB, 20%)
- For noisy apps: Increase confidence requirements
- For strict environments: Lower CRITICAL threshold (50MB)

### Known Limitations

**Current Limitations**:
- Only analyzes inuse_space (not alloc_space or other sample types)
- Requires both dumps to be from same binary (function names must match)
- Pattern matching is case-insensitive (may miss some patterns)
- Cannot detect leaks that span >2 dumps (no trend analysis yet)
- No historical tracking (each analysis is independent)

**Future Enhancements**:
- Trend analysis across multiple dumps (monotonic growth detection)
- Database storage of leak candidates for tracking
- False positive suppression (user feedback loop)
- Integration with git to show source code snippets
- Custom heuristics via config file
- Leak prediction (estimate time to OOM)

### Alternative Options Considered

**Option 1: Client-side analysis** (not chosen)
- User downloads dump and runs pprof locally
- Pros: Small container, no server resources
- Cons: Requires Go installed, poor UX

**Option 2: Static HTML export** (not chosen)
- Pre-generate pprof HTML on upload
- Pros: Fast, no subprocess
- Cons: No interactive features, large storage

**Option 3: Embedded pprof** (chosen)
- Spawn pprof subprocess on demand
- Pros: Full interactivity, auto-cleanup
- Cons: Larger container (~550MB)

## Upgrade Guide

### From Pre-SQLite Version

**Before upgrading:**
1. Backup existing dumps directory
2. Note: Old dumps will remain accessible
3. No data loss expected

**Upgrade steps:**
1. Update dump server deployment
2. Database is created automatically on first run
3. Existing dumps are **not** imported automatically
4. New dumps will use database immediately

**What changes:**
- UI shows database-backed dumps
- Old dumps (without DB records) are ignored by UI
- Both old and new dumps coexist on filesystem
- Restart tracking only for new dumps

**Rollback procedure:**
1. Redeploy old dump server version
2. Database file will be ignored
3. Old filesystem-based listing resumes

### Migration Tool (Optional)

To import existing dumps into database:

```bash
# Build migration tool
go run cmd/migrate-dumps/main.go \
  --dumps-dir=/data/dumps \
  --db-path=/data/db/metadata.db

# Dry run
go run cmd/migrate-dumps/main.go --dry-run

# Import
go run cmd/migrate-dumps/main.go
```

**Note:** Migration tool is not included in main repository. Existing dumps without metadata cannot be fully imported (missing namespace, pod name, etc.).

## Development Guide

### Running Locally

```bash
# Start dump server
go run cmd/dumpserver/main.go

# Start sidecar (in separate terminal)
go run cmd/oomwatcher/main.go
```

### Testing

```bash
# Unit tests
go test ./...

# Test migrations
go test ./pkg/storage -run TestMigration

# Integration test (requires K8s cluster)
kubectl apply -f deploy/
```

### Adding New Features

**Adding a new API endpoint:**
1. Add handler function in `cmd/dumpserver/main.go`
2. Register with `http.HandleFunc`
3. Add to API reference in README.md
4. Update UI if needed

**Adding database columns:**
1. Create new migration (see Migration System above)
2. Update `Dump` struct in `pkg/storage/types.go`
3. Update SQL queries in `pkg/storage/queries.go`
4. Test with both old and new databases

**Extending metadata:**
1. Add field to `Dump` struct
2. Update upload handler to accept new field
3. Update sidecar to send new metadata
4. Add migration if database column needed

## Future Enhancements

### Phase 3: Advanced Features (Planned)

**Tagging and Annotations:**
- Add comments to dumps via UI
- Tag dumps with custom labels
- Search by tags/comments

**Export/Import:**
- Export dumps with metadata
- Import from backups
- Dump sets for sharing

**Alerting:**
- Webhook notifications on high memory
- Slack/email integration
- Alert on repeated OOM patterns

### Phase 4: Analysis Tools (Ideas)

**Memory Trend Analysis:**
- Chart memory growth over time
- Predict OOM before it happens
- Compare dumps from same pod

**Diff View:**
- Compare two dumps
- Highlight allocation changes
- Identify leak sources

**Automatic Leak Detection:**
- Analyze multiple dumps from same pod
- Identify growing allocations
- Suggest leak candidates

## Security Considerations

### API Endpoints

**No authentication by default:**
- Flush and prune endpoints have no auth
- Production: Add reverse proxy with auth
- Network policies recommended

**RBAC for restart tracking:**
- ClusterRole to read pods
- Can be restricted to specific namespaces
- Not required (restart tracking optional)

### Data Handling

**Heap dumps contain sensitive data:**
- May include secrets, passwords, tokens
- Access control at network level
- Consider encryption at rest

**Database access:**
- SQLite file is unencrypted
- Readable by anyone with filesystem access
- PVC should have appropriate permissions

## Troubleshooting

### Database Issues

**"database is locked":**
- Multiple processes accessing same DB
- Check for multiple dump server pods
- Use `ReadWriteOnce` PVC

**Migration fails:**
- Check logs for specific error
- Verify schema_migrations table exists
- See Migration Troubleshooting above

**Slow queries:**
- Check for missing indexes
- Analyze with `EXPLAIN QUERY PLAN`
- Consider archiving old dumps

### Restart Tracking

**All restart counts show NULL:**
- Check RBAC permissions
- Verify ServiceAccount is correct
- Check K8s API connectivity from pod

**Restart count is 0 for restarted pods:**
- oomwatcher sidecar being selected
- Should skip containers named "oomwatcher"
- Check container selection logic

### Pprof Issues

**"pprof not found":**
- Go toolchain not in container
- Use Dockerfile.dumpserver to build
- Verify `go tool pprof` works

**Subprocess not cleaning up:**
- Check for orphaned processes
- Verify connection close handlers
- Review pprofServers map for leaks

### UI Issues

**Auto-refresh not working:**
- Check browser console for JavaScript errors
- Verify localStorage is enabled in browser
- Try clearing localStorage and reloading:
  ```javascript
  // In browser console
  localStorage.removeItem('autoRefresh');
  location.reload();
  ```

**Charts not loading / "No data available":**
- Check browser console for API errors
- Verify stats API is responding: `GET /api/stats?hours=1`
- Check server logs for SQL errors
- Ensure dumps have valid `captured_at` timestamps:
  ```bash
  sqlite3 /data/db/metadata.db "SELECT COUNT(*) FROM dumps WHERE captured_at IS NULL"
  ```

**Memory Trend shows wrong time range:**
- Check saved preference in localStorage:
  ```javascript
  // In browser console
  localStorage.getItem('trendInterval');
  ```
- Reset to default (15 minutes):
  ```javascript
  localStorage.setItem('trendInterval', '0.25');
  location.reload();
  ```

**Filters/settings not persisting:**
- Browser localStorage disabled or full
- Private/incognito mode (localStorage cleared on close)
- Check browser storage quota:
  ```javascript
  // In browser console
  navigator.storage.estimate().then(estimate => {
    console.log(estimate.usage, estimate.quota);
  });
  ```
