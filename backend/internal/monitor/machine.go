package monitor

import (
	"errors"
	"time"
)

// Override errors.
var (
	ErrNotSnoozed      = errors.New("not snoozed")
	ErrInvalidOverride = errors.New("invalid override")
)

// RestoreGrace is how long a machine restored into OUTAGE or SHUTDOWN_*
// publishes at most OB and takes no shutdown step, so the ESP32 (one heartbeat
// every 5 s) can report that the grid is fine before any server sees LB.
const RestoreGrace = 10 * time.Second

// Machine is the outage/shutdown state machine. It is not safe for concurrent
// use; the caller serialises Heartbeat, Tick, Override and Snapshot.
type Machine struct {
	timers Timers
	state  State

	startedAt     time.Time
	lastHeartbeat Heartbeat // zero value until the first heartbeat

	// Current outage; all zero outside OUTAGE / SHUTDOWN_*.
	outageStartedAt     time.Time
	computeReleasedAt   time.Time // set on entering SHUTDOWN_COMPUTE
	dependentsDownSince time.Time // SHUTDOWN_COMPUTE only; zero while any dependent is up
	// Restore grace: restoreGraceUntil is non-zero while it is active;
	// restoreGraceUsed records that this outage already had one (persisted).
	restoreGraceUntil time.Time
	restoreGraceUsed  bool

	// Current snooze; all zero outside SNOOZED.
	snoozeStartedAt      time.Time
	snoozeUntil          time.Time // timed snooze deadline; zero for until-heartbeat
	snoozeUntilHeartbeat bool
}

// New returns a machine in STARTING. now is the backend start time.
func New(t Timers, now time.Time) *Machine {
	return &Machine{timers: t, state: Starting, startedAt: now}
}

// Heartbeat records a heartbeat and, if the machine was not ONLINE, moves it
// back to ONLINE (the UPSes go back to OL immediately). A timed snooze only
// records it; an until-heartbeat snooze ends on it.
func (m *Machine) Heartbeat(hb Heartbeat) []Event {
	prev := m.state
	// Restored events: At is when power came back; LastHeartbeat is the
	// heartbeat before the silence (zero if none).
	ev := m.event("", hb.At)
	if !hb.At.Before(m.lastHeartbeat.At) {
		m.lastHeartbeat = hb // never roll the last heartbeat backwards
	}

	var evs []Event
	switch prev {
	case Starting:
		// First heartbeat after start: no email.
	case Outage:
		ev.Kind = EvRestoredCancelled
		evs = []Event{ev}
	case ShutdownCompute, ShutdownStorage:
		ev.Kind = EvRestoredAfterShutdown
		ev.StorageReleased = prev == ShutdownStorage
		evs = []Event{ev}
	case Online:
		return nil
	case Snoozed:
		// Only a heartbeat stamped at or after the snooze started ends an
		// until-heartbeat snooze (one processed late does not). No email.
		if !m.snoozeUntilHeartbeat || hb.At.Before(m.snoozeStartedAt) {
			return nil
		}
	default:
		// Unknown state (a bug): fail safe to ONLINE / OL.
	}
	m.goOnline()
	return evs
}

// Override applies a manual snooze or resume. A timed snooze is allowed in
// every state (replacing the current snooze in SNOOZED); an until-heartbeat
// snooze only while heartbeats are missing (OUTAGE, SHUTDOWN_* and SNOOZED;
// in STARTING or ONLINE it would end at the next heartbeat, so it is invalid).
// A snooze in SHUTDOWN_* does not stop a shutdown already under way on the
// servers, but servers powered on afterwards see OL instead of LB (no boot
// loop while the ESP32 is still missing); its event is marked DuringShutdown,
// and StorageReleased when the NAS had been told too (SHUTDOWN_STORAGE).
// Resume is allowed only in SNOOZED and ends the snooze as if a timed one
// expired now. On error the machine is unchanged.
func (m *Machine) Override(now time.Time, req OverrideRequest) ([]Event, error) {
	switch req.Action {
	case ActionSnooze:
		timed := !req.UntilHeartbeat && req.Duration > 0
		untilHB := req.UntilHeartbeat && req.Duration == 0
		if !timed && !untilHB {
			return nil, ErrInvalidOverride
		}
		duringShutdown := m.state == ShutdownCompute || m.state == ShutdownStorage
		storageReleased := m.state == ShutdownStorage
		if untilHB && m.state != Outage && m.state != Snoozed && !duringShutdown {
			return nil, ErrInvalidOverride
		}
		m.state = Snoozed
		m.clearOutage()
		m.snoozeStartedAt = now
		m.snoozeUntilHeartbeat = untilHB
		m.snoozeUntil = time.Time{}
		if timed {
			m.snoozeUntil = now.Add(req.Duration)
		}
		ev := m.event(EvSnoozed, now)
		ev.SnoozeUntil = m.snoozeUntil
		ev.DuringShutdown = duringShutdown
		ev.StorageReleased = storageReleased
		return []Event{ev}, nil
	case ActionResume:
		if req.Duration != 0 || req.UntilHeartbeat {
			return nil, ErrInvalidOverride
		}
		if m.state != Snoozed {
			return nil, ErrNotSnoozed
		}
		return m.endSnooze(now), nil
	default:
		return nil, ErrInvalidOverride
	}
}

