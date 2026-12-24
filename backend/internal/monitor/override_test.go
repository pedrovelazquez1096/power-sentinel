package monitor

import (
	"errors"
	"testing"
	"time"
)

func snoozeFor(d time.Duration) OverrideRequest {
	return OverrideRequest{Action: ActionSnooze, Duration: d}
}

var (
	snoozeUntilHB = OverrideRequest{Action: ActionSnooze, UntilHeartbeat: true}
	resume        = OverrideRequest{Action: ActionResume}
)

func mustOverride(t *testing.T, m *Machine, now time.Time, req OverrideRequest) []Event {
	t.Helper()
	evs, err := m.Override(now, req)
	if err != nil {
		t.Fatalf("Override(%+v) at %v: unexpected error %v", req, now, err)
	}
	return evs
}

// onlineAt returns a machine that received a heartbeat at t0 (ONLINE).
func onlineAt(t *testing.T) *Machine {
	t.Helper()
	m := New(defaultTimers, t0)
	expectNoEvents(t, "first heartbeat", m.Heartbeat(hbAt(t0)))
	return m
}

func expectSnoozed(t *testing.T, m *Machine, until time.Time, untilHeartbeat bool) Snapshot {
	t.Helper()
	s := expectState(t, m, Snoozed, OnLine, OnLine)
	if !s.SnoozeUntil.Equal(until) || s.SnoozeUntilHeartbeat != untilHeartbeat {
		t.Fatalf("snooze fields: got until=%v untilHeartbeat=%v, want %v/%v", s.SnoozeUntil, s.SnoozeUntilHeartbeat, until, untilHeartbeat)
	}
	if !s.OutageStartedAt.IsZero() || !s.ShutdownAt.IsZero() || !s.ComputeReleasedAt.IsZero() || !s.StorageDeadline.IsZero() {
		t.Fatalf("outage fields not cleared while snoozed: %+v", s)
	}
	return s
}

func TestSnoozeFromOutageGoesOnlineStatuses(t *testing.T) {
	m := onlineThenOutage(t)
	now := t0.Add(40 * time.Second)
	ev := expectOneEvent(t, "snooze", mustOverride(t, m, now, snoozeFor(time.Hour)), EvSnoozed)
	if want := now.Add(time.Hour); !ev.SnoozeUntil.Equal(want) {
		t.Errorf("SnoozeUntil: got %v, want %v", ev.SnoozeUntil, want)
	}
	if !ev.At.Equal(now) || !ev.LastHeartbeat.Equal(t0) {
		t.Errorf("At/LastHeartbeat: got %v/%v, want %v/%v", ev.At, ev.LastHeartbeat, now, t0)
	}
	if !ev.OutageStartedAt.IsZero() || !ev.ShutdownAt.IsZero() {
		t.Errorf("snoozed event carries outage fields: %+v", ev)
	}
	expectSnoozed(t, m, now.Add(time.Hour), false)
}

// inShutdownStorage returns a machine in SHUTDOWN_STORAGE (max wait ran out)
// and the time storage was released (compute release + 6m).
func inShutdownStorage(t *testing.T) (*Machine, time.Time) {
	t.Helper()
	m, released := inShutdownCompute(t)
	at := released.Add(6 * time.Minute)
	expectOneEvent(t, "max wait", m.Tick(at, false), EvShutdownStorage)
	return m, at
}

// shutdownBuilders build a machine in each SHUTDOWN_* state and return the
// time it entered that state.
var shutdownBuilders = map[string]func(t *testing.T) (*Machine, time.Time){
	"SHUTDOWN_COMPUTE": inShutdownCompute,
	"SHUTDOWN_STORAGE": inShutdownStorage,
}

