package app

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/notify"
)

type upsWrite struct {
	name string
	s    monitor.UPSStatus
}

type fakeUPS struct {
	mu     sync.Mutex
	writes []upsWrite
	err    error
}

func (f *fakeUPS) Write(name string, s monitor.UPSStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, upsWrite{name, s})
	return f.err
}
func (f *fakeUPS) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.writes) }
func (f *fakeUPS) last(name string) monitor.UPSStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.writes) - 1; i >= 0; i-- {
		if f.writes[i].name == name {
			return f.writes[i].s
		}
	}
	return ""
}

type fakeSaver struct {
	mu    sync.Mutex
	saved []monitor.Persisted
	errs  int // fail this many Saves
}

func (f *fakeSaver) Save(p monitor.Persisted) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, p)
	if f.errs > 0 {
		f.errs--
		return errors.New("disk full")
	}
	return nil
}

type fakeMail struct {
	mu     sync.Mutex
	emails []notify.Email
	res    notify.Result
}

func (f *fakeMail) Enqueue(e notify.Email) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emails = append(f.emails, e)
}
func (f *fakeMail) LastResult() notify.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.res
}

type fakeProbe struct{ down bool }

func (f *fakeProbe) AllDown() bool { return f.down }

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type rig struct {
	svc   *Service
	ups   *fakeUPS
	saver *fakeSaver
	mail  *fakeMail
	clk   *clock
}

func newRig() *rig {
	clk := &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	r := &rig{ups: &fakeUPS{}, saver: &fakeSaver{}, mail: &fakeMail{}, clk: clk}
	timers := monitor.Timers{OutageAfter: 30 * time.Second, ShutdownAfter: 10 * time.Minute,
		StartupGrace: 60 * time.Second, StorageMaxWait: 6 * time.Minute, StorageMargin: 30 * time.Second}
	r.svc = NewService(Deps{
		Machine: monitor.New(timers, clk.Now()), UPS: r.ups, State: r.saver, Mail: r.mail,
		Probe: &fakeProbe{},
		Compose: func(ev monitor.Event) notify.Email {
			return notify.Compose(ev, notify.ComposeContext{Loc: time.UTC})
		},
		Now: clk.Now, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return r
}

func (r *rig) outage() {
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now(), DeviceID: "esp", RSSI: -50})
	r.clk.Add(30 * time.Second)
	r.svc.Tick()
}

func TestOutageWritesFilesPersistsAndEmails(t *testing.T) {
	r := newRig()
	r.outage()
	if r.ups.last("compute") != monitor.OnBattery || r.ups.last("storage") != monitor.OnBattery {
		t.Fatalf("ups = %q/%q", r.ups.last("compute"), r.ups.last("storage"))
	}
	if n := len(r.saver.saved); n < 1 || r.saver.saved[n-1].State != monitor.Outage {
		t.Fatalf("saved = %+v", r.saver.saved)
	}
	if len(r.mail.emails) != 1 || r.mail.emails[0].Subject != "[Power Sentinel] Power outage detected" {
		t.Fatalf("emails = %+v", r.mail.emails)
	}
}

func TestHeartbeatAfterShutdownWritesOnline(t *testing.T) {
	r := newRig()
	r.outage()
	r.clk.Add(10 * time.Minute)
	r.svc.Tick()
	if r.ups.last("compute") != monitor.LowBattery {
		t.Fatalf("compute = %q", r.ups.last("compute"))
	}
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()})
	if r.ups.last("compute") != monitor.OnLine || r.ups.last("storage") != monitor.OnLine {
		t.Fatalf("ups = %q/%q", r.ups.last("compute"), r.ups.last("storage"))
	}
}

func TestRefreshUPSRewritesCurrentStatus(t *testing.T) {
	r := newRig()
	r.svc.RefreshUPS()
	before := r.ups.count()
	r.svc.RefreshUPS()
	if r.ups.count() != before+2 {
		t.Fatalf("writes %d -> %d", before, r.ups.count())
	}
}

