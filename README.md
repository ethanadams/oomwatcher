# OOM Watcher

A Kubernetes sidecar that monitors memory usage and captures Go heap dumps before OOM kills occur.

## How It Works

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
               │   (centralized)    │
               └────────────────────┘
```

1. **OOM Watcher** runs as a sidecar, monitoring container memory via cgroups
2. When memory exceeds the threshold, it fetches a heap profile from your app's pprof endpoint
3. The heap dump is pushed to the centralized **Dump Server** via HTTP
4. Access dumps through the Dump Server's web UI

## Features

- **Automatic Heap Dumps**: Captures Go heap profiles when memory usage exceeds threshold
- **Pod Restart Tracking**: Automatically tracks pod restart counts to identify the last dump before an OOM kill
- **Centralized Storage**: All dumps stored in one place with SQLite metadata and PVC storage
- **Web UI**: Browse, filter, search, and group dumps by namespace, deployment, or pod
- **Interactive pprof**: View dumps directly in browser with flamegraphs and call graphs
- **Data Management**: Prune old dumps before restarts or flush all data via UI or API
- **Sortable Columns**: Click any column header to sort dumps by time, memory, pod, etc.
- **Visual Restart Boundaries**: Red dividers clearly mark when pods restart in the UI
- **Cgroup v1/v2 Support**: Works with both cgroup versions
- **Low Overhead**: Minimal resource usage (32Mi memory, 10m CPU)

## Quick Start

### 1. Deploy the Dump Server

```bash
# Using Helm (recommended - includes RBAC for restart tracking)
helm install oomwatcher ./charts/oomwatcher

# Or manually
kubectl apply -f deploy/rbac.yaml        # ServiceAccount and ClusterRole for dumpserver
kubectl apply -f deploy/pvc.yaml
kubectl apply -f deploy/dumpserver.yaml
```

### 2. Add pprof to Your Go App

```go
import _ "net/http/pprof"

func main() {
    // Start pprof server
    go http.ListenAndServe(":5999", nil)

    // Your app code...
}
```

### 3. Add the Sidecar to Your Deployment

```yaml
spec:
  template:
    spec:
      containers:
        - name: myapp
          image: myapp:latest
          # ... your app config

        - name: oomwatcher
          image: ghcr.io/ethanadams/oomwatcher:latest
          env:
            - name: PPROF_URL
              value: "http://localhost:5999"
            - name: DUMP_SERVER_URL
              value: "http://oomwatcher-dumpserver"
            - name: MEMORY_THRESHOLD
              value: "90"
            - name: POD_NAME
              valueFrom:
                fieldRef:
                  fieldPath: metadata.name
            - name: POD_UID
              valueFrom:
                fieldRef:
                  fieldPath: metadata.uid
            - name: NAMESPACE
              valueFrom:
                fieldRef:
                  fieldPath: metadata.namespace
          volumeMounts:
            - name: host-cgroup
              mountPath: /host-cgroup
              readOnly: true

      volumes:
        - name: host-cgroup
          hostPath:
            path: /sys/fs/cgroup
            type: Directory
```

See `deploy/example-with-sidecar.yaml` for a complete example.

## Configuration

### OOM Watcher

| Variable | Default | Description |
|----------|---------|-------------|
| `PPROF_URL` | `http://localhost:5999` | pprof endpoint URL |
| `DUMP_SERVER_URL` | `http://oomwatcher-dumpserver` | Dump server URL |
| `MEMORY_THRESHOLD` | `90` | Memory % to trigger dump |
| `POLL_INTERVAL` | `5s` | Memory check interval |
| `COOLDOWN_PERIOD` | `60s` | Min time between dumps |
| `POD_NAME` | `unknown` | Pod name (use fieldRef) |
| `POD_UID` | | Pod UID for cgroup lookup (use fieldRef) |
| `NAMESPACE` | `default` | Namespace (use fieldRef) |

### Dump Server

