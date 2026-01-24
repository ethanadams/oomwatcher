# OOM Watcher Roadmap - Making It Really Awesome

## Current Strengths

OOM Watcher already has a solid foundation with unique value propositions:

- ✨ **Proactive Memory Capture** - Captures heap dumps BEFORE OOM kills occur (unique in the market)
- 🎨 **Modern Web UI** - Beautiful Tailwind-based interface with charts, filtering, and grouping
- 🔄 **Restart Boundary Tracking** - Automatically tracks pod restarts and shows visual boundaries
- 🔥 **Interactive pprof** - One-click flamegraphs and call graphs in the browser
- 📦 **SQLite-backed Metadata** - Rich metadata storage with zero ops overhead
- ✂️ **Smart Pruning** - Keeps N dumps before each restart boundary
- ⚙️ **Automatic Retention Policies** - Background pruning with multiple strategies (count/age/size/hybrid)
- 🧹 **Nonexistent Pod Cleanup** - Automatic removal of dumps for deleted pods with age safety checks
- 📊 **Prometheus Metrics** - Full observability integration with 10+ metrics for monitoring and alerting
- 🚀 **Low Overhead** - 32Mi memory, 10m CPU is negligible
- 🐳 **Kubernetes-native** - Works seamlessly with cgroup v1/v2

## Feature Recommendations

### IMMEDIATE WINS (1-2 days each)

#### 1. Prometheus Metrics Export ✅ **COMPLETED** ⭐ HIGHEST IMPACT

**Problem**: No observability integration - teams can't alert or dashboard on memory trends

**Why Awesome**: Instant integration with existing monitoring stacks (Prometheus, Grafana, Datadog, etc.)

**✅ IMPLEMENTED** (January 2026)

**What We Built**:
- ✅ `/metrics` endpoint with full Prometheus integration
- ✅ **Dump tracking metrics**: `dumps_total`, `dumps_by_namespace`, `memory_percent`, `avg_memory_percent`, `time_since_last_dump_seconds`
- ✅ **Storage metrics**: `storage_bytes`
- ✅ **Pod restart tracking**: `pod_restarts_total`
- ✅ **Pruning metrics**: `prune_operations_total`, `pruned_dumps_total`, `pruned_bytes_total`
- ✅ **Cleanup metrics**: `cleanup_operations_total`
- ✅ **Automatic collection**: Background collector updates metrics every 30 seconds
- ✅ **Real-time updates**: Metrics updated on dump upload, prune, and cleanup operations
- ✅ **Label support**: All metrics include namespace, pod, and deployment labels for filtering
- ✅ **Documentation**: README includes Prometheus config, ServiceMonitor example, and alert rules

**Example Metrics Output**:
```prometheus
# Dump tracking
oom_watcher_dumps_total{namespace="production",deployment="api-server"} 142
oom_watcher_memory_percent{namespace="production",pod="api-server-abc123"} 92.5

# Storage
oom_watcher_storage_bytes 10485760000

# Pod restarts
oom_watcher_pod_restarts_total{namespace="production",pod="api-server-abc123"} 3

# Pruning effectiveness
oom_watcher_pruned_dumps_total 457
oom_watcher_pruned_bytes_total 156749441
```

**Effort**: 4 hours actual
**Impact**: VERY HIGH - Makes OOM Watcher a first-class observability citizen

---

#### 2. Webhook Alerting System ⭐ GAME CHANGER

**Problem**: No proactive notifications when memory thresholds are exceeded or patterns emerge

**Why Awesome**: Catch memory leaks before they cause outages, integrate with existing incident management

**Implementation**:
```yaml
# Webhook configuration (env vars or config file)
WEBHOOK_URL: https://hooks.slack.com/services/XXX
WEBHOOK_EVENTS: dump_captured,repeated_oom,high_memory
WEBHOOK_FILTERS: namespace=production
WEBHOOK_RETRY_ATTEMPTS: 3
```

