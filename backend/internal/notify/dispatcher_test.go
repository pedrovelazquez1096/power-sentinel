package notify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type fakeSender struct {
	mu    sync.Mutex
	calls int
	failN int // fail the first failN calls; <0 = always
}

func (f *fakeSender) Send(ctx context.Context, e Email) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failN < 0 || f.calls <= f.failN {
		return errors.New("boom")
	}
	return nil
}

func (f *fakeSender) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func runOnce(t *testing.T, s Sender, backoff []time.Duration) (*Dispatcher, []time.Duration) {
	t.Helper()
	var sleeps []time.Duration
	d := NewDispatcher(s, quiet(), backoff, func(ctx context.Context, dur time.Duration) error {
		sleeps = append(sleeps, dur)
		return nil
	}, func() time.Time { return t0 })
	d.Enqueue(Email{Subject: "s"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for d.LastResult().Subject == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	return d, sleeps
}

func TestDispatcherRetriesThenSucceeds(t *testing.T) {
	f := &fakeSender{failN: 2}
	d, sleeps := runOnce(t, f, []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second})
	if f.count() != 3 {
		t.Errorf("calls = %d", f.count())
	}
	if len(sleeps) != 2 || sleeps[0] != 5*time.Second || sleeps[1] != 10*time.Second {
		t.Errorf("sleeps = %v", sleeps)
	}
	if r := d.LastResult(); !r.OK || r.Subject != "s" || !r.At.Equal(t0) {
		t.Errorf("result = %+v", r)
	}
}

func TestDispatcherGivesUpAfterBackoff(t *testing.T) {
	f := &fakeSender{failN: -1}
	b := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second}
	d, _ := runOnce(t, f, b)
	if f.count() != 1+len(b) {
		t.Errorf("calls = %d", f.count())
	}
	if r := d.LastResult(); r.OK || r.Err == "" {
		t.Errorf("result = %+v", r)
	}
}

func TestDispatcherStopsDuringBackoffSleep(t *testing.T) {
	f := &fakeSender{failN: -1}
	d := NewDispatcher(f, quiet(), DefaultBackoff, func(ctx context.Context, dur time.Duration) error {
		<-ctx.Done()
		return ctx.Err()
	}, time.Now)
	d.Enqueue(Email{Subject: "s"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	for f.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestEnqueueNeverBlocksWhenFull(t *testing.T) {
	d := NewDispatcher(&fakeSender{}, quiet(), nil, nil, time.Now)
	start := time.Now()
	for i := 0; i < 100; i++ {
		d.Enqueue(Email{Subject: "s"})
	}
	if el := time.Since(start); el > 100*time.Millisecond {
		t.Errorf("took %v", el)
	}
}
