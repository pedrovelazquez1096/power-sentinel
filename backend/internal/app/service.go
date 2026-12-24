// Package app wires the pure state machine to its side effects.
package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/notify"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/upsfile"
)

type UPSWriter interface {
	Write(name string, s monitor.UPSStatus) error
}
type StateSaver interface {
	Save(p monitor.Persisted) error
}
type Mailer interface {
	Enqueue(e notify.Email)
	LastResult() notify.Result
}
type Prober interface{ AllDown() bool }

type Deps struct {
	Machine *monitor.Machine
	UPS     UPSWriter
	State   StateSaver
	Mail    Mailer
	Probe   Prober
	Compose func(monitor.Event) notify.Email
	Now     func() time.Time
	Log     *slog.Logger
}

// Service serialises machine calls and performs their side effects.
// Side-effect errors are logged, never returned or allowed to block.
type Service struct {
	mu         sync.Mutex
	d          Deps
	saveFailed bool
}

func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}
}

type StatusView struct {
	State                string            `json:"state"`
	UPS                  map[string]string `json:"ups"`
	LastHeartbeat        *time.Time        `json:"last_heartbeat"`
	LastHeartbeatAgeS    *float64          `json:"last_heartbeat_age_s"`
	DeviceID             string            `json:"device_id,omitempty"`
	RSSI                 int               `json:"rssi,omitempty"`
	OutageStartedAt      *time.Time        `json:"outage_started_at,omitempty"`
	ShutdownAt           *time.Time        `json:"shutdown_at,omitempty"`
	StorageDeadline      *time.Time        `json:"storage_deadline,omitempty"`
	SnoozeUntil          *time.Time        `json:"snooze_until,omitempty"`
	SnoozeUntilHeartbeat bool              `json:"snooze_until_heartbeat"`
	LastEmail            *notify.Result    `json:"last_email,omitempty"`
}

// apply runs fn (a machine call) under the lock, then performs effects.
func (s *Service) apply(fn func() ([]monitor.Event, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.d.Machine.Snapshot()
	pBefore := persistedKey(s.d.Machine.Persisted())
	evs, err := fn()
	after := s.d.Machine.Snapshot()
	if before.State != after.State || before.Compute != after.Compute || before.Storage != after.Storage {
		s.writeUPS(after)
	}
	if p := s.d.Machine.Persisted(); persistedKey(p) != pBefore {
		s.save(p)
	}
	for _, ev := range evs {
		s.d.Log.Info("event", "kind", string(ev.Kind), "state", string(after.State))
		s.d.Mail.Enqueue(s.d.Compose(ev))
	}
	return err
}

// persistedKey drops LastHeartbeat so routine heartbeats do not hit the disk.
func persistedKey(p monitor.Persisted) monitor.Persisted {
	p.LastHeartbeat = time.Time{}
	return p
}

func (s *Service) save(p monitor.Persisted) {
	if err := s.d.State.Save(p); err != nil {
		s.saveFailed = true
		s.d.Log.Error("save state", "err", err)
		return
	}
	s.saveFailed = false
}

func (s *Service) writeUPS(sn monitor.Snapshot) {
	for _, w := range []struct {
		name string
		st   monitor.UPSStatus
	}{{upsfile.UPSCompute, sn.Compute}, {upsfile.UPSStorage, sn.Storage}} {
		if err := s.d.UPS.Write(w.name, w.st); err != nil {
			s.d.Log.Error("write ups file", "ups", w.name, "err", err)
		}
	}
}

func (s *Service) Heartbeat(hb monitor.Heartbeat) {
	_ = s.apply(func() ([]monitor.Event, error) { return s.d.Machine.Heartbeat(hb), nil })
}

func (s *Service) Override(req monitor.OverrideRequest) error {
	return s.apply(func() ([]monitor.Event, error) { return s.d.Machine.Override(s.d.Now(), req) })
}

func (s *Service) Tick() {
	down := s.d.Probe.AllDown()
	_ = s.apply(func() ([]monitor.Event, error) { return s.d.Machine.Tick(s.d.Now(), down), nil })
}

func (s *Service) RefreshUPS() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeUPS(s.d.Machine.Snapshot())
	if s.saveFailed {
		s.save(s.d.Machine.Persisted())
	}
}

// SaveState writes the machine's persisted state now. It is called right
// after a restore, which can change the persisted state (the restore grace
// is marked used) without a transition. A failure is retried by RefreshUPS.
func (s *Service) SaveState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.save(s.d.Machine.Persisted())
}

func tp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Service) Status() StatusView {
	s.mu.Lock()
	sn := s.d.Machine.Snapshot()
	s.mu.Unlock()
	last := s.d.Mail.LastResult()
	v := StatusView{
		State:                string(sn.State),
		UPS:                  map[string]string{upsfile.UPSCompute: string(sn.Compute), upsfile.UPSStorage: string(sn.Storage)},
		LastHeartbeat:        tp(sn.LastHeartbeat.At),
		DeviceID:             sn.LastHeartbeat.DeviceID,
		RSSI:                 sn.LastHeartbeat.RSSI,
		OutageStartedAt:      tp(sn.OutageStartedAt),
		ShutdownAt:           tp(sn.ShutdownAt),
		StorageDeadline:      tp(sn.StorageDeadline),
		SnoozeUntil:          tp(sn.SnoozeUntil),
		SnoozeUntilHeartbeat: sn.SnoozeUntilHeartbeat,
	}
	if v.LastHeartbeat != nil {
		age := s.d.Now().Sub(sn.LastHeartbeat.At).Seconds()
		v.LastHeartbeatAgeS = &age
	}
	if !last.At.IsZero() {
		v.LastEmail = &last
	}
	return v
}

// Run refreshes the UPS files, then ticks every second and refreshes them
// every five seconds until ctx is done.
func (s *Service) Run(ctx context.Context) {
	s.RefreshUPS()
	tick := time.NewTicker(time.Second)
	refresh := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	defer refresh.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Tick()
		case <-refresh.C:
			s.RefreshUPS()
		}
	}
}