// A snooze is allowed once shutdown has begun (power back but the ESP32 is
// not: otherwise every server powered on would see LB and shut down again).
// It moves to SNOOZED exactly as from OUTAGE and says so in the event.
func TestSnoozeDuringShutdownGoesSnoozed(t *testing.T) {
	for name, build := range shutdownBuilders {
		for _, req := range []OverrideRequest{snoozeFor(time.Hour), snoozeUntilHB} {
			t.Run(name+"/"+map[bool]string{true: "until-heartbeat", false: "timed"}[req.UntilHeartbeat], func(t *testing.T) {
				m, entered := build(t)
				now := entered.Add(time.Minute)
				ev := expectOneEvent(t, "snooze", mustOverride(t, m, now, req), EvSnoozed)
				if !ev.DuringShutdown {
					t.Errorf("DuringShutdown: want true, got %+v", ev)
				}
				// Only from SHUTDOWN_STORAGE was the NAS told to shut down too.
				if want := name == "SHUTDOWN_STORAGE"; ev.StorageReleased != want {
					t.Errorf("StorageReleased: got %v, want %v", ev.StorageReleased, want)
				}
				if !ev.At.Equal(now) || !ev.LastHeartbeat.Equal(t0) {
					t.Errorf("At/LastHeartbeat: got %v/%v, want %v/%v", ev.At, ev.LastHeartbeat, now, t0)
				}
				if !ev.OutageStartedAt.IsZero() || !ev.ShutdownAt.IsZero() {
					t.Errorf("snoozed event carries outage fields: %+v", ev)
				}
				until := time.Time{}
				if !req.UntilHeartbeat {
					until = now.Add(time.Hour)
				}
				if !ev.SnoozeUntil.Equal(until) {
					t.Errorf("SnoozeUntil: got %v, want %v", ev.SnoozeUntil, until)
				}
				expectSnoozed(t, m, until, req.UntilHeartbeat)
				p := m.Persisted()
				if p.State != Snoozed || !p.OutageStartedAt.IsZero() || !p.ComputeReleasedAt.IsZero() || p.RestoreGraceUsed {
					t.Errorf("persisted outage fields not cleared: %+v", p)
				}
				// Further ticks (probes say everything is down) change nothing.
				expectNoEvents(t, "tick", m.Tick(now.Add(time.Minute), true))
				expectSnoozed(t, m, until, req.UntilHeartbeat)
			})
		}
	}
}

// Only a snooze taken in SHUTDOWN_* is marked DuringShutdown.
func TestSnoozeOutsideShutdownIsNotDuringShutdown(t *testing.T) {
	m := onlineThenOutage(t)
	ev := expectOneEvent(t, "OUTAGE", mustOverride(t, m, t0.Add(40*time.Second), snoozeFor(time.Hour)), EvSnoozed)
	if ev.DuringShutdown || ev.StorageReleased {
		t.Error("OUTAGE snooze marked DuringShutdown/StorageReleased")
	}
	m, released := inShutdownStorage(t)
	mustOverride(t, m, released.Add(time.Second), snoozeUntilHB)
	ev = expectOneEvent(t, "re-snooze", mustOverride(t, m, released.Add(2*time.Second), snoozeFor(time.Hour)), EvSnoozed)
	if ev.DuringShutdown || ev.StorageReleased {
		t.Error("re-snooze from SNOOZED marked DuringShutdown/StorageReleased")
	}
	m = onlineAt(t)
	ev = expectOneEvent(t, "ONLINE", mustOverride(t, m, t0.Add(time.Second), snoozeFor(time.Hour)), EvSnoozed)
	if ev.DuringShutdown || ev.StorageReleased {
		t.Error("ONLINE snooze marked DuringShutdown/StorageReleased")
	}
}

// A timed snooze taken during shutdown that expires with still no heartbeat
// starts a fresh OUTAGE (email 1, new 10-minute window from the expiry), and
// that outage runs the shutdown sequence again.
func TestSnoozeDuringShutdownExpiryWithoutHeartbeatStartsFreshOutage(t *testing.T) {
	for name, build := range shutdownBuilders {
		t.Run(name, func(t *testing.T) {
			m, entered := build(t)
			s := entered.Add(time.Minute)
			mustOverride(t, m, s, snoozeFor(time.Hour))
			expectNoEvents(t, "before expiry", m.Tick(s.Add(time.Hour-time.Second), true))

			exp := s.Add(time.Hour)
			ev := expectOneEvent(t, "expiry", m.Tick(exp, true), EvOutageDetected)
			if !ev.OutageStartedAt.Equal(exp) || !ev.ShutdownAt.Equal(exp.Add(10*time.Minute)) {
				t.Errorf("outage fields: %+v", ev)
			}
			if !ev.LastHeartbeat.Equal(t0) || ev.NoHeartbeatSinceStart {
				t.Errorf("LastHeartbeat/NoHeartbeatSinceStart: %+v", ev)
			}
			snap := expectState(t, m, Outage, OnBattery, OnBattery)
			if !snap.ComputeReleasedAt.IsZero() || !snap.StorageDeadline.IsZero() {
				t.Errorf("old shutdown fields leaked into the fresh outage: %+v", snap)
			}
			expectNoEvents(t, "before new deadline", m.Tick(exp.Add(10*time.Minute-time.Second), true))
			expectOneEvent(t, "new deadline", m.Tick(exp.Add(10*time.Minute), true), EvShutdownCompute)
			expectState(t, m, ShutdownCompute, LowBattery, OnBattery)
		})
	}
}

