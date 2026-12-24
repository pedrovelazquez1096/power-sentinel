package nutsup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Reaper is the only place in the process that waits for children. The
// supervisor runs as PID 1, so besides its own children it inherits every
// orphan in the container; a single wait4(-1) loop reaps both. Children
// started through Start are tracked by PID and get their exit status
// delivered on their Child; anything else is passed to the orphan callback.
//
// Because Reaper owns all waiting, callers must never call exec.Cmd.Wait or
// os.Process.Wait on a child started through it (that would race the loop
// for the exit status), and nothing else in the process may wait for
// children.
type Reaper struct {
	onOrphan func(pid int, ws syscall.WaitStatus)

	mu       sync.Mutex
	children map[int]*Child
}

// NewReaper returns a Reaper; onOrphan (may be nil) is called from Run for
// every reaped process that was not started through Start.
func NewReaper(onOrphan func(pid int, ws syscall.WaitStatus)) *Reaper {
	return &Reaper{onOrphan: onOrphan, children: make(map[int]*Child)}
}

// Child is a process started through a Reaper.
type Child struct {
	Name string

	cmd  *exec.Cmd
	done chan struct{}

	mu     sync.Mutex // guards reaped and serialises Signal with Release
	reaped bool
	status syscall.WaitStatus
}

// Start starts cmd and tracks it. The lock is held across cmd.Start and the
// registration, so a child that exits immediately cannot be mistaken for an
// orphan: Run looks the PID up under the same lock. cmd must not use pipes
// that need copying goroutines (set Stdout/Stderr to *os.File or nil), since
// exec.Cmd.Wait is never called.
func (r *Reaper) Start(name string, cmd *exec.Cmd) (*Child, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Child{Name: name, cmd: cmd, done: make(chan struct{})}
	r.children[cmd.Process.Pid] = c
	return c, nil
}

// Run reaps children until ctx ends: on every SIGCHLD and, as a safety net
// for coalesced or missed signals, once a second.
func (r *Reaper) Run(ctx context.Context) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGCHLD)
	defer signal.Stop(sig)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		r.reapAll()
		select {
		case <-ctx.Done():
			return
		case <-sig:
		case <-tick.C:
		}
	}
}

func (r *Reaper) reapAll() {
	for {
		// r.mu is held across wait4 and the lookup: otherwise a concurrent
		// Start could fork a child that reuses the PID just reaped, register
		// it, and have this (older) exit status attributed to it. wait4 with
		// WNOHANG does not block, so holding the lock is cheap.
		var ws syscall.WaitStatus
		r.mu.Lock()
		pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
		var c *Child
		if err == nil && pid > 0 {
			c = r.children[pid]
			delete(r.children, pid)
		}
		r.mu.Unlock()
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil || pid <= 0 { // ECHILD: no children; 0: none exited
			return
		}
		if c == nil {
			if r.onOrphan != nil {
				r.onOrphan(pid, ws)
			}
			continue
		}
		c.mu.Lock()
		c.reaped = true
		c.status = ws
		_ = c.cmd.Process.Release()
		c.mu.Unlock()
		close(c.done)
	}
}

// Pid returns the child's process ID.
func (c *Child) Pid() int { return c.cmd.Process.Pid }

// Done is closed once the child has been reaped.
func (c *Child) Done() <-chan struct{} { return c.done }

// Exited reports whether the child has been reaped.
func (c *Child) Exited() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// Status returns the child's wait status; it is meaningful only after Done
// is closed.
func (c *Child) Status() syscall.WaitStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Signal sends sig unless the child has already been reaped.
func (c *Child) Signal(sig os.Signal) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reaped {
		return os.ErrProcessDone
	}
	return c.cmd.Process.Signal(sig)
}

// Stop sends SIGTERM, waits up to grace for the child to exit, then sends
// SIGKILL, and waits for the child to be reaped. It reports whether the
// child has been reaped: false means ctx ended first (the child may still be
// running and Stop can be called again). It needs Run to be running and is a
// no-op returning true for a child that already exited.
func (c *Child) Stop(ctx context.Context, grace time.Duration) bool {
	if c.Exited() {
		return true
	}
	_ = c.Signal(syscall.SIGTERM)
	t := time.NewTimer(grace)
	defer t.Stop()
	select {
	case <-c.done:
		return true
	case <-ctx.Done():
		return false
	case <-t.C:
	}
	_ = c.Signal(syscall.SIGKILL)
	select {
	case <-c.done:
		return true
	case <-ctx.Done():
		return false
	}
}
