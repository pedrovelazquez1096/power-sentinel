package monitor

import (
	"testing"
	"time"
)

func persistedOutage(start time.Time) Persisted {
	return Persisted{Version: 1, State: Outage, LastHeartbeat: start.Add(-30 * time.Second), OutageStartedAt: start}
}

func TestRestoreOutageKeepsOriginalDeadline(t *testing.T) {
	m := Restore(defaultTimers, t0.Add(9*time.Minute), persistedOutage(t0))
	s := expectState(t, m, Outage, OnBattery, OnBattery)
	if !s.ShutdownAt.Equal(t0.Add(10 * time.Minute)) {
		t.Fatalf("ShutdownAt = %v", s.ShutdownAt)
	}
	expectNoEvents(t, "before deadline", m.Tick(t0.Add(10*time.Minute-time.Second), false))
	expectOneEvent(t, "deadline", m.Tick(t0.Add(10*time.Minute), false), EvShutdownCompute)
}

// A restored overdue outage waits RestoreGrace (so the ESP32 can report
// first) before releasing compute.
func TestRestoreOverdueOutageShutsDownAfterGrace(t *testing.T) {
	restored := t0.Add(15 * time.Minute)
	m := Restore(defaultTimers, restored, persistedOutage(t0))
	expectState(t, m, Outage, OnBattery, OnBattery)
	if !m.Persisted().RestoreGraceUsed {
		t.Fatal("grace not marked used")
	}
	for _, d := range []time.Duration{0, time.Second, RestoreGrace - time.Second} {
		expectNoEvents(t, "during grace", m.Tick(restored.Add(d), true))
		expectState(t, m, Outage, OnBattery, OnBattery)
	}
	expectOneEvent(t, "grace over", m.Tick(restored.Add(RestoreGrace), false), EvShutdownCompute)
	expectState(t, m, ShutdownCompute, LowBattery, OnBattery)
	expectNoEvents(t, "next tick", m.Tick(restored.Add(RestoreGrace+time.Second), false))
}

// The grace is granted once per outage: a second restore of the same outage
// (crash loop) acts on the overdue deadline at once.
func TestSecondRestoreOfSameOutageGetsNoGrace(t *testing.T) {
	first := Restore(defaultTimers, t0.Add(15*time.Minute), persistedOutage(t0))
	p := first.Persisted()
	if !p.RestoreGraceUsed {
		t.Fatal("first restore did not mark the grace used")
	}
	again := t0.Add(15*time.Minute + 3*time.Second)
	m := Restore(defaultTimers, again, p)
	expectOneEvent(t, "first tick", m.Tick(again, false), EvShutdownCompute)
	expectState(t, m, ShutdownCompute, LowBattery, OnBattery)

	ps := Persisted{Version: 1, State: ShutdownStorage, OutageStartedAt: t0, ComputeReleasedAt: t0.Add(10 * time.Minute), RestoreGraceUsed: true}
	m = Restore(defaultTimers, t0.Add(20*time.Minute), ps)
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
}

