package storage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCreateDump tests creating a new dump record
func TestCreateDump(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)
	restartCount := 0
	memoryUsage := int64(1073741824)
	memoryLimit := int64(2147483648)

	dump := &Dump{
		ID:               "test-dump-id",
		Filename:         "heap-test.pb.gz",
		Namespace:        "default",
		PodName:          "test-pod",
		DeploymentName:   "test-deployment",
		ContainerName:    "app",
		NodeName:         "node-1",
		RestartCount:     &restartCount,
		MemoryPercent:    85.5,
		MemoryUsageBytes: &memoryUsage,
		MemoryLimitBytes: &memoryLimit,
		RapidGrowth:      false,
		FileSize:         1024,
		FilePath:         "test-dump-id.pb.gz",
		CapturedAt:       now,
		UploadedAt:       now,
		GitCommit:        "abc123",
		GitBranch:        "main",
		AppVersion:       "v1.0.0",
	}

	err = db.CreateDump(dump)
	require.NoError(t, err)

	// Verify it was created
	retrieved, err := db.GetDump("test-dump-id")
	require.NoError(t, err)
	assert.Equal(t, dump.ID, retrieved.ID)
	assert.Equal(t, dump.Filename, retrieved.Filename)
	assert.Equal(t, dump.Namespace, retrieved.Namespace)
	assert.Equal(t, dump.PodName, retrieved.PodName)
	assert.Equal(t, dump.MemoryPercent, retrieved.MemoryPercent)
	assert.Equal(t, dump.GitCommit, retrieved.GitCommit)
}

// TestGetDump tests retrieving a dump by ID
func TestGetDump(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	dump := &Dump{
		ID:            "get-test-id",
		Filename:      "heap-get.pb.gz",
		Namespace:     "default",
		PodName:       "test-pod",
		MemoryPercent: 90.0,
		FileSize:      2048,
		FilePath:      "get-test-id.pb.gz",
		CapturedAt:    now,
		UploadedAt:    now,
	}

	err = db.CreateDump(dump)
	require.NoError(t, err)

	t.Run("existing dump", func(t *testing.T) {
		retrieved, err := db.GetDump("get-test-id")
		require.NoError(t, err)
		assert.Equal(t, dump.ID, retrieved.ID)
	})

	t.Run("nonexistent dump", func(t *testing.T) {
		_, err := db.GetDump("nonexistent-id")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
	})
}

// TestGetDumpByFilename tests retrieving a dump by filename
func TestGetDumpByFilename(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	dump := &Dump{
		ID:            "filename-test-id",
		Filename:      "unique-heap.pb.gz",
		Namespace:     "default",
		PodName:       "test-pod",
		MemoryPercent: 85.0,
		FileSize:      1024,
		FilePath:      "filename-test-id.pb.gz",
		CapturedAt:    now,
		UploadedAt:    now,
	}

	err = db.CreateDump(dump)
	require.NoError(t, err)

	retrieved, err := db.GetDumpByFilename("unique-heap.pb.gz")
	require.NoError(t, err)
	assert.Equal(t, dump.ID, retrieved.ID)
}

