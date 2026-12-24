package probe

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestAllDownNeedsThreeConsecutiveFailures(t *testing.T) {
	tr := NewTracker([]string{"a"}, 3)
	tr.Record("a", false)
	tr.Record("a", false)
	if tr.AllDown() {
		t.Fatal("down after 2 failures")
	}
	tr.Record("a", false)
	if !tr.AllDown() {
		t.Fatal("not down after 3 failures")
	}
}

func TestSuccessResetsFailures(t *testing.T) {
	tr := NewTracker([]string{"a"}, 3)
	for _, ok := range []bool{false, false, true, false, false} {
		tr.Record("a", ok)
	}
	if tr.AllDown() {
		t.Fatal("success should reset the count")
	}
}

func TestAllDownRequiresEveryTarget(t *testing.T) {
	tr := NewTracker([]string{"a", "b"}, 3)
	for i := 0; i < 3; i++ {
		tr.Record("a", false)
	}
	if tr.AllDown() {
		t.Fatal("b is not down")
	}
	tr.Record("unknown", false) // ignored
	for i := 0; i < 3; i++ {
		tr.Record("b", false)
	}
	if !tr.AllDown() {
		t.Fatal("both down")
	}
}

func TestNoTargetsIsAllDown(t *testing.T) {
	if !NewTracker(nil, 3).AllDown() {
		t.Fatal("no targets should be all down")
	}
}

func TestRunProbesRealListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	addr := ln.Addr().String()
	tr := NewTracker([]string{addr}, 3)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		d := net.Dialer{}
		Run(ctx, tr, d.DialContext, 10*time.Millisecond, 100*time.Millisecond)
	}()
	defer func() { cancel(); <-done }()

	time.Sleep(100 * time.Millisecond)
	if tr.AllDown() {
		t.Fatal("listener up but reported down")
	}
	ln.Close()
	deadline := time.Now().Add(1500 * time.Millisecond)
	for !tr.AllDown() {
		if time.Now().After(deadline) {
			t.Fatal("never reported down after listener closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