// A heartbeat during the grace restores as usual.
func TestHeartbeatDuringRestoreGraceGoesOnline(t *testing.T) {
	restored := t0.Add(15 * time.Minute)
	t.Run("outage", func(t *testing.T) {
		m := Restore(defaultTimers, restored, persistedOutage(t0))
		expectNoEvents(t, "tick", m.Tick(restored.Add(time.Second), false))
		expectOneEvent(t, "hb", m.Heartbeat(hbAt(restored.Add(2*time.Second))), EvRestoredCancelled)
		expectState(t, m, Online, OnLine, OnLine)
		if m.Persisted().RestoreGraceUsed {
			t.Fatal("grace flag not reset when the outage ended")
		}
		expectNoEvents(t, "after grace", m.Tick(restored.Add(RestoreGrace), false))
		expectState(t, m, Online, OnLine, OnLine)
	})
	t.Run("shutdown_compute", func(t *testing.T) {
		p := Persisted{Version: 1, State: ShutdownCompute, OutageStartedAt: t0, ComputeReleasedAt: t0.Add(10 * time.Minute)}
		m := Restore(defaultTimers, restored, p)
		ev := expectOneEvent(t, "hb", m.Heartbeat(hbAt(restored.Add(4*time.Second))), EvRestoredAfterShutdown)
		if ev.StorageReleased {
			t.Fatal("StorageReleased must be false from SHUTDOWN_COMPUTE")
		}
		expectState(t, m, Online, OnLine, OnLine)
	})
	t.Run("shutdown_storage", func(t *testing.T) {
		p := Persisted{Version: 1, State: ShutdownStorage, OutageStartedAt: t0, ComputeReleasedAt: t0.Add(10 * time.Minute)}
		m := Restore(defaultTimers, restored, p)
		ev := expectOneEvent(t, "hb", m.Heartbeat(hbAt(restored.Add(4*time.Second))), EvRestoredAfterShutdown)
		if !ev.StorageReleased {
			t.Fatal("StorageReleased must be true from SHUTDOWN_STORAGE")
		}
		expectState(t, m, Online, OnLine, OnLine)
	})
}

// A restored outage whose deadline is beyond the grace needs no grace and
// does not use it up.
func TestRestoreOutageFarFromDeadlineKeepsGrace(t *testing.T) {
	m := Restore(defaultTimers, t0.Add(time.Minute), persistedOutage(t0))
	if m.Persisted().RestoreGraceUsed {
		t.Fatal("grace used although the deadline is far away")
	}
}

func TestRestoreShutdownComputeKeepsStorageDeadline(t *testing.T) {
	released := t0.Add(10 * time.Minute)
	p := Persisted{Version: 1, State: ShutdownCompute, OutageStartedAt: t0, ComputeReleasedAt: released}
	restored := released.Add(2 * time.Minute)
	m := Restore(defaultTimers, restored, p)
	s := expectState(t, m, ShutdownCompute, OnBattery, OnBattery) // restore grace
	if !s.StorageDeadline.Equal(released.Add(6 * time.Minute)) {
		t.Fatalf("StorageDeadline = %v", s.StorageDeadline)
	}
	expectNoEvents(t, "grace over", m.Tick(restored.Add(RestoreGrace), false))
	expectState(t, m, ShutdownCompute, LowBattery, OnBattery)
	expectNoEvents(t, "before deadline", m.Tick(released.Add(6*time.Minute-time.Second), false))
	ev := expectOneEvent(t, "deadline", m.Tick(released.Add(6*time.Minute), false), EvShutdownStorage)
	if ev.StorageConfirmedDown {
		t.Fatal("deadline release must not be marked confirmed")
	}
}

func TestRestoreShutdownStorageIsOnBatteryDuringGraceThenLowBatteryBoth(t *testing.T) {
	p := Persisted{Version: 1, State: ShutdownStorage, OutageStartedAt: t0, ComputeReleasedAt: t0.Add(10 * time.Minute)}
	restored := t0.Add(20 * time.Minute)
	m := Restore(defaultTimers, restored, p)
	expectState(t, m, ShutdownStorage, OnBattery, OnBattery)
	expectNoEvents(t, "during grace", m.Tick(restored.Add(RestoreGrace-time.Second), true))
	expectState(t, m, ShutdownStorage, OnBattery, OnBattery)
	expectNoEvents(t, "grace over", m.Tick(restored.Add(RestoreGrace), true))
	expectState(t, m, ShutdownStorage, LowBattery, LowBattery)
	expectNoEvents(t, "tick", m.Tick(t0.Add(21*time.Minute), true))
	hbTime := t0.Add(22 * time.Minute)
	expectOneEvent(t, "heartbeat", m.Heartbeat(hbAt(hbTime)), EvRestoredAfterShutdown)
	expectState(t, m, Online, OnLine, OnLine)
}

