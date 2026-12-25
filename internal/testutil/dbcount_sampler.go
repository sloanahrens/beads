package testutil

import (
	"context"
	"fmt"
	"io"
	"time"
)

// DatabaseCountSampler calls count per tick and writes "dbcount n=<count>" or "dbcount error=<err>" to w; nil on ctx end or closed ticks; write error on write failure.
func DatabaseCountSampler(ctx context.Context, count func(context.Context) (int, error), ticks <-chan time.Time, w io.Writer) error {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-ticks:
			if !ok {
				return nil
			}
		}
		n, err := count(ctx)
		line := fmt.Sprintf("dbcount n=%d", n)
		if err != nil {
			line = fmt.Sprintf("dbcount error=%v", err)
		}
		if _, werr := fmt.Fprintln(w, line); werr != nil {
			return werr
		}
	}
	return nil
}
