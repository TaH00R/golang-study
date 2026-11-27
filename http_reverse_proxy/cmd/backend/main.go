package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

type Response struct {
	Message string `json:"message"`
	Status  string `json:"status"`
	Backend string `json:"backend"`
}

var backendPort string

func handler(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	fmt.Println("========== Backend Received Request ==========")
	fmt.Println("Backend:", backendPort)
	fmt.Println("Method:", r.Method)
	fmt.Println("Path:", r.URL.Path)

	// Health-check endpoint.
	if r.URL.Path == "/health" {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
		return
	}

	// Simulate a slow backend operation.
	if r.URL.Path == "/slow" ||
		strings.HasSuffix(r.URL.Path, "/slow") {

		fmt.Println("Starting slow operation...")

		select {
		case <-time.After(20 * time.Second):
			fmt.Println("Slow operation completed")

		case <-r.Context().Done():
			fmt.Println("Request cancelled by client")
			return
		}
	}

	// Read incoming request body.
	body, err := io.ReadAll(r.Body)

	if err != nil {
		http.Error(
			w,
			"Failed to read request body",
			http.StatusBadRequest,
		)
		return
	}

	fmt.Println("Body:", string(body))

	// Construct JSON response.
	response := Response{
		Message: "Hello from Backend!",
		Status:  "success",
		Backend: backendPort,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Println("Failed to encode response:", err)
	}
}

func main() {
	backendPort = "8081"

	if len(os.Args) > 1 {
		backendPort = os.Args[1]
	}

	addr := ":" + backendPort

	mux := http.NewServeMux()
	mux.HandleFunc("/", handler)

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Println("Backend server listening on", addr)

	if err := server.ListenAndServe(); err != nil &&
		err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
