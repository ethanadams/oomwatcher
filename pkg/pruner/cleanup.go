// Package pruner provides automatic cleanup of orphaned dumps
package pruner

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethan/oomwatcher/pkg/metrics"
	"github.com/ethan/oomwatcher/pkg/storage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// NonexistentPodCleaner manages automatic cleanup of dumps for deleted pods
type NonexistentPodCleaner struct {
	db        *storage.DB
	k8sClient *kubernetes.Clientset
	dumpsDir  string
	ticker    *time.Ticker
	stopCh    chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	running   bool
}

// NewCleaner creates a new NonexistentPodCleaner
func NewCleaner(db *storage.DB, k8sClient *kubernetes.Clientset, dumpsDir string) *NonexistentPodCleaner {
	ctx, cancel := context.WithCancel(context.Background())
	return &NonexistentPodCleaner{
		db:        db,
		k8sClient: k8sClient,
		dumpsDir:  dumpsDir,
		stopCh:    make(chan struct{}),
		ctx:       ctx,
		cancel:    cancel,
	}
}

// Start starts the cleanup goroutine
func (c *NonexistentPodCleaner) Start() error {
	config, err := c.db.GetCleanupConfig()
	if err != nil {
		return fmt.Errorf("getting cleanup config: %w", err)
	}

	if !config.Enabled {
		log.Println("Nonexistent pod cleanup is disabled")
		return nil
	}

	if c.k8sClient == nil {
		return fmt.Errorf("kubernetes client not available - cannot run nonexistent pod cleanup")
	}

	// Recreate channels if needed (after a previous Stop)
	if c.stopCh == nil {
		c.stopCh = make(chan struct{})
	}
	if c.ctx == nil || c.ctx.Err() != nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
	}

	log.Printf("Starting nonexistent pod cleanup (interval: %d minutes)", config.IntervalMinutes)

	// Create ticker with configured interval
	c.ticker = time.NewTicker(time.Duration(config.IntervalMinutes) * time.Minute)
	c.running = true

	go c.run()

	return nil
}

// Stop stops the cleanup goroutine
func (c *NonexistentPodCleaner) Stop() {
	if !c.running {
		return // Already stopped
	}

	c.running = false

	if c.ticker != nil {
		c.ticker.Stop()
		c.ticker = nil
	}

	if c.cancel != nil {
		c.cancel()
	}

	if c.stopCh != nil {
		close(c.stopCh)
		c.stopCh = nil
	}

	log.Println("Nonexistent pod cleanup stopped")
}

// Restart restarts the cleanup with new configuration
func (c *NonexistentPodCleaner) Restart() error {
	c.Stop()
	time.Sleep(100 * time.Millisecond) // Brief pause
	return c.Start()
}

// run is the main cleanup loop
func (c *NonexistentPodCleaner) run() {
	for {
		select {
		case <-c.ticker.C:
			if err := c.executeCleanup(); err != nil {
				log.Printf("Nonexistent pod cleanup error: %v", err)
			}
		case <-c.stopCh:
			return
		case <-c.ctx.Done():
			return
		}
	}
}