func TestUPSWriteErrorDoesNotBlockEvents(t *testing.T) {
	r := newRig()
	r.ups.err = errors.New("disk full")
	r.outage()
	if len(r.mail.emails) != 1 {
		t.Fatalf("emails = %d", len(r.mail.emails))
	}
	if n := len(r.saver.saved); n < 1 || r.saver.saved[n-1].State != monitor.Outage {
		t.Fatalf("state not saved: %+v", r.saver.saved)
	}
	before := r.ups.count()
	r.svc.RefreshUPS()
	if r.ups.count() <= before {
		t.Fatal("RefreshUPS did not retry the writer")
	}
}

func TestOverrideErrorPropagates(t *testing.T) {
	r := newRig()
	r.outage()
	err := r.svc.Override(monitor.OverrideRequest{Action: monitor.ActionResume})
	if !errors.Is(err, monitor.ErrNotSnoozed) {
		t.Fatalf("err = %v", err)
	}
}

// A snooze once shutdown has begun (power back, ESP32 not) puts both UPS
// files back to OL, so servers powered on now stay up, and is persisted.
func TestSnoozeDuringShutdownWritesOnlineAndSaves(t *testing.T) {
	for _, tc := range []struct {
		name    string
		advance []time.Duration // ticks after the outage
		state   monitor.State
		req     monitor.OverrideRequest
		says    string // state-specific sentence in email 4
	}{
		{"compute/timed", []time.Duration{10 * time.Minute}, monitor.ShutdownCompute,
			monitor.OverrideRequest{Action: monitor.ActionSnooze, Duration: time.Hour}, "The NAS had not"},
		{"storage/until-heartbeat", []time.Duration{10 * time.Minute, 6 * time.Minute}, monitor.ShutdownStorage,
			monitor.OverrideRequest{Action: monitor.ActionSnooze, UntilHeartbeat: true}, "The servers had already been told to shut down"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig()
			r.outage()
			for _, d := range tc.advance {
				r.clk.Add(d)
				r.svc.Tick()
			}
			if st := r.svc.Status().State; st != string(tc.state) {
				t.Fatalf("setup: state %s, want %s", st, tc.state)
			}
			if r.ups.last("compute") != monitor.LowBattery {
				t.Fatalf("setup: compute = %q", r.ups.last("compute"))
			}
			emails := len(r.mail.emails)
			r.clk.Add(time.Minute)
			if err := r.svc.Override(tc.req); err != nil {
				t.Fatalf("snooze: %v", err)
			}
			if r.ups.last("compute") != monitor.OnLine || r.ups.last("storage") != monitor.OnLine {
				t.Fatalf("ups = %q/%q", r.ups.last("compute"), r.ups.last("storage"))
			}
			n := len(r.saver.saved)
			p := r.saver.saved[n-1]
			if p.State != monitor.Snoozed || !p.OutageStartedAt.IsZero() || !p.ComputeReleasedAt.IsZero() ||
				p.SnoozeUntilHeartbeat != tc.req.UntilHeartbeat || !p.SnoozeStartedAt.Equal(r.clk.Now()) {
				t.Fatalf("saved = %+v", p)
			}
			if len(r.mail.emails) != emails+1 {
				t.Fatalf("emails %d -> %d", emails, len(r.mail.emails))
			}
			if e := r.mail.emails[emails]; !strings.HasPrefix(e.Subject, "[Power Sentinel] Shutdown snoozed by you until ") ||
				!strings.Contains(e.Text, tc.says) || !strings.Contains(e.Text, "Only snooze if the power is really back") {
				t.Fatalf("email = %+v", e)
			}
		})
	}
}

func TestStatusViewFields(t *testing.T) {
	r := newRig()
	if v := r.svc.Status(); v.LastHeartbeat != nil || v.LastHeartbeatAgeS != nil || v.LastEmail != nil {
		t.Fatalf("fresh view = %+v", v)
	}
	r.outage()
	r.clk.Add(5 * time.Second)
	v := r.svc.Status()
	if v.State != "OUTAGE" || v.UPS["compute"] != "OB" || v.UPS["storage"] != "OB" {
		t.Fatalf("view = %+v", v)
	}
	if v.ShutdownAt == nil || v.OutageStartedAt == nil || v.SnoozeUntil != nil {
		t.Fatalf("times = %+v", v)
	}
	if v.LastHeartbeatAgeS == nil || *v.LastHeartbeatAgeS != 35 || v.DeviceID != "esp" || v.RSSI != -50 {
		t.Fatalf("hb = %+v", v)
	}
	r.mail.res = notify.Result{Subject: "x", OK: true, At: r.clk.Now()}
	if r.svc.Status().LastEmail == nil {
		t.Fatal("LastEmail nil")
	}
}