func TestRestoreOnlineStartsInStarting(t *testing.T) {
	now := t0.Add(time.Hour)
	p := Persisted{Version: 1, State: Online, LastHeartbeat: now.Add(-time.Second)}
	m := Restore(defaultTimers, now, p)
	s := expectState(t, m, Starting, OnLine, OnLine)
	if !s.LastHeartbeat.At.Equal(p.LastHeartbeat) {
		t.Fatalf("last heartbeat not kept for status: %v", s.LastHeartbeat.At)
	}
	expectNoEvents(t, "within grace", m.Tick(now.Add(59*time.Second), false))
	ev := expectOneEvent(t, "grace over", m.Tick(now.Add(60*time.Second), false), EvOutageDetected)
	if !ev.NoHeartbeatSinceStart {
		t.Fatal("NoHeartbeatSinceStart must be true: no heartbeat since this start")
	}
	if !ev.LastHeartbeat.Equal(p.LastHeartbeat) {
		t.Fatalf("event LastHeartbeat = %v, want persisted", ev.LastHeartbeat)
	}
}

func TestRestoreUnknownStateStartsInStarting(t *testing.T) {
	m := Restore(defaultTimers, t0, Persisted{Version: 1, State: "BOGUS"})
	expectState(t, m, Starting, OnLine, OnLine)
}

func TestRestoreSnoozed(t *testing.T) {
	t.Run("timed", func(t *testing.T) {
		until := t0.Add(time.Hour)
		p := Persisted{Version: 1, State: Snoozed, LastHeartbeat: t0.Add(-time.Second), SnoozeStartedAt: t0, SnoozeUntil: until}
		m := Restore(defaultTimers, t0.Add(10*time.Minute), p)
		expectState(t, m, Snoozed, OnLine, OnLine)
		expectNoEvents(t, "before expiry", m.Tick(until.Add(-time.Second), false))
		// Expiry with a stale last heartbeat starts a fresh outage.
		expectOneEvent(t, "expiry", m.Tick(until, false), EvOutageDetected)
	})
	t.Run("until heartbeat", func(t *testing.T) {
		p := Persisted{Version: 1, State: Snoozed, SnoozeStartedAt: t0, SnoozeUntilHeartbeat: true}
		m := Restore(defaultTimers, t0.Add(10*time.Minute), p)
		s := expectState(t, m, Snoozed, OnLine, OnLine)
		if !s.SnoozeUntilHeartbeat {
			t.Fatal("until-heartbeat lost")
		}
		expectNoEvents(t, "tick", m.Tick(t0.Add(5*time.Hour), false))
		// A heartbeat stamped before the snooze started does not end it.
		expectNoEvents(t, "old heartbeat", m.Heartbeat(hbAt(t0.Add(-time.Second))))
		expectState(t, m, Snoozed, OnLine, OnLine)
		expectNoEvents(t, "new heartbeat", m.Heartbeat(hbAt(t0.Add(11*time.Minute))))
		expectState(t, m, Online, OnLine, OnLine)
	})
}

// A snooze taken while a restored SHUTDOWN_* is still in its restore grace
// ends the grace: the snooze is OL/OL, the grace flag is reset with the
// outage, and the old grace window no longer holds back any transition.
func TestSnoozeDuringRestoreGraceInShutdownClearsGrace(t *testing.T) {
	for _, state := range []State{ShutdownCompute, ShutdownStorage} {
		t.Run(string(state), func(t *testing.T) {
			p := Persisted{Version: 1, State: state, LastHeartbeat: t0, OutageStartedAt: t0.Add(30 * time.Second),
				ComputeReleasedAt: t0.Add(10*time.Minute + 30*time.Second)}
			restored := t0.Add(time.Hour)
			m := Restore(defaultTimers, restored, p)
			expectState(t, m, state, OnBattery, OnBattery) // grace active
			s := restored.Add(time.Second)
			ev := expectOneEvent(t, "snooze", mustOverride(t, m, s, snoozeFor(2*time.Second)), EvSnoozed)
			if !ev.DuringShutdown {
				t.Errorf("DuringShutdown: want true")
			}
			expectState(t, m, Snoozed, OnLine, OnLine)
			if m.Persisted().RestoreGraceUsed {
				t.Fatal("grace flag not reset when the snooze cleared the outage")
			}
			// The snooze expires at restored+3s, inside the old grace window
			// (restored+10s): it must expire now, not be held back.
			ev = expectOneEvent(t, "expiry inside old grace", m.Tick(s.Add(2*time.Second), true), EvOutageDetected)
			if !ev.ShutdownAt.Equal(s.Add(2*time.Second + 10*time.Minute)) {
				t.Errorf("ShutdownAt = %v", ev.ShutdownAt)
			}
			expectState(t, m, Outage, OnBattery, OnBattery)
			if m.Persisted().RestoreGraceUsed {
				t.Fatal("fresh outage starts with the grace already used")
			}
		})
	}
}

