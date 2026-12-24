package monitor

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// defaultTimers are the timer values from the original design spec (§6.2), used
// as fixed inputs by the state-machine tests. The configured defaults live in
// internal/config and are shorter (SHUTDOWN_AFTER and STORAGE_MAX_WAIT 3m).
var defaultTimers = Timers{
	OutageAfter:    30 * time.Second,
	ShutdownAfter:  10 * time.Minute,
	StartupGrace:   60 * time.Second,
	StorageMaxWait: 6 * time.Minute,
	StorageMargin:  30 * time.Second,
}

func hbAt(at time.Time) Heartbeat {
	return Heartbeat{At: at, DeviceID: "esp32-test", RSSI: -60, UptimeMs: 1000, FwVersion: "1.0.0", Seq: 1}
}

func expectNoEvents(t *testing.T, where string, evs []Event) {
	t.Helper()
	if len(evs) != 0 {
		t.Fatalf("%s: expected no events, got %+v", where, evs)
	}
}

func expectOneEvent(t *testing.T, where string, evs []Event, kind EventKind) Event {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("%s: expected exactly one %s event, got %+v", where, kind, evs)
	}
	if evs[0].Kind != kind {
		t.Fatalf("%s: expected %s, got %s", where, kind, evs[0].Kind)
	}
	return evs[0]
}

func expectState(t *testing.T, m *Machine, state State, compute, storage UPSStatus) Snapshot {
	t.Helper()
	s := m.Snapshot()
	if s.State != state || s.Compute != compute || s.Storage != storage {
		t.Fatalf("snapshot: got %s %q/%q, want %s %q/%q", s.State, s.Compute, s.Storage, state, compute, storage)
	}
	return s
}

// onlineThenOutage returns a machine with a heartbeat at t0 that went into
// OUTAGE at t0+30s.
func onlineThenOutage(t *testing.T) *Machine {
	t.Helper()
	m := New(defaultTimers, t0)
	expectNoEvents(t, "first heartbeat", m.Heartbeat(hbAt(t0)))
	expectOneEvent(t, "outage tick", m.Tick(t0.Add(30*time.Second), false), EvOutageDetected)
	return m
}

// inShutdownCompute returns a machine in SHUTDOWN_COMPUTE and the time compute
// was released (t0+30s+10m).
func inShutdownCompute(t *testing.T) (*Machine, time.Time) {
	t.Helper()
	m := onlineThenOutage(t)
	released := t0.Add(30 * time.Second).Add(10 * time.Minute)
	expectOneEvent(t, "shutdown compute tick", m.Tick(released, false), EvShutdownCompute)
	return m, released
}

func TestStartsInStartingWithBothOnline(t *testing.T) {
	m := New(defaultTimers, t0)
	s := expectState(t, m, Starting, OnLine, OnLine)
	if !s.LastHeartbeat.At.IsZero() || !s.OutageStartedAt.IsZero() || !s.ShutdownAt.IsZero() ||
		!s.ComputeReleasedAt.IsZero() || !s.StorageDeadline.IsZero() || !s.SnoozeUntil.IsZero() || s.SnoozeUntilHeartbeat {
		t.Fatalf("expected zero-valued optional fields, got %+v", s)
	}
}

func TestFirstHeartbeatGoesOnlineWithoutEvent(t *testing.T) {
	m := New(defaultTimers, t0)
	hb := hbAt(t0.Add(time.Second))
	expectNoEvents(t, "first heartbeat", m.Heartbeat(hb))
	s := expectState(t, m, Online, OnLine, OnLine)
	if s.LastHeartbeat != hb {
		t.Fatalf("last heartbeat: got %+v, want %+v", s.LastHeartbeat, hb)
	}
}

