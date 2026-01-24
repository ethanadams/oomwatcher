package helpers

import (
	"testing"
	"time"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/stretchr/testify/require"
)

// SetupTestDB creates a new in-memory database for testing
func SetupTestDB(t *testing.T) *storage.DB {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err, "failed to create test database")
	t.Cleanup(func() {
		db.Close()
	})
	return db
}

// CreateTestDump creates a test dump with sensible defaults
func CreateTestDump(t *testing.T, db *storage.DB, overrides map[string]interface{}) *storage.Dump {
	dump := &storage.Dump{
		ID:            "test-" + time.Now().Format("20060102150405"),
		Filename:      "heap-test.pb.gz",
		Namespace:     "default",
		PodName:       "test-pod",
		MemoryPercent: 85.0,
		FileSize:      1024000,
		FilePath:      "test.pb.gz",
		CapturedAt:    time.Now().UTC(),
		UploadedAt:    time.Now().UTC(),
	}

	// Apply overrides
	if v, ok := overrides["namespace"].(string); ok {
		dump.Namespace = v
	}
	if v, ok := overrides["pod_name"].(string); ok {
		dump.PodName = v
	}
	if v, ok := overrides["memory_percent"].(float64); ok {
		dump.MemoryPercent = v
	}
	if v, ok := overrides["restart_count"].(*int); ok {
		dump.RestartCount = v
	}
	if v, ok := overrides["rapid_growth"].(bool); ok {
		dump.RapidGrowth = v
	}
	if v, ok := overrides["growth_rate"].(*float64); ok {
		dump.GrowthRate = v
	}
	if v, ok := overrides["captured_at"].(time.Time); ok {
		dump.CapturedAt = v
	}

	err := db.CreateDump(dump)
	require.NoError(t, err, "failed to create test dump")

	return dump
}

// CountDumps returns the number of dumps in the database
func CountDumps(t *testing.T, db *storage.DB) int {
	dumps, err := db.ListDumps(&storage.DumpFilter{})
	require.NoError(t, err)
	return len(dumps)
}
