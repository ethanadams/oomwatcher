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

			// Log memory usage periodically
			fmt.Printf("Memory: %.1f%% (%.1f MB / %.1f MB)\n",
				stats.Percentage,
				float64(stats.UsageBytes)/(1024*1024),
				float64(stats.LimitBytes)/(1024*1024),
			)

			// Check if we've exceeded the threshold
			if stats.Percentage >= cfg.MemoryThreshold {
				if !thresholdExceeded {
					fmt.Printf("⚠️  Memory threshold exceeded: %.1f%% >= %.1f%%\n",
						stats.Percentage, cfg.MemoryThreshold)
					thresholdExceeded = true
				}

				// Check cooldown period
				if time.Since(lastDumpTime) >= cfg.CooldownPeriod {
					fmt.Println("Capturing heap dump...")
					filename, err := d.CaptureHeapDump(stats.Percentage)
					if err != nil {
						fmt.Fprintf(os.Stderr, "Error capturing heap dump: %v\n", err)
					} else {
						fmt.Printf("✅ Heap dump pushed: %s\n", filename)
						lastDumpTime = time.Now()
					}
				} else {
					remaining := cfg.CooldownPeriod - time.Since(lastDumpTime)
					fmt.Printf("Cooldown active, next dump available in %s\n", remaining.Round(time.Second))
				}
			} else {
				if thresholdExceeded {
					fmt.Printf("Memory usage dropped below threshold: %.1f%% < %.1f%%\n",
						stats.Percentage, cfg.MemoryThreshold)
					thresholdExceeded = false
				}
			}
		}
	}
}