// TestListDumps tests listing dumps with filters
func TestListDumps(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	// Create test dumps
	now := time.Now().UTC().Truncate(time.Second)
	dumps := []*Dump{
		{
			ID:            "dump1",
			Filename:      "heap1.pb.gz",
			Namespace:     "ns1",
			PodName:       "pod1",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      "dump1.pb.gz",
			CapturedAt:    now.Add(-2 * time.Hour),
			UploadedAt:    now,
		},
		{
			ID:            "dump2",
			Filename:      "heap2.pb.gz",
			Namespace:     "ns1",
			PodName:       "pod2",
			MemoryPercent: 90.0,
			FileSize:      2048,
			FilePath:      "dump2.pb.gz",
			CapturedAt:    now.Add(-1 * time.Hour),
			UploadedAt:    now,
		},
		{
			ID:            "dump3",
			Filename:      "heap3.pb.gz",
			Namespace:     "ns2",
			PodName:       "pod1",
			MemoryPercent: 95.0,
			FileSize:      4096,
			FilePath:      "dump3.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	t.Run("no filter", func(t *testing.T) {
		result, err := db.ListDumps(&DumpFilter{})
		require.NoError(t, err)
		assert.Len(t, result, 3)
	})

	t.Run("filter by namespace", func(t *testing.T) {
		result, err := db.ListDumps(&DumpFilter{Namespace: "ns1"})
		require.NoError(t, err)
		assert.Len(t, result, 2)
		for _, dump := range result {
			assert.Equal(t, "ns1", dump.Namespace)
		}
	})

	t.Run("filter by pod name", func(t *testing.T) {
		result, err := db.ListDumps(&DumpFilter{PodName: "pod1"})
		require.NoError(t, err)
		assert.Len(t, result, 2)
		for _, dump := range result {
			assert.Equal(t, "pod1", dump.PodName)
		}
	})

	t.Run("filter by memory percentage", func(t *testing.T) {
		minPct := 90.0
		result, err := db.ListDumps(&DumpFilter{MinMemoryPct: &minPct})
		require.NoError(t, err)
		assert.Len(t, result, 2)
		for _, dump := range result {
			assert.GreaterOrEqual(t, dump.MemoryPercent, minPct)
		}
	})

	t.Run("filter by date range", func(t *testing.T) {
		fromDate := now.Add(-90 * time.Minute)
		result, err := db.ListDumps(&DumpFilter{FromDate: &fromDate})
		require.NoError(t, err)
		assert.Len(t, result, 2)
	})

	t.Run("limit and offset", func(t *testing.T) {
		result, err := db.ListDumps(&DumpFilter{Limit: 2, Offset: 1})
		require.NoError(t, err)
		assert.Len(t, result, 2)
	})

	t.Run("order by memory percent", func(t *testing.T) {
		result, err := db.ListDumps(&DumpFilter{OrderBy: "memory_percent ASC"})
		require.NoError(t, err)
		assert.Len(t, result, 3)
		assert.Equal(t, 85.0, result[0].MemoryPercent)
		assert.Equal(t, 95.0, result[2].MemoryPercent)
	})

	t.Run("combined filters", func(t *testing.T) {
		minPct := 88.0
		result, err := db.ListDumps(&DumpFilter{
			Namespace:    "ns1",
			MinMemoryPct: &minPct,
		})
		require.NoError(t, err)
		assert.Len(t, result, 1)
		assert.Equal(t, "dump2", result[0].ID)
	})
}

// TestDeleteDump tests deleting a dump
func TestDeleteDump(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	dump := &Dump{
		ID:            "delete-test-id",
		Filename:      "heap-delete.pb.gz",
		Namespace:     "default",
		PodName:       "test-pod",
		MemoryPercent: 85.0,
		FileSize:      1024,
		FilePath:      "delete-test-id.pb.gz",
		CapturedAt:    now,
		UploadedAt:    now,
	}

	err = db.CreateDump(dump)
	require.NoError(t, err)

	t.Run("delete existing dump", func(t *testing.T) {
		err := db.DeleteDump("delete-test-id")
		require.NoError(t, err)

		// Verify it's gone
		_, err = db.GetDump("delete-test-id")
		assert.Error(t, err)
	})

	t.Run("delete nonexistent dump", func(t *testing.T) {
		err := db.DeleteDump("nonexistent-id")
		assert.Error(t, err)
	})
}

