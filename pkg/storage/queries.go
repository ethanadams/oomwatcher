package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// CreateDump inserts a new dump record into the database
func (db *DB) CreateDump(dump *Dump) error {
	query := `
		INSERT INTO dumps (
			id, filename, namespace, pod_name, deployment_name, container_name, node_name, restart_count,
			memory_percent, memory_usage_bytes, memory_limit_bytes, rapid_growth, growth_rate, file_size, file_path,
			captured_at, uploaded_at, k8s_labels, annotations, git_commit, git_branch, app_version,
			total_alloc_bytes, heap_objects_count, top_allocator
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	_, err := db.conn.Exec(query,
		dump.ID, dump.Filename, dump.Namespace, dump.PodName, dump.DeploymentName,
		dump.ContainerName, dump.NodeName, dump.RestartCount, dump.MemoryPercent, dump.MemoryUsageBytes,
		dump.MemoryLimitBytes, dump.RapidGrowth, dump.GrowthRate, dump.FileSize, dump.FilePath, dump.CapturedAt, dump.UploadedAt,
		dump.K8sLabels, dump.Annotations, dump.GitCommit, dump.GitBranch, dump.AppVersion,
		dump.TotalAllocBytes, dump.HeapObjectsCount, dump.TopAllocator,
	)

	if err != nil {
		return fmt.Errorf("inserting dump: %w", err)
	}

	return nil
}

// GetDump retrieves a dump by ID
func (db *DB) GetDump(id string) (*Dump, error) {
	query := `
		SELECT id, filename, namespace, pod_name, deployment_name, container_name, node_name, restart_count,
			   memory_percent, memory_usage_bytes, memory_limit_bytes, rapid_growth, growth_rate, file_size, file_path,
			   captured_at, uploaded_at, k8s_labels, annotations, git_commit, git_branch, app_version,
			   total_alloc_bytes, heap_objects_count, top_allocator
		FROM dumps
		WHERE id = ?
	`

	dump := &Dump{}
	err := db.conn.QueryRow(query, id).Scan(
		&dump.ID, &dump.Filename, &dump.Namespace, &dump.PodName, &dump.DeploymentName,
		&dump.ContainerName, &dump.NodeName, &dump.RestartCount, &dump.MemoryPercent, &dump.MemoryUsageBytes,
		&dump.MemoryLimitBytes, &dump.RapidGrowth, &dump.GrowthRate, &dump.FileSize, &dump.FilePath, &dump.CapturedAt, &dump.UploadedAt,
		&dump.K8sLabels, &dump.Annotations, &dump.GitCommit, &dump.GitBranch, &dump.AppVersion,
		&dump.TotalAllocBytes, &dump.HeapObjectsCount, &dump.TopAllocator,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("dump not found: %s", id)
	}
	if err != nil {
		return nil, fmt.Errorf("querying dump: %w", err)
	}

	return dump, nil
}

// GetDumpByFilename retrieves a dump by its filename
func (db *DB) GetDumpByFilename(filename string) (*Dump, error) {
	query := `
		SELECT id, filename, namespace, pod_name, deployment_name, container_name, node_name, restart_count,
			   memory_percent, memory_usage_bytes, memory_limit_bytes, rapid_growth, growth_rate, file_size, file_path,
			   captured_at, uploaded_at, k8s_labels, annotations, git_commit, git_branch, app_version,
			   total_alloc_bytes, heap_objects_count, top_allocator
		FROM dumps
		WHERE filename = ?
	`

	dump := &Dump{}
	err := db.conn.QueryRow(query, filename).Scan(
		&dump.ID, &dump.Filename, &dump.Namespace, &dump.PodName, &dump.DeploymentName,
		&dump.ContainerName, &dump.NodeName, &dump.RestartCount, &dump.MemoryPercent, &dump.MemoryUsageBytes,
		&dump.MemoryLimitBytes, &dump.RapidGrowth, &dump.GrowthRate, &dump.FileSize, &dump.FilePath, &dump.CapturedAt, &dump.UploadedAt,
		&dump.K8sLabels, &dump.Annotations, &dump.GitCommit, &dump.GitBranch, &dump.AppVersion,
		&dump.TotalAllocBytes, &dump.HeapObjectsCount, &dump.TopAllocator,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("dump not found: %s", filename)
	}
	if err != nil {
		return nil, fmt.Errorf("querying dump: %w", err)
	}

	return dump, nil
}

// ListDumps retrieves dumps with optional filtering
func (db *DB) ListDumps(filter *DumpFilter) ([]Dump, error) {
	query := `
		SELECT id, filename, namespace, pod_name, deployment_name, container_name, node_name, restart_count,
			   memory_percent, memory_usage_bytes, memory_limit_bytes, rapid_growth, growth_rate, file_size, file_path,
			   captured_at, uploaded_at, k8s_labels, annotations, git_commit, git_branch, app_version,
			   total_alloc_bytes, heap_objects_count, top_allocator
		FROM dumps
		WHERE 1=1
	`

	var args []interface{}

	if filter.Namespace != "" {
		query += " AND namespace = ?"
		args = append(args, filter.Namespace)
	}

	if filter.PodName != "" {
		query += " AND pod_name = ?"
		args = append(args, filter.PodName)
	}

	if filter.DeploymentName != "" {
		query += " AND deployment_name = ?"
		args = append(args, filter.DeploymentName)
	}

	if filter.FromDate != nil {
		query += " AND captured_at >= ?"
		args = append(args, filter.FromDate)
	}

	if filter.ToDate != nil {
		query += " AND captured_at <= ?"
		args = append(args, filter.ToDate)
	}

	if filter.MinMemoryPct != nil {
		query += " AND memory_percent >= ?"
		args = append(args, *filter.MinMemoryPct)
	}

	if filter.MaxMemoryPct != nil {
		query += " AND memory_percent <= ?"
		args = append(args, *filter.MaxMemoryPct)
	}

	// Ordering
	orderBy := "captured_at DESC"
	if filter.OrderBy != "" {
		orderBy = filter.OrderBy
	}
	query += " ORDER BY " + orderBy

	// Pagination
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Offset > 0 {
			query += " OFFSET ?"
			args = append(args, filter.Offset)
		}
	}

	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying dumps: %w", err)
	}
	defer rows.Close()

	var dumps []Dump
	for rows.Next() {
		var dump Dump
		err := rows.Scan(
			&dump.ID, &dump.Filename, &dump.Namespace, &dump.PodName, &dump.DeploymentName,
			&dump.ContainerName, &dump.NodeName, &dump.RestartCount, &dump.MemoryPercent, &dump.MemoryUsageBytes,
			&dump.MemoryLimitBytes, &dump.RapidGrowth, &dump.GrowthRate, &dump.FileSize, &dump.FilePath, &dump.CapturedAt, &dump.UploadedAt,
			&dump.K8sLabels, &dump.Annotations, &dump.GitCommit, &dump.GitBranch, &dump.AppVersion,
			&dump.TotalAllocBytes, &dump.HeapObjectsCount, &dump.TopAllocator,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning dump: %w", err)
		}
		dumps = append(dumps, dump)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating dumps: %w", err)
	}

	return dumps, nil
}

// DeleteDump removes a dump from the database (does not delete the file)
func (db *DB) DeleteDump(id string) error {
	result, err := db.conn.Exec("DELETE FROM dumps WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting dump: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}

	if rows == 0 {
		return fmt.Errorf("dump not found: %s", id)
	}

	return nil
}

// GetStats returns aggregate statistics about dumps
func (db *DB) GetStats(hours float64) (*Stats, error) {
	stats := &Stats{
		DumpsByNamespace: make(map[string]int),
	}

	// Total dumps
	err := db.conn.QueryRow("SELECT COUNT(*) FROM dumps").Scan(&stats.TotalDumps)
	if err != nil {
		return nil, fmt.Errorf("counting dumps: %w", err)
	}

	// Total namespaces
	err = db.conn.QueryRow("SELECT COUNT(DISTINCT namespace) FROM dumps").Scan(&stats.TotalNamespaces)
	if err != nil {
		return nil, fmt.Errorf("counting namespaces: %w", err)
	}

	// Total pods
	err = db.conn.QueryRow("SELECT COUNT(DISTINCT pod_name) FROM dumps").Scan(&stats.TotalPods)
	if err != nil {
		return nil, fmt.Errorf("counting pods: %w", err)
	}

	// Average memory percentage
	err = db.conn.QueryRow("SELECT COALESCE(AVG(memory_percent), 0) FROM dumps").Scan(&stats.AvgMemoryPct)
	if err != nil {
		return nil, fmt.Errorf("calculating avg memory: %w", err)
	}

	// Dumps by namespace
	rows, err := db.conn.Query(`
		SELECT namespace, COUNT(*) as count
		FROM dumps
		GROUP BY namespace
		ORDER BY count DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("querying dumps by namespace: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var namespace string
		var count int
		if err := rows.Scan(&namespace, &count); err != nil {
			return nil, fmt.Errorf("scanning namespace count: %w", err)
		}
		stats.DumpsByNamespace[namespace] = count
	}

	// Memory timeline
	cutoffTime := time.Now().UTC().Add(-time.Duration(hours * float64(time.Hour)))
	cutoffTimeStr := cutoffTime.Format("2006-01-02 15:04:05")

	// For short time ranges (< 24 hours), group by hour
	// For longer ranges, group by day
	var timelineQuery string
	if hours < 24 {
		// Use substr to extract hour from ISO 8601 timestamps (YYYY-MM-DD HH:MM:SS)
		timelineQuery = `
			SELECT
				substr(captured_at, 1, 13) || ':00' as date,
				AVG(memory_percent) as avg_memory,
				MAX(memory_percent) as max_memory,
				COUNT(*) as dump_count
			FROM dumps
			WHERE captured_at >= ?
			  AND captured_at IS NOT NULL
			GROUP BY substr(captured_at, 1, 13)
			ORDER BY date ASC
		`
	} else {
		// Use substr to extract date from ISO 8601 timestamps
		timelineQuery = `
			SELECT
				substr(captured_at, 1, 10) as date,
				AVG(memory_percent) as avg_memory,
				MAX(memory_percent) as max_memory,
				COUNT(*) as dump_count
			FROM dumps
			WHERE captured_at >= ?
			  AND captured_at IS NOT NULL
			GROUP BY substr(captured_at, 1, 10)
			ORDER BY date ASC
		`
	}

	timelineRows, err := db.conn.Query(timelineQuery, cutoffTimeStr)
	if err != nil {
		return nil, fmt.Errorf("querying timeline: %w", err)
	}
	defer timelineRows.Close()

	for timelineRows.Next() {
		var point TimelinePoint
		if err := timelineRows.Scan(&point.Date, &point.AvgMemory, &point.MaxMemory, &point.DumpCount); err != nil {
			return nil, fmt.Errorf("scanning timeline point: %w", err)
		}
		stats.MemoryTimeline = append(stats.MemoryTimeline, point)
	}

	return stats, nil
}

