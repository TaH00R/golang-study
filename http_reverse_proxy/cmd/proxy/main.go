package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// HTTP transport and connection pooling.
var transport = &http.Transport{
	DialContext: (&net.Dialer{
		Timeout: 5 * time.Second,
	}).DialContext,

	TLSHandshakeTimeout:   5 * time.Second,
	ResponseHeaderTimeout: 10 * time.Second,
	IdleConnTimeout:       90 * time.Second,

	MaxIdleConns:        100,
	MaxIdleConnsPerHost: 10,
}

// Shared HTTP client for proxy requests.
var client = &http.Client{
	Transport: transport,
	Timeout:   15 * time.Second,
}

// Backend representation.
type Backend struct {
	URL     string
	Healthy bool
}

// Backend pool.
var backends = []*Backend{
	{URL: "http://localhost:8082", Healthy: false},
	{URL: "http://localhost:8083", Healthy: false},
	{URL: "http://localhost:8084", Healthy: false},
}

// Shared state protection.
var mu sync.Mutex
var currentIndex int

// Health-check HTTP client.
var healthClient = &http.Client{
	Timeout: 2 * time.Second,
}

// Select the next healthy backend.
func getNextBackend() string {
	mu.Lock()
	defer mu.Unlock()

	if len(backends) == 0 {
		return ""
	}

	for i := 0; i < len(backends); i++ {
		backend := backends[currentIndex]

		currentIndex = (currentIndex + 1) % len(backends)

		if backend.Healthy {
			return backend.URL
		}
	}

	return ""
}

// Check whether a backend is healthy.
func checkBackendHealth(ctx context.Context, backend *Backend) bool {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		backend.URL+"/health",
		nil,
	)

	if err != nil {
		return false
	}

	resp, err := healthClient.Do(req)
	if err != nil {
		return false
	}

	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// Check all registered backends.
func checkAllBackends(ctx context.Context) {
	for _, backend := range backends {
		if ctx.Err() != nil {
			return
		}

		healthy := checkBackendHealth(ctx, backend)

		mu.Lock()
		previousHealth := backend.Healthy
		backend.Healthy = healthy
		mu.Unlock()

		// Log only when health status changes.
		if previousHealth != healthy {
			if healthy {
				log.Println("Backend recovered:", backend.URL)
			} else {
				log.Println("Backend became unhealthy:", backend.URL)
			}
		}
	}
}

// Periodically monitor backend health.
func startHealthChecker(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			checkAllBackends(ctx)

		case <-ctx.Done():
			return
		}
	}
}

// Remove hop-by-hop HTTP headers.
func removeHopByHopHeaders(header http.Header) {
	for _, value := range header.Values("Connection") {
		for _, field := range strings.Split(value, ",") {
			field = strings.TrimSpace(field)

			if field != "" {
				header.Del(field)
			}
		}
	}

	hopByHopHeaders := []string{
		"Connection",
		"Keep-Alive",
		"Proxy-Authenticate",
		"Proxy-Authorization",
		"TE",
		"Trailer",
		"Transfer-Encoding",
		"Upgrade",
	}

	for _, key := range hopByHopHeaders {
		header.Del(key)
	}
}

// Main proxy handler.
func handler(w http.ResponseWriter, r *http.Request) {
	fmt.Println("========== Proxy Received Request ==========")
	fmt.Println("Method:", r.Method)
	fmt.Println("Path:", r.URL.Path)

	var backendURL string

	// Route selection.
	if r.URL.Path == "/auth" ||
		strings.HasPrefix(r.URL.Path, "/auth/") {

		backendURL = "http://localhost:8081"

	} else if r.URL.Path == "/users" ||
		strings.HasPrefix(r.URL.Path, "/users/") {

		backendURL = getNextBackend()

		if backendURL == "" {
			http.Error(
				w,
				"No healthy backend available",
				http.StatusServiceUnavailable,
			)
			return
		}

	} else {
		http.Error(w, "Route not found", http.StatusNotFound)
		return
	}

	fmt.Println("Selected backend:", backendURL)

	targetURL := backendURL + r.URL.RequestURI()

	// Construct outgoing request.
	proxyReq, err := http.NewRequestWithContext(
		r.Context(),
		r.Method,
		targetURL,
		r.Body,
	)

	if err != nil {
		http.Error(
			w,
			"Failed to create proxy request",
			http.StatusInternalServerError,
		)
		return
	}

	// Copy incoming headers.
	proxyReq.Header = r.Header.Clone()

	// Remove connection-specific headers.
	removeHopByHopHeaders(proxyReq.Header)

	// Forward request to backend.
	resp, err := client.Do(proxyReq)

	if err != nil {
		log.Println("Backend request failed:", err)

		if errors.Is(err, context.DeadlineExceeded) {
			http.Error(
				w,
				"Gateway Timeout",
				http.StatusGatewayTimeout,
			)
			return
		}

		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			http.Error(
				w,
				"Gateway Timeout",
				http.StatusGatewayTimeout,
			)
			return
		}

		http.Error(
			w,
			"Bad Gateway",
			http.StatusBadGateway,
		)
		return
	}

	defer resp.Body.Close()

	fmt.Println("Backend Status:", resp.Status)

	// Filter backend response headers.
	removeHopByHopHeaders(resp.Header)

	// Copy response headers.
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}

	// Forward response status.
	w.WriteHeader(resp.StatusCode)

	// Forward response body.
	_, err = io.Copy(w, resp.Body)

	if err != nil {
		log.Println("Failed to copy backend response:", err)
	}
}

func main() {
	// Perform initial health checks before accepting requests.
	healthCtx, cancelHealth := context.WithCancel(
		context.Background(),
	)

	checkAllBackends(healthCtx)

	var healthWG sync.WaitGroup
	healthWG.Add(1)

	go startHealthChecker(healthCtx, &healthWG)

	// HTTP router.
	mux := http.NewServeMux()
	mux.HandleFunc("/", handler)

	// HTTP server.
	server := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Listen for shutdown signals.
	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	go func() {
		fmt.Println("Reverse proxy listening on :8080")

		err := server.ListenAndServe()

		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Println("Proxy server failed:", err)
		}
	}()

	<-signalCtx.Done()

	fmt.Println("\nShutting down proxy...")

	// Stop health monitoring.
	cancelHealth()
	healthWG.Wait()

	// Graceful HTTP server shutdown.
	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Println("Graceful shutdown failed:", err)

		if closeErr := server.Close(); closeErr != nil {
			log.Println("Forced shutdown failed:", closeErr)
		}
	}

	transport.CloseIdleConnections()

	fmt.Println("Proxy shutdown complete.")
}
