package storage

import (
	"time"
)

// Dump represents a heap dump with its metadata
type Dump struct {
	ID              string    `json:"id"`
	Filename        string    `json:"filename"`
	Namespace       string    `json:"namespace"`
	PodName         string    `json:"pod_name"`
	DeploymentName  string    `json:"deployment_name,omitempty"`
	ContainerName   string    `json:"container_name,omitempty"`
	NodeName        string    `json:"node_name,omitempty"`
	RestartCount    *int      `json:"restart_count,omitempty"`
	MemoryPercent   float64   `json:"memory_percent"`
	MemoryUsageBytes *int64   `json:"memory_usage_bytes,omitempty"`
	MemoryLimitBytes *int64   `json:"memory_limit_bytes,omitempty"`
	RapidGrowth     bool      `json:"rapid_growth"`
	GrowthRate      *float64  `json:"growth_rate,omitempty"` // % per second
	FileSize        int64     `json:"file_size"`
	FilePath        string    `json:"file_path"`
	CapturedAt      time.Time `json:"captured_at"`
	UploadedAt      time.Time `json:"uploaded_at"`

	// Rich metadata
	K8sLabels   string `json:"k8s_labels,omitempty"`   // JSON blob
	Annotations string `json:"annotations,omitempty"`  // JSON blob
	GitCommit   string `json:"git_commit,omitempty"`
	GitBranch   string `json:"git_branch,omitempty"`
	AppVersion  string `json:"app_version,omitempty"`

	// Analysis results (future use)
	TotalAllocBytes  *int64 `json:"total_alloc_bytes,omitempty"`
	HeapObjectsCount *int64 `json:"heap_objects_count,omitempty"`
	TopAllocator     string `json:"top_allocator,omitempty"`
}

// Tag represents a tag on a dump
type Tag struct {
	DumpID    string    `json:"dump_id"`
	Tag       string    `json:"tag"`
	CreatedAt time.Time `json:"created_at"`
}

// Annotation represents a user comment on a dump
type Annotation struct {
	ID        int64     `json:"id"`
	DumpID    string    `json:"dump_id"`
	User      string    `json:"user,omitempty"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
}

// DumpFilter holds filter criteria for querying dumps
type DumpFilter struct {
	Namespace      string
	PodName        string
	DeploymentName string
	FromDate       *time.Time
	ToDate         *time.Time
	MinMemoryPct   *float64
	MaxMemoryPct   *float64
	Limit          int
	Offset         int
	OrderBy        string // e.g., "captured_at DESC"
}

// Stats holds aggregate statistics about dumps
type Stats struct {
	TotalDumps      int                `json:"total_dumps"`
	TotalNamespaces int                `json:"total_namespaces"`
	TotalPods       int                `json:"total_pods"`
	AvgMemoryPct    float64            `json:"avg_memory_pct"`
	DumpsByNamespace map[string]int    `json:"dumps_by_namespace"`
	MemoryTimeline  []TimelinePoint    `json:"memory_timeline"`
}

// TimelinePoint represents a point in time with aggregate memory stats
type TimelinePoint struct {
	Date       string  `json:"date"`
	AvgMemory  float64 `json:"avg_memory"`
	MaxMemory  float64 `json:"max_memory"`
	DumpCount  int     `json:"dump_count"`
}

// PruneConfig holds the configuration for the automatic pruner
type PruneConfig struct {
	ID                    int        `json:"id"`
	Enabled               bool       `json:"enabled"`
	IntervalMinutes       int        `json:"interval_minutes"`
	KeepBeforeRestart     int        `json:"keep_before_restart"`
	PruneCurrentRestart   bool       `json:"prune_current_restart"`
	PruneNonexistentPods  bool       `json:"prune_nonexistent_pods"`
	MaxAgeDays            *int       `json:"max_age_days,omitempty"`
	MaxTotalSizeMB        *int       `json:"max_total_size_mb,omitempty"`
	NamespaceFilter       string     `json:"namespace_filter,omitempty"`
	PodFilter             string     `json:"pod_filter,omitempty"`
	MinDumpsPerPod        int        `json:"min_dumps_per_pod"`
	DryRun                bool       `json:"dry_run"`
	LastRunAt             *time.Time `json:"last_run_at,omitempty"`
	LastDeletedCount      int        `json:"last_deleted_count"`
	LastDeletedBytes      int64      `json:"last_deleted_bytes"`
	LastError             string     `json:"last_error,omitempty"`
	RetentionStrategy     string     `json:"retention_strategy"`
	MaxDeletesPerRun      *int       `json:"max_deletes_per_run,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

// CleanupConfig holds the configuration for nonexistent pod cleanup
type CleanupConfig struct {
	ID                int        `json:"id"`
	Enabled           bool       `json:"enabled"`
	IntervalMinutes   int        `json:"interval_minutes"`
	MinAgeHours       *int       `json:"min_age_hours,omitempty"`
	NamespaceFilter   string     `json:"namespace_filter,omitempty"`
	PodFilter         string     `json:"pod_filter,omitempty"`
	DryRun            bool       `json:"dry_run"`
	LastRunAt         *time.Time `json:"last_run_at,omitempty"`
	LastDeletedCount  int        `json:"last_deleted_count"`
	LastDeletedBytes  int64      `json:"last_deleted_bytes"`
	LastError         string     `json:"last_error,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}
