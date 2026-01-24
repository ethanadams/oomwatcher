package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ethan/oomwatcher/pkg/config"
	"github.com/ethan/oomwatcher/pkg/dumper"
	"github.com/ethan/oomwatcher/pkg/monitor"
)

func main() {
	fmt.Println("OOM Watcher starting...")

	// Load configuration
	cfg, err := config.LoadFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading configuration: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Configuration loaded:\n")
	fmt.Printf("  - Pprof URL: %s\n", cfg.PprofURL)
	fmt.Printf("  - Dump Server URL: %s\n", cfg.DumpServerURL)
	fmt.Printf("  - Memory Threshold: %.1f%%\n", cfg.MemoryThreshold)
	fmt.Printf("  - Poll Interval: %s\n", cfg.PollInterval)
	fmt.Printf("  - Cooldown Period: %s\n", cfg.CooldownPeriod)
	fmt.Printf("  - Pod: %s/%s\n", cfg.Namespace, cfg.PodName)
	if cfg.RapidGrowthEnabled {
		fmt.Printf("  - Rapid Growth Detection: Enabled\n")
		fmt.Printf("    - Growth Threshold: %.1f%% per second\n", cfg.RapidGrowthThreshold)
		fmt.Printf("    - Rapid Dump Interval: %s\n", cfg.RapidDumpInterval)
	} else {
		fmt.Printf("  - Rapid Growth Detection: Disabled\n")
	}

	// Initialize cgroup monitor
	cgroupMon, err := monitor.NewCgroupMonitor()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing cgroup monitor: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Cgroup monitor initialized (version: %d, path: %s)\n", cgroupMon.CgroupVersion(), cgroupMon.BasePath())

	// Initialize heap dumper
	heapDumper := dumper.NewHeapDumper(dumper.Config{
		PprofURL:      cfg.PprofURL,
		DumpServerURL: cfg.DumpServerURL,
		PodName:       cfg.PodName,
		Namespace:     cfg.Namespace,
	})

	// Wait for pprof endpoint to become available
	fmt.Println("Waiting for pprof endpoint to become available...")
	if err := waitForPprof(heapDumper, 5*time.Minute); err != nil {
		fmt.Fprintf(os.Stderr, "Error: pprof endpoint not available: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Pprof endpoint is available")

	// Wait for dump server to become available
	fmt.Println("Waiting for dump server to become available...")
	if err := waitForDumpServer(heapDumper, 5*time.Minute); err != nil {
		fmt.Fprintf(os.Stderr, "Error: dump server not available: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Dump server is available")

	// Setup signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigCh
		fmt.Printf("\nReceived signal %v, shutting down...\n", sig)
		cancel()
	}()

	// Run the monitoring loop
	if err := runMonitorLoop(ctx, cfg, cgroupMon, heapDumper); err != nil {
		fmt.Fprintf(os.Stderr, "Error in monitor loop: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("OOM Watcher stopped")
}

func waitForPprof(d *dumper.HeapDumper, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := d.CheckPprofEndpoint(); err == nil {
			return nil
		}
		time.Sleep(5 * time.Second)
	}
	return fmt.Errorf("timeout waiting for pprof endpoint")
}

func waitForDumpServer(d *dumper.HeapDumper, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := d.CheckDumpServer(); err == nil {
			return nil
		}
		time.Sleep(5 * time.Second)
	}
	return fmt.Errorf("timeout waiting for dump server")
}

func runMonitorLoop(ctx context.Context, cfg *config.Config, mon *monitor.CgroupMonitor, d *dumper.HeapDumper) error {
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	var lastDumpTime time.Time
	var thresholdExceeded bool
	var previousMemory float64
	var previousTime time.Time
	var rapidGrowthActive bool

	fmt.Println("Starting memory monitoring loop...")

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			stats, err := mon.GetMemoryStats()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error getting memory stats: %v\n", err)
				continue
			}

			currentTime := time.Now()
			currentMemory := stats.Percentage

			// Calculate memory growth rate if we have a previous reading
			var growthRate float64
			if !previousTime.IsZero() && cfg.RapidGrowthEnabled {
				timeElapsed := currentTime.Sub(previousTime).Seconds()
				if timeElapsed > 0 {
					memoryDelta := currentMemory - previousMemory
					growthRate = memoryDelta / timeElapsed // % per second
				}
			}

			// Log memory usage periodically
			if growthRate > 0 && cfg.RapidGrowthEnabled {
				fmt.Printf("Memory: %.1f%% (%.1f MB / %.1f MB) [Growth: +%.2f%%/s]\n",
					stats.Percentage,
					float64(stats.UsageBytes)/(1024*1024),
					float64(stats.LimitBytes)/(1024*1024),
					growthRate,
				)
			} else {
				fmt.Printf("Memory: %.1f%% (%.1f MB / %.1f MB)\n",
					stats.Percentage,
					float64(stats.UsageBytes)/(1024*1024),
					float64(stats.LimitBytes)/(1024*1024),
				)
			}

			// Check if we've exceeded the threshold
			if stats.Percentage >= cfg.MemoryThreshold {
				if !thresholdExceeded {
					fmt.Printf("⚠️  Memory threshold exceeded: %.1f%% >= %.1f%%\n",
						stats.Percentage, cfg.MemoryThreshold)
					thresholdExceeded = true
				}

				// Determine if rapid growth is occurring
				wasRapidGrowth := rapidGrowthActive
				if cfg.RapidGrowthEnabled && growthRate >= cfg.RapidGrowthThreshold {
					rapidGrowthActive = true
					if !wasRapidGrowth {
						fmt.Printf("🚨 Rapid memory growth detected: %.2f%%/s (threshold: %.1f%%/s)\n",
							growthRate, cfg.RapidGrowthThreshold)
						fmt.Printf("   Entering rapid dump mode (interval: %s)\n", cfg.RapidDumpInterval)
					}
				} else {
					if wasRapidGrowth {
						fmt.Printf("   Rapid growth subsided (%.2f%%/s), returning to normal cooldown\n", growthRate)
					}
					rapidGrowthActive = false
				}

				// Select appropriate cooldown period based on growth rate
				activeCooldown := cfg.CooldownPeriod
				if rapidGrowthActive {
					activeCooldown = cfg.RapidDumpInterval
				}

				// Check cooldown period
				if time.Since(lastDumpTime) >= activeCooldown {
					if rapidGrowthActive {
						fmt.Printf("Capturing rapid growth heap dump (growth: %.2f%%/s)...\n", growthRate)
					} else {
						fmt.Println("Capturing heap dump...")
					}
					filename, err := d.CaptureHeapDump(stats.Percentage, rapidGrowthActive, growthRate)
					if err != nil {
						fmt.Fprintf(os.Stderr, "Error capturing heap dump: %v\n", err)
					} else {
						fmt.Printf("✅ Heap dump pushed: %s\n", filename)
						lastDumpTime = time.Now()
					}
				} else {
					remaining := activeCooldown - time.Since(lastDumpTime)
					cooldownType := "normal"
					if rapidGrowthActive {
						cooldownType = "rapid"
					}
					fmt.Printf("Cooldown active (%s), next dump available in %s\n",
						cooldownType, remaining.Round(time.Second))
				}
			} else {
				if thresholdExceeded {
					fmt.Printf("Memory usage dropped below threshold: %.1f%% < %.1f%%\n",
						stats.Percentage, cfg.MemoryThreshold)
					thresholdExceeded = false
					rapidGrowthActive = false
				}
			}

			// Update previous readings for next iteration
			previousMemory = currentMemory
			previousTime = currentTime
		}
	}
}