**Webhook Payload**:
```json
{
  "event": "dump_captured",
  "timestamp": "2026-01-22T12:34:56Z",
  "namespace": "production",
  "pod_name": "api-server-abc123",
  "deployment_name": "api-server",
  "memory_percent": 92.5,
  "memory_usage_mb": 3840,
  "memory_limit_mb": 4096,
  "restart_count": 3,
  "dump_url": "https://oomwatcher.example.com/files/abc-123",
  "pprof_url": "https://oomwatcher.example.com/pprof/abc-123/"
}
```

**Event Types**:
- `dump_captured` - Any time a heap dump is captured
- `high_memory` - Memory exceeds configurable threshold (e.g., 85%)
- `repeated_oom` - Pod has restarted N times in X minutes
- `storage_warning` - Disk usage exceeds threshold

**Integrations**:
- Slack/Discord webhook
- PagerDuty
- OpsGenie
- Generic webhook (custom integrations)

**Effort**: 2-3 days
**Impact**: VERY HIGH - Proactive incident prevention

---

#### 3. Automatic Retention Policies ✅ **COMPLETED**

**Problem**: No automatic cleanup - users must manually prune or risk runaway storage

**Why Awesome**: Set-and-forget storage management for production deployments

**✅ IMPLEMENTED** (January 2026) - **Exceeded original scope!**

**What We Built**:
- ✅ **Database-backed configuration** (not just env vars - fully configurable via API/UI)
- ✅ **Web UI for management** - Full configuration panel in Data Management modal
- ✅ **Multiple retention strategies**: `count`, `age`, `size`, `hybrid`
- ✅ **Count-based retention** - `KeepBeforeRestart` + `MinDumpsPerPod` safety floor
- ✅ **Time-based retention** - `MaxAgeDays` configuration
- ✅ **Storage quota enforcement** - `MaxTotalSizeMB` with oldest-first deletion
- ✅ **Scheduled automatic pruning** - Configurable interval (minutes)
- ✅ **Prune current restart** - Optional with safety checks
- ✅ **Prune nonexistent pods** - Automatic cleanup of dumps for deleted pods
- ✅ **Separate cleanup service** - Independent nonexistent pod cleanup with `min_age_hours`
- ✅ **Dry run mode** - Test retention policies without deleting
- ✅ **Manual trigger** - On-demand prune runs via API
- ✅ **Status tracking** - `last_run_at`, `last_deleted_count`, `last_deleted_bytes`, errors
- ✅ **Max deletes per run** - Rate limiting to prevent runaway deletions
- ✅ **Restart boundary awareness** - Intelligently keeps N dumps before each restart
- ✅ **Filters** - Namespace and pod filters for targeted retention

**API Endpoints**:
```bash
GET  /api/prune/config        # Get configuration
PUT  /api/prune/config        # Update configuration
POST /api/prune/run           # Manual trigger
GET  /api/cleanup/config      # Nonexistent pod cleanup config
PUT  /api/cleanup/config      # Update cleanup config
POST /api/cleanup/run         # Manual cleanup trigger
```

**Still TODO**:
- ❌ Prometheus metrics for retention policy violations
- ❌ Cron-style scheduling (currently interval-based only)

**Effort**: ~2 weeks actual (original estimate: 4-6 hours)
**Impact**: HIGH - Essential for production reliability

---

#### 4. Bulk Export

**Problem**: Can only download dumps one at a time - painful for incident response

**Why Awesome**: Quick forensic export for offline analysis or incident reports

**Implementation**:
```bash
# API endpoint
POST /api/export
{
  "filters": {
    "namespace": "production",
    "deployment": "api-server",
    "start_date": "2026-01-15",
    "end_date": "2026-01-22"
  },
  "include_metadata": true
}

# Returns .tar.gz containing:
- dumps/*.pb.gz (all matching heap dumps)
- metadata.json (structured metadata)
- README.md (export summary)
```

**UI Changes**:
- "Export Filtered Dumps" button above table
- Shows count of dumps to be exported
- Progress indicator for large exports

