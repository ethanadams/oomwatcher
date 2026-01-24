// Package pruner provides automatic pruning of old heap dumps
package pruner

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ethan/oomwatcher/pkg/metrics"
	"github.com/ethan/oomwatcher/pkg/storage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// AutoPruner manages automatic pruning of old dumps
type AutoPruner struct {
	db        *storage.DB
	k8sClient *kubernetes.Clientset
	dumpsDir  string
	ticker    *time.Ticker
	stopCh    chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	running   bool
}

// New creates a new AutoPruner
func New(db *storage.DB, k8sClient *kubernetes.Clientset, dumpsDir string) *AutoPruner {
	ctx, cancel := context.WithCancel(context.Background())
	return &AutoPruner{
		db:        db,
		k8sClient: k8sClient,
		dumpsDir:  dumpsDir,
		stopCh:    make(chan struct{}),
		ctx:       ctx,
		cancel:    cancel,
	}
}

// Start starts the auto-pruner goroutine
func (p *AutoPruner) Start() error {
	config, err := p.db.GetPruneConfig()
	if err != nil {
		return fmt.Errorf("getting prune config: %w", err)
	}

	if !config.Enabled {
		log.Println("Auto-pruner is disabled")
		return nil
	}

	// Recreate channels if needed (after a previous Stop)
	if p.stopCh == nil {
		p.stopCh = make(chan struct{})
	}
	if p.ctx == nil || p.ctx.Err() != nil {
		p.ctx, p.cancel = context.WithCancel(context.Background())
	}

	log.Printf("Starting auto-pruner (interval: %d minutes)", config.IntervalMinutes)

	// Create ticker with configured interval
	p.ticker = time.NewTicker(time.Duration(config.IntervalMinutes) * time.Minute)
	p.running = true

	go p.run()

	return nil
}

// Stop stops the auto-pruner
func (p *AutoPruner) Stop() {
	if !p.running {
		return // Already stopped
	}

	p.running = false

	if p.ticker != nil {
		p.ticker.Stop()
		p.ticker = nil
	}

	if p.cancel != nil {
		p.cancel()
	}

	if p.stopCh != nil {
		close(p.stopCh)
		p.stopCh = nil
	}

	log.Println("Auto-pruner stopped")
}

// Restart restarts the auto-pruner with new configuration
func (p *AutoPruner) Restart() error {
	p.Stop()
	time.Sleep(100 * time.Millisecond) // Brief pause
	return p.Start()
}

