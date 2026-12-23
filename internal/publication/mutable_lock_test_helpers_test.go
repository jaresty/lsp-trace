//go:build darwin || linux

package publication

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Observe real native mutable-namespace lock contention, not a fake lock.
type quotaLockObservedContext struct {
	context.Context
	blocked chan struct{}
	once    sync.Once
}

func (c *quotaLockObservedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.blocked) })
	return c.Context.Done()
}
func awaitQuotaBlocked(t *testing.T, blocked <-chan struct{}) bool {
	t.Helper()
	select {
	case <-blocked:
		return true
	case <-time.After(2 * time.Second):
		t.Error("COORDINATION_CONTENTION_NOT_OBSERVED")
		return false
	}
}
func awaitQuotaResult(t *testing.T, done <-chan error) (error, bool) {
	t.Helper()
	select {
	case e := <-done:
		return e, true
	case <-time.After(2 * time.Second):
		t.Error("BOUNDED_LOCK_WORKER_DID_NOT_FINISH")
		return nil, false
	}
}
