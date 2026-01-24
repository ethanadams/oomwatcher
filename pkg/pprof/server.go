package pprof

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Server manages pprof web UI instances for heap dump profiles.
// It starts `go tool pprof` subprocesses on demand and proxies requests to them.
type Server struct {
	mu        sync.RWMutex
	instances map[string]*instance
	dumpsDir  string
	nextPort  int
}

type instance struct {
	cmd        *exec.Cmd
	port       int
	proxy      *httputil.ReverseProxy
	lastAccess time.Time
}

const (
	// basePort is the starting port number for pprof subprocess instances
	basePort = 9100
	// idleTimeout is how long to keep an idle pprof instance running
	idleTimeout = 30 * time.Minute
)

// NewServer creates a new pprof server that serves profiles from dumpsDir.
func NewServer(dumpsDir string) *Server {
	s := &Server{
		instances: make(map[string]*instance),
		dumpsDir:  dumpsDir,
		nextPort:  basePort,
	}
	go s.cleanupLoop()
	return s
}

// ServeHTTP handles requests under /pprof/{filename}/...
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Extract filename from path: /pprof/{filename}/...
	path := strings.TrimPrefix(r.URL.Path, "/pprof/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, "filename required", http.StatusBadRequest)
		return
	}

	filename := parts[0]
	remainder := ""
	if len(parts) > 1 {
		remainder = "/" + parts[1]
	}

	// Sanitize filename
	filename = filepath.Base(filename)
	profilePath := filepath.Join(s.dumpsDir, filename)

	// Verify file exists
	if _, err := os.Stat(profilePath); os.IsNotExist(err) {
		http.Error(w, "profile not found", http.StatusNotFound)
		return
	}

	// Get or create pprof instance
	inst, err := s.getOrCreate(filename, profilePath)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to start pprof: %v", err), http.StatusInternalServerError)
		return
	}

	// Update last access time
	s.mu.Lock()
	inst.lastAccess = time.Now()
	s.mu.Unlock()

	// Rewrite URL path for the proxy
	r.URL.Path = remainder
	if r.URL.Path == "" {
		r.URL.Path = "/"
	}

	inst.proxy.ServeHTTP(w, r)
}

// ServeDiffHTTP handles requests under /pprof-diff/{baseFilename}/{compareFilename}/...
func (s *Server) ServeDiffHTTP(w http.ResponseWriter, r *http.Request) {
	// Extract filenames from path: /pprof-diff/{baseFilename}/{compareFilename}/...
	path := strings.TrimPrefix(r.URL.Path, "/pprof-diff/")
	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		http.Error(w, "two filenames required for diff", http.StatusBadRequest)
		return
	}

	baseFilename := parts[0]
	compareFilename := parts[1]
	remainder := ""
	if len(parts) > 2 {
		remainder = "/" + parts[2]
	}

	// Sanitize filenames
	baseFilename = filepath.Base(baseFilename)
	compareFilename = filepath.Base(compareFilename)
	basePath := filepath.Join(s.dumpsDir, baseFilename)
	comparePath := filepath.Join(s.dumpsDir, compareFilename)

	// Verify both files exist
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		http.Error(w, "base profile not found", http.StatusNotFound)
		return
	}
	if _, err := os.Stat(comparePath); os.IsNotExist(err) {
		http.Error(w, "compare profile not found", http.StatusNotFound)
		return
	}

	// Get or create pprof diff instance
	inst, err := s.getOrCreateDiff(baseFilename, compareFilename, basePath, comparePath)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to start pprof diff: %v", err), http.StatusInternalServerError)
		return
	}

	// Update last access time
	s.mu.Lock()
	inst.lastAccess = time.Now()
	s.mu.Unlock()

	// Rewrite URL path for the proxy
	r.URL.Path = remainder
	if r.URL.Path == "" {
		r.URL.Path = "/"
	}

	inst.proxy.ServeHTTP(w, r)
}