// A snooze taken during shutdown is persisted like any snooze and restores as
// SNOOZED (OL/OL, no restore grace), then follows the SNOOZED rules.
func TestPersistedRoundTripSnoozeDuringShutdown(t *testing.T) {
	t.Run("timed from SHUTDOWN_COMPUTE", func(t *testing.T) {
		m, released := inShutdownCompute(t)
		s := released.Add(time.Minute)
		mustOverride(t, m, s, snoozeFor(time.Hour))
		p := m.Persisted()
		want := Persisted{Version: 1, State: Snoozed, LastHeartbeat: t0, SnoozeStartedAt: s, SnoozeUntil: s.Add(time.Hour)}
		if p != want {
			t.Fatalf("persisted:\n got %+v\nwant %+v", p, want)
		}
		restored := s.Add(10 * time.Minute)
		r := Restore(defaultTimers, restored, p)
		expectSnoozed(t, r, s.Add(time.Hour), false)
		if r.Persisted().RestoreGraceUsed {
			t.Fatal("restored snooze took a restore grace")
		}
		expectNoEvents(t, "before expiry", r.Tick(s.Add(time.Hour-time.Second), true))
		ev := expectOneEvent(t, "expiry", r.Tick(s.Add(time.Hour), true), EvOutageDetected)
		if !ev.OutageStartedAt.Equal(s.Add(time.Hour)) || ev.NoHeartbeatSinceStart || !ev.LastHeartbeat.Equal(t0) {
			t.Errorf("expiry event: %+v", ev)
		}
	})
	t.Run("until-heartbeat from SHUTDOWN_STORAGE", func(t *testing.T) {
		m, entered := inShutdownStorage(t)
		s := entered.Add(time.Minute)
		mustOverride(t, m, s, snoozeUntilHB)
		p := m.Persisted()
		want := Persisted{Version: 1, State: Snoozed, LastHeartbeat: t0, SnoozeStartedAt: s, SnoozeUntilHeartbeat: true}
		if p != want {
			t.Fatalf("persisted:\n got %+v\nwant %+v", p, want)
		}
		restored := s.Add(time.Hour)
		r := Restore(defaultTimers, restored, p)
		expectSnoozed(t, r, time.Time{}, true)
		expectNoEvents(t, "tick", r.Tick(restored.Add(time.Hour), true))
		expectNoEvents(t, "hb", r.Heartbeat(hbAt(restored.Add(time.Hour+time.Second))))
		expectState(t, r, Online, OnLine, OnLine)
	})
}