// RunNow triggers an immediate prune run (manual trigger)
// Returns the number of deleted dumps, deleted bytes, and any error
func (p *AutoPruner) RunNow(ctx context.Context, dryRun bool) (int, int64, error) {
	log.Printf("Manual prune triggered (dry_run=%v)", dryRun)

	config, err := p.db.GetPruneConfig()
	if err != nil {
		return 0, 0, fmt.Errorf("getting prune config: %w", err)
	}

	// Override dry_run setting for this manual run
	originalDryRun := config.DryRun
	config.DryRun = dryRun

	startTime := time.Now()
	deletedCount := 0
	deletedBytes := int64(0)
	var lastError string

	// Execute pruning based on strategy
	switch config.RetentionStrategy {
	case "count":
		deletedCount, deletedBytes, err = p.pruneByCount(config)
	case "age":
		deletedCount, deletedBytes, err = p.pruneByAge(config)
	case "size":
		deletedCount, deletedBytes, err = p.pruneBySize(config)
	case "hybrid":
		deletedCount, deletedBytes, err = p.pruneHybrid(config)
	default:
		err = fmt.Errorf("unknown retention strategy: %s", config.RetentionStrategy)
	}

	if err != nil {
		lastError = err.Error()
	}

	// Update status (only if not dry run)
	if !dryRun {
		if updateErr := p.db.UpdatePruneStatus(deletedCount, deletedBytes, lastError); updateErr != nil {
			log.Printf("Failed to update prune status: %v", updateErr)
		}
		// Record metrics
		if deletedCount > 0 {
			metrics.RecordPrune(deletedCount, deletedBytes)
		}
	}

	// Restore original dry_run setting
	config.DryRun = originalDryRun

	duration := time.Since(startTime)
	if dryRun {
		log.Printf("Manual prune: DRY RUN completed in %v (would delete %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	} else {
		log.Printf("Manual prune: Completed in %v (deleted %d dumps, %.1f MB)",
			duration, deletedCount, float64(deletedBytes)/(1024*1024))
	}

	return deletedCount, deletedBytes, err
}

// run is the main pruner loop
func (p *AutoPruner) run() {
	for {
		select {
		case <-p.ticker.C:
			if err := p.executePrune(); err != nil {
				log.Printf("Auto-prune error: %v", err)
			}
		case <-p.stopCh:
			return
		case <-p.ctx.Done():
			return
		}
	}
}

// executePrune performs a single prune operation
func (p *AutoPruner) executePrune() error {
	config, err := p.db.GetPruneConfig()
	if err != nil {
		return fmt.Errorf("getting prune config: %w", err)
	}

	if !config.Enabled {
		log.Println("Auto-pruner is disabled, skipping")
		return nil
	}

	log.Printf("Auto-prune: Starting (strategy=%s, dry_run=%v)", config.RetentionStrategy, config.DryRun)

	startTime := time.Now()
	deletedCount := 0
	deletedBytes := int64(0)
	var lastError string

	// Execute pruning based on strategy
	switch config.RetentionStrategy {
	case "count":
		deletedCount, deletedBytes, err = p.pruneByCount(config)
	case "age":
		deletedCount, deletedBytes, err = p.pruneByAge(config)
	case "size":
		deletedCount, deletedBytes, err = p.pruneBySize(config)
	case "hybrid":
		deletedCount, deletedBytes, err = p.pruneHybrid(config)
	default:
		err = fmt.Errorf("unknown retention strategy: %s", config.RetentionStrategy)
	}

	if err != nil {
		lastError = err.Error()
		log.Printf("Auto-prune error: %v", err)
	}

	// Update status
	if updateErr := p.db.UpdatePruneStatus(deletedCount, deletedBytes, lastError); updateErr != nil {
		log.Printf("Failed to update prune status: %v", updateErr)
	}

	// Record metrics (only for non-dry-run)
	if !config.DryRun && deletedCount > 0 {
		metrics.RecordPrune(deletedCount, deletedBytes)
	}

	duration := time.Since(startTime)
	if config.DryRun {
		log.Printf("Auto-prune: DRY RUN completed in %v (would delete %d dumps, %d MB)",
			duration, deletedCount, deletedBytes/(1024*1024))
	} else {
		log.Printf("Auto-prune: Completed in %v (deleted %d dumps, %d MB)",
			duration, deletedCount, deletedBytes/(1024*1024))
	}

	return err
}

// pruneByCount prunes based on dump counts (restart boundaries)
func (p *AutoPruner) pruneByCount(config *storage.PruneConfig) (int, int64, error) {
	filter := p.buildFilter(config)
	dumps, err := p.db.ListDumps(filter)
	if err != nil {
		return 0, 0, fmt.Errorf("listing dumps: %w", err)
	}

	// Group dumps by pod
	podDumps := make(map[string][]storage.Dump)
	for _, dump := range dumps {
		podDumps[dump.PodName] = append(podDumps[dump.PodName], dump)
	}

	deletedCount := 0
	deletedBytes := int64(0)
	totalDeletes := 0

	// Handle nonexistent pods first
	if config.PruneNonexistentPods {
		count, bytes, err := p.pruneNonexistentPods(config, podDumps)
		if err != nil {
			log.Printf("Warning: Failed to prune nonexistent pods: %v", err)
		} else {
			deletedCount += count
			deletedBytes += bytes
			totalDeletes += count
		}
	}

	// Process each pod
	for pod, dumps := range podDumps {
		// Check minDumpsPerPod
		if len(dumps) <= config.MinDumpsPerPod {
			continue
		}

		// Sort by captured_at
		sort.Slice(dumps, func(i, j int) bool {
			return dumps[i].CapturedAt.Before(dumps[j].CapturedAt)
		})

		// Find restart boundaries and mark dumps for deletion
		var toDelete []storage.Dump
		currentRestartCount := -1
		var dumpsInCurrentRestart []storage.Dump

		for _, dump := range dumps {
			restartCount := -1
			if dump.RestartCount != nil {
				restartCount = *dump.RestartCount
			}

			// Restart boundary detected
			if currentRestartCount != -1 && restartCount != currentRestartCount {
				// Keep only the last N dumps before the restart
				if len(dumpsInCurrentRestart) > config.KeepBeforeRestart {
					toDelete = append(toDelete, dumpsInCurrentRestart[:len(dumpsInCurrentRestart)-config.KeepBeforeRestart]...)
				}
				// Start new restart group
				dumpsInCurrentRestart = []storage.Dump{dump}
				currentRestartCount = restartCount
			} else {
				// Same restart count or first dump
				dumpsInCurrentRestart = append(dumpsInCurrentRestart, dump)
				currentRestartCount = restartCount
			}
		}

		// Handle the current restart group
		if config.PruneCurrentRestart {
			// For current restart, keep at least MinDumpsPerPod or KeepBeforeRestart, whichever is greater
			keepCount := max(config.KeepBeforeRestart, config.MinDumpsPerPod)

			if len(dumpsInCurrentRestart) > keepCount {
				toDelete = append(toDelete, dumpsInCurrentRestart[:len(dumpsInCurrentRestart)-keepCount]...)
			}
		}

		// Ensure we don't violate MinDumpsPerPod after all deletions
		remainingCount := len(dumps) - len(toDelete)
		if remainingCount < config.MinDumpsPerPod {
			// Reduce deletions to meet MinDumpsPerPod requirement
			excessDeletes := config.MinDumpsPerPod - remainingCount
			if excessDeletes >= len(toDelete) {
				// Can't delete any without violating MinDumpsPerPod
				toDelete = nil
			} else {
				// Remove the most recent dumps from deletion list
				toDelete = toDelete[:len(toDelete)-excessDeletes]
			}
		}

		// Delete marked dumps
		for _, dump := range toDelete {
			// Check max deletes limit
			if config.MaxDeletesPerRun != nil && totalDeletes >= *config.MaxDeletesPerRun {
				log.Printf("Auto-prune: Reached max deletes per run (%d), stopping", *config.MaxDeletesPerRun)
				return deletedCount, deletedBytes, nil
			}

			if !config.DryRun {
				// Delete file
				filePath := filepath.Join(p.dumpsDir, dump.FilePath)
				if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
					log.Printf("Warning: Failed to delete file %s: %v", dump.Filename, err)
				} else {
					deletedBytes += dump.FileSize
				}

				// Delete from database
				if err := p.db.DeleteDump(dump.ID); err != nil {
					log.Printf("Warning: Failed to delete dump %s from DB: %v", dump.ID, err)
				} else {
					deletedCount++
					totalDeletes++
				}
			} else {
				// Dry run - just count
				deletedCount++
				deletedBytes += dump.FileSize
				totalDeletes++
			}
		}

		log.Printf("Auto-prune: Pod %s - would delete %d dumps", pod, len(toDelete))
	}

	return deletedCount, deletedBytes, nil
}