// Resume from a snooze taken during shutdown, with no fresh heartbeat, is a
// fresh OUTAGE too.
func TestSnoozeDuringShutdownResumeWithoutHeartbeatStartsFreshOutage(t *testing.T) {
	m, entered := inShutdownStorage(t)
	s := entered.Add(time.Minute)
	mustOverride(t, m, s, snoozeUntilHB)
	now := s.Add(5 * time.Minute)
	ev := expectOneEvent(t, "resume", mustOverride(t, m, now, resume), EvOutageDetected)
	if !ev.OutageStartedAt.Equal(now) || !ev.ShutdownAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("outage fields: %+v", ev)
	}
	expectState(t, m, Outage, OnBattery, OnBattery)
}

// The ESP32 coming back ends an until-heartbeat snooze taken during shutdown:
// ONLINE, OL/OL, no email (the SNOOZED rule).
func TestSnoozeDuringShutdownUntilHeartbeatEndsOnHeartbeat(t *testing.T) {
	for name, build := range shutdownBuilders {
		t.Run(name, func(t *testing.T) {
			m, entered := build(t)
			s := entered.Add(time.Minute)
			mustOverride(t, m, s, snoozeUntilHB)
			expectNoEvents(t, "s+48h", m.Tick(s.Add(48*time.Hour), true))
			expectSnoozed(t, m, time.Time{}, true)
			expectNoEvents(t, "hb", m.Heartbeat(hbAt(s.Add(48*time.Hour+time.Second))))
			snap := expectState(t, m, Online, OnLine, OnLine)
			if !snap.OutageStartedAt.IsZero() || !snap.ComputeReleasedAt.IsZero() || snap.SnoozeUntilHeartbeat {
				t.Errorf("fields not cleared: %+v", snap)
			}
		})
	}
}

func TestTimedSnoozeIgnoresHeartbeats(t *testing.T) {
	m := onlineAt(t)
	s := t0.Add(time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	hb := hbAt(s.Add(5 * time.Second))
	expectNoEvents(t, "hb while snoozed", m.Heartbeat(hb))
	snap := expectSnoozed(t, m, s.Add(time.Hour), false)
	if snap.LastHeartbeat != hb {
		t.Errorf("heartbeat not recorded: got %+v, want %+v", snap.LastHeartbeat, hb)
	}
	expectNoEvents(t, "tick while snoozed", m.Tick(s.Add(30*time.Minute), true))
	expectSnoozed(t, m, s.Add(time.Hour), false)
}

func TestTimedSnoozeExpiryWithFreshHeartbeatGoesOnline(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(s.Add(59*time.Minute+50*time.Second))))
	expectNoEvents(t, "just before expiry", m.Tick(s.Add(time.Hour-time.Second), false))
	expectSnoozed(t, m, s.Add(time.Hour), false)

	expectNoEvents(t, "expiry", m.Tick(s.Add(time.Hour), false))
	snap := expectState(t, m, Online, OnLine, OnLine)
	if !snap.SnoozeUntil.IsZero() || snap.SnoozeUntilHeartbeat {
		t.Errorf("snooze fields not cleared: %+v", snap)
	}
}