func sameTime(t *testing.T, name string, got, want time.Time) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func TestPersistedRoundTrip(t *testing.T) {
	build := map[string]func(t *testing.T) *Machine{
		"outage": onlineThenOutage,
		"shutdown_compute": func(t *testing.T) *Machine {
			m, _ := inShutdownCompute(t)
			return m
		},
		"shutdown_storage": func(t *testing.T) *Machine {
			m, at := inShutdownCompute(t)
			expectOneEvent(t, "storage", m.Tick(at.Add(6*time.Minute), false), EvShutdownStorage)
			return m
		},
		"snoozed_timed": func(t *testing.T) *Machine {
			m := onlineAt(t)
			mustOverride(t, m, t0.Add(5*time.Second), snoozeFor(time.Hour))
			return m
		},
		"snoozed_until_heartbeat": func(t *testing.T) *Machine {
			m := onlineThenOutage(t)
			mustOverride(t, m, t0.Add(35*time.Second), OverrideRequest{Action: ActionSnooze, UntilHeartbeat: true})
			return m
		},
	}
	for name, mk := range build {
		t.Run(name, func(t *testing.T) {
			m := mk(t)
			want := m.Snapshot()
			p := m.Persisted()
			if p.Version != 1 {
				t.Fatalf("Version = %d", p.Version)
			}
			restoredAt := t0.Add(time.Minute)
			r := Restore(defaultTimers, restoredAt, p)
			// Statuses are compared once any restore grace is over; the tick
			// at restoredAt+RestoreGrace is before every deadline above.
			expectNoEvents(t, "grace over", r.Tick(restoredAt.Add(RestoreGrace), false))
			got := r.Snapshot()
			if got.State != want.State || got.Compute != want.Compute || got.Storage != want.Storage ||
				got.SnoozeUntilHeartbeat != want.SnoozeUntilHeartbeat {
				t.Fatalf("got %+v, want %+v", got, want)
			}
			sameTime(t, "LastHeartbeat.At", got.LastHeartbeat.At, want.LastHeartbeat.At)
			sameTime(t, "OutageStartedAt", got.OutageStartedAt, want.OutageStartedAt)
			sameTime(t, "ShutdownAt", got.ShutdownAt, want.ShutdownAt)
			sameTime(t, "ComputeReleasedAt", got.ComputeReleasedAt, want.ComputeReleasedAt)
			sameTime(t, "StorageDeadline", got.StorageDeadline, want.StorageDeadline)
			sameTime(t, "SnoozeUntil", got.SnoozeUntil, want.SnoozeUntil)
		})
	}
}

func TestSnoozeEndWithHeartbeatExactlyOutageAfterOldIsOutage(t *testing.T) {
	t.Run("expiry", func(t *testing.T) {
		m := New(defaultTimers, t0)
		m.Heartbeat(hbAt(t0))
		mustOverride(t, m, t0.Add(time.Second), snoozeFor(29*time.Second))
		expectOneEvent(t, "expiry", m.Tick(t0.Add(30*time.Second), false), EvOutageDetected)
	})
	t.Run("resume", func(t *testing.T) {
		m := New(defaultTimers, t0)
		m.Heartbeat(hbAt(t0))
		mustOverride(t, m, t0.Add(time.Second), snoozeFor(time.Hour))
		evs := mustOverride(t, m, t0.Add(30*time.Second), OverrideRequest{Action: ActionResume})
		expectOneEvent(t, "resume", evs, EvOutageDetected)
	})
}

func TestHeartbeatNeverRollsLastHeartbeatBackwards(t *testing.T) {
	m := New(defaultTimers, t0)
	m.Heartbeat(hbAt(t0.Add(10 * time.Second)))
	m.Heartbeat(hbAt(t0.Add(5 * time.Second))) // processed late
	sameTime(t, "LastHeartbeat.At", m.Snapshot().LastHeartbeat.At, t0.Add(10*time.Second))
	m.Heartbeat(hbAt(t0.Add(15 * time.Second)))
	sameTime(t, "LastHeartbeat.At", m.Snapshot().LastHeartbeat.At, t0.Add(15*time.Second))
}

func TestStaleHeartbeatStillAppliesTransition(t *testing.T) {
	m := onlineThenOutage(t) // last heartbeat t0
	m.Heartbeat(hbAt(t0.Add(40 * time.Second)))
	// An older heartbeat after a newer one: still ONLINE, timestamp kept.
	m.Heartbeat(hbAt(t0.Add(35 * time.Second)))
	s := expectState(t, m, Online, OnLine, OnLine)
	sameTime(t, "LastHeartbeat.At", s.LastHeartbeat.At, t0.Add(40*time.Second))
}
