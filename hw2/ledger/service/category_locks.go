package service

import (
	"context"
	"sync"
)

// categoryLocks keeps a budget check and its insert together with respect to
// other transactions and budget updates in the same category.
type categoryLocks struct {
	mu   sync.Mutex
	held map[categoryLockKey]chan struct{}
}

type categoryLockKey struct {
	userID   int64
	category string
}

func (l *categoryLocks) lock(ctx context.Context, category categoryLockKey) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		l.mu.Lock()
		released, busy := l.held[category]
		if !busy {
			released = make(chan struct{})
			l.held[category] = released
			l.mu.Unlock()
			return func() {
				l.mu.Lock()
				delete(l.held, category)
				close(released)
				l.mu.Unlock()
			}, nil
		}
		l.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-released:
		}
	}
}