// pruneByAge prunes dumps older than maxAgeDays
func (p *AutoPruner) pruneByAge(config *storage.PruneConfig) (int, int64, error) {
	if config.MaxAgeDays == nil || *config.MaxAgeDays <= 0 {
		return 0, 0, nil // No age limit configured
	}

	cutoffDate := time.Now().AddDate(0, 0, -*config.MaxAgeDays)
	filter := p.buildFilter(config)
	filter.ToDate = &cutoffDate // Only get dumps older than cutoff

	dumps, err := p.db.ListDumps(filter)
	if err != nil {
		return 0, 0, fmt.Errorf("listing dumps: %w", err)
	}

	// Group by pod to respect minDumpsPerPod
	podDumps := make(map[string][]storage.Dump)
	for _, dump := range dumps {
		podDumps[dump.PodName] = append(podDumps[dump.PodName], dump)
	}

	deletedCount := 0
	deletedBytes := int64(0)

	for pod, dumps := range podDumps {
		// Check total dumps for this pod
		allDumpsFilter := &storage.DumpFilter{PodName: pod}
		allDumps, err := p.db.ListDumps(allDumpsFilter)
		if err != nil {
			continue
		}

		// Calculate how many we can delete while respecting minDumpsPerPod
		canDelete := len(allDumps) - config.MinDumpsPerPod
		if canDelete <= 0 {
			continue
		}

		// Delete old dumps (up to canDelete)
		for i, dump := range dumps {
			if i >= canDelete {
				break
			}

			if config.MaxDeletesPerRun != nil && deletedCount >= *config.MaxDeletesPerRun {
				return deletedCount, deletedBytes, nil
			}

			if !config.DryRun {
				filePath := filepath.Join(p.dumpsDir, dump.FilePath)
				if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
					log.Printf("Warning: Failed to delete file %s: %v", dump.Filename, err)
				} else {
					deletedBytes += dump.FileSize
				}

				if err := p.db.DeleteDump(dump.ID); err != nil {
					log.Printf("Warning: Failed to delete dump %s from DB: %v", dump.ID, err)
				} else {
					deletedCount++
				}
			} else {
				deletedCount++
				deletedBytes += dump.FileSize
			}
		}
	}

	return deletedCount, deletedBytes, nil
}