**Effort**: 4-6 hours
**Impact**: MEDIUM - Frequent user workflow improvement

---

### SHORT-TERM (1-2 weeks)

#### 5. User Annotations & Tags

**Problem**: Can't add context about what was happening during high memory events

**Why Awesome**: Correlate dumps with deployments, incidents, code changes, business events

**Implementation**:
```go
// Database: annotations and tags tables already modeled in storage/models.go!
// Just need to add API endpoints and UI

// API endpoints
POST /api/dumps/{id}/annotations
{
  "text": "Occurred during Black Friday sale spike",
  "author": "alice@example.com"
}

POST /api/dumps/{id}/tags
{
  "tags": ["memory-leak", "prod-incident-456", "needs-investigation"]
}

GET /api/dumps?tags=memory-leak,prod-incident-456
GET /api/dumps?search=Black Friday
```

**UI Changes**:
- Click row to expand, show annotation form
- Tag autocomplete with existing tags
- Filter by tags (multi-select)
- Search annotations (full-text)

**Use Cases**:
- Link dumps to incident IDs
- Track which dumps have been investigated
- Note deployment version or git commit
- Mark false positives

**Effort**: 1-2 days
**Impact**: HIGH - Essential for post-mortem analysis

---

#### 6. Heap Dump Diff View ✅ **COMPLETED** ⭐ CRITICAL FEATURE

**Problem**: Hard to see what's growing between dumps from the same pod

**Why Awesome**: Instantly identify leak sources by comparing allocations over time

**Implementation**:
```bash
# Backend: Use pprof's built-in diff capability
go tool pprof -base=dump1.pb.gz dump2.pb.gz -output=diff.pb.gz

# Or use pprof's HTTP API:
go tool pprof -http=:0 -base=dump1.pb.gz dump2.pb.gz
```

**UI Changes**:
- Multi-select mode: checkbox on each dump
- "Compare Selected (2)" button appears
- Diff view shows:
  - Allocation deltas (+ added, - freed)
  - Growing functions highlighted in red
  - Shrinking functions in green
  - Flame graph showing growth areas
  - Top allocations ranked by delta

**Features**:
- Compare any two dumps (same pod or different)
- Time-series view: compare first vs. last dump in a sequence
- Export diff as text report
- Permalink to diff view

**✅ IMPLEMENTED** (January 2026)

**What We Built**:
- ✅ **Multi-select UI** - Checkboxes on each dump row with "select all" support
- ✅ **Smart comparison button** - Floating "Compare Selected (2)" button appears when exactly 2 dumps are selected
- ✅ **Automatic ordering** - Compares older dump as base vs newer dump (chronologically correct)
- ✅ **Backend diff support** - Extended pprof server to spawn diff instances using `go tool pprof -base`
- ✅ **New endpoint** - `/pprof-diff/{base}/{compare}/` for diff visualization
- ✅ **Interactive diff view** - Full pprof interface showing allocation deltas, growing functions, and flamegraphs
- ✅ **Visual feedback** - Selected rows highlighted in blue
- ✅ **User guidance** - Helpful instruction text above table
- ✅ **Documentation** - Updated README with usage examples and API reference

**Effort**: 4 hours actual (original estimate: 1 week)
**Impact**: VERY HIGH - Core debugging workflow

---

#### 7. Automatic Leak Detection ✅ **COMPLETED**

**Problem**: Manual analysis of memory growth patterns is tedious and error-prone

**Why Awesome**: AI-assisted debugging - automatically identify suspicious allocations

**Implementation**:
```go
// Background analysis job (runs every 10 minutes)
type LeakCandidate struct {
    PodName      string
    FunctionName string
    GrowthRateMB float64  // MB per hour
    Confidence   string   // HIGH, MEDIUM, LOW
    FirstSeen    time.Time
    LastSeen     time.Time
    DumpIDs      []string // Supporting evidence
}

// Algorithm:
1. Group dumps by pod_name
2. Sort by captured_at (chronological)
3. For each function in pprof:
   - Calculate allocation trend (linear regression)
   - Flag if monotonic growth + R² > 0.8
4. Rank by growth rate
5. Store in DB: leak_candidates table
```

