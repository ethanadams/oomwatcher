package config

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadFromEnv tests loading configuration from environment variables
func TestLoadFromEnv(t *testing.T) {
	tests := []struct {
		name      string
		setup     func()
		cleanup   func()
		wantErr   bool
		checkFunc func(*testing.T, *Config)
	}{
		{
			name: "default values",
			setup: func() {
				// Clear all relevant env vars
				os.Unsetenv("PPROF_URL")
				os.Unsetenv("DUMP_SERVER_URL")
				os.Unsetenv("MEMORY_THRESHOLD")
				os.Unsetenv("POLL_INTERVAL")
				os.Unsetenv("COOLDOWN_PERIOD")
				os.Unsetenv("POD_NAME")
				os.Unsetenv("NAMESPACE")
				os.Unsetenv("RAPID_GROWTH_ENABLED")
				os.Unsetenv("RAPID_GROWTH_THRESHOLD")
				os.Unsetenv("RAPID_DUMP_INTERVAL")
			},
			cleanup: func() {},
			wantErr: false,
			checkFunc: func(t *testing.T, cfg *Config) {
				assert.Equal(t, "http://localhost:5999", cfg.PprofURL)
				assert.Equal(t, "http://oomwatcher-dumpserver", cfg.DumpServerURL)
				assert.Equal(t, 90.0, cfg.MemoryThreshold)
				assert.Equal(t, 5*time.Second, cfg.PollInterval)
				assert.Equal(t, 60*time.Second, cfg.CooldownPeriod)
				assert.Equal(t, "unknown", cfg.PodName)
				assert.Equal(t, "default", cfg.Namespace)
				assert.True(t, cfg.RapidGrowthEnabled)
				assert.Equal(t, 5.0, cfg.RapidGrowthThreshold)
				assert.Equal(t, 10*time.Second, cfg.RapidDumpInterval)
			},
		},
		{
			name: "custom values",
			setup: func() {
				os.Setenv("PPROF_URL", "http://custom:8080")
				os.Setenv("DUMP_SERVER_URL", "http://dumpserver:9000")
				os.Setenv("MEMORY_THRESHOLD", "85.5")
				os.Setenv("POLL_INTERVAL", "10s")
				os.Setenv("COOLDOWN_PERIOD", "30s")
				os.Setenv("POD_NAME", "test-pod")
				os.Setenv("NAMESPACE", "test-ns")
				os.Setenv("RAPID_GROWTH_ENABLED", "false")
				os.Setenv("RAPID_GROWTH_THRESHOLD", "10.0")
				os.Setenv("RAPID_DUMP_INTERVAL", "5s")
			},
			cleanup: func() {
				os.Unsetenv("PPROF_URL")
				os.Unsetenv("DUMP_SERVER_URL")
				os.Unsetenv("MEMORY_THRESHOLD")
				os.Unsetenv("POLL_INTERVAL")
				os.Unsetenv("COOLDOWN_PERIOD")
				os.Unsetenv("POD_NAME")
				os.Unsetenv("NAMESPACE")
				os.Unsetenv("RAPID_GROWTH_ENABLED")
				os.Unsetenv("RAPID_GROWTH_THRESHOLD")
				os.Unsetenv("RAPID_DUMP_INTERVAL")
			},
			wantErr: false,
			checkFunc: func(t *testing.T, cfg *Config) {
				assert.Equal(t, "http://custom:8080", cfg.PprofURL)
				assert.Equal(t, "http://dumpserver:9000", cfg.DumpServerURL)
				assert.Equal(t, 85.5, cfg.MemoryThreshold)
				assert.Equal(t, 10*time.Second, cfg.PollInterval)
				assert.Equal(t, 30*time.Second, cfg.CooldownPeriod)
				assert.Equal(t, "test-pod", cfg.PodName)
				assert.Equal(t, "test-ns", cfg.Namespace)
				assert.False(t, cfg.RapidGrowthEnabled)
				assert.Equal(t, 10.0, cfg.RapidGrowthThreshold)
				assert.Equal(t, 5*time.Second, cfg.RapidDumpInterval)
			},
		},
		{
			name: "invalid URL",
			setup: func() {
				os.Setenv("PPROF_URL", "://invalid-url")
			},
			cleanup: func() {
				os.Unsetenv("PPROF_URL")
			},
			wantErr: true,
		},
		{
			name: "invalid memory threshold - too low",
			setup: func() {
				os.Setenv("MEMORY_THRESHOLD", "-10")
			},
			cleanup: func() {
				os.Unsetenv("MEMORY_THRESHOLD")
			},
			wantErr: true,
		},
		{
			name: "invalid memory threshold - too high",
			setup: func() {
				os.Setenv("MEMORY_THRESHOLD", "150")
			},
			cleanup: func() {
				os.Unsetenv("MEMORY_THRESHOLD")
			},
			wantErr: true,
		},
		{
			name: "invalid poll interval",
			setup: func() {
				os.Setenv("POLL_INTERVAL", "500ms")
			},
			cleanup: func() {
				os.Unsetenv("POLL_INTERVAL")
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.setup()
			defer tt.cleanup()

			cfg, err := LoadFromEnv()
			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, cfg)
			if tt.checkFunc != nil {
				tt.checkFunc(t, cfg)
			}
		})
	}
}

