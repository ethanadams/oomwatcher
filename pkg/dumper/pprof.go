// Package dumper handles capturing heap dumps from pprof endpoints and uploading them to the dump server.
package dumper

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	// httpTimeout is the timeout for HTTP requests to pprof and dump server
	httpTimeout = 60 * time.Second
)

// Config holds configuration for the heap dump capture
type Config struct {
	PprofURL      string // e.g., "http://localhost:5999"
	DumpServerURL string // e.g., "http://dumpserver:80" - if set, pushes dumps here
	PodName       string // Pod name for file naming
	Namespace     string // Namespace for file naming
}

// HeapDumper captures heap dumps from a pprof endpoint
type HeapDumper struct {
	config     Config
	httpClient *http.Client
}

// NewHeapDumper creates a new heap dumper
func NewHeapDumper(config Config) *HeapDumper {
	return &HeapDumper{
		config: config,
		httpClient: &http.Client{
			Timeout: httpTimeout,
		},
	}
}

// CaptureHeapDump fetches a heap dump from the pprof endpoint and pushes it to the dump server
func (d *HeapDumper) CaptureHeapDump(memoryPercentage float64, rapidGrowth bool, growthRate float64) (string, error) {
	// Generate filename with timestamp and memory percentage
	timestamp := time.Now().UTC().Format("20060102-150405")
	filename := fmt.Sprintf("heap-%s-%s-%s-%.0fpct.pb.gz",
		d.config.Namespace,
		d.config.PodName,
		timestamp,
		memoryPercentage,
	)

	// Fetch heap profile from pprof endpoint
	pprofURL := fmt.Sprintf("%s/debug/pprof/heap", d.config.PprofURL)
	resp, err := d.httpClient.Get(pprofURL)
	if err != nil {
		return "", fmt.Errorf("fetching heap profile from %s: %w", pprofURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("pprof endpoint returned status %d: %s", resp.StatusCode, string(body))
	}

	// Read the heap dump into memory
	heapData, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading heap profile: %w", err)
	}

	// Push to dump server
	if err := d.pushToDumpServer(filename, heapData, memoryPercentage, rapidGrowth, growthRate); err != nil {
		return "", fmt.Errorf("pushing to dump server: %w", err)
	}

	fmt.Printf("Captured and pushed heap dump: %s (%d bytes)\n", filename, len(heapData))
	return filename, nil
}

// pushToDumpServer uploads a heap dump to the dump server with metadata
func (d *HeapDumper) pushToDumpServer(filename string, data []byte, memoryPercent float64, rapidGrowth bool, growthRate float64) error {
	// Use legacy upload format (filename in query param) with headers for rapid growth metadata
	uploadURL := fmt.Sprintf("%s/api/upload?filename=%s", d.config.DumpServerURL, url.QueryEscape(filename))

	req, err := http.NewRequest(http.MethodPost, uploadURL, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Filename", filename)
	req.Header.Set("X-Rapid-Growth", fmt.Sprintf("%v", rapidGrowth))
	if rapidGrowth && growthRate > 0 {
		req.Header.Set("X-Growth-Rate", fmt.Sprintf("%.2f", growthRate))
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("uploading to %s: %w", uploadURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("dump server returned status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// CheckPprofEndpoint verifies the pprof endpoint is accessible
func (d *HeapDumper) CheckPprofEndpoint() error {
	pprofURL := fmt.Sprintf("%s/debug/pprof/", d.config.PprofURL)
	resp, err := d.httpClient.Get(pprofURL)
	if err != nil {
		return fmt.Errorf("pprof endpoint not accessible: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pprof endpoint returned status %d", resp.StatusCode)
	}

	return nil
}

// CheckDumpServer verifies the dump server is accessible
func (d *HeapDumper) CheckDumpServer() error {
	healthURL := fmt.Sprintf("%s/health", d.config.DumpServerURL)
	resp, err := d.httpClient.Get(healthURL)
	if err != nil {
		return fmt.Errorf("dump server not accessible: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dump server returned status %d", resp.StatusCode)
	}

	return nil
}