func (s *Server) getOrCreate(filename, profilePath string) (*instance, error) {
	s.mu.RLock()
	inst, ok := s.instances[filename]
	s.mu.RUnlock()

	if ok {
		return inst, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Double-check after acquiring write lock
	if inst, ok := s.instances[filename]; ok {
		return inst, nil
	}

	// Start new pprof instance
	inst, err := s.startPprof(filename, profilePath)
	if err != nil {
		return nil, err
	}

	s.instances[filename] = inst
	return inst, nil
}

func (s *Server) getOrCreateDiff(baseFilename, compareFilename, basePath, comparePath string) (*instance, error) {
	// Use composite key for diff instances
	key := fmt.Sprintf("%s_vs_%s", baseFilename, compareFilename)

	s.mu.RLock()
	inst, ok := s.instances[key]
	s.mu.RUnlock()

	if ok {
		return inst, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Double-check after acquiring write lock
	if inst, ok := s.instances[key]; ok {
		return inst, nil
	}

	// Start new pprof diff instance
	inst, err := s.startPprofDiff(key, basePath, comparePath)
	if err != nil {
		return nil, err
	}

	s.instances[key] = inst
	return inst, nil
}

func (s *Server) startPprof(filename, profilePath string) (*instance, error) {
	// Allocate a port from our range
	port := s.nextPort
	s.nextPort++
	if s.nextPort > basePort+100 {
		s.nextPort = basePort
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	cmd := exec.Command("go", "tool", "pprof", "-http="+addr, "-no_browser", profilePath)

	// Capture stderr for logging
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("creating stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting pprof: %w", err)
	}

	// Log pprof output in background
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			fmt.Printf("pprof [%d]: %s\n", port, scanner.Text())
		}
	}()

	// Wait for the server to be ready by polling
	ready := false
	for i := 0; i < 50; i++ { // 5 seconds max
		time.Sleep(100 * time.Millisecond)
		resp, err := http.Get(fmt.Sprintf("http://%s/", addr))
		if err == nil {
			resp.Body.Close()
			ready = true
			break
		}
	}

	if !ready {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("pprof server not ready on port %d", port)
	}

	fmt.Printf("pprof started on port %d for %s\n", port, profilePath)

	// Create reverse proxy
	target, _ := url.Parse("http://" + addr)
	proxy := httputil.NewSingleHostReverseProxy(target)

	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		req.Host = target.Host
	}

	// Rewrite redirect locations to preserve the base path
	proxy.ModifyResponse = func(resp *http.Response) error {
		if location := resp.Header.Get("Location"); location != "" {
			// If it's a relative path, prepend the base path
			if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "/pprof/") {
				resp.Header.Set("Location", "/pprof/"+filename+location)
			}
		}
		return nil
	}

	return &instance{
		cmd:        cmd,
		port:       port,
		proxy:      proxy,
		lastAccess: time.Now(),
	}, nil
}

func (s *Server) startPprofDiff(key, basePath, comparePath string) (*instance, error) {
	// Allocate a port from our range
	port := s.nextPort
	s.nextPort++
	if s.nextPort > basePort+100 {
		s.nextPort = basePort
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	// Use -base flag to compare two profiles
	cmd := exec.Command("go", "tool", "pprof", "-http="+addr, "-no_browser", "-base="+basePath, comparePath)

	// Capture stderr for logging
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("creating stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting pprof diff: %w", err)
	}

	// Log pprof output in background
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			fmt.Printf("pprof-diff [%d]: %s\n", port, scanner.Text())
		}
	}()

	// Wait for the server to be ready by polling
	ready := false
	for i := 0; i < 50; i++ { // 5 seconds max
		time.Sleep(100 * time.Millisecond)
		resp, err := http.Get(fmt.Sprintf("http://%s/", addr))
		if err == nil {
			resp.Body.Close()
			ready = true
			break
		}
	}

	if !ready {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("pprof diff server not ready on port %d", port)
	}

	fmt.Printf("pprof diff started on port %d for %s vs %s\n", port, basePath, comparePath)

	// Create reverse proxy
	target, _ := url.Parse("http://" + addr)
	proxy := httputil.NewSingleHostReverseProxy(target)

	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		req.Host = target.Host
	}

	// Rewrite redirect locations to preserve the base path (with two filenames)
	baseFilename := filepath.Base(basePath)
	compareFilename := filepath.Base(comparePath)
	proxy.ModifyResponse = func(resp *http.Response) error {
		if location := resp.Header.Get("Location"); location != "" {
			// If it's a relative path, prepend the base path
			if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "/pprof-diff/") {
				resp.Header.Set("Location", "/pprof-diff/"+baseFilename+"/"+compareFilename+location)
			}
		}
		return nil
	}

	return &instance{
		cmd:        cmd,
		port:       port,
		proxy:      proxy,
		lastAccess: time.Now(),
	}, nil
}

func (s *Server) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		s.cleanupIdle()
	}
}

func (s *Server) cleanupIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for filename, inst := range s.instances {
		if time.Since(inst.lastAccess) > idleTimeout {
			fmt.Printf("Cleaning up idle pprof instance for %s\n", filename)
			if inst.cmd.Process != nil {
				_ = inst.cmd.Process.Kill()
			}
			delete(s.instances, filename)
		}
	}
}

// Shutdown stops all running pprof instances.
func (s *Server) Shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for filename, inst := range s.instances {
		fmt.Printf("Stopping pprof instance for %s\n", filename)
		if inst.cmd.Process != nil {
			_ = inst.cmd.Process.Kill()
		}
		delete(s.instances, filename)
	}
}
