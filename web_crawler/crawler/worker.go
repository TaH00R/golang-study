package crawler

import (
	"context"
	"sync"
)

func (c *Crawler) worker(
	ctx context.Context,
	id int,
	jobs <-chan URLItem,
	results chan<- PageResult,
	wg *sync.WaitGroup,
) {
	defer wg.Done()

	for {
		select {
		case <-ctx.Done():
			return

		case item, ok := <-jobs:
			if !ok {
				return
			}

			if ctx.Err() != nil {
				return
			}

			result := c.fetchConcurrent(ctx, item)

			select {
			case results <- result:
			case <-ctx.Done():
				return
			}
		}
	}
}