// pruneBySize prunes oldest dumps when total size exceeds limit
func (p *AutoPruner) pruneBySize(config *storage.PruneConfig) (int, int64, error) {
	if config.MaxTotalSizeMB == nil || *config.MaxTotalSizeMB <= 0 {
		return 0, 0, nil // No size limit configured
	}

	maxBytes := int64(*config.MaxTotalSizeMB) * 1024 * 1024

	// Get all dumps
	filter := p.buildFilter(config)
	dumps, err := p.db.ListDumps(filter)
	if err != nil {
		return 0, 0, fmt.Errorf("listing dumps: %w", err)
	}

	// Calculate total size
	var totalSize int64
	for _, dump := range dumps {
		totalSize += dump.FileSize
	}

	if totalSize <= maxBytes {
		return 0, 0, nil // Under limit
	}

	// Sort by date (oldest first)
	sort.Slice(dumps, func(i, j int) bool {
		return dumps[i].CapturedAt.Before(dumps[j].CapturedAt)
	})

	// Delete oldest until under limit
	deletedCount := 0
	deletedBytes := int64(0)
	currentSize := totalSize

	for _, dump := range dumps {
		if currentSize <= maxBytes {
			break
		}

		if config.MaxDeletesPerRun != nil && deletedCount >= *config.MaxDeletesPerRun {
			break
		}

		// Check minDumpsPerPod
		podDumpsFilter := &storage.DumpFilter{PodName: dump.PodName}
		podDumps, _ := p.db.ListDumps(podDumpsFilter)
		if len(podDumps) <= config.MinDumpsPerPod {
			continue
		}

		if !config.DryRun {
			filePath := filepath.Join(p.dumpsDir, dump.FilePath)
			if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
				log.Printf("Warning: Failed to delete file %s: %v", dump.Filename, err)
			} else {
				deletedBytes += dump.FileSize
				currentSize -= dump.FileSize
			}

			if err := p.db.DeleteDump(dump.ID); err != nil {
				log.Printf("Warning: Failed to delete dump %s from DB: %v", dump.ID, err)
			} else {
				deletedCount++
			}
		} else {
			deletedCount++
			deletedBytes += dump.FileSize
			currentSize -= dump.FileSize
		}
	}

	return deletedCount, deletedBytes, nil
}

