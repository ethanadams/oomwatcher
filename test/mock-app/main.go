package main

import (
	"fmt"
	"log"
	"net/http"
	_ "net/http/pprof"
)

func main() {
	// Simple HTTP server with pprof endpoints enabled
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Mock app with pprof enabled\n"))
	})

	fmt.Println("Mock app starting on :5999 with pprof enabled at /debug/pprof/")
	log.Fatal(http.ListenAndServe(":5999", nil))
}