// Tick advances timers to now. dependentsDown reports whether every target in
// STORAGE_WAITS_FOR is currently considered down. At most one transition
// happens per tick. During a restore grace nothing happens; the first tick at
// or after its end clears it and then applies the normal rules.
func (m *Machine) Tick(now time.Time, dependentsDown bool) []Event {
	if !m.restoreGraceUntil.IsZero() {
		if now.Before(m.restoreGraceUntil) {
			return nil
		}
		m.restoreGraceUntil = time.Time{}
	}
	switch m.state {
	case Starting:
		if now.Sub(m.startedAt) >= m.timers.StartupGrace {
			return m.startOutage(now, true)
		}
	case Online:
		if now.Sub(m.lastHeartbeat.At) >= m.timers.OutageAfter {
			return m.startOutage(now, false)
		}
	case Outage:
		if !now.Before(m.shutdownAt()) {
			// This tick's dependentsDown is deliberately ignored: the margin
			// starts counting from the next tick in SHUTDOWN_COMPUTE.
			m.state = ShutdownCompute
			m.computeReleasedAt = now
			m.dependentsDownSince = time.Time{}
			return []Event{m.event(EvShutdownCompute, now)}
		}
	case ShutdownCompute:
		return m.tickShutdownCompute(now, dependentsDown)
	case ShutdownStorage:
		// Terminal until a heartbeat.
	case Snoozed:
		// Only a timed snooze expires; until-heartbeat waits for a heartbeat.
		if !m.snoozeUntilHeartbeat && !now.Before(m.snoozeUntil) {
			return m.endSnooze(now)
		}
	default:
		// Unknown state (a bug): fail safe to ONLINE / OL; the next tick
		// applies the ONLINE silence rule.
		m.goOnline()
	}
	return nil
}

// endSnooze leaves SNOOZED at now (timed expiry or resume): ONLINE if the last
// heartbeat is younger than OutageAfter, else a fresh OUTAGE (new
// ShutdownAfter window, outage_detected emitted again).
func (m *Machine) endSnooze(now time.Time) []Event {
	if !m.lastHeartbeat.At.IsZero() && now.Sub(m.lastHeartbeat.At) < m.timers.OutageAfter {
		m.goOnline()
		return nil
	}
	return m.startOutage(now, m.lastHeartbeat.At.IsZero())
}

func (m *Machine) tickShutdownCompute(now time.Time, dependentsDown bool) []Event {
	if !dependentsDown {
		m.dependentsDownSince = time.Time{}
	} else if m.dependentsDownSince.IsZero() {
		m.dependentsDownSince = now
	}

	confirmed := dependentsDown && now.Sub(m.dependentsDownSince) >= m.timers.StorageMargin
	if !confirmed && now.Before(m.storageDeadline()) {
		return nil
	}
	m.state = ShutdownStorage
	ev := m.event(EvShutdownStorage, now)
	ev.StorageConfirmedDown = confirmed
	return []Event{ev}
}

// Snapshot returns the current state; time fields that do not apply to the
// current state are zero.
func (m *Machine) Snapshot() Snapshot {
	s := Snapshot{State: m.state, LastHeartbeat: m.lastHeartbeat}
	s.Compute, s.Storage = upsStatuses(m.state)
	if !m.restoreGraceUntil.IsZero() {
		// Restore grace: never publish LB before the ESP32 had a chance to report.
		s.Compute, s.Storage = atMostOnBattery(s.Compute), atMostOnBattery(s.Storage)
	}
	switch m.state {
	case Snoozed:
		s.SnoozeUntil = m.snoozeUntil
		s.SnoozeUntilHeartbeat = m.snoozeUntilHeartbeat
	case ShutdownCompute, ShutdownStorage:
		s.ComputeReleasedAt = m.computeReleasedAt
		s.StorageDeadline = m.storageDeadline()
		fallthrough
	case Outage:
		s.OutageStartedAt = m.outageStartedAt
		s.ShutdownAt = m.shutdownAt()
	}
	return s
}

// upsStatuses is the single mapping from state to virtual-UPS statuses
// (compute, storage).
func upsStatuses(s State) (compute, storage UPSStatus) {
	switch s {
	case Outage:
		return OnBattery, OnBattery
	case ShutdownCompute:
		return LowBattery, OnBattery
	case ShutdownStorage:
		return LowBattery, LowBattery
	default: // Starting, Online, Snoozed
		return OnLine, OnLine
	}
}

func atMostOnBattery(s UPSStatus) UPSStatus {
	if s == LowBattery {
		return OnBattery
	}
	return s
}

func (m *Machine) startOutage(now time.Time, noHeartbeatSinceStart bool) []Event {
	m.state = Outage
	m.clearOutage()
	m.clearSnooze()
	m.outageStartedAt = now
	ev := m.event(EvOutageDetected, now)
	ev.NoHeartbeatSinceStart = noHeartbeatSinceStart
	return []Event{ev}
}

