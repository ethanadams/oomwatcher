package main

import (
	_ "embed"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ethan/oomwatcher/pkg/analyzer"
	"github.com/ethan/oomwatcher/pkg/metrics"
	"github.com/ethan/oomwatcher/pkg/pprof"
	"github.com/ethan/oomwatcher/pkg/pruner"
	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/ethan/oomwatcher/pkg/util"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

//go:embed index.html
var indexHTML string

const (
	// defaultKeepBeforeRestart is the default number of dumps to keep before each restart
	defaultKeepBeforeRestart = 3
	// maxMultipartFormSize is the maximum size for multipart form uploads (100MB)
	maxMultipartFormSize = 100 << 20
)

type FileInfo struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"modTime"`
	Path      string    `json:"path"`
	PprofPath string    `json:"pprofPath"`
}

var (
	dataDir          = util.GetEnvOrDefault("DATA_DIR", "/data")
	dumpsDir         = filepath.Join(dataDir, "dumps")
	dbDir            = filepath.Join(dataDir, "db")
	port             = util.GetEnvOrDefault("PORT", "8080")
	db               *storage.DB
	k8sClient        *kubernetes.Clientset
	autoPruner       *pruner.AutoPruner
	podCleaner       *pruner.NonexistentPodCleaner
	metricsCollector *metrics.Collector
)

func main() {
	fmt.Printf("Heap Dump Server starting on port %s\n", port)
	fmt.Printf("Data directory: %s\n", dataDir)
	fmt.Printf("Dumps directory: %s\n", dumpsDir)
	fmt.Printf("Database directory: %s\n", dbDir)

	// Ensure directories exist
	if err := os.MkdirAll(dumpsDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating dumps directory: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating database directory: %v\n", err)
		os.Exit(1)
	}

	// Initialize database
	dbPath := filepath.Join(dbDir, "metadata.db")
	var err error
	db, err = storage.NewDB(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing database: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	fmt.Printf("Database initialized: %s\n", dbPath)

	// Initialize Kubernetes client (for querying pod restart counts)
	if config, err := rest.InClusterConfig(); err == nil {
		if clientset, err := kubernetes.NewForConfig(config); err == nil {
			k8sClient = clientset
			fmt.Println("Kubernetes client initialized - restart tracking enabled")
		} else {
			fmt.Printf("Warning: Failed to create k8s client: %v (restart tracking disabled)\n", err)
		}
	} else {
		fmt.Printf("Warning: Not running in Kubernetes cluster (restart tracking disabled)\n")
	}

	// Initialize auto-pruner
	autoPruner = pruner.New(db, k8sClient, dumpsDir)
	if err := autoPruner.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Failed to start auto-pruner: %v\n", err)
	} else {
		fmt.Println("Auto-pruner initialized")
	}

	// Initialize nonexistent pod cleaner
	podCleaner = pruner.NewCleaner(db, k8sClient, dumpsDir)
	if err := podCleaner.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Failed to start pod cleaner: %v\n", err)
	} else {
		fmt.Println("Nonexistent pod cleaner initialized")
	}

	// Initialize metrics collector (collect every 30 seconds)
	metricsCollector = metrics.NewCollector(db, 30*time.Second)
	metricsCollector.Start()
	fmt.Println("Prometheus metrics collector initialized")

	// Create pprof server for interactive profile viewing
	pprofServer := pprof.NewServer(dumpsDir)

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/api/files", handleAPIFiles)
	http.HandleFunc("/api/upload", handleUpload)
	http.HandleFunc("/api/stats", handleStats)
	http.HandleFunc("/api/flush", handleFlush)
	http.HandleFunc("/api/prune", handlePrune)
	http.HandleFunc("/api/prune/config", handlePruneConfig)
	http.HandleFunc("/api/prune/run", handlePruneRun)
	http.HandleFunc("/api/cleanup/config", handleCleanupConfig)
	http.HandleFunc("/api/cleanup/run", handleCleanupRun)
	http.HandleFunc("/files/", handleDownload)
	http.HandleFunc("/pprof/", pprofServer.ServeHTTP)
	http.HandleFunc("/pprof-diff/", pprofServer.ServeDiffHTTP)
	http.HandleFunc("/api/analyze-diff", handleAnalyzeDiff)
	http.HandleFunc("/health", handleHealth)
	http.Handle("/metrics", promhttp.Handler())

	// Setup graceful shutdown
	server := &http.Server{Addr: ":" + port}

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigChan
		fmt.Println("\nShutting down gracefully...")

		// Stop metrics collector
		if metricsCollector != nil {
			metricsCollector.Stop()
		}

		// Stop auto-pruner
		if autoPruner != nil {
			autoPruner.Stop()
		}

		// Stop pod cleaner
		if podCleaner != nil {
			podCleaner.Stop()
		}

		// Shutdown HTTP server
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(os.Stderr, "Server shutdown error: %v\n", err)
		}
	}()

	fmt.Printf("Server listening on port %s\n", port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// handleFlush deletes all dump files and clears the database
func handleFlush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		http.Error(w, "method not allowed, use POST or DELETE", http.StatusMethodNotAllowed)
		return
	}

	// Require confirmation parameter for safety
	confirm := r.URL.Query().Get("confirm")
	if confirm != "true" {
		http.Error(w, "must provide ?confirm=true to flush all data", http.StatusBadRequest)
		return
	}

	fmt.Println("⚠️  Flushing all data (files and database)...")

	// Count files before deletion
	files, err := os.ReadDir(dumpsDir)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to read dumps directory: %v", err), http.StatusInternalServerError)
		return
	}

	deletedFiles := 0
	var deleteErrors []string

	// Delete all .pb.gz dump files
	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".pb.gz") {
			filePath := filepath.Join(dumpsDir, file.Name())
			if err := os.Remove(filePath); err != nil {
				deleteErrors = append(deleteErrors, fmt.Sprintf("%s: %v", file.Name(), err))
			} else {
				deletedFiles++
			}
		}
	}

	// Clear all tables in the database
	tables := []string{"dumps", "tags", "annotations", "schema_migrations"}
	for _, table := range tables {
		if _, err := db.Conn().Exec(fmt.Sprintf("DELETE FROM %s", table)); err != nil {
			deleteErrors = append(deleteErrors, fmt.Sprintf("table %s: %v", table, err))
		}
	}

	// Build response
	response := map[string]interface{}{
		"deleted_files": deletedFiles,
		"status":        "success",
	}

	if len(deleteErrors) > 0 {
		response["status"] = "partial"
		response["errors"] = deleteErrors
	}

	fmt.Printf("✅ Flushed %d dump files and cleared database\n", deletedFiles)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// handlePrune removes old dumps before restarts, keeping only the most recent N dumps before each restart
func handlePrune(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		http.Error(w, "method not allowed, use POST or DELETE", http.StatusMethodNotAllowed)
		return
	}

	// Require confirmation parameter for safety
	confirm := r.URL.Query().Get("confirm")
	if confirm != "true" {
		http.Error(w, "must provide ?confirm=true to prune data", http.StatusBadRequest)
		return
	}

	// Parameters
	podName := r.URL.Query().Get("pod_name")
	keepBeforeRestart := defaultKeepBeforeRestart
	if keepStr := r.URL.Query().Get("keep"); keepStr != "" {
		if n, err := strconv.Atoi(keepStr); err == nil && n >= 0 {
			keepBeforeRestart = n
		}
	}
	pruneCurrent := r.URL.Query().Get("prune_current") == "true"
	pruneNonexistent := r.URL.Query().Get("prune_nonexistent") == "true"

	// Get all dumps (optionally filtered by pod)
	filter := &storage.DumpFilter{
		OrderBy: "pod_name, captured_at ASC",
	}
	if podName != "" {
		filter.PodName = podName
	}

	dumps, err := db.ListDumps(filter)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to list dumps: %v", err), http.StatusInternalServerError)
		return
	}

	// Group dumps by pod
	podDumps := make(map[string][]storage.Dump)
	for _, dump := range dumps {
		podDumps[dump.PodName] = append(podDumps[dump.PodName], dump)
	}

	deletedCount := 0
	deletedSize := int64(0)
	var deleteErrors []string
	deletedByPod := make(map[string]int)

	// Handle pruning of nonexistent pods first
	if pruneNonexistent {
		if k8sClient == nil {
			deleteErrors = append(deleteErrors, "Cannot prune nonexistent pods: Kubernetes client not available")
		} else {
			// Get list of existing pods from Kubernetes
			existingPods := make(map[string]bool)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			// Get all namespaces from dumps
			namespaces := make(map[string]bool)
			for _, dump := range dumps {
				if dump.Namespace != "" {
					namespaces[dump.Namespace] = true
				}
			}

			// Query each namespace for pods
			for ns := range namespaces {
				podList, err := k8sClient.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
				if err != nil {
					deleteErrors = append(deleteErrors, fmt.Sprintf("Failed to list pods in namespace %s: %v", ns, err))
					continue
				}
				for _, pod := range podList.Items {
					existingPods[ns+"/"+pod.Name] = true
				}
			}

			// Delete dumps for pods that don't exist
			for pod, dumps := range podDumps {
				// Get namespace from first dump in the group
				if len(dumps) == 0 {
					continue
				}
				namespace := dumps[0].Namespace
				podKey := namespace + "/" + pod

				if !existingPods[podKey] {
					fmt.Printf("Pod %s no longer exists, deleting %d dumps\n", pod, len(dumps))
					for _, dump := range dumps {
						// Delete file
						filePath := filepath.Join(dumpsDir, dump.FilePath)
						if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
							deleteErrors = append(deleteErrors, fmt.Sprintf("%s: %v", dump.Filename, err))
						} else {
							deletedSize += dump.FileSize
						}

						// Delete from database
						if err := db.DeleteDump(dump.ID); err != nil {
							deleteErrors = append(deleteErrors, fmt.Sprintf("db %s: %v", dump.ID, err))
						} else {
							deletedCount++
							deletedByPod[pod]++
						}
					}
					// Remove from podDumps so it's not processed again
					delete(podDumps, pod)
				}
			}
		}
	}

	// Process each pod
	for pod, dumps := range podDumps {
		// Sort by captured_at to ensure chronological order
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
				if len(dumpsInCurrentRestart) > keepBeforeRestart {
					toDelete = append(toDelete, dumpsInCurrentRestart[:len(dumpsInCurrentRestart)-keepBeforeRestart]...)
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

		// Handle the current restart group (most recent dumps)
		if pruneCurrent && len(dumpsInCurrentRestart) > keepBeforeRestart {
			// Keep only the last N dumps (most recent)
			toDelete = append(toDelete, dumpsInCurrentRestart[:len(dumpsInCurrentRestart)-keepBeforeRestart]...)
		}

		// Delete marked dumps
		for _, dump := range toDelete {
			// Delete file
			filePath := filepath.Join(dumpsDir, dump.FilePath)
			if err := os.Remove(filePath); err != nil {
				deleteErrors = append(deleteErrors, fmt.Sprintf("%s: %v", dump.Filename, err))
			} else {
				deletedSize += dump.FileSize
			}

			// Delete from database
			if err := db.DeleteDump(dump.ID); err != nil {
				deleteErrors = append(deleteErrors, fmt.Sprintf("db %s: %v", dump.ID, err))
			} else {
				deletedCount++
				deletedByPod[pod]++
			}
		}
	}

	// Build response
	response := map[string]interface{}{
		"deleted_dumps":      deletedCount,
		"deleted_bytes":      deletedSize,
		"deleted_by_pod":     deletedByPod,
		"keep_per_restart":   keepBeforeRestart,
		"prune_current":      pruneCurrent,
		"prune_nonexistent":  pruneNonexistent,
		"status":             "success",
	}

	if podName != "" {
		response["pod_name"] = podName
	}

	if len(deleteErrors) > 0 {
		response["status"] = "partial"
		response["errors"] = deleteErrors
	}

	fmt.Printf("✅ Pruned %d dumps (%.1f MB) across %d pods\n",
		deletedCount, float64(deletedSize)/(1024*1024), len(deletedByPod))

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// handlePruneConfig handles GET and PUT requests for auto-pruner configuration
func handlePruneConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// Get current configuration
		config, err := db.GetPruneConfig()
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to get config: %v", err), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(config)

	case http.MethodPut:
		// Update configuration
		var config storage.PruneConfig
		if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
			http.Error(w, fmt.Sprintf("invalid JSON: %v", err), http.StatusBadRequest)
			return
		}

		// Update in database
		if err := db.UpdatePruneConfig(&config); err != nil {
			http.Error(w, fmt.Sprintf("failed to update config: %v", err), http.StatusInternalServerError)
			return
		}

		// Restart auto-pruner with new configuration
		if autoPruner != nil {
			if err := autoPruner.Restart(); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: Failed to restart auto-pruner: %v\n", err)
			} else {
				fmt.Println("Auto-pruner restarted with new configuration")
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "success",
			"message": "Configuration updated and auto-pruner restarted",
		})

	default:
		http.Error(w, "method not allowed, use GET or PUT", http.StatusMethodNotAllowed)
	}
}

// handlePruneRun triggers an immediate prune run (manual trigger)
func handlePruneRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed, use POST", http.StatusMethodNotAllowed)
		return
	}

	// Parse optional dry_run parameter
	dryRun := r.URL.Query().Get("dry_run") == "true"

	if autoPruner == nil {
		http.Error(w, "auto-pruner not initialized", http.StatusInternalServerError)
		return
	}

	// Trigger immediate run
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	deletedCount, deletedBytes, err := autoPruner.RunNow(ctx, dryRun)
	if err != nil {
		http.Error(w, fmt.Sprintf("prune failed: %v", err), http.StatusInternalServerError)
		return
	}

	response := map[string]interface{}{
		"status":        "success",
		"deleted_dumps": deletedCount,
		"deleted_bytes": deletedBytes,
		"dry_run":       dryRun,
	}

	if dryRun {
		response["message"] = "Dry run completed - no files were actually deleted"
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// handleCleanupConfig handles GET and PUT requests for nonexistent pod cleanup configuration
func handleCleanupConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// Get current configuration
		config, err := db.GetCleanupConfig()
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to get config: %v", err), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(config)

	case http.MethodPut:
		// Update configuration
		var config storage.CleanupConfig
		if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
			http.Error(w, fmt.Sprintf("invalid JSON: %v", err), http.StatusBadRequest)
			return
		}

		// Update in database
		if err := db.UpdateCleanupConfig(&config); err != nil {
			http.Error(w, fmt.Sprintf("failed to update config: %v", err), http.StatusInternalServerError)
			return
		}

		// Restart pod cleaner with new configuration
		if podCleaner != nil {
			if err := podCleaner.Restart(); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: Failed to restart pod cleaner: %v\n", err)
			} else {
				fmt.Println("Pod cleaner restarted with new configuration")
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  "success",
			"message": "Configuration updated and pod cleaner restarted",
		})

	default:
		http.Error(w, "method not allowed, use GET or PUT", http.StatusMethodNotAllowed)
	}
}

// handleCleanupRun triggers an immediate cleanup run (manual trigger)
func handleCleanupRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed, use POST", http.StatusMethodNotAllowed)
		return
	}

	// Parse optional dry_run parameter
	dryRun := r.URL.Query().Get("dry_run") == "true"

	if podCleaner == nil {
		http.Error(w, "pod cleaner not initialized", http.StatusInternalServerError)
		return
	}

	// Trigger immediate run
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	deletedCount, deletedBytes, err := podCleaner.RunNow(ctx, dryRun)
	if err != nil {
		http.Error(w, fmt.Sprintf("cleanup failed: %v", err), http.StatusInternalServerError)
		return
	}

	response := map[string]interface{}{
		"status":        "success",
		"deleted_dumps": deletedCount,
		"deleted_bytes": deletedBytes,
		"dry_run":       dryRun,
	}

	if dryRun {
		response["message"] = "Dry run completed - no files were actually deleted"
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// handleUpload receives heap dumps from oomwatcher sidecars
func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Try to parse as multipart form (new format with metadata)
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		handleUploadWithMetadata(w, r)
		return
	}

	// Fallback to old format (filename in query param)
	handleUploadLegacy(w, r)
}

// handleUploadWithMetadata handles new upload format with rich metadata
func handleUploadWithMetadata(w http.ResponseWriter, r *http.Request) {
	// Parse multipart form (max 100MB)
	if err := r.ParseMultipartForm(maxMultipartFormSize); err != nil {
		http.Error(w, fmt.Sprintf("failed to parse form: %v", err), http.StatusBadRequest)
		return
	}

	// Get metadata JSON
	metadataStr := r.FormValue("metadata")
	if metadataStr == "" {
		http.Error(w, "metadata required", http.StatusBadRequest)
		return
	}

	var metadata struct {
		Namespace       string   `json:"namespace"`
		PodName         string   `json:"pod_name"`
		DeploymentName  string   `json:"deployment_name"`
		ContainerName   string   `json:"container_name"`
		NodeName        string   `json:"node_name"`
		RestartCount    *int     `json:"restart_count"`
		MemoryPercent   float64  `json:"memory_percent"`
		MemoryUsageBytes *int64   `json:"memory_usage_bytes"`
		MemoryLimitBytes *int64   `json:"memory_limit_bytes"`
		RapidGrowth     bool     `json:"rapid_growth"`
		GrowthRate      *float64 `json:"growth_rate"`
		K8sLabels       string   `json:"k8s_labels"`
		Annotations     string   `json:"annotations"`
		GitCommit       string   `json:"git_commit"`
		GitBranch       string   `json:"git_branch"`
		AppVersion      string   `json:"app_version"`
	}

	if err := json.Unmarshal([]byte(metadataStr), &metadata); err != nil {
		http.Error(w, fmt.Sprintf("invalid metadata JSON: %v", err), http.StatusBadRequest)
		return
	}

	// Get file from form
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to get file: %v", err), http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Generate UUID for file storage
	id := uuid.New().String()
	filePath := filepath.Join(dumpsDir, id+".pb.gz")

	// Save file to disk
	outFile, err := os.Create(filePath)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to create file: %v", err), http.StatusInternalServerError)
		return
	}
	defer outFile.Close()

	written, err := io.Copy(outFile, file)
	if err != nil {
		os.Remove(filePath)
		http.Error(w, fmt.Sprintf("failed to write file: %v", err), http.StatusInternalServerError)
		return
	}

	// Generate user-friendly filename
	timestamp := time.Now().UTC().Format("20060102-150405")
	filename := fmt.Sprintf("heap-%s-%s-%s-%.0fpct.pb.gz",
		metadata.Namespace, metadata.PodName, timestamp, metadata.MemoryPercent)

	// Extract deployment name if not provided
	deploymentName := metadata.DeploymentName
	if deploymentName == "" {
		deploymentName = storage.ExtractDeploymentName(metadata.PodName)
	}

	// Query restart count from Kubernetes API if not provided in metadata
	restartCount := metadata.RestartCount
	if restartCount == nil {
		restartCount = getRestartCount(metadata.Namespace, metadata.PodName)
	}

	// Create dump record
	dump := &storage.Dump{
		ID:               id,
		Filename:         filename,
		Namespace:        metadata.Namespace,
		PodName:          metadata.PodName,
		DeploymentName:   deploymentName,
		ContainerName:    metadata.ContainerName,
		NodeName:         metadata.NodeName,
		RestartCount:     restartCount,
		MemoryPercent:    metadata.MemoryPercent,
		MemoryUsageBytes: metadata.MemoryUsageBytes,
		MemoryLimitBytes: metadata.MemoryLimitBytes,
		RapidGrowth:      metadata.RapidGrowth,
		GrowthRate:       metadata.GrowthRate,
		FileSize:         written,
		FilePath:         id + ".pb.gz",
		CapturedAt:       time.Now().UTC(),
		UploadedAt:       time.Now().UTC(),
		K8sLabels:        metadata.K8sLabels,
		Annotations:      metadata.Annotations,
		GitCommit:        metadata.GitCommit,
		GitBranch:        metadata.GitBranch,
		AppVersion:       metadata.AppVersion,
	}

	if err := db.CreateDump(dump); err != nil {
		os.Remove(filePath)
		http.Error(w, fmt.Sprintf("failed to save metadata: %v", err), http.StatusInternalServerError)
		return
	}

	// Record metrics
	metrics.RecordDump(metadata.Namespace, deploymentName, metadata.PodName, metadata.MemoryPercent, restartCount)

	fmt.Printf("Received heap dump: %s (%d bytes) [id=%s]\n", filename, written, id)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":       id,
		"filename": filename,
		"size":     written,
	})
}

// handleUploadLegacy handles old upload format (filename in query param)
func handleUploadLegacy(w http.ResponseWriter, r *http.Request) {
	// Get filename from query param or header
	filename := r.URL.Query().Get("filename")
	if filename == "" {
		filename = r.Header.Get("X-Filename")
	}
	if filename == "" {
		http.Error(w, "filename required (query param or X-Filename header)", http.StatusBadRequest)
		return
	}

	// Parse filename to extract metadata
	// Format: heap-{namespace}-{podname}-{timestamp}-{pct}pct.pb.gz
	metadata, err := parseFilename(filename)
	if err != nil {
		http.Error(w, fmt.Sprintf("invalid filename format: %v", err), http.StatusBadRequest)
		return
	}

	// Generate UUID for file storage
	id := uuid.New().String()
	filePath := filepath.Join(dumpsDir, id+".pb.gz")

	// Save file to disk
	file, err := os.Create(filePath)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to create file: %v", err), http.StatusInternalServerError)
		return
	}
	defer file.Close()

	written, err := io.Copy(file, r.Body)
	if err != nil {
		os.Remove(filePath)
		http.Error(w, fmt.Sprintf("failed to write file: %v", err), http.StatusInternalServerError)
		return
	}

	// Query restart count from Kubernetes API
	restartCount := getRestartCount(metadata.Namespace, metadata.PodName)

	// Parse rapid growth headers
	rapidGrowth := r.Header.Get("X-Rapid-Growth") == "true"
	var growthRate *float64
	if rapidGrowthStr := r.Header.Get("X-Growth-Rate"); rapidGrowthStr != "" {
		if rate, err := strconv.ParseFloat(rapidGrowthStr, 64); err == nil {
			growthRate = &rate
		}
	}

	// Create dump record
	dump := &storage.Dump{
		ID:             id,
		Filename:       filename,
		Namespace:      metadata.Namespace,
		PodName:        metadata.PodName,
		DeploymentName: storage.ExtractDeploymentName(metadata.PodName),
		RestartCount:   restartCount,
		MemoryPercent:  metadata.MemoryPercent,
		RapidGrowth:    rapidGrowth,
		GrowthRate:     growthRate,
		FileSize:       written,
		FilePath:       id + ".pb.gz",
		CapturedAt:     metadata.CapturedAt,
		UploadedAt:     time.Now().UTC(),
	}

	if err := db.CreateDump(dump); err != nil {
		os.Remove(filePath)
		http.Error(w, fmt.Sprintf("failed to save metadata: %v", err), http.StatusInternalServerError)
		return
	}

	// Record metrics
	metrics.RecordDump(metadata.Namespace, dump.DeploymentName, metadata.PodName, metadata.MemoryPercent, restartCount)

	fmt.Printf("Received heap dump: %s (%d bytes) [id=%s]\n", filename, written, id)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":       id,
		"filename": filename,
		"size":     written,
	})
}

// parseFilename extracts metadata from the legacy filename format
func parseFilename(filename string) (*storage.Dump, error) {
	// Format: heap-{namespace}-{podname}-{timestamp}-{pct}pct.pb.gz
	// Example: heap-default-myapp-abc123-20240115-120000-85pct.pb.gz
	// Challenge: namespace and podname can contain dashes, so we need to find timestamp first

	if !strings.HasPrefix(filename, "heap-") || !strings.HasSuffix(filename, ".pb.gz") {
		return nil, fmt.Errorf("invalid filename format")
	}

	// Remove prefix and suffix
	base := strings.TrimPrefix(filename, "heap-")
	base = strings.TrimSuffix(base, ".pb.gz")

	// Split by dash
	parts := strings.Split(base, "-")
	if len(parts) < 5 {
		return nil, fmt.Errorf("filename has too few parts: %d", len(parts))
	}

	// Extract memory percent (last part)
	pctStr := parts[len(parts)-1]
	if !strings.HasSuffix(pctStr, "pct") {
		return nil, fmt.Errorf("missing memory percent: expected suffix 'pct', got '%s'", pctStr)
	}

	// Remove "pct" suffix and parse the number
	numStr := strings.TrimSuffix(pctStr, "pct")
	var memPct float64
	if _, err := fmt.Sscanf(numStr, "%f", &memPct); err != nil {
		return nil, fmt.Errorf("invalid memory percent: cannot parse '%s' as float: %v", numStr, err)
	}

	// Find timestamp by looking for YYYYMMDD pattern (8 digits) followed by HHMMSS (6 digits)
	// Work backwards from the end to find these patterns
	var timestampIdx int = -1
	for i := len(parts) - 2; i >= 1; i-- {
		// Check if parts[i] is 8 digits (date) and parts[i+1] is 6 digits (time)
		if len(parts[i]) == 8 && isAllDigits(parts[i]) &&
			i+1 < len(parts)-1 && len(parts[i+1]) == 6 && isAllDigits(parts[i+1]) {
			timestampIdx = i
			break
		}
	}

	if timestampIdx == -1 {
		return nil, fmt.Errorf("timestamp not found in filename")
	}

	// Extract timestamp
	timeStr := parts[timestampIdx] + parts[timestampIdx+1]
	timestamp, err := time.Parse("20060102150405", timeStr)
	if err != nil {
		return nil, fmt.Errorf("invalid timestamp '%s': %v", timeStr, err)
	}

	// Everything before timestamp is namespace and pod name
	// First part is namespace, rest is pod name
	if timestampIdx < 2 {
		return nil, fmt.Errorf("missing namespace or pod name")
	}

	namespace := parts[0]
	podParts := parts[1:timestampIdx]
	podName := strings.Join(podParts, "-")

	return &storage.Dump{
		Namespace:     namespace,
		PodName:       podName,
		MemoryPercent: memPct,
		CapturedAt:    timestamp,
	}, nil
}

// isAllDigits checks if a string contains only digits
func isAllDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}

func handleAPIFiles(w http.ResponseWriter, r *http.Request) {
	// Parse filter parameters
	filter := &storage.DumpFilter{
		Namespace:      r.URL.Query().Get("namespace"),
		PodName:        r.URL.Query().Get("pod_name"),
		DeploymentName: r.URL.Query().Get("deployment"),
	}

	// Parse date filters
	if fromStr := r.URL.Query().Get("from"); fromStr != "" {
		if from, err := time.Parse(time.RFC3339, fromStr); err == nil {
			filter.FromDate = &from
		}
	}
	if toStr := r.URL.Query().Get("to"); toStr != "" {
		if to, err := time.Parse(time.RFC3339, toStr); err == nil {
			filter.ToDate = &to
		}
	}

	dumps, err := db.ListDumps(filter)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(dumps)
}

// handleStats returns aggregate statistics about dumps
func handleStats(w http.ResponseWriter, r *http.Request) {
	hours := 0.25 // Default: 15 minutes
	if hoursStr := r.URL.Query().Get("hours"); hoursStr != "" {
		if _, err := fmt.Sscanf(hoursStr, "%f", &hours); err != nil {
			hours = 0.25 // Fallback to default on parse error
		}
	} else if daysStr := r.URL.Query().Get("days"); daysStr != "" {
		// Support legacy days parameter
		var days int
		if _, err := fmt.Sscanf(daysStr, "%d", &days); err == nil {
			hours = float64(days * 24)
		}
	}

	stats, err := db.GetStats(hours)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting stats: %v\n", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(stats)
}

// handleAnalyzeDiff performs automatic leak detection on two dumps
func handleAnalyzeDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse request body
	var req struct {
		BaseID    string `json:"base_id"`
		CompareID string `json:"compare_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.BaseID == "" || req.CompareID == "" {
		http.Error(w, "base_id and compare_id are required", http.StatusBadRequest)
		return
	}

	// Get dump metadata from database
	baseDump, err := db.GetDump(req.BaseID)
	if err != nil {
		http.Error(w, "Base dump not found: "+err.Error(), http.StatusNotFound)
		return
	}

	compareDump, err := db.GetDump(req.CompareID)
	if err != nil {
		http.Error(w, "Compare dump not found: "+err.Error(), http.StatusNotFound)
		return
	}

	// Get file paths
	basePath := filepath.Join(dumpsDir, baseDump.FilePath)
	comparePath := filepath.Join(dumpsDir, compareDump.FilePath)

	// Verify files exist
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		http.Error(w, "Base dump file not found", http.StatusNotFound)
		return
	}
	if _, err := os.Stat(comparePath); os.IsNotExist(err) {
		http.Error(w, "Compare dump file not found", http.StatusNotFound)
		return
	}

	// Run leak detection analysis
	detector := analyzer.NewLeakDetector()
	analysis, err := detector.AnalyzeDumps(
		basePath,
		comparePath,
		baseDump.CapturedAt,
		compareDump.CapturedAt,
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error analyzing dumps: %v\n", err)
		http.Error(w, "Analysis failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Add dump IDs to response
	analysis.BaseID = req.BaseID
	analysis.CompareID = req.CompareID

	// Return analysis results
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(analysis)
}

func handleDownload(w http.ResponseWriter, r *http.Request) {
	// Extract ID or filename from path
	idOrFilename := strings.TrimPrefix(r.URL.Path, "/files/")
	if idOrFilename == "" {
		http.Error(w, "id required", http.StatusBadRequest)
		return
	}

	// Try to get dump by ID first
	dump, err := db.GetDump(idOrFilename)
	if err != nil {
		// Fallback: try to get by filename for backward compatibility
		dump, err = db.GetDumpByFilename(idOrFilename)
		if err != nil {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
	}

	filePath := filepath.Join(dumpsDir, dump.FilePath)

	// Check file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		http.Error(w, "file not found on disk", http.StatusNotFound)
		return
	}

	// Set headers for download
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", dump.Filename))
	w.Header().Set("Content-Type", "application/octet-stream")

	http.ServeFile(w, r, filePath)
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	// Get all dumps from database
	dumps, err := db.ListDumps(&storage.DumpFilter{})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Get namespaces and deployments for filter dropdowns
	namespaces, _ := db.GetNamespaces()
	deployments, _ := db.GetDeployments()

	// Get existing pods from Kubernetes (for filtering nonexistent pods)
	existingPods := getExistingPods(dumps)
	existingPodsJSON, _ := json.Marshal(existingPods)

	// Convert dumps to JSON for JavaScript
	dumpsJSON, _ := json.Marshal(dumps)

	// Use embedded template
	tmpl := template.Must(template.New("index").Funcs(template.FuncMap{
		"formatSize": formatSize,
		"formatTime": func(t time.Time) string {
			return t.Format("2006-01-02 15:04:05 UTC")
		},
	}).Parse(indexHTML))

	w.Header().Set("Content-Type", "text/html")
	_ = tmpl.Execute(w, map[string]any{
		"Dumps":           dumps,
		"DumpsJSON":       template.JS(dumpsJSON), // Use template.JS to output raw JavaScript
		"Namespaces":      namespaces,
		"Deployments":     deployments,
		"ExistingPodsJSON": template.JS(existingPodsJSON),
	})
}

// getExistingPods queries Kubernetes to find which pods from the dumps still exist
// Returns a map of "namespace/pod_name" -> true for existing pods
func getExistingPods(dumps []storage.Dump) map[string]bool {
	existingPods := make(map[string]bool)

	// If no k8s client, assume all pods exist (don't filter)
	if k8sClient == nil {
		for _, dump := range dumps {
			key := dump.Namespace + "/" + dump.PodName
			existingPods[key] = true
		}
		return existingPods
	}

	// Get unique namespaces from dumps
	namespaces := make(map[string]bool)
	for _, dump := range dumps {
		if dump.Namespace != "" {
			namespaces[dump.Namespace] = true
		}
	}

	// Query each namespace for existing pods
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for ns := range namespaces {
		podList, err := k8sClient.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			// On error, assume all pods in this namespace exist
			for _, dump := range dumps {
				if dump.Namespace == ns {
					existingPods[ns+"/"+dump.PodName] = true
				}
			}
			continue
		}
		for _, pod := range podList.Items {
			existingPods[ns+"/"+pod.Name] = true
		}
	}

	return existingPods
}

func formatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// getRestartCount queries the Kubernetes API for a pod's restart count
func getRestartCount(namespace, podName string) *int {
	// If no k8s client, return nil
	if k8sClient == nil {
		return nil
	}

	if namespace == "" || podName == "" {
		return nil
	}

	// Get pod from Kubernetes API
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pod, err := k8sClient.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		fmt.Printf("Warning: failed to get pod restart count for %s/%s: %v\n", namespace, podName, err)
		return nil
	}

	// Get restart count from main application container (skip oomwatcher sidecar)
	for _, container := range pod.Status.ContainerStatuses {
		// Skip the oomwatcher sidecar - we want the main app container's restart count
		if container.Name == "oomwatcher" {
			continue
		}
		// Return the first non-oomwatcher container's restart count
		count := int(container.RestartCount)
		return &count
	}

	// Fallback: if no non-oomwatcher containers found, return first container
	if len(pod.Status.ContainerStatuses) > 0 {
		count := int(pod.Status.ContainerStatuses[0].RestartCount)
		return &count
	}

	return nil
}
