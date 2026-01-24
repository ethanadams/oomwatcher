// Package monitor provides cgroup-based memory monitoring for containers.
// It supports both cgroup v1 and v2, automatically detecting which version is in use.
package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MemoryStats holds current memory usage information
type MemoryStats struct {
	UsageBytes uint64
	LimitBytes uint64
	Percentage float64
}

// CgroupMonitor monitors memory usage via cgroup filesystem
type CgroupMonitor struct {
	cgroupVersion int
	basePath      string
}

const hostCgroupPath = "/host-cgroup"

// NewCgroupMonitor creates a new cgroup monitor, auto-detecting the cgroup version and path
func NewCgroupMonitor() (*CgroupMonitor, error) {
	// Preferred: find the pod's cgroup in the host cgroup tree.
	// The host's /sys/fs/cgroup is mounted at /host-cgroup, and we use the pod UID
	// to locate the pod-level cgroup which has the correct aggregate memory limits.
	if podUID := os.Getenv("POD_UID"); podUID != "" {
		if path := findPodCgroup(hostCgroupPath, podUID); path != "" {
			if _, err := os.Stat(filepath.Join(path, "memory.current")); err == nil {
				return &CgroupMonitor{cgroupVersion: 2, basePath: path}, nil
			}
			if _, err := os.Stat(filepath.Join(path, "memory.usage_in_bytes")); err == nil {
				return &CgroupMonitor{cgroupVersion: 1, basePath: path}, nil
			}
		}
	}

	// Fallback: native cgroup namespace (shows this container's own cgroup)
	if _, err := os.Stat("/sys/fs/cgroup/memory.current"); err == nil {
		return &CgroupMonitor{cgroupVersion: 2, basePath: "/sys/fs/cgroup"}, nil
	}
	if _, err := os.Stat("/sys/fs/cgroup/memory/memory.usage_in_bytes"); err == nil {
		return &CgroupMonitor{cgroupVersion: 1, basePath: "/sys/fs/cgroup/memory"}, nil
	}

	return nil, fmt.Errorf("unable to find pod cgroup; ensure host cgroup is mounted at /host-cgroup and POD_UID env is set")
}

// findPodCgroup searches the host cgroup tree for the pod's cgroup directory using the pod UID.
func findPodCgroup(hostPath, podUID string) string {
	// systemd cgroup driver uses underscores instead of dashes in the pod UID
	escapedUID := strings.ReplaceAll(podUID, "-", "_")

	var podPath string
	_ = filepath.WalkDir(hostPath, func(path string, d os.DirEntry, err error) error {
		if err != nil || podPath != "" {
			return filepath.SkipDir
		}
		// Limit search depth
		if strings.Count(path, "/") > strings.Count(hostPath, "/")+4 {
			return filepath.SkipDir
		}
		if d.IsDir() && strings.Contains(d.Name(), escapedUID) {
			podPath = path
			return filepath.SkipAll
		}
		return nil
	})
	return podPath
}

// GetMemoryStats returns current memory usage statistics
func (m *CgroupMonitor) GetMemoryStats() (*MemoryStats, error) {
	var usage, limit uint64
	var err error

	if m.cgroupVersion == 2 {
		usage, err = m.readUint64File(filepath.Join(m.basePath, "memory.current"))
		if err != nil {
			return nil, fmt.Errorf("reading memory.current: %w", err)
		}
		limit, err = m.readMemoryMax()
		if err != nil {
			return nil, fmt.Errorf("reading memory.max: %w", err)
		}
	} else {
		usage, err = m.readUint64File(filepath.Join(m.basePath, "memory.usage_in_bytes"))
		if err != nil {
			return nil, fmt.Errorf("reading memory.usage_in_bytes: %w", err)
		}
		limit, err = m.readUint64File(filepath.Join(m.basePath, "memory.limit_in_bytes"))
		if err != nil {
			return nil, fmt.Errorf("reading memory.limit_in_bytes: %w", err)
		}
	}

	// Handle unlimited memory
	if limit > 1<<62 || limit == 0 {
		limit = m.getSystemMemory()
	}

	return &MemoryStats{
		UsageBytes: usage,
		LimitBytes: limit,
		Percentage: float64(usage) / float64(limit) * 100,
	}, nil
}

// readMemoryMax reads the memory.max file from cgroup v2.
// Returns system memory if the value is "max" (unlimited).
func (m *CgroupMonitor) readMemoryMax() (uint64, error) {
	path := filepath.Join(m.basePath, "memory.max")
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}

	content := strings.TrimSpace(string(data))
	if content == "max" {
		return m.getSystemMemory(), nil
	}
	return strconv.ParseUint(content, 10, 64)
}

// readUint64File reads a cgroup file and parses it as a uint64.
func (m *CgroupMonitor) readUint64File(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

// getSystemMemory returns the total system memory by reading /proc/meminfo.
// Returns 0 if unable to determine system memory.
func (m *CgroupMonitor) getSystemMemory() uint64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 1 << 62
	}

	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 1 << 62
}

// CgroupVersion returns the detected cgroup version (1 or 2)
func (m *CgroupMonitor) CgroupVersion() int {
	return m.cgroupVersion
}

// BasePath returns the cgroup path being monitored
func (m *CgroupMonitor) BasePath() string {
	return m.basePath
}