// executeCleanup performs a single cleanup operation
func (c *NonexistentPodCleaner) executeCleanup() error {
	config, err := c.db.GetCleanupConfig()
	if err != nil {
		return fmt.Errorf("getting cleanup config: %w", err)
	}

	if !config.Enabled {
		log.Println("Nonexistent pod cleanup is disabled, skipping")
		return nil
	}

	log.Printf("Nonexistent pod cleanup: Starting (dry_run=%v)", config.DryRun)

	startTime := time.Now()
	deletedCount := 0
	deletedBytes := int64(0)
	var lastError string

	// Execute cleanup
	deleted, bytes, err := c.cleanupNonexistentPods(config)
	deletedCount += deleted
	deletedBytes += bytes

	if err != nil {
		lastError = err.Error()
		log.Printf("Nonexistent pod cleanup error: %v", err)
	}

	// Update status (only if not dry run)
	if !config.DryRun {
		if updateErr := c.db.UpdateCleanupStatus(deletedCount, deletedBytes, lastError); updateErr != nil {
			log.Printf("Failed to update cleanup status: %v", updateErr)
		}
		// Record metrics
		if deletedCount > 0 {
			metrics.RecordCleanup(deletedCount, deletedBytes)
		}
	}

	duration := time.Since(startTime)
	if config.DryRun {
		log.Printf("Nonexistent pod cleanup: DRY RUN completed in %v (would delete %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	} else {
		log.Printf("Nonexistent pod cleanup: Completed in %v (deleted %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	}

	return nil
}

// RunNow triggers an immediate cleanup run (manual trigger)
// Returns the number of deleted dumps, deleted bytes, and any error
func (c *NonexistentPodCleaner) RunNow(ctx context.Context, dryRun bool) (int, int64, error) {
	log.Printf("Manual nonexistent pod cleanup triggered (dry_run=%v)", dryRun)

	config, err := c.db.GetCleanupConfig()
	if err != nil {
		return 0, 0, fmt.Errorf("getting cleanup config: %w", err)
	}

	// Override dry_run setting for this manual run
	originalDryRun := config.DryRun
	config.DryRun = dryRun

	startTime := time.Now()
	deletedCount, deletedBytes, err := c.cleanupNonexistentPods(config)

	var lastError string
	if err != nil {
		lastError = err.Error()
	}

	// Update status (only if not dry run)
	if !dryRun {
		if updateErr := c.db.UpdateCleanupStatus(deletedCount, deletedBytes, lastError); updateErr != nil {
			log.Printf("Failed to update cleanup status: %v", updateErr)
		}
		// Record metrics
		if deletedCount > 0 {
			metrics.RecordCleanup(deletedCount, deletedBytes)
		}
	}

	// Restore original dry_run setting
	config.DryRun = originalDryRun

	duration := time.Since(startTime)
	if dryRun {
		log.Printf("Manual nonexistent pod cleanup: DRY RUN completed in %v (would delete %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	} else {
		log.Printf("Manual nonexistent pod cleanup: Completed in %v (deleted %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	}

	return deletedCount, deletedBytes, err
}

// cleanupNonexistentPods deletes dumps for pods that no longer exist
func (c *NonexistentPodCleaner) cleanupNonexistentPods(config *storage.CleanupConfig) (int, int64, error) {
	if c.k8sClient == nil {
		return 0, 0, fmt.Errorf("kubernetes client not available")
	}

	// Get all dumps (apply filters if configured)
	filter := &storage.DumpFilter{
		OrderBy: "pod_name, captured_at ASC",
	}

	// Apply namespace filter
	if config.NamespaceFilter != "" {
		// For simplicity, we'll filter in memory after fetching
		// A more efficient implementation would use SQL WHERE clause
	}

	dumps, err := c.db.ListDumps(filter)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to list dumps: %w", err)
	}

	// Apply namespace filter in memory
	var filteredDumps []storage.Dump
	if config.NamespaceFilter != "" {
		allowedNamespaces := make(map[string]bool)
		for _, ns := range strings.Split(config.NamespaceFilter, ",") {
			allowedNamespaces[strings.TrimSpace(ns)] = true
		}
		for _, dump := range dumps {
			if allowedNamespaces[dump.Namespace] {
				filteredDumps = append(filteredDumps, dump)
			}
		}
	} else {
		filteredDumps = dumps
	}

	// Apply pod filter in memory
	if config.PodFilter != "" {
		var podFilteredDumps []storage.Dump
		patterns := strings.Split(config.PodFilter, ",")
		for _, dump := range filteredDumps {
			for _, pattern := range patterns {
				pattern = strings.TrimSpace(pattern)
				// Simple wildcard matching (prefix/suffix)
				if strings.HasSuffix(pattern, "*") {
					prefix := strings.TrimSuffix(pattern, "*")
					if strings.HasPrefix(dump.PodName, prefix) {
						podFilteredDumps = append(podFilteredDumps, dump)
						break
					}
				} else if strings.HasPrefix(pattern, "*") {
					suffix := strings.TrimPrefix(pattern, "*")
					if strings.HasSuffix(dump.PodName, suffix) {
						podFilteredDumps = append(podFilteredDumps, dump)
						break
					}
				} else {
					// Exact match
					if dump.PodName == pattern {
						podFilteredDumps = append(podFilteredDumps, dump)
						break
					}
				}
			}
		}
		filteredDumps = podFilteredDumps
	}

	// Group dumps by pod
	podDumps := make(map[string][]storage.Dump)
	for _, dump := range filteredDumps {
		podDumps[dump.PodName] = append(podDumps[dump.PodName], dump)
	}

	// Get list of existing pods from Kubernetes
	existingPods := make(map[string]bool)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Get all unique namespaces from dumps
	namespaces := make(map[string]bool)
	for _, dump := range filteredDumps {
		if dump.Namespace != "" {
			namespaces[dump.Namespace] = true
		}
	}

	// Query each namespace for pods
	var queryErrors []string
	for ns := range namespaces {
		podList, err := c.k8sClient.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			queryErrors = append(queryErrors, fmt.Sprintf("Failed to list pods in namespace %s: %v", ns, err))
			continue
		}
		for _, pod := range podList.Items {
			existingPods[ns+"/"+pod.Name] = true
		}
	}

	// Delete dumps for pods that don't exist
	deletedCount := 0
	deletedSize := int64(0)
	var deleteErrors []string

	for pod, dumps := range podDumps {
		if len(dumps) == 0 {
			continue
		}
		namespace := dumps[0].Namespace
		podKey := namespace + "/" + pod

		if !existingPods[podKey] {
			// Check if minimum age requirement is met (if configured)
			if config.MinAgeHours != nil {
				// Find the most recent dump for this pod
				var mostRecentTime time.Time
				for _, dump := range dumps {
					if dump.CapturedAt.After(mostRecentTime) {
						mostRecentTime = dump.CapturedAt
					}
				}

				// Calculate age of most recent dump
				ageHours := time.Since(mostRecentTime).Hours()
				minAge := float64(*config.MinAgeHours)

				if ageHours < minAge {
					log.Printf("Pod %s no longer exists, but most recent dump is only %.1f hours old (min age: %.0f hours) - skipping",
						pod, ageHours, minAge)
					continue
				}
			}

			log.Printf("Pod %s no longer exists, deleting %d dumps (dry_run=%v)", pod, len(dumps), config.DryRun)
			for _, dump := range dumps {
				deletedSize += dump.FileSize

				if !config.DryRun {
					// Delete file
					filePath := filepath.Join(c.dumpsDir, dump.FilePath)
					if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
						deleteErrors = append(deleteErrors, fmt.Sprintf("%s: %v", dump.Filename, err))
					}

					// Delete from database
					if err := c.db.DeleteDump(dump.ID); err != nil {
						deleteErrors = append(deleteErrors, fmt.Sprintf("db %s: %v", dump.ID, err))
					} else {
						deletedCount++
					}
				} else {
					// Dry run - just count
					deletedCount++
				}
			}
		}
	}

	if len(queryErrors) > 0 || len(deleteErrors) > 0 {
		allErrors := append(queryErrors, deleteErrors...)
		return deletedCount, deletedSize, fmt.Errorf("cleanup completed with errors: %s", strings.Join(allErrors, "; "))
	}

	return deletedCount, deletedSize, nil
}
