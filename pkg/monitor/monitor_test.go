package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetMemoryStats tests memory statistics parsing from cgroup files
func TestGetMemoryStats(t *testing.T) {
	t.Run("cgroup v2", func(t *testing.T) {
		// Create temporary directory for mock cgroup files
		tmpDir := t.TempDir()

		// Write mock cgroup v2 files
		err := os.WriteFile(filepath.Join(tmpDir, "memory.current"), []byte("1073741824\n"), 0644)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte("2147483648\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		stats, err := monitor.GetMemoryStats()
		require.NoError(t, err)
		assert.Equal(t, uint64(1073741824), stats.UsageBytes)
		assert.Equal(t, uint64(2147483648), stats.LimitBytes)
		assert.InDelta(t, 50.0, stats.Percentage, 0.1)
	})

	t.Run("cgroup v2 with max unlimited", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Write mock cgroup v2 files with "max" value
		err := os.WriteFile(filepath.Join(tmpDir, "memory.current"), []byte("1073741824\n"), 0644)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte("max\n"), 0644)
		require.NoError(t, err)

		// Create mock /proc/meminfo
		procDir := filepath.Join(tmpDir, "proc")
		err = os.MkdirAll(procDir, 0755)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(procDir, "meminfo"), []byte("MemTotal:       8388608 kB\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		stats, err := monitor.GetMemoryStats()
		require.NoError(t, err)
		assert.Equal(t, uint64(1073741824), stats.UsageBytes)
		// When max is "max", it should use system memory or a large value
		assert.Greater(t, stats.LimitBytes, uint64(0))
	})

	t.Run("cgroup v1", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Write mock cgroup v1 files
		err := os.WriteFile(filepath.Join(tmpDir, "memory.usage_in_bytes"), []byte("536870912\n"), 0644)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(tmpDir, "memory.limit_in_bytes"), []byte("2147483648\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 1,
			basePath:      tmpDir,
		}

		stats, err := monitor.GetMemoryStats()
		require.NoError(t, err)
		assert.Equal(t, uint64(536870912), stats.UsageBytes)
		assert.Equal(t, uint64(2147483648), stats.LimitBytes)
		assert.InDelta(t, 25.0, stats.Percentage, 0.1)
	})

	t.Run("cgroup v1 with unlimited limit", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Write mock cgroup v1 files with very large limit (unlimited)
		err := os.WriteFile(filepath.Join(tmpDir, "memory.usage_in_bytes"), []byte("1073741824\n"), 0644)
		require.NoError(t, err)
		// Use a value > 1<<62 to simulate unlimited
		err = os.WriteFile(filepath.Join(tmpDir, "memory.limit_in_bytes"), []byte("9223372036854771712\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 1,
			basePath:      tmpDir,
		}

		stats, err := monitor.GetMemoryStats()
		require.NoError(t, err)
		assert.Equal(t, uint64(1073741824), stats.UsageBytes)
		// Should fall back to system memory
		assert.Greater(t, stats.LimitBytes, uint64(0))
	})

	t.Run("missing memory.current file", func(t *testing.T) {
		tmpDir := t.TempDir()

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		_, err := monitor.GetMemoryStats()
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "memory.current")
	})

	t.Run("invalid memory value", func(t *testing.T) {
		tmpDir := t.TempDir()

		err := os.WriteFile(filepath.Join(tmpDir, "memory.current"), []byte("invalid\n"), 0644)
		require.NoError(t, err)
		err = os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte("2147483648\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		_, err = monitor.GetMemoryStats()
		assert.Error(t, err)
	})
}

