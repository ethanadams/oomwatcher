// Package config handles loading and validation of OOM watcher configuration from environment variables.
package config

import (
	"fmt"
	"net/url"
	"time"

	"github.com/ethan/oomwatcher/pkg/util"
)

// Config holds all configuration for the OOM watcher
type Config struct {
	// PprofURL is the base URL of the pprof endpoint (e.g., "http://localhost:5999")
	PprofURL string

	// DumpServerURL is the URL of the dump server to push heap dumps to
	DumpServerURL string

	// MemoryThreshold is the percentage at which to capture a heap dump (e.g., 80.0)
	MemoryThreshold float64

	// PollInterval is how often to check memory usage
	PollInterval time.Duration

	// CooldownPeriod is the minimum time between heap dump captures
	CooldownPeriod time.Duration

	// PodName is the name of the pod being monitored
	PodName string

	// Namespace is the Kubernetes namespace
	Namespace string

	// RapidGrowthEnabled enables adaptive dumping when memory grows rapidly
	RapidGrowthEnabled bool

	// RapidGrowthThreshold is the memory growth rate (% per second) that triggers rapid dumping
	// Example: 5.0 means if memory grows by 5% per second, enter rapid dump mode
	RapidGrowthThreshold float64

	// RapidDumpInterval is the reduced cooldown period when rapid growth is detected
	RapidDumpInterval time.Duration
}

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() (*Config, error) {
	config := &Config{
		PprofURL:             util.GetEnvOrDefault("PPROF_URL", "http://localhost:5999"),
		DumpServerURL:        util.GetEnvOrDefault("DUMP_SERVER_URL", "http://oomwatcher-dumpserver"),
		MemoryThreshold:      util.GetEnvFloatOrDefault("MEMORY_THRESHOLD", 90.0),
		PollInterval:         util.GetEnvDurationOrDefault("POLL_INTERVAL", 5*time.Second),
		CooldownPeriod:       util.GetEnvDurationOrDefault("COOLDOWN_PERIOD", 60*time.Second),
		PodName:              util.GetEnvOrDefault("POD_NAME", "unknown"),
		Namespace:            util.GetEnvOrDefault("NAMESPACE", "default"),
		RapidGrowthEnabled:   util.GetEnvBoolOrDefault("RAPID_GROWTH_ENABLED", true),
		RapidGrowthThreshold: util.GetEnvFloatOrDefault("RAPID_GROWTH_THRESHOLD", 5.0),
		RapidDumpInterval:    util.GetEnvDurationOrDefault("RAPID_DUMP_INTERVAL", 10*time.Second),
	}

	if err := config.Validate(); err != nil {
		return nil, err
	}

	return config, nil
}

// Validate checks that the configuration is valid
func (c *Config) Validate() error {
	if c.PprofURL == "" {
		return fmt.Errorf("PPROF_URL is required")
	}
	if _, err := url.Parse(c.PprofURL); err != nil {
		return fmt.Errorf("PPROF_URL is not a valid URL: %w", err)
	}

	if c.DumpServerURL == "" {
		return fmt.Errorf("DUMP_SERVER_URL is required")
	}
	if _, err := url.Parse(c.DumpServerURL); err != nil {
		return fmt.Errorf("DUMP_SERVER_URL is not a valid URL: %w", err)
	}

	if c.MemoryThreshold <= 0 || c.MemoryThreshold > 100 {
		return fmt.Errorf("MEMORY_THRESHOLD must be between 0 and 100, got %.2f", c.MemoryThreshold)
	}

	if c.PollInterval < time.Second {
		return fmt.Errorf("POLL_INTERVAL must be at least 1 second")
	}

	return nil
}