func TestTimedSnoozeExpiryWithoutHeartbeatStartsFreshOutage(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)

	now := s.Add(time.Hour)
	ev := expectOneEvent(t, "expiry", m.Tick(now, false), EvOutageDetected)
	if !ev.At.Equal(now) || !ev.OutageStartedAt.Equal(now) {
		t.Errorf("At/OutageStartedAt: got %v/%v, want %v", ev.At, ev.OutageStartedAt, now)
	}
	if want := now.Add(10 * time.Minute); !ev.ShutdownAt.Equal(want) {
		t.Errorf("ShutdownAt: got %v, want %v", ev.ShutdownAt, want)
	}
	if !ev.LastHeartbeat.Equal(t0) || ev.NoHeartbeatSinceStart {
		t.Errorf("LastHeartbeat/NoHeartbeatSinceStart: got %v/%v, want %v/false", ev.LastHeartbeat, ev.NoHeartbeatSinceStart, t0)
	}
	snap := expectState(t, m, Outage, OnBattery, OnBattery)
	if !snap.SnoozeUntil.IsZero() || snap.SnoozeUntilHeartbeat {
		t.Errorf("snooze fields not cleared: %+v", snap)
	}
	if !snap.OutageStartedAt.Equal(now) || !snap.ShutdownAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("snapshot outage fields: %+v", snap)
	}
	expectNoEvents(t, "tick again", m.Tick(now, false))
}

// A snooze taken in STARTING that expires with no heartbeat ever is an outage
// "with no heartbeat since start".
func TestSnoozeFromStartingExpiryWithoutAnyHeartbeat(t *testing.T) {
	m := New(defaultTimers, t0)
	s := t0.Add(10 * time.Second)
	ev := expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	if !ev.LastHeartbeat.IsZero() {
		t.Errorf("LastHeartbeat: want zero, got %v", ev.LastHeartbeat)
	}
	expectNoEvents(t, "past startup grace", m.Tick(t0.Add(2*time.Minute), false))
	expectSnoozed(t, m, s.Add(time.Hour), false)

	ev = expectOneEvent(t, "expiry", m.Tick(s.Add(time.Hour), false), EvOutageDetected)
	if !ev.NoHeartbeatSinceStart || !ev.LastHeartbeat.IsZero() {
		t.Errorf("NoHeartbeatSinceStart/LastHeartbeat: got %v/%v, want true/zero", ev.NoHeartbeatSinceStart, ev.LastHeartbeat)
	}
	expectState(t, m, Outage, OnBattery, OnBattery)
}

func TestUntilHeartbeatSnoozeEndsOnNextHeartbeat(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	ev := expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeUntilHB), EvSnoozed)
	if !ev.SnoozeUntil.IsZero() {
		t.Errorf("SnoozeUntil: want zero for until-heartbeat, got %v", ev.SnoozeUntil)
	}
	expectSnoozed(t, m, time.Time{}, true)

	hb := hbAt(s.Add(time.Second))
	expectNoEvents(t, "hb", m.Heartbeat(hb))
	snap := expectState(t, m, Online, OnLine, OnLine)
	if snap.LastHeartbeat != hb {
		t.Errorf("LastHeartbeat: got %+v, want %+v", snap.LastHeartbeat, hb)
	}
	if !snap.SnoozeUntil.IsZero() || snap.SnoozeUntilHeartbeat {
		t.Errorf("snooze fields not cleared: %+v", snap)
	}
}

func TestUntilHeartbeatSnoozeNeverExpiresByTime(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeUntilHB), EvSnoozed)
	expectNoEvents(t, "s+1h", m.Tick(s.Add(time.Hour), false))
	expectNoEvents(t, "s+48h", m.Tick(s.Add(48*time.Hour), true))
	expectSnoozed(t, m, time.Time{}, true)
}

func TestResumeOnlyWhenSnoozed(t *testing.T) {
	m := onlineAt(t)
	evs, err := m.Override(t0.Add(time.Second), resume)
	if !errors.Is(err, ErrNotSnoozed) {
		t.Fatalf("resume in ONLINE: got err %v, want ErrNotSnoozed", err)
	}
	expectNoEvents(t, "resume in ONLINE", evs)
	expectState(t, m, Online, OnLine, OnLine)

	m = onlineThenOutage(t)
	before := m.Snapshot()
	if _, err := m.Override(t0.Add(40*time.Second), resume); !errors.Is(err, ErrNotSnoozed) {
		t.Fatalf("resume in OUTAGE: got err %v, want ErrNotSnoozed", err)
	}
	if after := m.Snapshot(); after != before {
		t.Fatalf("state changed: before %+v after %+v", before, after)
	}
}