// GetNamespaces returns a list of all unique namespaces
func (db *DB) GetNamespaces() ([]string, error) {
	rows, err := db.conn.Query("SELECT DISTINCT namespace FROM dumps ORDER BY namespace")
	if err != nil {
		return nil, fmt.Errorf("querying namespaces: %w", err)
	}
	defer rows.Close()

	var namespaces []string
	for rows.Next() {
		var ns string
		if err := rows.Scan(&ns); err != nil {
			return nil, fmt.Errorf("scanning namespace: %w", err)
		}
		namespaces = append(namespaces, ns)
	}

	return namespaces, nil
}

// GetDeployments returns a list of all unique deployment names
func (db *DB) GetDeployments() ([]string, error) {
	rows, err := db.conn.Query(`
		SELECT DISTINCT deployment_name
		FROM dumps
		WHERE deployment_name IS NOT NULL AND deployment_name != ''
		ORDER BY deployment_name
	`)
	if err != nil {
		return nil, fmt.Errorf("querying deployments: %w", err)
	}
	defer rows.Close()

	var deployments []string
	for rows.Next() {
		var dep string
		if err := rows.Scan(&dep); err != nil {
			return nil, fmt.Errorf("scanning deployment: %w", err)
		}
		deployments = append(deployments, dep)
	}

	return deployments, nil
}

