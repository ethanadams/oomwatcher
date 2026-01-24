package main

import (
	"fmt"
	"log"
	"net/http"
	_ "net/http/pprof"
	"strconv"
	"time"
)

var leak [][]byte

func main() {
	// Health endpoint
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK\n"))
	})

	// Endpoint to trigger gradual memory leak
	http.HandleFunc("/leak", func(w http.ResponseWriter, r *http.Request) {
		chunks := 10
		chunkSize := 50 * 1024 * 1024 // 50MB

		if c := r.URL.Query().Get("chunks"); c != "" {
			if n, err := strconv.Atoi(c); err == nil && n > 0 {
				chunks = n
			}
		}
		if s := r.URL.Query().Get("chunk_mb"); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				chunkSize = n * 1024 * 1024
			}
		}

		fmt.Printf("Leaking %d chunks of %d MB each\n", chunks, chunkSize/(1024*1024))
		for i := 0; i < chunks; i++ {
			leak = append(leak, make([]byte, chunkSize))
			fmt.Printf("Leaked chunk %d/%d\n", i+1, chunks)
			time.Sleep(2 * time.Second)
		}

		totalMB := len(leak) * chunkSize / (1024 * 1024)
		msg := fmt.Sprintf("Leaked %d MB total (%d chunks)\n", totalMB, len(leak))
		w.Write([]byte(msg))
	})

	// Endpoint to trigger RAPID memory leak
	http.HandleFunc("/leak-rapid", func(w http.ResponseWriter, r *http.Request) {
		chunks := 8
		chunkSize := 100 * 1024 * 1024 // 100MB
		delay := 500 * time.Millisecond

		if c := r.URL.Query().Get("chunks"); c != "" {
			if n, err := strconv.Atoi(c); err == nil && n > 0 {
				chunks = n
			}
		}
		if s := r.URL.Query().Get("chunk_mb"); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				chunkSize = n * 1024 * 1024
			}
		}
		if d := r.URL.Query().Get("delay_ms"); d != "" {
			if n, err := strconv.Atoi(d); err == nil && n > 0 {
				delay = time.Duration(n) * time.Millisecond
			}
		}

		fmt.Printf("🚨 Rapid leak: %d chunks of %d MB, delay %v\n", chunks, chunkSize/(1024*1024), delay)
		for i := 0; i < chunks; i++ {
			leak = append(leak, make([]byte, chunkSize))
			fmt.Printf("🚨 Rapid chunk %d/%d\n", i+1, chunks)
			time.Sleep(delay)
		}

		totalMB := len(leak) * chunkSize / (1024 * 1024)
		msg := fmt.Sprintf("Rapid leaked %d MB total (%d chunks)\n", totalMB, len(leak))
		w.Write([]byte(msg))
	})

	// Endpoint to clear memory leak
	http.HandleFunc("/clear", func(w http.ResponseWriter, r *http.Request) {
		chunks := len(leak)
		leak = nil
		w.Write([]byte(fmt.Sprintf("Cleared %d chunks\n", chunks)))
	})

	// Endpoint to get current memory usage
	http.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		totalMB := len(leak) * 50
		w.Write([]byte(fmt.Sprintf("Current: %d chunks, ~%d MB leaked\n", len(leak), totalMB)))
	})

	fmt.Println("Memory leaker starting on :5999")
	fmt.Println("Endpoints:")
	fmt.Println("  /leak         - Gradual leak (default: 10x50MB over 20s)")
	fmt.Println("  /leak-rapid   - Rapid leak (default: 8x100MB over 4s)")
	fmt.Println("  /clear        - Clear leaked memory")
	fmt.Println("  /status       - Show current leak status")
	fmt.Println("  /debug/pprof/ - pprof endpoints")
	log.Fatal(http.ListenAndServe(":5999", nil))
}
