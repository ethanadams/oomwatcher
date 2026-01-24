package pruner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPruneByCount tests the count-based pruning strategy
func TestPruneByCount(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	// Create temporary dumps directory
	dumpsDir := t.TempDir()

	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)
	restartCount0 := 0
	restartCount1 := 1

	// Create test dumps - simulate dumps before and after restart
	dumps := []*storage.Dump{
		// Restart 0 - keep last 3
		{ID: "dump1", Filename: "heap1.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount0,
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "dump1.pb.gz", CapturedAt: now.Add(-5 * time.Hour), UploadedAt: now},
		{ID: "dump2", Filename: "heap2.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount0,
			MemoryPercent: 86.0, FileSize: 1024, FilePath: "dump2.pb.gz", CapturedAt: now.Add(-4 * time.Hour), UploadedAt: now},
		{ID: "dump3", Filename: "heap3.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount0,
			MemoryPercent: 87.0, FileSize: 1024, FilePath: "dump3.pb.gz", CapturedAt: now.Add(-3 * time.Hour), UploadedAt: now},
		{ID: "dump4", Filename: "heap4.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount0,
			MemoryPercent: 88.0, FileSize: 1024, FilePath: "dump4.pb.gz", CapturedAt: now.Add(-2 * time.Hour), UploadedAt: now},
		{ID: "dump5", Filename: "heap5.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount0,
			MemoryPercent: 89.0, FileSize: 1024, FilePath: "dump5.pb.gz", CapturedAt: now.Add(-1 * time.Hour), UploadedAt: now},
		// Restart 1 - current restart, keep all unless prune_current_restart is true
		{ID: "dump6", Filename: "heap6.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount1,
			MemoryPercent: 90.0, FileSize: 1024, FilePath: "dump6.pb.gz", CapturedAt: now, UploadedAt: now},
	}

	// Create dump files
	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		// Create dummy file
		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Configure pruner to keep 3 dumps before restart
	config := &storage.PruneConfig{
		Enabled:             true,
		KeepBeforeRestart:   3,
		PruneCurrentRestart: false,
		MinDumpsPerPod:      1,
		DryRun:              false,
		RetentionStrategy:   "count",
	}
	err = db.UpdatePruneConfig(config)
	require.NoError(t, err)

	// Run pruner
	deletedCount, deletedBytes, err := pruner.pruneByCount(config)
	require.NoError(t, err)

	// Should delete first 2 dumps from restart 0 (dump1 and dump2)
	assert.Equal(t, 2, deletedCount)
	assert.Equal(t, int64(2048), deletedBytes)

	// Verify dumps were deleted
	_, err = db.GetDump("dump1")
	assert.Error(t, err)
	_, err = db.GetDump("dump2")
	assert.Error(t, err)

	// Verify remaining dumps still exist
	_, err = db.GetDump("dump3")
	assert.NoError(t, err)
	_, err = db.GetDump("dump6")
	assert.NoError(t, err)
}

// TestPruneByAge tests the age-based pruning strategy
func TestPruneByAge(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)

	// Create dumps with varying ages
	dumps := []*storage.Dump{
		{ID: "old1", Filename: "old1.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "old1.pb.gz",
			CapturedAt: now.Add(-40 * 24 * time.Hour), UploadedAt: now},
		{ID: "old2", Filename: "old2.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 86.0, FileSize: 1024, FilePath: "old2.pb.gz",
			CapturedAt: now.Add(-35 * 24 * time.Hour), UploadedAt: now},
		{ID: "recent1", Filename: "recent1.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 87.0, FileSize: 1024, FilePath: "recent1.pb.gz",
			CapturedAt: now.Add(-1 * 24 * time.Hour), UploadedAt: now},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Configure to delete dumps older than 30 days
	maxAge := 30
	config := &storage.PruneConfig{
		MaxAgeDays:     &maxAge,
		MinDumpsPerPod: 1,
		DryRun:         false,
	}

	deletedCount, deletedBytes, err := pruner.pruneByAge(config)
	require.NoError(t, err)

	// Should delete 2 old dumps
	assert.Equal(t, 2, deletedCount)
	assert.Equal(t, int64(2048), deletedBytes)

	// Verify old dumps were deleted
	_, err = db.GetDump("old1")
	assert.Error(t, err)
	_, err = db.GetDump("old2")
	assert.Error(t, err)

	// Verify recent dump still exists
	_, err = db.GetDump("recent1")
	assert.NoError(t, err)
}

