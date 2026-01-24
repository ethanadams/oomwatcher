package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethan/oomwatcher/pkg/storage"
	"github.com/google/uuid"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <dumps-directory>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Example: %s /data/dumps\n", os.Args[0])
		os.Exit(1)
	}

	dumpsDir := os.Args[1]

	fmt.Printf("Migrating dumps from: %s\n", dumpsDir)

	// Initialize database (in ../db relative to dumps directory)
	dataDir := filepath.Dir(dumpsDir)
	dbDir := filepath.Join(dataDir, "db")
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating db directory: %v\n", err)
		os.Exit(1)
	}
	dbPath := filepath.Join(dbDir, "metadata.db")
	db, err := storage.NewDB(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing database: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	fmt.Printf("Database initialized: %s\n", dbPath)

	// Scan directory for dump files
	entries, err := os.ReadDir(dumpsDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading directory: %v\n", err)
		os.Exit(1)
	}

	migrated := 0
	skipped := 0
	errors := 0

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		filename := entry.Name()

		// Skip database file
		if filename == "metadata.db" || filename == "metadata.db-wal" || filename == "metadata.db-shm" {
			continue
		}

		// Skip non-gzip files
		if !strings.HasSuffix(filename, ".pb.gz") {
			continue
		}

		// Check if already in database
		if _, err := db.GetDumpByFilename(filename); err == nil {
			fmt.Printf("  [SKIP] %s (already in database)\n", filename)
			skipped++
			continue
		}

		// Get file info
		info, err := entry.Info()
		if err != nil {
			fmt.Printf("  [ERROR] %s: failed to get info: %v\n", filename, err)
			errors++
			continue
		}

		// Parse filename to extract metadata
		metadata, err := parseFilename(filename)
		if err != nil {
			fmt.Printf("  [ERROR] %s: failed to parse: %v\n", filename, err)
			errors++
			continue
		}

		// Generate new UUID-based filename
		id := uuid.New().String()
		newFilename := id + ".pb.gz"
		oldPath := filepath.Join(dumpsDir, filename)
		newPath := filepath.Join(dumpsDir, newFilename)

		// Create dump record
		dump := &storage.Dump{
			ID:             id,
			Filename:       filename,
			Namespace:      metadata.Namespace,
			PodName:        metadata.PodName,
			DeploymentName: storage.ExtractDeploymentName(metadata.PodName),
			MemoryPercent:  metadata.MemoryPercent,
			FileSize:       info.Size(),
			FilePath:       newFilename,
			CapturedAt:     metadata.CapturedAt,
			UploadedAt:     info.ModTime(),
		}

		// Insert into database
		if err := db.CreateDump(dump); err != nil {
			fmt.Printf("  [ERROR] %s: failed to insert: %v\n", filename, err)
			errors++
			continue
		}

		// Rename file to UUID-based name
		if err := os.Rename(oldPath, newPath); err != nil {
			fmt.Printf("  [ERROR] %s: failed to rename: %v\n", filename, err)
			// Remove from database since rename failed
			_ = db.DeleteDump(id)
			errors++
			continue
		}

		fmt.Printf("  [OK] %s -> %s\n", filename, newFilename)
		migrated++
	}

	fmt.Printf("\nMigration complete:\n")
	fmt.Printf("  Migrated: %d\n", migrated)
	fmt.Printf("  Skipped:  %d\n", skipped)
	fmt.Printf("  Errors:   %d\n", errors)
}

// parseFilename extracts metadata from the legacy filename format
func parseFilename(filename string) (*storage.Dump, error) {
	// Format: heap-{namespace}-{podname}-{timestamp}-{pct}pct.pb.gz
	// Example: heap-default-myapp-abc123-20240115-120000-85pct.pb.gz

	if !strings.HasPrefix(filename, "heap-") || !strings.HasSuffix(filename, ".pb.gz") {
		return nil, fmt.Errorf("invalid filename format")
	}

	// Remove prefix and suffix
	base := strings.TrimPrefix(filename, "heap-")
	base = strings.TrimSuffix(base, ".pb.gz")

	// Split by dash
	parts := strings.Split(base, "-")
	if len(parts) < 5 {
		return nil, fmt.Errorf("filename has too few parts")
	}

	// Extract memory percent
	pctStr := parts[len(parts)-1]
	if !strings.HasSuffix(pctStr, "pct") {
		return nil, fmt.Errorf("missing memory percent")
	}
	var memPct float64
	if _, err := fmt.Sscanf(pctStr, "%fpct", &memPct); err != nil {
		return nil, fmt.Errorf("invalid memory percent: %v", err)
	}

	// Extract timestamp
	timeStr := parts[len(parts)-3] + parts[len(parts)-2]
	timestamp, err := time.Parse("20060102150405", timeStr)
	if err != nil {
		return nil, fmt.Errorf("invalid timestamp: %v", err)
	}

	// Extract namespace (first part)
	namespace := parts[0]

	// Extract pod name (everything between namespace and timestamp)
	podParts := parts[1 : len(parts)-3]
	podName := strings.Join(podParts, "-")

	return &storage.Dump{
		Namespace:     namespace,
		PodName:       podName,
		MemoryPercent: memPct,
		CapturedAt:    timestamp,
	}, nil
}