// pruneHybrid applies all configured strategies
func (p *AutoPruner) pruneHybrid(config *storage.PruneConfig) (int, int64, error) {
	totalDeleted := 0
	totalBytes := int64(0)

	// 1. Prune by count (restart boundaries)
	count, bytes, err := p.pruneByCount(config)
	if err != nil {
		return totalDeleted, totalBytes, err
	}
	totalDeleted += count
	totalBytes += bytes

	// 2. Prune by age
	count, bytes, err = p.pruneByAge(config)
	if err != nil {
		log.Printf("Warning: Age-based pruning failed: %v", err)
	} else {
		totalDeleted += count
		totalBytes += bytes
	}

	// 3. Prune by size
	count, bytes, err = p.pruneBySize(config)
	if err != nil {
		log.Printf("Warning: Size-based pruning failed: %v", err)
	} else {
		totalDeleted += count
		totalBytes += bytes
	}

	return totalDeleted, totalBytes, nil
}

// pruneNonexistentPods deletes dumps for pods that no longer exist
func (p *AutoPruner) pruneNonexistentPods(config *storage.PruneConfig, podDumps map[string][]storage.Dump) (int, int64, error) {
	if p.k8sClient == nil {
		return 0, 0, fmt.Errorf("kubernetes client not available")
	}

	// Get list of existing pods from Kubernetes
	existingPods := make(map[string]bool)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Get all namespaces from dumps
	namespaces := make(map[string]bool)
	for _, dumps := range podDumps {
		if len(dumps) > 0 {
			namespaces[dumps[0].Namespace] = true
		}
	}

	// Query each namespace for pods
	for ns := range namespaces {
		podList, err := p.k8sClient.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			log.Printf("Warning: Failed to list pods in namespace %s: %v", ns, err)
			continue
		}
		for _, pod := range podList.Items {
			existingPods[ns+"/"+pod.Name] = true
		}
	}

	deletedCount := 0
	deletedBytes := int64(0)

	// Delete dumps for pods that don't exist
	for pod, dumps := range podDumps {
		if len(dumps) == 0 {
			continue
		}
		namespace := dumps[0].Namespace
		podKey := namespace + "/" + pod

		if !existingPods[podKey] {
			log.Printf("Auto-prune: Pod %s no longer exists, deleting %d dumps", pod, len(dumps))
			for _, dump := range dumps {
				if config.MaxDeletesPerRun != nil && deletedCount >= *config.MaxDeletesPerRun {
					return deletedCount, deletedBytes, nil
				}

				if !config.DryRun {
					filePath := filepath.Join(p.dumpsDir, dump.FilePath)
					if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
						log.Printf("Warning: Failed to delete file %s: %v", dump.Filename, err)
					} else {
						deletedBytes += dump.FileSize
					}

					if err := p.db.DeleteDump(dump.ID); err != nil {
						log.Printf("Warning: Failed to delete dump %s from DB: %v", dump.ID, err)
					} else {
						deletedCount++
					}
				} else {
					deletedCount++
					deletedBytes += dump.FileSize
				}
			}
			// Remove from podDumps so it's not processed again
			delete(podDumps, pod)
		}
	}

	return deletedCount, deletedBytes, nil
}

// buildFilter creates a DumpFilter from PruneConfig
func (p *AutoPruner) buildFilter(config *storage.PruneConfig) *storage.DumpFilter {
	filter := &storage.DumpFilter{
		OrderBy: "pod_name, captured_at ASC",
	}

	// Apply namespace filter
	if config.NamespaceFilter != "" {
		// For simplicity, only use first namespace if multiple specified
		namespaces := strings.Split(config.NamespaceFilter, ",")
		if len(namespaces) > 0 {
			filter.Namespace = strings.TrimSpace(namespaces[0])
		}
	}

	// Apply pod filter
	if config.PodFilter != "" {
		// For simplicity, only use first pod if multiple specified
		pods := strings.Split(config.PodFilter, ",")
		if len(pods) > 0 {
			filter.PodName = strings.TrimSpace(pods[0])
		}
	}

	return filter
}

// RunOnce executes a single prune operation immediately (useful for testing)
func (p *AutoPruner) RunOnce() error {
	return p.executePrune()
}
