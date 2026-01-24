package main

import (
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	"time"
)

// Sample Go application that exposes pprof endpoint
// This can be used for testing the OOM watcher

func main() {
	pprofPort := getEnvOrDefault("PPROF_PORT", "5999")
	appPort := getEnvOrDefault("APP_PORT", "8080")

	// Start pprof server in background
	go func() {
		fmt.Printf("Starting pprof server on :%s\n", pprofPort)
		if err := http.ListenAndServe(":"+pprofPort, nil); err != nil {
			fmt.Fprintf(os.Stderr, "pprof server error: %v\n", err)
		}
	}()

	// Simple HTTP server for the app
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Hello from sample app!\n"))
	})

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	// Endpoint to simulate memory allocation for testing
	var memoryHog [][]byte
	mux.HandleFunc("/allocate", func(w http.ResponseWriter, r *http.Request) {
		// Allocate 10MB
		chunk := make([]byte, 10*1024*1024)
		for i := range chunk {
			chunk[i] = byte(i % 256)
		}
		memoryHog = append(memoryHog, chunk)
		fmt.Fprintf(w, "Allocated 10MB, total allocations: %d\n", len(memoryHog))
	})

	mux.HandleFunc("/free", func(w http.ResponseWriter, r *http.Request) {
		memoryHog = nil
		fmt.Fprintf(w, "Freed all allocations\n")
	})

	fmt.Printf("Starting app server on :%s\n", appPort)
	fmt.Println("Endpoints:")
	fmt.Println("  GET /         - Hello message")
	fmt.Println("  GET /health   - Health check")
	fmt.Println("  GET /allocate - Allocate 10MB (for testing)")
	fmt.Println("  GET /free     - Free all allocations")
	fmt.Printf("  pprof at http://localhost:%s/debug/pprof/\n", pprofPort)

	server := &http.Server{
		Addr:         ":" + appPort,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	if err := server.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