func TestConcurrentHeartbeatsAndTicks(t *testing.T) {
	r := newRig()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()})
			case 1:
				r.svc.Tick()
			default:
				_ = r.svc.Status()
			}
			r.clk.Add(time.Second)
		}(i)
	}
	wg.Wait()
}

func TestResnoozePersists(t *testing.T) {
	r := newRig()
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()})
	if err := r.svc.Override(monitor.OverrideRequest{Action: monitor.ActionSnooze, Duration: time.Hour}); err != nil {
		t.Fatal(err)
	}
	n := len(r.saver.saved)
	if err := r.svc.Override(monitor.OverrideRequest{Action: monitor.ActionSnooze, Duration: 4 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if len(r.saver.saved) != n+1 {
		t.Fatalf("saves %d -> %d", n, len(r.saver.saved))
	}
	if got, want := r.saver.saved[n].SnoozeUntil, r.clk.Now().Add(4*time.Hour); !got.Equal(want) {
		t.Fatalf("SnoozeUntil = %v want %v", got, want)
	}
}

func TestHeartbeatInOnlineDoesNotSave(t *testing.T) {
	r := newRig()
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()})
	n := len(r.saver.saved)
	r.clk.Add(5 * time.Second)
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()})
	if len(r.saver.saved) != n {
		t.Fatalf("saves %d -> %d", n, len(r.saver.saved))
	}
}

func TestFailedSaveRetriedOnRefresh(t *testing.T) {
	r := newRig()
	r.saver.errs = 1
	r.svc.Heartbeat(monitor.Heartbeat{At: r.clk.Now()}) // STARTING -> ONLINE, Save fails
	n := len(r.saver.saved)
	if n != 1 {
		t.Fatalf("saves = %d", n)
	}
	r.svc.RefreshUPS()
	if len(r.saver.saved) != n+1 {
		t.Fatal("RefreshUPS did not retry Save")
	}
	r.svc.RefreshUPS()
	if len(r.saver.saved) != n+1 {
		t.Fatal("Save retried after success")
	}
}

func TestSaveStateWritesNowAndFailureIsRetried(t *testing.T) {
	r := newRig()
	r.saver.errs = 1
	r.svc.SaveState()
	if len(r.saver.saved) != 1 {
		t.Fatalf("saves = %d", len(r.saver.saved))
	}
	r.svc.RefreshUPS()
	if len(r.saver.saved) != 2 {
		t.Fatal("RefreshUPS did not retry the failed SaveState")
	}
}

// After the restore grace the UPS files go to LB without a state change.
func TestRestoreGraceEndRewritesUPSFiles(t *testing.T) {
	r := newRig()
	timers := monitor.Timers{OutageAfter: 30 * time.Second, ShutdownAfter: 10 * time.Minute,
		StartupGrace: 60 * time.Second, StorageMaxWait: 6 * time.Minute, StorageMargin: 30 * time.Second}
	start := r.clk.Now().Add(-time.Hour)
	r.svc.d.Machine = monitor.Restore(timers, r.clk.Now(), monitor.Persisted{Version: 1, State: monitor.ShutdownStorage,
		OutageStartedAt: start, ComputeReleasedAt: start.Add(10 * time.Minute)})
	r.svc.RefreshUPS()
	if r.ups.last("compute") != monitor.OnBattery || r.ups.last("storage") != monitor.OnBattery {
		t.Fatalf("during grace ups = %q/%q", r.ups.last("compute"), r.ups.last("storage"))
	}
	r.clk.Add(monitor.RestoreGrace)
	r.svc.Tick()
	if r.ups.last("compute") != monitor.LowBattery || r.ups.last("storage") != monitor.LowBattery {
		t.Fatalf("after grace ups = %q/%q", r.ups.last("compute"), r.ups.last("storage"))
	}
}