// TestGetStats tests aggregate statistics
func TestGetStats(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create test dumps
	dumps := []*Dump{
		{
			ID:            "stats1",
			Filename:      "heap1.pb.gz",
			Namespace:     "ns1",
			PodName:       "pod1",
			MemoryPercent: 80.0,
			FileSize:      1024,
			FilePath:      "stats1.pb.gz",
			CapturedAt:    now.Add(-2 * time.Hour),
			UploadedAt:    now,
		},
		{
			ID:            "stats2",
			Filename:      "heap2.pb.gz",
			Namespace:     "ns1",
			PodName:       "pod2",
			MemoryPercent: 90.0,
			FileSize:      2048,
			FilePath:      "stats2.pb.gz",
			CapturedAt:    now.Add(-1 * time.Hour),
			UploadedAt:    now,
		},
		{
			ID:            "stats3",
			Filename:      "heap3.pb.gz",
			Namespace:     "ns2",
			PodName:       "pod3",
			MemoryPercent: 100.0,
			FileSize:      4096,
			FilePath:      "stats3.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	stats, err := db.GetStats(24.0)
	require.NoError(t, err)

	assert.Equal(t, 3, stats.TotalDumps)
	assert.Equal(t, 2, stats.TotalNamespaces)
	assert.Equal(t, 3, stats.TotalPods)
	assert.InDelta(t, 90.0, stats.AvgMemoryPct, 0.1) // (80+90+100)/3

	assert.Equal(t, 2, stats.DumpsByNamespace["ns1"])
	assert.Equal(t, 1, stats.DumpsByNamespace["ns2"])
}

// TestGetNamespaces tests retrieving unique namespaces
func TestGetNamespaces(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	dumps := []*Dump{
		{
			ID:            "ns1",
			Filename:      "heap1.pb.gz",
			Namespace:     "default",
			PodName:       "pod1",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      "ns1.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
		{
			ID:            "ns2",
			Filename:      "heap2.pb.gz",
			Namespace:     "kube-system",
			PodName:       "pod2",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      "ns2.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
		{
			ID:            "ns3",
			Filename:      "heap3.pb.gz",
			Namespace:     "default",
			PodName:       "pod3",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      "ns3.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	namespaces, err := db.GetNamespaces()
	require.NoError(t, err)
	assert.Len(t, namespaces, 2)
	assert.Contains(t, namespaces, "default")
	assert.Contains(t, namespaces, "kube-system")
}

// TestExtractDeploymentName tests deployment name extraction
func TestExtractDeploymentName(t *testing.T) {
	testCases := []struct {
		podName    string
		deployment string
	}{
		{"my-app-7756dbcb7d-z762g", "my-app"}, // Full deployment pattern: deployment-replicaset-pod
		{"nginx-deployment-5d59d67564-abcde", "nginx-deployment"},
		{"simple-pod", "simple-pod"},                   // No hash suffix
		{"app-abc12", "app-abc12"},                     // 5 chars but with numbers, doesn't match pattern
		{"my-service-12345", "my-service"},             // Last part is 5 chars alphanumeric, remove it
		{"test", "test"},                               // Single part
		{"a-b-c-d-e-f-g-12345", "a-b-c-d-e-f-g"},       // Last part is 5 chars alphanumeric, remove it
		{"myapp-abcde", "myapp-abcde"},                 // Only 2 parts, return as-is
		{"myapp-abcdefgh", "myapp-abcdefgh"},           // Last part is 8 chars but not with 5-char pod hash
		{"app-something-abc12", "app"},                 // "something" is 9 chars (replicaset-like), "abc12" is 5 chars
		{"app-12345678-abcde", "app"},                  // Both replicaset (8 chars) and pod hash (5 chars)
		{"service-1234567890-vwxyz", "service"},        // replicaset (10 chars) and pod hash (5 chars)
	}

	for _, tc := range testCases {
		t.Run(tc.podName, func(t *testing.T) {
			result := ExtractDeploymentName(tc.podName)
			assert.Equal(t, tc.deployment, result)
		})
	}
}

// TestPruneConfig tests prune configuration management
func TestPruneConfig(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Run("get default config", func(t *testing.T) {
		config, err := db.GetPruneConfig()
		require.NoError(t, err)
		assert.False(t, config.Enabled)
		assert.Equal(t, 60, config.IntervalMinutes)
		assert.Equal(t, 3, config.KeepBeforeRestart)
		assert.Equal(t, "hybrid", config.RetentionStrategy)
	})

	t.Run("update config", func(t *testing.T) {
		maxAge := 30
		maxSize := 1000
		config := &PruneConfig{
			ID:                  1,
			Enabled:             true,
			IntervalMinutes:     120,
			KeepBeforeRestart:   5,
			PruneCurrentRestart: false,
			MaxAgeDays:          &maxAge,
			MaxTotalSizeMB:      &maxSize,
			NamespaceFilter:     "default,kube-system",
			MinDumpsPerPod:      2,
			DryRun:              true,
			RetentionStrategy:   "count",
		}

		err := db.UpdatePruneConfig(config)
		require.NoError(t, err)

		// Retrieve and verify
		retrieved, err := db.GetPruneConfig()
		require.NoError(t, err)
		assert.True(t, retrieved.Enabled)
		assert.Equal(t, 120, retrieved.IntervalMinutes)
		assert.Equal(t, 5, retrieved.KeepBeforeRestart)
		assert.NotNil(t, retrieved.MaxAgeDays)
		assert.Equal(t, 30, *retrieved.MaxAgeDays)
		assert.Equal(t, "count", retrieved.RetentionStrategy)
	})

	t.Run("update prune status", func(t *testing.T) {
		err := db.UpdatePruneStatus(10, 1024000, "")
		require.NoError(t, err)

		config, err := db.GetPruneConfig()
		require.NoError(t, err)
		assert.Equal(t, 10, config.LastDeletedCount)
		assert.Equal(t, int64(1024000), config.LastDeletedBytes)
		assert.NotNil(t, config.LastRunAt)
	})
}

// TestCleanupConfig tests cleanup configuration management
func TestCleanupConfig(t *testing.T) {
	db, err := NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Run("get config", func(t *testing.T) {
		config, err := db.GetCleanupConfig()
		require.NoError(t, err)
		assert.False(t, config.Enabled)
		assert.Equal(t, 1440, config.IntervalMinutes) // Default 24 hours
	})

	t.Run("update config", func(t *testing.T) {
		minAge := 24
		config := &CleanupConfig{
			ID:              1,
			Enabled:         true,
			IntervalMinutes: 720,
			MinAgeHours:     &minAge,
			NamespaceFilter: "default",
			DryRun:          true,
		}

		err := db.UpdateCleanupConfig(config)
		require.NoError(t, err)

		retrieved, err := db.GetCleanupConfig()
		require.NoError(t, err)
		assert.True(t, retrieved.Enabled)
		assert.Equal(t, 720, retrieved.IntervalMinutes)
		assert.NotNil(t, retrieved.MinAgeHours)
		assert.Equal(t, 24, *retrieved.MinAgeHours)
	})

	t.Run("update cleanup status", func(t *testing.T) {
		err := db.UpdateCleanupStatus(5, 512000, "")
		require.NoError(t, err)

		config, err := db.GetCleanupConfig()
		require.NoError(t, err)
		assert.Equal(t, 5, config.LastDeletedCount)
		assert.Equal(t, int64(512000), config.LastDeletedBytes)
		assert.NotNil(t, config.LastRunAt)
	})
}

// TestConcurrentReads tests concurrent database reads (SQLite handles reads well)
func TestConcurrentReads(t *testing.T) {
	// Use a file-based database instead of :memory: for better concurrent support
	tmpFile := filepath.Join(t.TempDir(), "test.db")
	db, err := NewDB(tmpFile)
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create some test dumps first
	for i := 0; i < 5; i++ {
		dump := &Dump{
			ID:            fmt.Sprintf("dump-%d", i),
			Filename:      fmt.Sprintf("heap-%d.pb.gz", i),
			Namespace:     "default",
			PodName:       "test-pod",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      fmt.Sprintf("dump-%d.pb.gz", i),
			CapturedAt:    now,
			UploadedAt:    now,
		}
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	// Now read concurrently
	done := make(chan error, 10)
	for i := 0; i < 10; i++ {
		go func() {
			// Each goroutine performs multiple read operations
			var lastErr error
			if _, err := db.ListDumps(&DumpFilter{}); err != nil {
				lastErr = err
			}
			if _, err := db.GetNamespaces(); err != nil {
				lastErr = err
			}
			if _, err := db.GetStats(24.0); err != nil {
				lastErr = err
			}
			done <- lastErr
		}()
	}

	// Wait for all goroutines and check for errors
	for i := 0; i < 10; i++ {
		err := <-done
		assert.NoError(t, err)
	}
}