func TestStartupGraceWithoutHeartbeatIsOutage(t *testing.T) {
	m := New(defaultTimers, t0)
	expectNoEvents(t, "t0+59s", m.Tick(t0.Add(59*time.Second), false))
	expectState(t, m, Starting, OnLine, OnLine)

	now := t0.Add(60 * time.Second)
	ev := expectOneEvent(t, "t0+60s", m.Tick(now, false), EvOutageDetected)
	if !ev.NoHeartbeatSinceStart {
		t.Errorf("NoHeartbeatSinceStart: want true")
	}
	if !ev.At.Equal(now) || !ev.OutageStartedAt.Equal(now) {
		t.Errorf("At/OutageStartedAt: got %v/%v, want %v", ev.At, ev.OutageStartedAt, now)
	}
	if want := now.Add(10 * time.Minute); !ev.ShutdownAt.Equal(want) {
		t.Errorf("ShutdownAt: got %v, want %v", ev.ShutdownAt, want)
	}
	if !ev.LastHeartbeat.IsZero() {
		t.Errorf("LastHeartbeat: want zero, got %v", ev.LastHeartbeat)
	}
	s := expectState(t, m, Outage, OnBattery, OnBattery)
	if !s.OutageStartedAt.Equal(now) || !s.ShutdownAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("snapshot outage fields: %+v", s)
	}
}

func TestSilenceAfterHeartbeatIsOutage(t *testing.T) {
	m := New(defaultTimers, t0)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(t0)))
	expectNoEvents(t, "t0+29s", m.Tick(t0.Add(29*time.Second), false))
	expectState(t, m, Online, OnLine, OnLine)

	now := t0.Add(30 * time.Second)
	ev := expectOneEvent(t, "t0+30s", m.Tick(now, false), EvOutageDetected)
	if !ev.LastHeartbeat.Equal(t0) {
		t.Errorf("LastHeartbeat: got %v, want %v", ev.LastHeartbeat, t0)
	}
	if !ev.OutageStartedAt.Equal(now) {
		t.Errorf("OutageStartedAt: got %v, want %v", ev.OutageStartedAt, now)
	}
	if want := now.Add(10 * time.Minute); !ev.ShutdownAt.Equal(want) {
		t.Errorf("ShutdownAt: got %v, want %v", ev.ShutdownAt, want)
	}
	if ev.NoHeartbeatSinceStart {
		t.Errorf("NoHeartbeatSinceStart: want false")
	}
	expectState(t, m, Outage, OnBattery, OnBattery)
}

// Review Focus 1: an ESP32 reboot / Wi-Fi reconnect gap below OUTAGE_AFTER
// must never start an outage.
func TestHeartbeatGapBelowThresholdStaysOnline(t *testing.T) {
	m := New(defaultTimers, t0)
	expectNoEvents(t, "hb t0", m.Heartbeat(hbAt(t0)))
	for s := 1; s <= 58; s++ {
		if s == 29 {
			expectNoEvents(t, "hb t0+29s", m.Heartbeat(hbAt(t0.Add(29*time.Second))))
		}
		expectNoEvents(t, "tick", m.Tick(t0.Add(time.Duration(s)*time.Second), false))
	}
	expectState(t, m, Online, OnLine, OnLine)
}

func TestHeartbeatDuringOutageCancels(t *testing.T) {
	m := onlineThenOutage(t)
	at := t0.Add(45 * time.Second)
	ev := expectOneEvent(t, "hb in outage", m.Heartbeat(hbAt(at)), EvRestoredCancelled)
	if !ev.At.Equal(at) {
		t.Errorf("At: got %v, want %v", ev.At, at)
	}
	if want := t0.Add(30 * time.Second); !ev.OutageStartedAt.Equal(want) {
		t.Errorf("OutageStartedAt: got %v, want %v", ev.OutageStartedAt, want)
	}
	if !ev.LastHeartbeat.Equal(t0) {
		t.Errorf("LastHeartbeat (before the silence): got %v, want %v", ev.LastHeartbeat, t0)
	}
	s := expectState(t, m, Online, OnLine, OnLine)
	if !s.LastHeartbeat.At.Equal(at) {
		t.Errorf("snapshot LastHeartbeat: got %v, want %v", s.LastHeartbeat.At, at)
	}
	if !s.OutageStartedAt.IsZero() || !s.ShutdownAt.IsZero() {
		t.Errorf("outage fields not cleared: %+v", s)
	}
}

