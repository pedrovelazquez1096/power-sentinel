// Package probe TCP-probes shutdown dependents (typically Proxmox's web UI, :8006).
package probe

import (
	"context"
	"net"
	"sync"
	"time"
)

// Tracker counts consecutive probe failures per target.
type Tracker struct {
	mu        sync.Mutex
	fails     map[string]int
	threshold int
}

func NewTracker(targets []string, failThreshold int) *Tracker {
	f := make(map[string]int, len(targets))
	for _, t := range targets {
		f[t] = 0
	}
	return &Tracker{fails: f, threshold: failThreshold}
}

// Record notes a probe result; unknown targets are ignored.
func (t *Tracker) Record(target string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, known := t.fails[target]; !known {
		return
	}
	if ok {
		t.fails[target] = 0
	} else {
		t.fails[target]++
	}
}

// AllDown is true iff every target has >= threshold consecutive failures
// (vacuously true with no targets).
func (t *Tracker) AllDown() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, n := range t.fails {
		if n < t.threshold {
			return false
		}
	}
	return true
}

func (t *Tracker) targets() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.fails))
	for k := range t.fails {
		out = append(out, k)
	}
	return out
}

type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Run probes every target immediately and then every interval until ctx is done.
func Run(ctx context.Context, t *Tracker, dial DialFunc, interval, timeout time.Duration) {
	round := func() {
		var wg sync.WaitGroup
		for _, target := range t.targets() {
			wg.Add(1)
			go func() {
				defer wg.Done()
				dctx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				conn, err := dial(dctx, "tcp", target)
				if err != nil {
					if ctx.Err() == nil {
						t.Record(target, false)
					}
					return
				}
				conn.Close()
				t.Record(target, true)
			}()
		}
		wg.Wait()
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		round()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
