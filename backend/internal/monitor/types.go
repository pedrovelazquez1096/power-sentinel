// Package monitor holds the pure power-outage state machine: it turns
// heartbeats and clock ticks into states, virtual-UPS statuses and events.
// It does no I/O, starts no goroutines and never reads the clock itself.
package monitor

import "time"

// State is the state machine's current state (spec §6.2).
type State string

const (
	Starting        State = "STARTING"
	Online          State = "ONLINE"
	Outage          State = "OUTAGE"
	ShutdownCompute State = "SHUTDOWN_COMPUTE"
	ShutdownStorage State = "SHUTDOWN_STORAGE"
	Snoozed         State = "SNOOZED"
)

// UPSStatus is the NUT ups.status value published for a virtual UPS.
type UPSStatus string

const (
	OnLine     UPSStatus = "OL"
	OnBattery  UPSStatus = "OB"
	LowBattery UPSStatus = "OB LB"
)

// Timers configures the state machine's durations.
type Timers struct {
	OutageAfter    time.Duration // silence after a heartbeat that means the grid is down
	ShutdownAfter  time.Duration // outage window before compute is released
	StartupGrace   time.Duration // silence after start (no heartbeat yet) that means the grid is down
	StorageMaxWait time.Duration // longest wait after compute release before storage is released anyway
	StorageMargin  time.Duration // extra wait once all dependents are seen down
}

// Heartbeat is one heartbeat received from the ESP32. At is the receive time.
type Heartbeat struct {
	At        time.Time
	DeviceID  string
	RSSI      int
	UptimeMs  int64
	FwVersion string
	Seq       int64
}

// EventKind identifies a transition worth notifying about.
type EventKind string

const (
	EvOutageDetected        EventKind = "outage_detected"
	EvShutdownCompute       EventKind = "shutdown_compute"
	EvShutdownStorage       EventKind = "shutdown_storage"
	EvRestoredCancelled     EventKind = "restored_cancelled"
	EvRestoredAfterShutdown EventKind = "restored_after_shutdown"
	EvSnoozed               EventKind = "snoozed"
)

// Event is emitted on a transition; the caller turns it into an email.
type Event struct {
	Kind                  EventKind
	At                    time.Time
	LastHeartbeat         time.Time // zero if none ever
	OutageStartedAt       time.Time
	ShutdownAt            time.Time // outage_detected: when compute goes LB
	StorageConfirmedDown  bool      // shutdown_storage: dependents seen down (vs. max wait)
	StorageReleased       bool      // restored_after_shutdown, snoozed during shutdown: the NAS was told to shut down too (SHUTDOWN_STORAGE)
	SnoozeUntil           time.Time // snoozed: zero means until heartbeat
	DuringShutdown        bool      // snoozed: taken in SHUTDOWN_* (servers were already told to shut down)
	NoHeartbeatSinceStart bool      // outage_detected from STARTING
}

// Snapshot is a read-only view of the machine for status pages and UPS files.
type Snapshot struct {
	State                                                                        State
	Compute, Storage                                                             UPSStatus
	LastHeartbeat                                                                Heartbeat // zero value if none
	OutageStartedAt, ShutdownAt, ComputeReleasedAt, StorageDeadline, SnoozeUntil time.Time // zero when not applicable
	SnoozeUntilHeartbeat                                                         bool
}

// OverrideAction is a manual override requested by the user.
type OverrideAction string

const (
	ActionSnooze OverrideAction = "snooze"
	ActionResume OverrideAction = "resume"
)

// OverrideRequest is one manual override. A snooze needs exactly one of
// Duration > 0 (timed) or UntilHeartbeat; a resume takes neither.
type OverrideRequest struct {
	Action         OverrideAction
	Duration       time.Duration
	UntilHeartbeat bool
}