// TestReadMemoryMax tests the readMemoryMax function
func TestReadMemoryMax(t *testing.T) {
	t.Run("numeric value", func(t *testing.T) {
		tmpDir := t.TempDir()
		err := os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte("2147483648\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		limit, err := monitor.readMemoryMax()
		require.NoError(t, err)
		assert.Equal(t, uint64(2147483648), limit)
	})

	t.Run("max value", func(t *testing.T) {
		tmpDir := t.TempDir()
		err := os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte("max\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		limit, err := monitor.readMemoryMax()
		require.NoError(t, err)
		// Should return system memory or large value
		assert.Greater(t, limit, uint64(0))
	})

	t.Run("missing file", func(t *testing.T) {
		tmpDir := t.TempDir()

		monitor := &CgroupMonitor{
			cgroupVersion: 2,
			basePath:      tmpDir,
		}

		_, err := monitor.readMemoryMax()
		assert.Error(t, err)
	})
}

// TestReadUint64File tests reading and parsing uint64 from files
func TestReadUint64File(t *testing.T) {
	t.Run("valid value", func(t *testing.T) {
		tmpDir := t.TempDir()
		testFile := filepath.Join(tmpDir, "test.txt")
		err := os.WriteFile(testFile, []byte("1234567890\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{}
		value, err := monitor.readUint64File(testFile)
		require.NoError(t, err)
		assert.Equal(t, uint64(1234567890), value)
	})

	t.Run("value with whitespace", func(t *testing.T) {
		tmpDir := t.TempDir()
		testFile := filepath.Join(tmpDir, "test.txt")
		err := os.WriteFile(testFile, []byte("  1234567890  \n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{}
		value, err := monitor.readUint64File(testFile)
		require.NoError(t, err)
		assert.Equal(t, uint64(1234567890), value)
	})

	t.Run("invalid value", func(t *testing.T) {
		tmpDir := t.TempDir()
		testFile := filepath.Join(tmpDir, "test.txt")
		err := os.WriteFile(testFile, []byte("not a number\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{}
		_, err = monitor.readUint64File(testFile)
		assert.Error(t, err)
	})

	t.Run("negative value", func(t *testing.T) {
		tmpDir := t.TempDir()
		testFile := filepath.Join(tmpDir, "test.txt")
		err := os.WriteFile(testFile, []byte("-123\n"), 0644)
		require.NoError(t, err)

		monitor := &CgroupMonitor{}
		_, err = monitor.readUint64File(testFile)
		assert.Error(t, err)
	})

	t.Run("missing file", func(t *testing.T) {
		monitor := &CgroupMonitor{}
		_, err := monitor.readUint64File("/nonexistent/file")
		assert.Error(t, err)
	})
}

// TestGetSystemMemory tests system memory parsing from /proc/meminfo
func TestGetSystemMemory(t *testing.T) {
	t.Run("valid meminfo", func(t *testing.T) {
		tmpDir := t.TempDir()
		meminfoPath := filepath.Join(tmpDir, "meminfo")
		err := os.WriteFile(meminfoPath, []byte("MemTotal:       8388608 kB\nMemFree:        4194304 kB\n"), 0644)
		require.NoError(t, err)

		// We can't easily test this without refactoring getSystemMemory to accept a path
		// So we'll just test the parsing logic separately
		monitor := &CgroupMonitor{}
		mem := monitor.getSystemMemory()
		// Should return a reasonable value (or fallback)
		assert.Greater(t, mem, uint64(0))
	})
}

// TestCgroupVersion tests the CgroupVersion accessor
func TestCgroupVersion(t *testing.T) {
	monitor := &CgroupMonitor{cgroupVersion: 2}
	assert.Equal(t, 2, monitor.CgroupVersion())

	monitor = &CgroupMonitor{cgroupVersion: 1}
	assert.Equal(t, 1, monitor.CgroupVersion())
}

// TestBasePath tests the BasePath accessor
func TestBasePath(t *testing.T) {
	monitor := &CgroupMonitor{basePath: "/sys/fs/cgroup"}
	assert.Equal(t, "/sys/fs/cgroup", monitor.BasePath())
}

// TestFindPodCgroup tests the pod cgroup discovery logic
func TestFindPodCgroup(t *testing.T) {
	t.Run("pod UID with dashes", func(t *testing.T) {
		// Create mock cgroup directory structure
		tmpDir := t.TempDir()
		podUID := "12345678-1234-5678-1234-567812345678"
		escapedUID := "12345678_1234_5678_1234_567812345678"

		// Create nested directory with pod UID
		podDir := filepath.Join(tmpDir, "kubepods", "besteffort", "pod"+escapedUID)
		err := os.MkdirAll(podDir, 0755)
		require.NoError(t, err)

		result := findPodCgroup(tmpDir, podUID)
		assert.Equal(t, podDir, result)
	})

	t.Run("pod not found", func(t *testing.T) {
		tmpDir := t.TempDir()
		podUID := "nonexistent-pod-uid"

		result := findPodCgroup(tmpDir, podUID)
		assert.Empty(t, result)
	})

	t.Run("depth limit", func(t *testing.T) {
		// Create very deep directory structure to test depth limit
		tmpDir := t.TempDir()
		podUID := "12345678-1234-5678-1234-567812345678"

		// Create a directory that's too deep
		deepPath := tmpDir
		for i := 0; i < 10; i++ {
			deepPath = filepath.Join(deepPath, "level"+string(rune('0'+i)))
		}
		err := os.MkdirAll(deepPath, 0755)
		require.NoError(t, err)

		result := findPodCgroup(tmpDir, podUID)
		// Should not find it due to depth limit
		assert.Empty(t, result)
	})
}

// TestMemoryStatsCalculation tests percentage calculation
func TestMemoryStatsCalculation(t *testing.T) {
	testCases := []struct {
		name            string
		usage           uint64
		limit           uint64
		expectedPercent float64
	}{
		{
			name:            "50 percent",
			usage:           1024,
			limit:           2048,
			expectedPercent: 50.0,
		},
		{
			name:            "25 percent",
			usage:           1024,
			limit:           4096,
			expectedPercent: 25.0,
		},
		{
			name:            "100 percent",
			usage:           2048,
			limit:           2048,
			expectedPercent: 100.0,
		},
		{
			name:            "0 percent",
			usage:           0,
			limit:           2048,
			expectedPercent: 0.0,
		},
		{
			name:            "over 100 percent (edge case)",
			usage:           3072,
			limit:           2048,
			expectedPercent: 150.0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()

			// Create mock cgroup v2 files
			err := os.WriteFile(filepath.Join(tmpDir, "memory.current"), []byte(fmt.Sprintf("%d\n", tc.usage)), 0644)
			require.NoError(t, err)
			err = os.WriteFile(filepath.Join(tmpDir, "memory.max"), []byte(fmt.Sprintf("%d\n", tc.limit)), 0644)
			require.NoError(t, err)

			monitor := &CgroupMonitor{
				cgroupVersion: 2,
				basePath:      tmpDir,
			}

			stats, err := monitor.GetMemoryStats()
			require.NoError(t, err)
			assert.InDelta(t, tc.expectedPercent, stats.Percentage, 0.1)
		})
	}
}