**Confidence Levels**:
- **HIGH**: Monotonic growth, R² > 0.9, >3 data points
- **MEDIUM**: Monotonic growth, R² > 0.7
- **LOW**: Appears to be growing but noisy data

**UI Changes**:
- New "Leak Detection" tab
- Table showing ranked leak candidates
- Click to see supporting dumps
- "Mark as investigated" / "Mark as false positive"
- Filter by confidence level

**Features**:
- Automatic analysis of new dumps
- Historical leak tracking
- Export leak report
- Suppress false positives

**✅ IMPLEMENTED** (January 2026)

**What We Built**:
- ✅ **New analyzer package** (`pkg/analyzer`) with comprehensive leak detection engine
- ✅ **pprof parsing** - Uses `github.com/google/pprof/profile` library to parse heap dumps
- ✅ **Pattern-based heuristics** - Detects 8 leak categories:
  - Goroutine leaks (stack growth, leaked goroutines)
  - HTTP/database connection leaks
  - Unbounded cache growth
  - Buffer/string builder growth
  - String concatenation in loops
  - Slice growth
  - Map growth
  - Closure/anonymous function leaks
- ✅ **Confidence scoring** - HIGH/MEDIUM/LOW based on growth patterns and evidence
- ✅ **Severity classification** - CRITICAL (>100MB), HIGH (50-100MB), MEDIUM (10-50MB), LOW (<10MB)
- ✅ **Actionable suggestions** - Specific recommendations for each leak type
- ✅ **Evidence trail** - Shows supporting data (growth rate, estimated goroutines, etc.)
- ✅ **API endpoint** - `POST /api/analyze-diff` with JSON request/response
- ✅ **UI integration** - Beautiful modal with ranked findings, color-coded severity, and badges
- ✅ **Dual button interface** - "Compare" for interactive diff, "Analyze" for leak detection
- ✅ **Smart analysis** - Automatically determines chronological order and calculates growth metrics

**Example Analysis Output**:
```json
{
  "summary": "2 high-confidence leaks detected, growing at 45.2 MB/hour",
  "growth_bytes": 52428800,
  "growth_rate_mb_per_hour": 45.2,
  "leak_candidates": [
    {
      "function": "main.(*Cache).Set",
      "confidence": "HIGH",
      "severity": "CRITICAL",
      "category": "CACHE_GROWTH",
      "growth_bytes": 41943040,
      "growth_percent": 250.5,
      "reason": "Unbounded cache growth detected",
      "suggestion": "Add size limit or TTL-based eviction to cache",
      "evidence": ["Cache doubled in size (251% growth)"]
    }
  ]
}
```

**Effort**: 6 hours actual (original estimate: 1-2 weeks)
**Impact**: VERY HIGH - Automated root cause analysis

---

#### 8. Multi-Language Support

**Problem**: Only works with Go applications - limits adoption

**Why Awesome**: 10x potential user base by supporting Java, Node.js, Python

**Implementation**:
```go
// Abstract the profile reader interface
type ProfileReader interface {
    Parse(data []byte) (*Profile, error)
    Format() string  // "pprof", "hprof", "heapsnapshot", etc.
}

// Supported formats:
- Go: pprof (existing)
- Java: JFR/hprof (via jcmd/VisualVM)
- Node.js: V8 heap snapshots (.heapsnapshot)
- Python: memory_profiler/tracemalloc

// Database changes:
ALTER TABLE dumps ADD COLUMN profile_format TEXT DEFAULT 'pprof';
ALTER TABLE dumps ADD COLUMN runtime_version TEXT;  // "go1.24", "java-17", etc.
```

**Sidecar Changes**:
- Detect application language (from env, labels, or runtime probe)
- Use appropriate dump mechanism per language
- Add metadata: language, runtime version, profile format