// TestConfigValidate tests the Validate method
func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid config",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 80.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "empty pprof URL",
			config: &Config{
				PprofURL:        "",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 80.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "PPROF_URL is required",
		},
		{
			name: "invalid pprof URL scheme",
			config: &Config{
				PprofURL:        "ftp://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 80.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: false, // URL parsing is permissive
		},
		{
			name: "empty dump server URL",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "",
				MemoryThreshold: 80.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "DUMP_SERVER_URL is required",
		},
		{
			name: "invalid dump server URL",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "ht!tp://invalid",
				MemoryThreshold: 80.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "DUMP_SERVER_URL is not a valid URL",
		},
		{
			name: "memory threshold zero",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 0,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "MEMORY_THRESHOLD must be between 0 and 100",
		},
		{
			name: "memory threshold negative",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: -10,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "MEMORY_THRESHOLD must be between 0 and 100",
		},
		{
			name: "memory threshold above 100",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 101,
				PollInterval:    5 * time.Second,
			},
			wantErr: true,
			errMsg:  "MEMORY_THRESHOLD must be between 0 and 100",
		},
		{
			name: "poll interval too short",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 80.0,
				PollInterval:    500 * time.Millisecond,
			},
			wantErr: true,
			errMsg:  "POLL_INTERVAL must be at least 1 second",
		},
		{
			name: "boundary: memory threshold 0.1",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 0.1,
				PollInterval:    5 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "boundary: memory threshold 100",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 100.0,
				PollInterval:    5 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "boundary: poll interval exactly 1 second",
			config: &Config{
				PprofURL:        "http://localhost:5999",
				DumpServerURL:   "http://dumpserver:8080",
				MemoryThreshold: 80.0,
				PollInterval:    1 * time.Second,
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestConfigParsing tests parsing of various environment variable formats
func TestConfigParsing(t *testing.T) {
	t.Run("duration parsing", func(t *testing.T) {
		testCases := []struct {
			envValue string
			expected time.Duration
		}{
			{"5s", 5 * time.Second},
			{"1m", 1 * time.Minute},
			{"30s", 30 * time.Second},
			{"1h30m", 90 * time.Minute},
		}

		for _, tc := range testCases {
			os.Setenv("POLL_INTERVAL", tc.envValue)
			cfg, err := LoadFromEnv()
			require.NoError(t, err)
			assert.Equal(t, tc.expected, cfg.PollInterval)
			os.Unsetenv("POLL_INTERVAL")
		}
	})

	t.Run("float parsing", func(t *testing.T) {
		testCases := []struct {
			envValue string
			expected float64
		}{
			{"85", 85.0},
			{"85.5", 85.5},
			{"90.123", 90.123},
		}

		for _, tc := range testCases {
			os.Setenv("MEMORY_THRESHOLD", tc.envValue)
			cfg, err := LoadFromEnv()
			require.NoError(t, err)
			assert.Equal(t, tc.expected, cfg.MemoryThreshold)
			os.Unsetenv("MEMORY_THRESHOLD")
		}
	})

	t.Run("bool parsing", func(t *testing.T) {
		testCases := []struct {
			envValue string
			expected bool
		}{
			{"true", true},
			{"false", false},
			{"1", true},
			{"0", false},
			{"True", true},
			{"FALSE", false},
		}

		for _, tc := range testCases {
			os.Setenv("RAPID_GROWTH_ENABLED", tc.envValue)
			cfg, err := LoadFromEnv()
			require.NoError(t, err)
			assert.Equal(t, tc.expected, cfg.RapidGrowthEnabled)
			os.Unsetenv("RAPID_GROWTH_ENABLED")
		}
	})
}