// TestPruneBySize tests the size-based pruning strategy
func TestPruneBySize(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)

	// Create dumps with total size > 5MB
	dumps := []*storage.Dump{
		{ID: "dump1", Filename: "dump1.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 85.0, FileSize: 2 * 1024 * 1024, FilePath: "dump1.pb.gz",
			CapturedAt: now.Add(-3 * time.Hour), UploadedAt: now},
		{ID: "dump2", Filename: "dump2.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 86.0, FileSize: 2 * 1024 * 1024, FilePath: "dump2.pb.gz",
			CapturedAt: now.Add(-2 * time.Hour), UploadedAt: now},
		{ID: "dump3", Filename: "dump3.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 87.0, FileSize: 2 * 1024 * 1024, FilePath: "dump3.pb.gz",
			CapturedAt: now.Add(-1 * time.Hour), UploadedAt: now},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, make([]byte, dump.FileSize), 0644)
		require.NoError(t, err)
	}

	// Configure to keep total size under 5MB
	maxSize := 5
	config := &storage.PruneConfig{
		MaxTotalSizeMB: &maxSize,
		MinDumpsPerPod: 1,
		DryRun:         false,
	}

	deletedCount, deletedBytes, err := pruner.pruneBySize(config)
	require.NoError(t, err)

	// Should delete at least 1 dump to get under 5MB
	assert.GreaterOrEqual(t, deletedCount, 1)
	assert.GreaterOrEqual(t, deletedBytes, int64(2*1024*1024))
}

// TestDryRun tests that dry run doesn't actually delete
func TestDryRun(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)
	restartCount := 0

	dumps := []*storage.Dump{
		{ID: "dry1", Filename: "dry1.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount,
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "dry1.pb.gz", CapturedAt: now.Add(-2 * time.Hour), UploadedAt: now},
		{ID: "dry2", Filename: "dry2.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount,
			MemoryPercent: 86.0, FileSize: 1024, FilePath: "dry2.pb.gz", CapturedAt: now.Add(-1 * time.Hour), UploadedAt: now},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Change dumps to be very old
	err = db.DeleteDump("dry1")
	require.NoError(t, err)
	err = db.DeleteDump("dry2")
	require.NoError(t, err)

	// Create dumps from 10 days ago to ensure they're old enough
	oldDumps := []*storage.Dump{
		{ID: "dry1", Filename: "dry1.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount,
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "dry1.pb.gz", CapturedAt: now.Add(-240 * time.Hour), UploadedAt: now},
		{ID: "dry2", Filename: "dry2.pb.gz", Namespace: "default", PodName: "pod1", RestartCount: &restartCount,
			MemoryPercent: 86.0, FileSize: 1024, FilePath: "dry2.pb.gz", CapturedAt: now.Add(-241 * time.Hour), UploadedAt: now},
	}

	for _, dump := range oldDumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	maxAge := 5 // Delete dumps older than 5 days
	config := &storage.PruneConfig{
		MaxAgeDays:     &maxAge,
		MinDumpsPerPod: 0,
		DryRun:         true, // Dry run!
	}

	deletedCount, deletedBytes, err := pruner.pruneByAge(config)
	require.NoError(t, err)

	// Should report what would be deleted
	assert.Equal(t, 2, deletedCount)
	assert.Equal(t, int64(2048), deletedBytes)

	// But dumps should still exist
	_, err = db.GetDump("dry1")
	assert.NoError(t, err)
	_, err = db.GetDump("dry2")
	assert.NoError(t, err)

	// Files should still exist
	_, err = os.Stat(filepath.Join(dumpsDir, "dry1.pb.gz"))
	assert.NoError(t, err)
}