**UI Changes**:
- Different visualizations per format
- Filter by language/runtime
- Language-specific analysis (e.g., Java GC logs, Node.js old space)

**Effort**: 2-4 weeks (1 week per language)
**Impact**: VERY HIGH - Dramatically expands market

---

### LONG-TERM (1+ month)

#### 9. Predictive OOM Alerting

**Problem**: Dumps are captured at 90% threshold - what if memory spikes faster than polling interval?

**Why Awesome**: Predict OOMs before they happen, enable proactive auto-scaling

**Implementation**:
```go
// Time-series analysis
type MemoryPrediction struct {
    PodName           string
    CurrentMemoryPct  float64
    GrowthRateMBPerMin float64
    PredictedOOMTime  time.Time
    Confidence        float64  // 0.0 - 1.0
    Model             string   // "linear", "exponential", "ml"
}

// Algorithm options:
1. Linear regression (simple, fast)
2. Exponential smoothing (handles spikes)
3. ML model (LSTM for time-series)

// Alert when:
- Predicted OOM time < 15 minutes
- Confidence > 80%
```

**Integrations**:
- VPA: Recommend memory increase
- HPA: Trigger scale-out
- PagerDuty: Alert on-call engineer
- Slack: "Pod will OOM in 12 minutes with 87% confidence"

**Features**:
- Dashboard showing predictions
- Historical prediction accuracy metrics
- Model tuning per namespace/deployment
- What-if scenarios ("What if we increase memory by 20%?")

**Effort**: 3-4 weeks
**Impact**: GAME CHANGER - Prevents outages entirely

---

#### 10. Continuous Profiling Mode

**Problem**: Only captures on threshold breach - misses gradual leaks that never hit 90%

**Why Awesome**: Full memory history like a flight recorder

**Implementation**:
```yaml
# Sidecar configuration
PROFILING_MODE: continuous  # vs "threshold"
SAMPLE_INTERVAL: 5m
MAX_DUMPS_PER_HOUR: 12
RETENTION_MODE: sliding_window  # Keep last 24h in high resolution

# Storage optimization:
- Store deltas between dumps (saves 70% space)
- Downsample older data (keep every 6h after 7 days)
- Compression: zstd for better ratio
```

**Integration**:
- Pyroscope/Grafana Phlare for continuous profiling view
- Flamegraph timeline (scrub through time)
- "Show me memory at 2:47 PM yesterday"

**Features**:
- Continuous mode with smart sampling
- Delta encoding for efficient storage
- Timeline scrubber in UI
- Query: "Show all functions that grew >10MB today"

**Effort**: 4-6 weeks
**Impact**: HIGH - Catch slow leaks that never hit threshold

---

#### 11. Source Code Integration

**Problem**: Flamegraphs show function names but not actual source code

**Why Awesome**: Jump directly to problematic code lines, see allocations in context

**Implementation**:
```go
// Git integration
type SourceContext struct {
    Repository string  // "github.com/ethan/oomwatcher"
    Commit     string  // "abc123def456"
    FilePath   string  // "cmd/oomwatcher/main.go"
    LineNumber int     // 142
    CodeSnippet string // 5 lines of context
}

// Process:
1. Read git_commit from dump metadata
2. Fetch source from GitHub/GitLab API
3. Parse pprof location data (file:line)
4. Annotate flamegraph nodes with code snippets
5. "This allocation comes from line 142 of handlers/api.go"
```

**Requirements**:
- `GITHUB_TOKEN` or `GITLAB_TOKEN` env var
- Git repo URL in dump metadata
- Source code hosted on GitHub/GitLab/Bitbucket

**UI Changes**:
- Click function in flamegraph → show source code
- Syntax highlighting
- Line numbers with allocation counts
- "View on GitHub" link
- Blame annotations (who wrote this line)

**Effort**: 2-3 weeks
**Impact**: VERY HIGH - Reduces debugging time by 80%

---

#### 12. Interactive Timeline Visualization