| Variable | Default | Description |
|----------|---------|-------------|
| `DATA_DIR` | `/data` | Base storage directory (contains `/data/dumps` for heap files and `/data/db` for SQLite database) |
| `PORT` | `8080` | HTTP server port |

## Analyzing Heap Dumps

**In the browser:** Click "View" on any dump in the web UI to open the interactive pprof visualization with flamegraph, call graph, and top views.

**Locally:** Download a dump and analyze with go tool pprof:

```bash
# Interactive CLI
go tool pprof heap-default-mypod-20240115-120000-85pct.pb.gz

# Web UI
go tool pprof -http=:8081 heap-default-mypod-20240115-120000-85pct.pb.gz
```

## Pre-built Images

```bash
docker pull ghcr.io/ethanadams/oomwatcher:latest
docker pull ghcr.io/ethanadams/dumpserver:latest
```

## Building from Source

```bash
docker build -t oomwatcher:latest -f Dockerfile .
docker build -t dumpserver:latest -f Dockerfile.dumpserver .
```

## Cgroup Support

Supports both cgroup v1 and v2. The sidecar mounts the host's cgroup filesystem at `/host-cgroup` and uses the pod UID to locate the pod-level cgroup, which reflects the correct aggregate memory limits for all containers in the pod.

## API Reference

### Dump Server Endpoints

| Method | Path | Description |
|--------|------|-------------|
| GET | `/` | Web UI |
| GET | `/health` | Health check |
| GET | `/api/files` | List dumps (JSON) |
| POST | `/api/upload?filename=<name>` | Upload dump |
| POST/DELETE | `/api/prune?confirm=true&keep=N&pod_name=X&prune_current=true` | Prune old dumps before restarts |
| POST/DELETE | `/api/flush?confirm=true` | Delete all dumps and clear database |
| GET | `/files/<filename>` | Download dump |
| GET | `/pprof/<filename>/` | Interactive pprof web UI |

### Prune Old Dumps

Remove dumps captured before pod restarts, keeping only the most recent N dumps before each restart boundary.

```bash
# Prune all pods, keeping only 3 dumps before each restart
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=3"

# Also prune current restart (keep only 3 most recent dumps overall)
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=3&prune_current=true"

# Prune a specific pod
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=5&pod_name=my-app-abc123"

# Response
{
  "deleted_dumps": 27,
  "deleted_bytes": 1048576,
  "deleted_by_pod": {
    "my-app-abc123": 15,
    "my-app-def456": 12
  },
  "keep_per_restart": 3,
  "prune_current": false,
  "status": "success"
}
```

### Flush All Data

⚠️ **Warning**: This permanently deletes all heap dumps and database records.

```bash
# Delete all dumps and clear database
curl -X POST "http://dumpserver:8080/api/flush?confirm=true"

# Response
{
  "deleted_files": 42,
  "status": "success"
}
```

## Storage Management

### When to Use Prune vs. Flush

**Use Prune when:**
- You want to keep recent dumps but clean up old ones
- Storage is filling up but you still need some history
- You want to keep the last few dumps before each restart for analysis
- Regular maintenance (e.g., weekly cleanup)

**Use Flush when:**
- You need a complete clean slate
- Testing/development environments
- After completing analysis and no longer need any dumps

### Recommended Pruning Strategy

For most production environments:

```bash
# Weekly: Keep 3 dumps before each restart + 3 most recent overall
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=3&prune_current=true"
```

This approach:
- Preserves the 3 most recent dumps before each OOM event
- Also trims long-running pods that haven't restarted
- Prevents unbounded storage growth
- Keeps enough history for debugging

For critical applications that need more history:

```bash
# Keep more dumps for forensic analysis
curl -X POST "http://dumpserver:8080/api/prune?confirm=true&keep=10&prune_current=true"
```

## Developer Documentation

For technical architecture, database schema, and development guide, see [CLAUDE.md](./CLAUDE.md).
