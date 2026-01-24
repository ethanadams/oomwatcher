package metrics

import (
	"testing"
	"time"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRecordDump tests recording dump metrics
func TestRecordDump(t *testing.T) {
	// RecordDump increments Prometheus counters/gauges
	// We can't easily assert on Prometheus metrics in unit tests,
	// but we can ensure it doesn't panic
	t.Run("basic recording", func(t *testing.T) {
		RecordDump("default", "my-app", "my-app-123", 85.5, nil)
		// Should not panic
	})

	t.Run("with restart count", func(t *testing.T) {
		restartCount := 3
		RecordDump("default", "my-app", "my-app-123", 90.0, &restartCount)
		// Should not panic
	})

	t.Run("empty values", func(t *testing.T) {
		RecordDump("", "", "", 0.0, nil)
		// Should not panic
	})
}

// TestRecordPrune tests recording prune metrics
func TestRecordPrune(t *testing.T) {
	t.Run("basic recording", func(t *testing.T) {
		RecordPrune(5, 1024000)
		// Should not panic
	})

	t.Run("zero values", func(t *testing.T) {
		RecordPrune(0, 0)
		// Should not panic
	})

	t.Run("large values", func(t *testing.T) {
		RecordPrune(1000, 1024*1024*1024)
		// Should not panic
	})
}

// TestRecordCleanup tests recording cleanup metrics
func TestRecordCleanup(t *testing.T) {
	t.Run("basic recording", func(t *testing.T) {
		RecordCleanup(3, 512000)
		// Should not panic
	})

	t.Run("zero values", func(t *testing.T) {
		RecordCleanup(0, 0)
		// Should not panic
	})
}

// TestMetricsCollector tests the metrics collector
func TestMetricsCollector(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create test dumps
	dumps := []*storage.Dump{
		{
			ID:            "metrics1",
			Filename:      "metrics1.pb.gz",
			Namespace:     "default",
			PodName:       "pod1",
			MemoryPercent: 80.0,
			FileSize:      1024,
			FilePath:      "metrics1.pb.gz",
			CapturedAt:    now.Add(-1 * time.Hour),
			UploadedAt:    now,
		},
		{
			ID:            "metrics2",
			Filename:      "metrics2.pb.gz",
			Namespace:     "default",
			PodName:       "pod2",
			MemoryPercent: 90.0,
			FileSize:      2048,
			FilePath:      "metrics2.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
		{
			ID:            "metrics3",
			Filename:      "metrics3.pb.gz",
			Namespace:     "kube-system",
			PodName:       "pod3",
			MemoryPercent: 100.0,
			FileSize:      4096,
			FilePath:      "metrics3.pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		},
	}

	for _, dump := range dumps {
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	collector := NewCollector(db, 1*time.Second)

	t.Run("collect metrics", func(t *testing.T) {
		err := collector.Collect()
		require.NoError(t, err)
		// Should not panic and should complete successfully
	})

	t.Run("collector lifecycle", func(t *testing.T) {
		// Start collector
		collector.Start()

		// Let it run briefly
		time.Sleep(100 * time.Millisecond)

		// Stop collector
		collector.Stop()
		// Should not panic
	})
}

// TestCollectorWithEmptyDatabase tests collector with no dumps
func TestCollectorWithEmptyDatabase(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	collector := NewCollector(db, 1*time.Second)

	err = collector.Collect()
	require.NoError(t, err)
	// Should handle empty database gracefully
}

// TestCollectorMultipleNamespaces tests collecting metrics from multiple namespaces
func TestCollectorMultipleNamespaces(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create dumps in multiple namespaces
	namespaces := []string{"default", "kube-system", "production", "staging"}
	for i, ns := range namespaces {
		dump := &storage.Dump{
			ID:            string(rune('a' + i)),
			Filename:      ns + ".pb.gz",
			Namespace:     ns,
			PodName:       "pod-" + ns,
			MemoryPercent: 85.0,
			FileSize:      1024,
			FilePath:      ns + ".pb.gz",
			CapturedAt:    now,
			UploadedAt:    now,
		}
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	collector := NewCollector(db, 1*time.Second)
	err = collector.Collect()
	require.NoError(t, err)
}

// TestCollectorTimeSeries tests time-based metrics collection
func TestCollectorTimeSeries(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create dumps at different times
	for i := 0; i < 5; i++ {
		dump := &storage.Dump{
			ID:            string(rune('a' + i)),
			Filename:      string(rune('a'+i)) + ".pb.gz",
			Namespace:     "default",
			PodName:       "pod1",
			MemoryPercent: 80.0 + float64(i)*2,
			FileSize:      1024,
			FilePath:      string(rune('a'+i)) + ".pb.gz",
			CapturedAt:    now.Add(-time.Duration(5-i) * time.Hour),
			UploadedAt:    now,
		}
		err = db.CreateDump(dump)
		require.NoError(t, err)
	}

	collector := NewCollector(db, 1*time.Second)
	err = collector.Collect()
	require.NoError(t, err)
}

// TestCollectorStopBeforeStart tests stopping collector before starting
func TestCollectorStopBeforeStart(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	collector := NewCollector(db, 1*time.Second)

	// Should not panic when stopping before starting
	collector.Stop()
}

// TestCollectorMultipleStarts tests starting collector multiple times
func TestCollectorMultipleStarts(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	collector := NewCollector(db, 1*time.Second)

	// Start multiple times
	collector.Start()
	collector.Start()

	time.Sleep(100 * time.Millisecond)

	// Stop
	collector.Stop()
}

// BenchmarkCollect benchmarks the metrics collection
func BenchmarkCollect(b *testing.B) {
	db, err := storage.NewDB(":memory:")
	require.NoError(b, err)
	defer db.Close()

	now := time.Now().UTC().Truncate(time.Second)

	// Create 100 test dumps
	for i := 0; i < 100; i++ {
		dump := &storage.Dump{
			ID:            string(rune('a' + (i % 26))),
			Filename:      string(rune('a'+(i%26))) + ".pb.gz",
			Namespace:     "default",
			PodName:       "pod" + string(rune('0'+(i%10))),
			MemoryPercent: 80.0 + float64(i%20),
			FileSize:      1024,
			FilePath:      string(rune('a'+(i%26))) + ".pb.gz",
			CapturedAt:    now.Add(-time.Duration(i) * time.Minute),
			UploadedAt:    now,
		}
		err = db.CreateDump(dump)
		require.NoError(b, err)
	}

	collector := NewCollector(db, 1*time.Second)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = collector.Collect()
	}
}

// TestNewCollector tests collector creation
func TestNewCollector(t *testing.T) {
	db, err := storage.NewDB(":memory:")
	require.NoError(t, err)
	defer db.Close()

	t.Run("valid parameters", func(t *testing.T) {
		collector := NewCollector(db, 5*time.Second)
		assert.NotNil(t, collector)
		assert.Equal(t, 5*time.Second, collector.interval)
	})

	t.Run("short interval", func(t *testing.T) {
		collector := NewCollector(db, 100*time.Millisecond)
		assert.NotNil(t, collector)
		assert.Equal(t, 100*time.Millisecond, collector.interval)
	})

	t.Run("long interval", func(t *testing.T) {
		collector := NewCollector(db, 1*time.Hour)
		assert.NotNil(t, collector)
		assert.Equal(t, 1*time.Hour, collector.interval)
	})
}