**Problem**: Hard to visualize memory trends across restarts over time

**Why Awesome**: See the complete memory story at a glance

**Implementation**:
```javascript
// D3.js timeline visualization
Components:
- X-axis: Time (hours/days)
- Y-axis: Memory percentage (0-100%)
- Points: Individual dumps (click to view)
- Lines: Connect dumps from same pod
- Vertical markers: Pod restarts
- Color coding: By memory percentage (green → yellow → red)
- Hover: Show allocation breakdown tooltip

Features:
- Zoom/pan for different timeframes
- Filter by pod/namespace/deployment
- Brush selection: "Analyze this period"
- Annotation markers on timeline
- Playback mode: Animate memory over time
```

**Like**: AWS CloudWatch Insights but for heap dumps

**Effort**: 2-3 weeks
**Impact**: HIGH - Visual debugging is powerful

---

#### 13. Collaborative Debugging Workspaces

**Problem**: Multiple engineers need to analyze same dumps during incidents

**Why Awesome**: Real-time collaboration with shared context

**Implementation**:
```go
// Multi-user features
- WebSocket-based live updates
- Shared annotation threads (like Google Docs comments)
- Tag team members (@alice, @bob)
- Investigation timeline view
- Workspace: Group related dumps + annotations
- Export workspace as incident report (PDF/Markdown)

// Example workspace:
Title: "Production Memory Leak - Incident #456"
Dumps: [dump1, dump2, dump5, dump9]
Annotations: 12
Collaborators: @alice, @bob, @charlie
Status: Investigating
```

**Auth System**:
- Integrate with K8s RBAC
- OAuth (Google, GitHub, Okta)
- API keys for automation

**Effort**: 4-6 weeks
**Impact**: MEDIUM - Team collaboration enhancement

---

#### 14. Cost Attribution & FinOps

**Problem**: Can't track which teams/apps are consuming resources or causing incidents

**Why Awesome**: Chargeback for infrastructure costs, justify optimization work

**Implementation**:
```go
// Cost tracking
type CostReport struct {
    Namespace     string
    Deployment    string
    CostCenter    string  // From K8s label
    MemoryGBHours float64
    OOMCount      int
    EstimatedCost float64  // GB-hours * cloud rate
}

// Pricing:
- Read from config: AWS/GCP/Azure pricing per GB-hour
- Or integrate with Kubecost
- Factor in OOM incident costs (SLA violations, eng time)

// Reports:
- Monthly cost by namespace/deployment
- Top 10 most expensive apps
- "Your team's OOM incidents cost $2,340 this month"
- Trend: Cost increase/decrease month-over-month
```

**Features**:
- Cost dashboard
- Email reports to team leads
- Budget alerts
- ROI calculator ("Fixing this leak saves $X/month")

**Effort**: 2-3 weeks
**Impact**: MEDIUM - FinOps use case, executive buy-in

---

## Prioritized Implementation Roadmap

### Phase 1: Production-Ready (Week 1-2)

**Goal**: Make OOM Watcher production-grade for enterprise adoption

1. ~~**Prometheus metrics** (4 hours)~~ ✅ **COMPLETED**
2. ~~**Retention policies** (4-6 hours)~~ ✅ **COMPLETED**
3. **Webhook alerting** (2-3 days) ← START HERE

**Outcome**: Integrates with existing observability stack, proactive alerting, automated storage management

**Progress**: 2 of 3 complete (67% done!)
- ✅ Prometheus metrics with full observability integration
- ✅ Retention policies with multiple strategies, Web UI, and API
- ⏳ Webhook alerting remaining

---

### Phase 2: Core Workflows (Week 3-4)

**Goal**: Essential debugging workflows

4. **Annotations & tags** (1-2 days)
5. **Bulk export** (4-6 hours)
6. ~~**Heap dump diff view** (1 week)~~ ✅ **COMPLETED**

**Outcome**: Link dumps to incidents, fast data export, compare allocations

