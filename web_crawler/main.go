package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"web-crawler/crawler"
)

func main() {
	startURL := flag.String(
		"url",
		"https://example.com",
		"Starting URL",
	)

	maxPages := flag.Int(
		"pages",
		100,
		"Maximum number of pages to crawl",
	)

	maxDepth := flag.Int(
		"depth",
		2,
		"Maximum crawl depth",
	)

	workers := flag.Int(
		"workers",
		5,
		"Number of concurrent workers",
	)

	delay := flag.Duration(
		"delay",
		time.Second,
		"Minimum delay between requests, e.g. 500ms or 1s",
	)

	flag.Parse()

	config := crawler.Config{
		MaxPages:     *maxPages,
		MaxDepth:     *maxDepth,
		WorkerCount:  *workers,
		RequestDelay: *delay,
		UserAgent:    "TaH00R-WebCrawler",
	}

	c, err := crawler.New(*startURL, config)
	if err != nil {
		fmt.Println("Could not create crawler:", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	fmt.Println("Starting crawler...")
	fmt.Println("Press Ctrl+C to stop gracefully.")

	start := time.Now()

	err = c.Crawl(ctx)

	if err != nil {
		if ctx.Err() != nil {
			fmt.Println("\nShutdown requested. Stopping crawler...")
		} else {
			fmt.Println("Crawler error:", err)
			os.Exit(1)
		}
	}

	fmt.Printf("Runtime: %s\n", time.Since(start))
	fmt.Println("Crawler stopped.")
}