func TestResumeWithoutHeartbeatStartsOutage(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(4*time.Hour)), EvSnoozed)

	now := s.Add(10 * time.Minute) // last hb at t0, far older than OUTAGE_AFTER
	ev := expectOneEvent(t, "resume", mustOverride(t, m, now, resume), EvOutageDetected)
	if !ev.OutageStartedAt.Equal(now) || !ev.ShutdownAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("outage fields: %+v", ev)
	}
	if !ev.LastHeartbeat.Equal(t0) || ev.NoHeartbeatSinceStart {
		t.Errorf("LastHeartbeat/NoHeartbeatSinceStart: %+v", ev)
	}
	snap := expectState(t, m, Outage, OnBattery, OnBattery)
	if !snap.SnoozeUntil.IsZero() || snap.SnoozeUntilHeartbeat {
		t.Errorf("snooze fields not cleared: %+v", snap)
	}
}

func TestResumeWithFreshHeartbeatGoesOnline(t *testing.T) {
	m := onlineAt(t)
	s := t0.Add(time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(s.Add(20*time.Minute))))
	expectNoEvents(t, "resume", mustOverride(t, m, s.Add(20*time.Minute+29*time.Second), resume))
	expectState(t, m, Online, OnLine, OnLine)
}

func TestInvalidOverrides(t *testing.T) {
	cases := map[string]OverrideRequest{
		"snooze without duration":     {Action: ActionSnooze},
		"snooze with negative":        {Action: ActionSnooze, Duration: -time.Hour},
		"snooze with both":            {Action: ActionSnooze, Duration: time.Hour, UntilHeartbeat: true},
		"until-hb with negative":      {Action: ActionSnooze, Duration: -time.Hour, UntilHeartbeat: true},
		"resume with duration":        {Action: ActionResume, Duration: time.Hour},
		"resume with until-heartbeat": {Action: ActionResume, UntilHeartbeat: true},
		"unknown action":              {Action: "cancel", Duration: time.Hour},
		"action is case-sensitive":    {Action: "SNOOZE", Duration: time.Hour},
		"empty action":                {},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			m := onlineThenOutage(t)
			before := m.Snapshot()
			evs, err := m.Override(t0.Add(40*time.Second), req)
			if !errors.Is(err, ErrInvalidOverride) {
				t.Fatalf("got err %v, want ErrInvalidOverride", err)
			}
			expectNoEvents(t, name, evs)
			if after := m.Snapshot(); after != before {
				t.Fatalf("state changed: before %+v after %+v", before, after)
			}
		})
	}
	// Invalid requests are reported as invalid even when shutdown is in progress.
	m, released := inShutdownCompute(t)
	if _, err := m.Override(released, OverrideRequest{Action: ActionSnooze}); !errors.Is(err, ErrInvalidOverride) {
		t.Fatalf("invalid in shutdown: got err %v, want ErrInvalidOverride", err)
	}
}

func TestResnoozeReplacesDeadline(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze 1h", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	ev := expectOneEvent(t, "snooze 4h", mustOverride(t, m, s.Add(10*time.Minute), snoozeFor(4*time.Hour)), EvSnoozed)
	want := s.Add(4*time.Hour + 10*time.Minute)
	if !ev.SnoozeUntil.Equal(want) {
		t.Errorf("event SnoozeUntil: got %v, want %v", ev.SnoozeUntil, want)
	}
	expectSnoozed(t, m, want, false)
	expectNoEvents(t, "old deadline passes", m.Tick(s.Add(time.Hour), false))
	expectSnoozed(t, m, want, false)
	expectOneEvent(t, "new deadline", m.Tick(want, false), EvOutageDetected)
}

// Switching a timed snooze to until-heartbeat: only heartbeats after the new
// snooze started end it, and the old deadline no longer applies.
func TestResnoozeTimedToUntilHeartbeat(t *testing.T) {
	m := onlineAt(t)
	s := t0.Add(time.Second)
	expectOneEvent(t, "snooze 1h", mustOverride(t, m, s, snoozeFor(time.Hour)), EvSnoozed)
	expectOneEvent(t, "snooze until hb", mustOverride(t, m, s.Add(time.Minute), snoozeUntilHB), EvSnoozed)
	expectSnoozed(t, m, time.Time{}, true)
	expectNoEvents(t, "old deadline", m.Tick(s.Add(2*time.Hour), false))
	expectSnoozed(t, m, time.Time{}, true)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(s.Add(3*time.Hour))))
	expectState(t, m, Online, OnLine, OnLine)
}