func TestShutdownAfterReleasesComputeOnly(t *testing.T) {
	m := onlineThenOutage(t)
	outageStart := t0.Add(30 * time.Second)
	expectNoEvents(t, "just before", m.Tick(outageStart.Add(10*time.Minute-time.Second), false))
	expectState(t, m, Outage, OnBattery, OnBattery)

	now := outageStart.Add(10 * time.Minute)
	ev := expectOneEvent(t, "shutdown tick", m.Tick(now, false), EvShutdownCompute)
	if !ev.At.Equal(now) || !ev.OutageStartedAt.Equal(outageStart) || !ev.LastHeartbeat.Equal(t0) {
		t.Errorf("event fields: %+v", ev)
	}
	s := expectState(t, m, ShutdownCompute, LowBattery, OnBattery)
	if !s.ComputeReleasedAt.Equal(now) {
		t.Errorf("ComputeReleasedAt: got %v, want %v", s.ComputeReleasedAt, now)
	}
	if want := now.Add(6 * time.Minute); !s.StorageDeadline.Equal(want) {
		t.Errorf("StorageDeadline: got %v, want %v", s.StorageDeadline, want)
	}
}

func TestStorageReleasedAfterDependentsDownPlusMargin(t *testing.T) {
	m, released := inShutdownCompute(t)
	x := released.Add(time.Minute)
	expectNoEvents(t, "x", m.Tick(x, true))
	expectNoEvents(t, "x+29s", m.Tick(x.Add(29*time.Second), true))
	expectState(t, m, ShutdownCompute, LowBattery, OnBattery)

	ev := expectOneEvent(t, "x+30s", m.Tick(x.Add(30*time.Second), true), EvShutdownStorage)
	if !ev.StorageConfirmedDown {
		t.Errorf("StorageConfirmedDown: want true")
	}
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
}

func TestDependentsFlapResetsMargin(t *testing.T) {
	m, released := inShutdownCompute(t)
	x := released.Add(time.Minute)
	expectNoEvents(t, "x", m.Tick(x, true))
	expectNoEvents(t, "x+10s", m.Tick(x.Add(10*time.Second), false))
	expectNoEvents(t, "x+20s", m.Tick(x.Add(20*time.Second), true))
	expectNoEvents(t, "x+30s", m.Tick(x.Add(30*time.Second), true))
	expectNoEvents(t, "x+49s", m.Tick(x.Add(49*time.Second), true))
	ev := expectOneEvent(t, "x+50s", m.Tick(x.Add(50*time.Second), true), EvShutdownStorage)
	if !ev.StorageConfirmedDown {
		t.Errorf("StorageConfirmedDown: want true")
	}
}

func TestStorageReleasedAtMaxWait(t *testing.T) {
	m, released := inShutdownCompute(t)
	deadline := released.Add(6 * time.Minute)
	for now := released.Add(time.Second); now.Before(deadline); now = now.Add(time.Second) {
		expectNoEvents(t, now.String(), m.Tick(now, false))
	}
	ev := expectOneEvent(t, "deadline", m.Tick(deadline, false), EvShutdownStorage)
	if ev.StorageConfirmedDown {
		t.Errorf("StorageConfirmedDown: want false")
	}
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
}

// expectRestoredEvent checks the outage context carried by a restored event
// for an outage started at t0+30s after a heartbeat at t0.
func expectRestoredEvent(t *testing.T, ev Event, at time.Time) {
	t.Helper()
	if !ev.At.Equal(at) {
		t.Errorf("At: got %v, want %v", ev.At, at)
	}
	if want := t0.Add(30 * time.Second); !ev.OutageStartedAt.Equal(want) {
		t.Errorf("OutageStartedAt: got %v, want %v", ev.OutageStartedAt, want)
	}
	if !ev.LastHeartbeat.Equal(t0) {
		t.Errorf("LastHeartbeat (before the silence): got %v, want %v", ev.LastHeartbeat, t0)
	}
}

// Margin and max wait both met on the same tick: confirmed down wins.
func TestStorageReleaseTieIsConfirmed(t *testing.T) {
	m, released := inShutdownCompute(t)
	deadline := released.Add(6 * time.Minute)
	expectNoEvents(t, "down at deadline-30s", m.Tick(deadline.Add(-30*time.Second), true))
	ev := expectOneEvent(t, "deadline", m.Tick(deadline, true), EvShutdownStorage)
	if !ev.StorageConfirmedDown {
		t.Errorf("StorageConfirmedDown: want true")
	}
}

