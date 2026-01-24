package pruner

import (
	"testing"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/stretchr/testify/require"
)

// Note: Cleanup tests require the production code to be refactored to use kubernetes.Interface
// instead of *kubernetes.Clientset to support fake clients for testing.
// These tests are placeholders and should be implemented after refactoring.

func TestCleanupNonexistentPods(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestCleanupWithMinAge(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestCleanupWithNamespaceFilter(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestCleanupWithPodFilter(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestCleanupDryRun(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestRunNowCleaner(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Skip("Cleanup tests require production code refactoring for testability")
}

func TestCleanupNoK8sClient(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	// This test can actually run since it doesn't need a fake client
	dumpsDir := t.TempDir()
	cleaner := NewCleaner(db, nil, dumpsDir)

	config := &storage.CleanupConfig{
		Enabled: true,
		DryRun:  false,
	}

	_, _, err = cleaner.cleanupNonexistentPods(config)
	require.Error(t, err)
	require.Contains(t, err.Error(), "kubernetes client not available")
}