func (m *Machine) goOnline() {
	m.state = Online
	m.clearOutage()
	m.clearSnooze()
}

// clearOutage drops the current outage, including any active restore grace
// and its once-per-outage flag (so a snooze taken during a restored
// SHUTDOWN_* ends the grace, and the next outage gets its own).
func (m *Machine) clearOutage() {
	m.outageStartedAt = time.Time{}
	m.computeReleasedAt = time.Time{}
	m.dependentsDownSince = time.Time{}
	m.restoreGraceUntil = time.Time{}
	m.restoreGraceUsed = false
}

func (m *Machine) clearSnooze() {
	m.snoozeStartedAt = time.Time{}
	m.snoozeUntil = time.Time{}
	m.snoozeUntilHeartbeat = false
}

// event builds an event carrying the current outage context.
func (m *Machine) event(kind EventKind, now time.Time) Event {
	return Event{
		Kind:            kind,
		At:              now,
		LastHeartbeat:   m.lastHeartbeat.At,
		OutageStartedAt: m.outageStartedAt,
		ShutdownAt:      m.shutdownAt(),
	}
}

// shutdownAt is derived, never stored: OutageStartedAt + ShutdownAfter.
func (m *Machine) shutdownAt() time.Time {
	if m.outageStartedAt.IsZero() {
		return time.Time{}
	}
	return m.outageStartedAt.Add(m.timers.ShutdownAfter)
}

func (m *Machine) storageDeadline() time.Time {
	if m.computeReleasedAt.IsZero() {
		return time.Time{}
	}
	return m.computeReleasedAt.Add(m.timers.StorageMaxWait)
}

// Persisted is the part of the machine that must survive a restart. Derived
// deadlines (ShutdownAt, StorageDeadline) are not stored.
type Persisted struct {
	Version              int       `json:"version"` // always 1
	State                State     `json:"state"`
	LastHeartbeat        time.Time `json:"last_heartbeat"`
	OutageStartedAt      time.Time `json:"outage_started_at"`
	ComputeReleasedAt    time.Time `json:"compute_released_at"`
	SnoozeStartedAt      time.Time `json:"snooze_started_at"`
	SnoozeUntil          time.Time `json:"snooze_until"`
	SnoozeUntilHeartbeat bool      `json:"snooze_until_heartbeat"`
	// RestoreGraceUsed: the current outage already had its restore grace, so
	// a crash-looping backend cannot postpone the shutdown forever.
	RestoreGraceUsed bool `json:"restore_grace_used"`
}

// Persisted returns the state to write to disk.
func (m *Machine) Persisted() Persisted {
	return Persisted{
		Version:              1,
		State:                m.state,
		LastHeartbeat:        m.lastHeartbeat.At,
		OutageStartedAt:      m.outageStartedAt,
		ComputeReleasedAt:    m.computeReleasedAt,
		SnoozeStartedAt:      m.snoozeStartedAt,
		SnoozeUntil:          m.snoozeUntil,
		SnoozeUntilHeartbeat: m.snoozeUntilHeartbeat,
		RestoreGraceUsed:     m.restoreGraceUsed,
	}
}

// Restore rebuilds a machine after a restart at now. OUTAGE, SHUTDOWN_* and
// SNOOZED resume with their original timestamps (Restore emits no events).
// SHUTDOWN_*, and OUTAGE whose deadline falls within RestoreGrace, get a
// one-time restore grace from now: at most OB on both UPSes and no shutdown
// step until now+RestoreGrace, so a heartbeat can arrive first; an overdue
// deadline is acted on by the first Tick after it. The grace is granted once
// per outage (Persisted.RestoreGraceUsed); a later restore of the same outage
// acts at once. Anything else, including ONLINE and unknown states, starts in
// STARTING with a fresh startup grace; the persisted last heartbeat is kept
// for status and event context only.
func Restore(t Timers, now time.Time, p Persisted) *Machine {
	m := New(t, now)
	m.lastHeartbeat = Heartbeat{At: p.LastHeartbeat}
	switch p.State {
	case Outage, ShutdownCompute, ShutdownStorage, Snoozed:
		m.state = p.State
		m.outageStartedAt = p.OutageStartedAt
		m.computeReleasedAt = p.ComputeReleasedAt
		m.snoozeStartedAt = p.SnoozeStartedAt
		m.snoozeUntil = p.SnoozeUntil
		m.snoozeUntilHeartbeat = p.SnoozeUntilHeartbeat
	}
	switch p.State {
	case Outage, ShutdownCompute, ShutdownStorage:
		m.restoreGraceUsed = p.RestoreGraceUsed
		// An OUTAGE that stays OB past the grace anyway does not need it.
		needed := p.State != Outage || m.shutdownAt().Before(now.Add(RestoreGrace))
		if needed && !m.restoreGraceUsed {
			m.restoreGraceUntil = now.Add(RestoreGrace)
			m.restoreGraceUsed = true
		}
	}
	return m
}
