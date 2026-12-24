package nutsup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// startReaper runs a Reaper until the test ends and returns it together with
// a channel that receives the PID of every untracked child it reaps.
func startReaper(t *testing.T) (*Reaper, <-chan int) {
	t.Helper()
	orphans := make(chan int, 16)
	r := NewReaper(func(pid int, _ syscall.WaitStatus) { orphans <- pid })
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); r.Run(ctx) }()
	t.Cleanup(func() { cancel(); wg.Wait() })
	return r, orphans
}

func waitDone(t *testing.T, c *Child) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatalf("%s (pid %d) not reaped", c.Name, c.Pid())
	}
}

func TestReaperDeliversExitStatusOfTrackedChild(t *testing.T) {
	r, orphans := startReaper(t)
	c, err := r.Start("exit3", exec.Command("/bin/sh", "-c", "exit 3"))
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, c)
	if ws := c.Status(); !ws.Exited() || ws.ExitStatus() != 3 {
		t.Fatalf("status %v", ws)
	}
	select {
	case pid := <-orphans:
		t.Fatalf("tracked child %d reported as orphan", pid)
	default:
	}
}

func TestReaperManyFastExitsAllDelivered(t *testing.T) {
	r, orphans := startReaper(t)
	var kids []*Child
	for i := 0; i < 20; i++ {
		c, err := r.Start("fast", exec.Command("/bin/sh", "-c", "exit 0"))
		if err != nil {
			t.Fatal(err)
		}
		kids = append(kids, c)
	}
	for _, c := range kids {
		waitDone(t, c)
		if ws := c.Status(); !ws.Exited() || ws.ExitStatus() != 0 {
			t.Fatalf("pid %d status %v", c.Pid(), ws)
		}
	}
	if len(orphans) != 0 {
		t.Fatalf("%d tracked children reported as orphans", len(orphans))
	}
}

func TestReaperReapsUntrackedChild(t *testing.T) {
	_, orphans := startReaper(t)
	p, err := os.StartProcess("/bin/sh", []string{"sh", "-c", "exit 0"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	pid := p.Pid
	_ = p.Release()
	select {
	case got := <-orphans:
		if got != pid {
			t.Fatalf("reaped %d, want %d", got, pid)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("untracked child not reaped")
	}
}

func TestChildStopTerminates(t *testing.T) {
	r, _ := startReaper(t)
	c, err := r.Start("sleep", exec.Command("/bin/sleep", "30"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if !c.Stop(context.Background(), 5*time.Second) {
		t.Fatal("Stop reported not reaped")
	}
	if el := time.Since(start); el > 4*time.Second {
		t.Fatalf("SIGTERM stop took %v", el)
	}
	if ws := c.Status(); !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("status %v", ws)
	}
}

func TestChildStopEscalatesToKill(t *testing.T) {
	r, _ := startReaper(t)
	c := startStubborn(t, r)
	c.Stop(context.Background(), 300*time.Millisecond)
	if ws := c.Status(); !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("status %v", ws)
	}
}

// startStubborn starts a child that ignores SIGTERM and waits until the
// trap is installed (the child creates a marker file right after it).
func startStubborn(t *testing.T, r *Reaper) *Child {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "trapped")
	// An ignored signal stays ignored across exec, so sleep ignores SIGTERM.
	c, err := r.Start("stubborn", exec.Command("/bin/sh", "-c", `trap "" TERM; : > "$1"; exec sleep 30`, "sh", marker))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatal("child never installed its trap")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestChildStopReturnsEarlyOnCancel(t *testing.T) {
	r, _ := startReaper(t)
	c := startStubborn(t, r)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if c.Stop(ctx, 10*time.Second) {
		t.Fatal("Stop reported reaped, but the child ignores SIGTERM")
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("cancelled Stop took %v", el)
	}
	if c.Exited() {
		t.Fatal("child should still be running")
	}
	// A later Stop still finishes the job.
	if !c.Stop(context.Background(), 100*time.Millisecond) {
		t.Fatal("second Stop reported not reaped")
	}
	if ws := c.Status(); !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("status %v", ws)
	}
}

func TestChildStopAfterExitIsNoop(t *testing.T) {
	r, _ := startReaper(t)
	c, err := r.Start("exit0", exec.Command("/bin/sh", "-c", "exit 0"))
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, c)
	if !c.Stop(context.Background(), time.Second) { // must not block or panic
		t.Fatal("Stop reported not reaped")
	}
	if ws := c.Status(); !ws.Exited() {
		t.Fatalf("status %v", ws)
	}
}

func TestReaperStartErrorDoesNotRegister(t *testing.T) {
	r, _ := startReaper(t)
	if _, err := r.Start("missing", exec.Command("/nonexistent/binary")); err == nil {
		t.Fatal("want error")
	}
}
