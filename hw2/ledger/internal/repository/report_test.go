package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCategoryTotalsCancelsAndJoinsConcurrentWorkers(t *testing.T) {
	categories := []string{"food", "transport", "rent"}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	started := make(chan string, len(categories))
	stopped := make(chan string, len(categories))
	result := make(chan error, 1)
	go func() {
		_, err := CategoryTotals(ctx, categories, func(ctx context.Context, category string) (int, error) {
			started <- category
			<-ctx.Done()
			stopped <- category
			return 0, ctx.Err()
		})
		result <- err
	}()

	var running []string
	for range categories {
		select {
		case category := <-started:
			running = append(running, category)
		case <-ctx.Done():
			t.Fatal("category workers did not all start before cancellation")
		}
	}
	require.ElementsMatch(t, categories, running)
	cancel()

	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
		require.Len(t, stopped, len(categories), "all workers must stop before returning")
	case <-time.After(time.Second):
		t.Fatal("report did not return after cancellation")
	}
}