**Progress**: 1 of 3 complete (33% done!)
- ✅ Heap dump diff view with multi-select UI and interactive comparison
- ⏳ Annotations & tags remaining
- ⏳ Bulk export remaining

---

### Phase 3: Intelligence (Month 2)

**Goal**: AI-assisted debugging and leak detection

7. ~~**Automatic leak detection** (1-2 weeks)~~ ✅ **COMPLETED**
8. **Predictive OOM alerting** (3-4 weeks)
9. **Multi-language support** (2-4 weeks, staged rollout)

**Outcome**: Automated root cause analysis, prevent OOMs before they happen, support Java/Node/Python

**Progress**: 1 of 3 complete (33% done!)
- ✅ Automatic leak detection with comprehensive heuristics and UI
- ⏳ Predictive OOM alerting remaining
- ⏳ Multi-language support remaining

---

### Phase 4: Advanced Features (Month 3+)

**Goal**: Best-in-class differentiation

10. **Continuous profiling mode** (4-6 weeks)
11. **Source code integration** (2-3 weeks)
12. **Timeline visualization** (2-3 weeks)
13. **Collaborative workspaces** (4-6 weeks)
14. **Cost attribution** (2-3 weeks)

**Outcome**: Feature parity with commercial APM tools at a fraction of the cost

---

## Success Metrics

Track these to measure impact:

**Adoption**:
- Number of namespaces using OOM Watcher
- Dumps captured per day
- Active users per week

**Value**:
- OOM incidents prevented (from predictive alerts)
- Time to root cause (before vs after leak detection)
- Storage costs saved (from pruning)

**Engagement**:
- Annotations added per week
- Webhook alerts sent
- Diffs viewed per day

---

## Competitive Positioning

After implementing Phases 1-3, OOM Watcher will be:

**Better than commercial APM** (Datadog, New Relic):
- Fraction of the cost
- Proactive capture before OOM
- Open source, self-hosted

**Better than Pyroscope/Phlare**:
- Kubernetes-native
- Restart tracking
- Predictive alerting

**Better than manual debugging**:
- Automated leak detection
- No lost state after OOM
- Centralized storage

**Unique value**: The only tool that combines proactive heap capture, restart tracking, automatic leak detection, and predictive alerting in a single platform.

---

## Quick Start: Highest ROI Features

If you want maximum impact with minimal effort:

**Already Complete** ✅:
1. ~~Prometheus metrics (4 hours)~~ ✅ Done!
2. ~~Retention policies (4 hours)~~ ✅ Done!
3. ~~Heap dump diff view (4 hours)~~ ✅ Done!

**Weekend Project** (2-4 hours):
- Basic webhook alerts ← Highest impact remaining feature!

**One Week Sprint**:
- Complete Phase 1 (add webhooks)
- Annotations & tags
- Bulk export

**One Month Sprint**:
- Phase 1 + Phase 2 complete
- Automatic leak detection
- Basic multi-language support (choose Java or Node.js)

---

## Notes & Considerations

### Architecture

- **Storage**: SQLite is fine up to ~100k dumps. Beyond that, consider PostgreSQL option
- **Analysis Jobs**: Use background workers for leak detection (don't block uploads)
- **Multi-language**: Abstract the "profile reader" interface, plugin architecture
- **Webhooks**: Retry with exponential backoff, dead-letter queue for failed deliveries
- **Metrics**: Use Prometheus client library, standard conventions

### Testing

- Add integration tests for new API endpoints
- Load test with 100k+ dumps in database
- Test webhook reliability with chaos engineering
- Benchmark automatic leak detection algorithm
- Browser testing for new UI features

### Documentation

- Update README.md with new features
- Add Grafana dashboard JSON exports
- Webhook integration examples (Slack, PagerDuty)
- Tutorial: "Debugging a Memory Leak from Start to Finish"
- Video demos of key features

### Community

- Create GitHub Discussions for feature requests
- Blog posts about unique features
- Conference talks (KubeCon, GopherCon)
- Case studies from production users