// A heartbeat stamped before an until-heartbeat snooze started (processed late)
// does not end it; it is still recorded.
func TestUntilHeartbeatSnoozeIgnoresHeartbeatFromBeforeSnooze(t *testing.T) {
	m := onlineThenOutage(t)
	s := t0.Add(40 * time.Second)
	expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeUntilHB), EvSnoozed)
	stale := hbAt(s.Add(-time.Second))
	expectNoEvents(t, "stale hb", m.Heartbeat(stale))
	snap := expectSnoozed(t, m, time.Time{}, true)
	if snap.LastHeartbeat != stale {
		t.Errorf("stale heartbeat not recorded: %+v", snap.LastHeartbeat)
	}
	expectNoEvents(t, "hb at snooze start", m.Heartbeat(hbAt(s)))
	expectState(t, m, Online, OnLine, OnLine)
}

// A timed snooze is allowed in every state.
func TestSnoozeAllowedStates(t *testing.T) {
	starting := New(defaultTimers, t0)
	online := onlineAt(t)
	outage := onlineThenOutage(t)
	snoozed := onlineThenOutage(t)
	mustOverride(t, snoozed, t0.Add(40*time.Second), snoozeUntilHB)
	shutdownCompute, _ := inShutdownCompute(t)
	shutdownStorage, _ := inShutdownStorage(t)
	for name, m := range map[string]*Machine{"STARTING": starting, "ONLINE": online, "OUTAGE": outage, "SNOOZED": snoozed,
		"SHUTDOWN_COMPUTE": shutdownCompute, "SHUTDOWN_STORAGE": shutdownStorage} {
		now := t0.Add(time.Hour)
		expectOneEvent(t, name, mustOverride(t, m, now, snoozeFor(time.Hour)), EvSnoozed)
		expectSnoozed(t, m, now.Add(time.Hour), false)
	}
}

// An until-heartbeat snooze only makes sense while heartbeats are missing:
// in STARTING or ONLINE it would end at the next heartbeat (5 s), so it is
// rejected as invalid. It is allowed in OUTAGE, SNOOZED and SHUTDOWN_*.
func TestUntilHeartbeatSnoozeOnlyWhileHeartbeatsMissing(t *testing.T) {
	for name, m := range map[string]*Machine{"STARTING": New(defaultTimers, t0), "ONLINE": onlineAt(t)} {
		before := m.Snapshot()
		evs, err := m.Override(t0.Add(time.Second), snoozeUntilHB)
		if !errors.Is(err, ErrInvalidOverride) {
			t.Fatalf("%s: got err %v, want ErrInvalidOverride", name, err)
		}
		expectNoEvents(t, name, evs)
		if after := m.Snapshot(); after != before {
			t.Fatalf("%s: state changed: before %+v after %+v", name, before, after)
		}
	}
	outage := onlineThenOutage(t)
	expectOneEvent(t, "OUTAGE", mustOverride(t, outage, t0.Add(40*time.Second), snoozeUntilHB), EvSnoozed)
	expectSnoozed(t, outage, time.Time{}, true)

	snoozed := onlineAt(t)
	mustOverride(t, snoozed, t0.Add(time.Second), snoozeFor(time.Hour))
	expectOneEvent(t, "SNOOZED", mustOverride(t, snoozed, t0.Add(2*time.Second), snoozeUntilHB), EvSnoozed)
	expectSnoozed(t, snoozed, time.Time{}, true)

	for name, build := range shutdownBuilders {
		m, entered := build(t)
		expectOneEvent(t, name, mustOverride(t, m, entered.Add(time.Second), snoozeUntilHB), EvSnoozed)
		expectSnoozed(t, m, time.Time{}, true)
	}
}

// An unknown state can only come from a bug; it fails safe as ONLINE (OL/OL).
func TestUnknownStateFailsSafeToOnline(t *testing.T) {
	m := onlineAt(t)
	m.state = "BOGUS"
	expectState(t, m, "BOGUS", OnLine, OnLine)
	expectNoEvents(t, "hb", m.Heartbeat(hbAt(t0.Add(time.Second))))
	expectState(t, m, Online, OnLine, OnLine)

	m.state = "BOGUS"
	expectNoEvents(t, "tick", m.Tick(t0.Add(2*time.Second), true))
	expectState(t, m, Online, OnLine, OnLine)
}
