package notify

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Sender delivers one email.
type Sender interface {
	Send(ctx context.Context, e Email) error
}

// Result is the outcome of the most recent delivery attempt sequence.
type Result struct {
	Subject string    `json:"subject"`
	OK      bool      `json:"ok"`
	Err     string    `json:"error,omitempty"`
	At      time.Time `json:"at"`
}

// DefaultBackoff gives up after roughly five minutes of retries.
var DefaultBackoff = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 145 * time.Second}

// Dispatcher sends queued emails from a single worker with retries.
type Dispatcher struct {
	s       Sender
	log     *slog.Logger
	backoff []time.Duration
	sleep   func(context.Context, time.Duration) error
	now     func() time.Time
	q       chan Email

	mu   sync.Mutex
	last Result
}

// NewDispatcher builds a dispatcher; nil sleep/now use real time.
func NewDispatcher(s Sender, log *slog.Logger, backoff []time.Duration,
	sleep func(context.Context, time.Duration) error, now func() time.Time) *Dispatcher {
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	if now == nil {
		now = time.Now
	}
	return &Dispatcher{s: s, log: log, backoff: backoff, sleep: sleep, now: now, q: make(chan Email, 32)}
}

// Enqueue never blocks; when the queue is full the new email is dropped.
func (d *Dispatcher) Enqueue(e Email) {
	select {
	case d.q <- e:
	default:
		d.log.Error("email queue full; dropping email", "subject", e.Subject)
	}
}

// LastResult returns the most recent outcome (zero before any attempt).
func (d *Dispatcher) LastResult() Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.last
}

func (d *Dispatcher) record(r Result) {
	d.mu.Lock()
	d.last = r
	d.mu.Unlock()
}

// Run sends queued emails until ctx is cancelled.
func (d *Dispatcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-d.q:
			if !d.deliver(ctx, e) {
				return
			}
		}
	}
}

// deliver returns false if ctx was cancelled.
func (d *Dispatcher) deliver(ctx context.Context, e Email) bool {
	for attempt := 0; ; attempt++ {
		err := d.s.Send(ctx, e)
		if err == nil {
			d.record(Result{Subject: e.Subject, OK: true, At: d.now()})
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if attempt >= len(d.backoff) {
			d.log.Error("email delivery failed; giving up", "subject", e.Subject, "attempts", attempt+1, "err", err)
			d.record(Result{Subject: e.Subject, Err: err.Error(), At: d.now()})
			return true
		}
		d.log.Warn("email delivery failed; will retry", "subject", e.Subject, "attempt", attempt+1, "retry_in", d.backoff[attempt], "err", err)
		if d.sleep(ctx, d.backoff[attempt]) != nil {
			return false
		}
	}
}