// ExtractDeploymentName extracts the deployment name from a pod name
// Examples:
//   my-app-abc123 -> my-app
//   my-app-7756dbcb7d-z762g -> my-app
func ExtractDeploymentName(podName string) string {
	// Remove trailing random suffix
	// Pattern: {deployment}-{replicaset-hash}-{pod-hash}
	parts := strings.Split(podName, "-")
	if len(parts) <= 2 {
		return podName
	}

	// Try to remove last two segments if they look like hashes
	lastPart := parts[len(parts)-1]
	secondLastPart := parts[len(parts)-2]

	// If last part is 5 chars alphanumeric, likely a pod hash
	if len(lastPart) == 5 && isAlphaNumeric(lastPart) {
		// If second last is 8-10 chars alphanumeric, likely a replicaset hash
		if len(secondLastPart) >= 8 && len(secondLastPart) <= 10 && isAlphaNumeric(secondLastPart) {
			return strings.Join(parts[:len(parts)-2], "-")
		}
		// Otherwise just remove the last part
		return strings.Join(parts[:len(parts)-1], "-")
	}

	return podName
}

func isAlphaNumeric(s string) bool {
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

// GetPruneConfig retrieves the prune configuration
func (db *DB) GetPruneConfig() (*PruneConfig, error) {
	query := `
		SELECT id, enabled, interval_minutes, keep_before_restart, prune_current_restart,
		       prune_nonexistent_pods, max_age_days, max_total_size_mb, namespace_filter,
		       pod_filter, min_dumps_per_pod, dry_run, last_run_at, last_deleted_count,
		       last_deleted_bytes, last_error, retention_strategy, max_deletes_per_run,
		       created_at, updated_at
		FROM prune_config
		WHERE id = 1
	`

	var config PruneConfig
	var maxAgeDays, maxTotalSizeMB, maxDeletesPerRun sql.NullInt64
	var namespaceFilter, podFilter, lastError sql.NullString
	var lastRunAt sql.NullTime

	err := db.conn.QueryRow(query).Scan(
		&config.ID, &config.Enabled, &config.IntervalMinutes, &config.KeepBeforeRestart,
		&config.PruneCurrentRestart, &config.PruneNonexistentPods, &maxAgeDays,
		&maxTotalSizeMB, &namespaceFilter, &podFilter,
		&config.MinDumpsPerPod, &config.DryRun, &lastRunAt, &config.LastDeletedCount,
		&config.LastDeletedBytes, &lastError, &config.RetentionStrategy,
		&maxDeletesPerRun, &config.CreatedAt, &config.UpdatedAt,
	)

	if err == sql.ErrNoRows {
		// Return default config if none exists
		return &PruneConfig{
			ID:                   1,
			Enabled:              false,
			IntervalMinutes:      60,
			KeepBeforeRestart:    3,
			PruneCurrentRestart:  true,
			PruneNonexistentPods: false,
			MinDumpsPerPod:       1,
			DryRun:               false,
			RetentionStrategy:    "hybrid",
			LastDeletedCount:     0,
			LastDeletedBytes:     0,
			CreatedAt:            time.Now(),
			UpdatedAt:            time.Now(),
		}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("querying prune config: %w", err)
	}

	// Handle nullable fields
	if maxAgeDays.Valid {
		val := int(maxAgeDays.Int64)
		config.MaxAgeDays = &val
	}
	if maxTotalSizeMB.Valid {
		val := int(maxTotalSizeMB.Int64)
		config.MaxTotalSizeMB = &val
	}
	if maxDeletesPerRun.Valid {
		val := int(maxDeletesPerRun.Int64)
		config.MaxDeletesPerRun = &val
	}
	if namespaceFilter.Valid {
		config.NamespaceFilter = namespaceFilter.String
	}
	if podFilter.Valid {
		config.PodFilter = podFilter.String
	}
	if lastError.Valid {
		config.LastError = lastError.String
	}
	if lastRunAt.Valid {
		config.LastRunAt = &lastRunAt.Time
	}

	return &config, nil
}

// UpdatePruneConfig updates the prune configuration
func (db *DB) UpdatePruneConfig(config *PruneConfig) error {
	query := `
		UPDATE prune_config
		SET enabled = ?, interval_minutes = ?, keep_before_restart = ?,
		    prune_current_restart = ?, prune_nonexistent_pods = ?, max_age_days = ?,
		    max_total_size_mb = ?, namespace_filter = ?, pod_filter = ?,
		    min_dumps_per_pod = ?, dry_run = ?, retention_strategy = ?,
		    max_deletes_per_run = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = 1
	`

	// Convert Go nil pointers to SQL NULL
	var maxAgeDays, maxTotalSizeMB, maxDeletesPerRun interface{}
	if config.MaxAgeDays != nil {
		maxAgeDays = *config.MaxAgeDays
	}
	if config.MaxTotalSizeMB != nil {
		maxTotalSizeMB = *config.MaxTotalSizeMB
	}
	if config.MaxDeletesPerRun != nil {
		maxDeletesPerRun = *config.MaxDeletesPerRun
	}

	_, err := db.conn.Exec(query,
		config.Enabled, config.IntervalMinutes, config.KeepBeforeRestart,
		config.PruneCurrentRestart, config.PruneNonexistentPods, maxAgeDays,
		maxTotalSizeMB, config.NamespaceFilter, config.PodFilter,
		config.MinDumpsPerPod, config.DryRun, config.RetentionStrategy,
		maxDeletesPerRun,
	)

	if err != nil {
		return fmt.Errorf("updating prune config: %w", err)
	}

	return nil
}

// UpdatePruneStatus updates the last run status of the pruner
func (db *DB) UpdatePruneStatus(deletedCount int, deletedBytes int64, lastError string) error {
	query := `
		UPDATE prune_config
		SET last_run_at = CURRENT_TIMESTAMP,
		    last_deleted_count = ?,
		    last_deleted_bytes = ?,
		    last_error = ?,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = 1
	`

	_, err := db.conn.Exec(query, deletedCount, deletedBytes, lastError)
	if err != nil {
		return fmt.Errorf("updating prune status: %w", err)
	}

	return nil
}

// GetCleanupConfig retrieves the nonexistent pod cleanup configuration
func (db *DB) GetCleanupConfig() (*CleanupConfig, error) {
	query := `
		SELECT id, enabled, interval_minutes, min_age_hours, namespace_filter, pod_filter, dry_run,
		       last_run_at, last_deleted_count, last_deleted_bytes, last_error,
		       created_at, updated_at
		FROM cleanup_config
		WHERE id = 1
	`

	var config CleanupConfig
	var minAgeHours sql.NullInt64
	var namespaceFilter, podFilter, lastError sql.NullString
	var lastRunAt sql.NullTime

	err := db.conn.QueryRow(query).Scan(
		&config.ID,
		&config.Enabled,
		&config.IntervalMinutes,
		&minAgeHours,
		&namespaceFilter,
		&podFilter,
		&config.DryRun,
		&lastRunAt,
		&config.LastDeletedCount,
		&config.LastDeletedBytes,
		&lastError,
		&config.CreatedAt,
		&config.UpdatedAt,
	)

	if err != nil {
		return nil, fmt.Errorf("getting cleanup config: %w", err)
	}

	// Handle nullable fields
	if minAgeHours.Valid {
		val := int(minAgeHours.Int64)
		config.MinAgeHours = &val
	}
	if namespaceFilter.Valid {
		config.NamespaceFilter = namespaceFilter.String
	}
	if podFilter.Valid {
		config.PodFilter = podFilter.String
	}
	if lastError.Valid {
		config.LastError = lastError.String
	}
	if lastRunAt.Valid {
		config.LastRunAt = &lastRunAt.Time
	}

	return &config, nil
}

// UpdateCleanupConfig updates the nonexistent pod cleanup configuration
func (db *DB) UpdateCleanupConfig(config *CleanupConfig) error {
	query := `
		UPDATE cleanup_config
		SET enabled = ?,
		    interval_minutes = ?,
		    min_age_hours = ?,
		    namespace_filter = ?,
		    pod_filter = ?,
		    dry_run = ?,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = 1
	`

	// Convert Go nil pointer to SQL NULL
	var minAgeHours interface{}
	if config.MinAgeHours != nil {
		minAgeHours = *config.MinAgeHours
	}

	_, err := db.conn.Exec(query,
		config.Enabled,
		config.IntervalMinutes,
		minAgeHours,
		config.NamespaceFilter,
		config.PodFilter,
		config.DryRun,
	)

	if err != nil {
		return fmt.Errorf("updating cleanup config: %w", err)
	}

	return nil
}

// UpdateCleanupStatus updates the last run status of the cleanup job
func (db *DB) UpdateCleanupStatus(deletedCount int, deletedBytes int64, lastError string) error {
	query := `
		UPDATE cleanup_config
		SET last_run_at = CURRENT_TIMESTAMP,
		    last_deleted_count = ?,
		    last_deleted_bytes = ?,
		    last_error = ?,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = 1
	`

	_, err := db.conn.Exec(query, deletedCount, deletedBytes, lastError)
	if err != nil {
		return fmt.Errorf("updating cleanup status: %w", err)
	}

	return nil
}
