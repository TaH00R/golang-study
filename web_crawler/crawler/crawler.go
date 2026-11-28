package crawler

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/temoto/robotstxt"
)

type Config struct {
	MaxPages    int
	MaxDepth    int
	WorkerCount int

	RequestDelay time.Duration

	UserAgent string
}

type URLItem struct {
	URL   string
	Depth int
}

type PageResult struct {
	URL   string
	Depth int
	Links []string
	Err   error
}

type Crawler struct {
	queue   []URLItem
	visited map[string]bool

	config  Config
	fetcher *Fetcher
	domain  string

	robots  *robotstxt.Group
	limiter *RateLimiter
}

func New(startURL string, config Config) (*Crawler, error) {
	parsed, err := url.Parse(startURL)
	if err != nil {
		return nil, fmt.Errorf("invalid start URL: %w", err)
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("URL must use HTTP or HTTPS")
	}

	if parsed.Host == "" {
		return nil, fmt.Errorf("URL must include a host")
	}

	if config.MaxPages <= 0 {
		config.MaxPages = 100
	}
	if config.MaxDepth < 0 {
		config.MaxDepth = 0
	}
	if config.WorkerCount <= 0 {
		config.WorkerCount = 5
	}
	if config.UserAgent == "" {
		config.UserAgent = "TaH00R-WebCrawler"
	}

	return &Crawler{
		queue: []URLItem{
			{URL: parsed.String(), Depth: 0},
		},
		visited: make(map[string]bool),

		config:  config,
		fetcher: NewFetcher(),
		domain:  parsed.Host,

		limiter: NewRateLimiter(config.RequestDelay),
	}, nil
}

type RateLimiter struct {
	mu       sync.Mutex
	next     time.Time
	interval time.Duration
}

func NewRateLimiter(interval time.Duration) *RateLimiter {
	return &RateLimiter{
		interval: interval,
	}
}

func (r *RateLimiter) SetMinimumInterval(interval time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if interval > r.interval {
		r.interval = interval
	}
}

func (r *RateLimiter) Wait(ctx context.Context) error {
	r.mu.Lock()

	now := time.Now()
	wait := time.Duration(0)

	if r.next.After(now) {
		wait = r.next.Sub(now)
	}

	start := now
	if r.next.After(start) {
		start = r.next
	}

	r.next = start.Add(r.interval)
	r.mu.Unlock()

	if wait <= 0 {
		return ctx.Err()
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Crawler) LoadRobots(ctx context.Context) error {
	robotsURL := "https://" + c.domain + "/robots.txt"

	if strings.HasPrefix(c.queue[0].URL, "http://") {
		robotsURL = "http://" + c.domain + "/robots.txt"
	}

	resp, err := c.fetcher.FetchRaw(ctx, robotsURL)
	if err != nil {
		return fmt.Errorf("could not fetch robots.txt: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		fmt.Println("robots.txt unavailable; proceeding under 4xx rules")
		return nil
	}

	if resp.StatusCode >= 500 {
		return fmt.Errorf("robots.txt server error: %s", resp.Status)
	}

	data, err := robotstxt.FromResponse(resp)
	if err != nil {
		return fmt.Errorf("could not parse robots.txt: %w", err)
	}

	c.robots = data.FindGroup(c.config.UserAgent)

	if c.robots == nil {
		c.robots = data.FindGroup("*")
	}

	if c.robots != nil {
		c.limiter.SetMinimumInterval(c.robots.CrawlDelay)
	}

	return nil
}

func (c *Crawler) allowedByRobots(target string) bool {
	if c.robots == nil {
		return true
	}

	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}

	return c.robots.Test(parsed.EscapedPath())
}

func (c *Crawler) sameDomain(target string) bool {
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}

	return strings.EqualFold(parsed.Host, c.domain)
}

func (c *Crawler) fetchConcurrent(ctx context.Context, item URLItem) PageResult {
	result := PageResult{
		URL:   item.URL,
		Depth: item.Depth,
	}

	if err := c.limiter.Wait(ctx); err != nil {
		result.Err = err
		return result
	}

	resp, err := c.fetcher.Fetch(ctx, item.URL)
	if err != nil {
		result.Err = err
		return result
	}
	defer resp.Body.Close()

	finalURL := item.URL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	baseURL, err := url.Parse(finalURL)
	if err != nil {
		result.Err = err
		return result
	}

	doc, err := ParseHTML(resp.Body)
	if err != nil {
		result.Err = err
		return result
	}

	result.URL = finalURL
	result.Links = ExtractLinks(doc, baseURL)

	return result
}

func (c *Crawler) Crawl(ctx context.Context) error {
	if err := c.LoadRobots(ctx); err != nil {
		return err
	}

	c.visited[c.queue[0].URL] = true

	pagesAttempted := 0

	for len(c.queue) > 0 && pagesAttempted < c.config.MaxPages {
		if err := ctx.Err(); err != nil {
			return err
		}

		remaining := c.config.MaxPages - pagesAttempted
		frontierSize := len(c.queue)

		if frontierSize > remaining {
			frontierSize = remaining
		}

		frontier := make([]URLItem, frontierSize)
		copy(frontier, c.queue[:frontierSize])
		c.queue = c.queue[frontierSize:]

		pagesAttempted += len(frontier)

		workerCount := c.config.WorkerCount
		if workerCount > len(frontier) {
			workerCount = len(frontier)
		}

		jobs := make(chan URLItem)
		results := make(chan PageResult)

		var wg sync.WaitGroup

		for i := 0; i < workerCount; i++ {
			wg.Add(1)
			go c.worker(ctx, i+1, jobs, results, &wg)
		}

		go func() {
			wg.Wait()
			close(results)
		}()

		go func() {
			defer close(jobs)

			for _, item := range frontier {
				select {
				case <-ctx.Done():
					return
				case jobs <- item:
				}
			}
		}()

		for result := range results {
			if result.Err != nil {
				if ctx.Err() != nil {
					continue
				}

				fmt.Printf("[ERROR] %s: %v\n", result.URL, result.Err)
				continue
			}

			fmt.Printf(
				"[CRAWLED] depth=%d url=%s links=%d\n",
				result.Depth,
				result.URL,
				len(result.Links),
			)

			if result.Depth >= c.config.MaxDepth {
				continue
			}

			for _, link := range result.Links {
				if ctx.Err() != nil {
					break
				}

				if !c.sameDomain(link) {
					continue
				}

				if c.visited[link] {
					continue
				}

				if !c.allowedByRobots(link) {
					continue
				}

				c.visited[link] = true

				c.queue = append(c.queue, URLItem{
					URL:   link,
					Depth: result.Depth + 1,
				})
			}
		}

		if err := ctx.Err(); err != nil {
			return err
		}
	}

	fmt.Printf("\nCrawl complete. Pages attempted: %d\n", pagesAttempted)
	fmt.Printf("Unique URLs discovered: %d\n", len(c.visited))

	return nil
}
