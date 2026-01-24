// Package metrics provides Prometheus metrics for OOM Watcher
package metrics

import (
	"log"
	"time"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// DumpsTotal tracks the total number of dumps captured
	DumpsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "oom_watcher_dumps_total",
			Help: "Total number of heap dumps captured",
		},
		[]string{"namespace", "deployment"},
	)

	// DumpsByNamespace tracks current number of dumps per namespace
	DumpsByNamespace = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "oom_watcher_dumps_by_namespace",
			Help: "Current number of dumps stored per namespace",
		},
		[]string{"namespace"},
	)

	// MemoryPercent tracks the memory percentage at dump time
	MemoryPercent = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "oom_watcher_memory_percent",
			Help: "Memory usage percentage when dump was captured",
		},
		[]string{"namespace", "pod"},
	)

	// AvgMemoryPercent tracks the average memory percentage across all dumps
	AvgMemoryPercent = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "oom_watcher_avg_memory_percent",
			Help: "Average memory percentage across all recent dumps",
		},
	)

	// TimeSinceLastDump tracks seconds since last dump for each pod
	TimeSinceLastDump = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "oom_watcher_time_since_last_dump_seconds",
			Help: "Seconds since last dump was captured for this pod",
		},
		[]string{"namespace", "pod"},
	)

	// StorageBytes tracks total storage used by dumps
	StorageBytes = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "oom_watcher_storage_bytes",
			Help: "Total storage used by heap dumps in bytes",
		},
	)

	// PodRestartsTotal tracks the total number of pod restarts observed
	PodRestartsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "oom_watcher_pod_restarts_total",
			Help: "Total number of pod restarts observed",
		},
		[]string{"namespace", "pod"},
	)

	// PruneOperationsTotal tracks the number of prune operations
	PruneOperationsTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "oom_watcher_prune_operations_total",
			Help: "Total number of prune operations executed",
		},
	)

	// PrunedDumpsTotal tracks the number of dumps deleted by pruning
	PrunedDumpsTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "oom_watcher_pruned_dumps_total",
			Help: "Total number of dumps deleted by pruning",
		},
	)

	// PrunedBytesTotal tracks the bytes freed by pruning
	PrunedBytesTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "oom_watcher_pruned_bytes_total",
			Help: "Total bytes freed by pruning operations",
		},
	)

	// CleanupOperationsTotal tracks the number of cleanup operations
	CleanupOperationsTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "oom_watcher_cleanup_operations_total",
			Help: "Total number of cleanup operations executed",
		},
	)
)

// Collector periodically collects metrics from the database
type Collector struct {
	db       *storage.DB
	interval time.Duration
	stopCh   chan struct{}
}

// NewCollector creates a new metrics collector
func NewCollector(db *storage.DB, interval time.Duration) *Collector {
	return &Collector{
		db:       db,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
}

// Start begins periodic metrics collection
func (c *Collector) Start() {
	go c.run()
}

// Stop stops the metrics collector
func (c *Collector) Stop() {
	close(c.stopCh)
}

// run is the main collection loop
func (c *Collector) run() {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()

	// Collect immediately on start
	if err := c.Collect(); err != nil {
		log.Printf("Failed to collect metrics: %v", err)
	}

	for {
		select {
		case <-ticker.C:
			if err := c.Collect(); err != nil {
				log.Printf("Failed to collect metrics: %v", err)
			}
		case <-c.stopCh:
			return
		}
	}
}

// Collect gathers metrics from the database
func (c *Collector) Collect() error {
	// Get all dumps
	dumps, err := c.db.ListDumps(&storage.DumpFilter{
		OrderBy: "captured_at DESC",
	})
	if err != nil {
		return err
	}

	// Reset gauges
	DumpsByNamespace.Reset()
	MemoryPercent.Reset()
	TimeSinceLastDump.Reset()

	// Track unique namespaces and pods
	namespaceCount := make(map[string]int)
	lastDumpTime := make(map[string]time.Time) // key: namespace/pod
	totalSize := int64(0)
	totalMemoryPct := 0.0
	dumpCount := 0

	now := time.Now()

	for _, dump := range dumps {
		// Count by namespace
		namespaceCount[dump.Namespace]++

		// Track latest dump time per pod
		podKey := dump.Namespace + "/" + dump.PodName
		if lastTime, exists := lastDumpTime[podKey]; !exists || dump.CapturedAt.After(lastTime) {
			lastDumpTime[podKey] = dump.CapturedAt
			// Update memory percent gauge (most recent per pod)
			MemoryPercent.WithLabelValues(dump.Namespace, dump.PodName).Set(dump.MemoryPercent)
		}

		// Accumulate storage size
		totalSize += dump.FileSize

		// Accumulate memory percentage for average
		totalMemoryPct += dump.MemoryPercent
		dumpCount++
	}

	// Update namespace counts
	for namespace, count := range namespaceCount {
		DumpsByNamespace.WithLabelValues(namespace).Set(float64(count))
	}

	// Update time since last dump for each pod
	for podKey, lastTime := range lastDumpTime {
		// Find the dump to get namespace and pod name
		for _, dump := range dumps {
			if dump.Namespace+"/"+dump.PodName == podKey && dump.CapturedAt.Equal(lastTime) {
				timeSince := now.Sub(lastTime).Seconds()
				TimeSinceLastDump.WithLabelValues(dump.Namespace, dump.PodName).Set(timeSince)
				break
			}
		}
	}

	// Update storage bytes
	StorageBytes.Set(float64(totalSize))

	// Update average memory percent
	if dumpCount > 0 {
		AvgMemoryPercent.Set(totalMemoryPct / float64(dumpCount))
	}

	return nil
}

// RecordDump records metrics when a new dump is captured
func RecordDump(namespace, deployment, podName string, memoryPercent float64, restartCount *int) {
	// Increment counter
	DumpsTotal.WithLabelValues(namespace, deployment).Inc()

	// Update memory percent gauge
	MemoryPercent.WithLabelValues(namespace, podName).Set(memoryPercent)

	// Reset time since last dump for this pod
	TimeSinceLastDump.WithLabelValues(namespace, podName).Set(0)

	// Track restart if this is a new restart count we haven't seen
	// (This is a simple heuristic - real tracking would need state)
	if restartCount != nil && *restartCount > 0 {
		// We increment the counter, but Prometheus counters only go up
		// So this will naturally track total restarts seen
		PodRestartsTotal.WithLabelValues(namespace, podName).Add(float64(*restartCount))
	}
}

// RecordPrune records metrics when a prune operation completes
func RecordPrune(deletedCount int, deletedBytes int64) {
	PruneOperationsTotal.Inc()
	PrunedDumpsTotal.Add(float64(deletedCount))
	PrunedBytesTotal.Add(float64(deletedBytes))
}

// RecordCleanup records metrics when a cleanup operation completes
func RecordCleanup(deletedCount int, deletedBytes int64) {
	CleanupOperationsTotal.Inc()
	PrunedDumpsTotal.Add(float64(deletedCount))
	PrunedBytesTotal.Add(float64(deletedBytes))
}