// TestMinDumpsPerPod tests that minimum dumps per pod is respected
func TestMinDumpsPerPod(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)

	// Create only 2 dumps for a pod
	dumps := []*storage.Dump{
		{ID: "min1", Filename: "min1.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "min1.pb.gz",
			CapturedAt: now.Add(-40 * 24 * time.Hour), UploadedAt: now},
		{ID: "min2", Filename: "min2.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 86.0, FileSize: 1024, FilePath: "min2.pb.gz",
			CapturedAt: now.Add(-1 * time.Hour), UploadedAt: now},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Try to delete old dumps but keep minimum 2
	maxAge := 1
	config := &storage.PruneConfig{
		MaxAgeDays:     &maxAge,
		MinDumpsPerPod: 2,
		DryRun:         false,
	}

	deletedCount, _, err := pruner.pruneByAge(config)
	require.NoError(t, err)

	// Should not delete anything because we need to keep minimum 2
	assert.Equal(t, 0, deletedCount)

	// Both dumps should still exist
	_, err = db.GetDump("min1")
	assert.NoError(t, err)
	_, err = db.GetDump("min2")
	assert.NoError(t, err)
}

// TestRunNow tests manual prune trigger
func TestRunNow(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)

	// Create old dumps
	dumps := []*storage.Dump{
		{ID: "manual1", Filename: "manual1.pb.gz", Namespace: "default", PodName: "pod1",
			MemoryPercent: 85.0, FileSize: 1024, FilePath: "manual1.pb.gz",
			CapturedAt: now.Add(-40 * 24 * time.Hour), UploadedAt: now},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Configure pruner
	maxAge := 30
	config := &storage.PruneConfig{
		Enabled:        true,
		MaxAgeDays:     &maxAge,
		MinDumpsPerPod: 0,
		DryRun:         false,
		RetentionStrategy: "age",
	}
	err = db.UpdatePruneConfig(config)
	require.NoError(t, err)

	ctx := context.Background()
	deletedCount, deletedBytes, err := pruner.RunNow(ctx, false)
	require.NoError(t, err)

	assert.Equal(t, 1, deletedCount)
	assert.Equal(t, int64(1024), deletedBytes)

	// Verify dump was deleted
	_, err = db.GetDump("manual1")
	assert.Error(t, err)
}

// TestMaxDeletesPerRun tests the max deletes limit
func TestMaxDeletesPerRun(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	dumpsDir := t.TempDir()
	pruner := New(db, nil, dumpsDir)

	now := time.Now().UTC().Truncate(time.Second)

	// Create 5 old dumps
	for i := 0; i < 5; i++ {
		dump := &storage.Dump{
			ID:            fmt.Sprintf("limit%d", i),
			Filename:      fmt.Sprintf("limit%d.pb.gz", i),
			Namespace:     "default",
			PodName:       "pod1",
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      fmt.Sprintf("limit%d.pb.gz", i),
			CapturedAt:    now.Add(-40 * 24 * time.Hour),
			UploadedAt:    now,
		}

		err = db.CreateDump(dump)
		require.NoError(t, err)

		dumpPath := filepath.Join(dumpsDir, dump.FilePath)
		err = os.WriteFile(dumpPath, []byte("dummy"), 0644)
		require.NoError(t, err)
	}

	// Configure to delete max 2 per run
	maxAge := 1
	maxDeletes := 2
	config := &storage.PruneConfig{
		MaxAgeDays:       &maxAge,
		MinDumpsPerPod:   0,
		MaxDeletesPerRun: &maxDeletes,
		DryRun:           false,
	}

	deletedCount, _, err := pruner.pruneByAge(config)
	require.NoError(t, err)

	// Should only delete 2 dumps
	assert.Equal(t, 2, deletedCount)
}

// TestBuildFilter tests filter building from config
func TestBuildFilter(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	pruner := New(db, nil, "")

	t.Run("empty config", func(t *testing.T) {
		config := &storage.PruneConfig{}
		filter := pruner.buildFilter(config)
		assert.NotNil(t, filter)
		assert.Empty(t, filter.Namespace)
		assert.Empty(t, filter.PodName)
	})

	t.Run("with namespace filter", func(t *testing.T) {
		config := &storage.PruneConfig{
			NamespaceFilter: "default,kube-system",
		}
		filter := pruner.buildFilter(config)
		assert.Equal(t, "default", filter.Namespace)
	})

	t.Run("with pod filter", func(t *testing.T) {
		config := &storage.PruneConfig{
			PodFilter: "my-pod,another-pod",
		}
		filter := pruner.buildFilter(config)
		assert.Equal(t, "my-pod", filter.PodName)
	})
}