// Dependents down but the margin still running when the max wait runs out:
// storage is released anyway, not confirmed.
func TestStorageDeadlineDuringMarginIsNotConfirmed(t *testing.T) {
	m, released := inShutdownCompute(t)
	deadline := released.Add(6 * time.Minute)
	expectNoEvents(t, "down at deadline-15s", m.Tick(deadline.Add(-15*time.Second), true))
	ev := expectOneEvent(t, "deadline", m.Tick(deadline, true), EvShutdownStorage)
	if ev.StorageConfirmedDown {
		t.Errorf("StorageConfirmedDown: want false")
	}
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
}

func TestHeartbeatDuringShutdownComputeRestores(t *testing.T) {
	m, released := inShutdownCompute(t)
	at := released.Add(time.Minute)
	ev := expectOneEvent(t, "hb", m.Heartbeat(hbAt(at)), EvRestoredAfterShutdown)
	expectRestoredEvent(t, ev, at)
	if ev.StorageReleased {
		t.Error("StorageReleased must be false: only compute was released")
	}
	s := expectState(t, m, Online, OnLine, OnLine)
	if !s.OutageStartedAt.IsZero() || !s.ShutdownAt.IsZero() || !s.ComputeReleasedAt.IsZero() || !s.StorageDeadline.IsZero() {
		t.Errorf("outage fields not cleared: %+v", s)
	}
}

func TestHeartbeatDuringShutdownStorageRestores(t *testing.T) {
	m, released := inShutdownCompute(t)
	expectOneEvent(t, "max wait", m.Tick(released.Add(6*time.Minute), false), EvShutdownStorage)
	at := released.Add(7 * time.Minute)
	ev := expectOneEvent(t, "hb", m.Heartbeat(hbAt(at)), EvRestoredAfterShutdown)
	expectRestoredEvent(t, ev, at)
	if !ev.StorageReleased {
		t.Error("StorageReleased must be true after SHUTDOWN_STORAGE")
	}
	s := expectState(t, m, Online, OnLine, OnLine)
	if !s.OutageStartedAt.IsZero() || !s.ShutdownAt.IsZero() || !s.ComputeReleasedAt.IsZero() || !s.StorageDeadline.IsZero() {
		t.Errorf("outage fields not cleared: %+v", s)
	}
}

func TestFlappingHeartbeatsDoNotDoubleEmail(t *testing.T) {
	m := New(defaultTimers, t0)
	counts := map[EventKind]int{}
	record := func(evs []Event) {
		for _, e := range evs {
			counts[e.Kind]++
		}
	}
	record(m.Heartbeat(hbAt(t0)))
	for s := 1; s <= 35; s++ { // first outage at t0+30s
		record(m.Tick(t0.Add(time.Duration(s)*time.Second), false))
	}
	// Restored at t0+36s; second outage at t0+66s.
	record(m.Heartbeat(hbAt(t0.Add(36 * time.Second))))
	for s := 37; s <= 70; s++ {
		record(m.Tick(t0.Add(time.Duration(s)*time.Second), false))
	}
	if counts[EvOutageDetected] != 2 || counts[EvRestoredCancelled] != 1 || len(counts) != 2 {
		t.Fatalf("event counts: %v", counts)
	}
	s := expectState(t, m, Outage, OnBattery, OnBattery)
	if want := t0.Add(66 * time.Second); !s.OutageStartedAt.Equal(want) {
		t.Errorf("second OutageStartedAt: got %v, want %v", s.OutageStartedAt, want)
	}
}

func TestTickIsIdempotentWithinState(t *testing.T) {
	m := New(defaultTimers, t0)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(t0)))
	outage := t0.Add(30 * time.Second)
	expectOneEvent(t, "outage", m.Tick(outage, false), EvOutageDetected)
	expectNoEvents(t, "outage again", m.Tick(outage, false))
	expectNoEvents(t, "outage again", m.Tick(outage, true))

	released := outage.Add(10 * time.Minute)
	expectOneEvent(t, "compute", m.Tick(released, false), EvShutdownCompute)
	expectNoEvents(t, "compute again", m.Tick(released, false))

	deadline := released.Add(6 * time.Minute)
	expectOneEvent(t, "storage", m.Tick(deadline, false), EvShutdownStorage)
	expectNoEvents(t, "storage again", m.Tick(deadline, false))
	expectNoEvents(t, "storage again", m.Tick(deadline, true))
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
}
