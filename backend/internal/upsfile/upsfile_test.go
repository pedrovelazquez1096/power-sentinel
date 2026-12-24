package upsfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

func expected(status, charge, runtime string) string {
	return "device.type: ups\n" +
		"ups.mfr: power-sentinel\n" +
		"ups.model: Grid sentinel\n" +
		"device.mfr: power-sentinel\n" +
		"device.model: Grid sentinel\n" +
		"ups.status: " + status + "\n" +
		"battery.charge: " + charge + "\n" +
		"battery.runtime: " + runtime + "\n"
}

func TestRenderOnline(t *testing.T) {
	if got := string(Render(monitor.OnLine)); got != expected("OL", "100", "3600") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderOnBattery(t *testing.T) {
	if got := string(Render(monitor.OnBattery)); got != expected("OB", "50", "600") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderLowBattery(t *testing.T) {
	if got := string(Render(monitor.LowBattery)); got != expected("OB LB", "5", "0") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderUnknownStatusPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	Render(monitor.UPSStatus("bogus"))
}

func TestWriteCreatesReadableFile(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir, time.Now)
	if err := w.Write(UPSCompute, monitor.OnBattery); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "compute.dev")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(path)
	if string(b) != string(Render(monitor.OnBattery)) {
		t.Fatalf("content %q", b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("leftover %s", e.Name())
		}
	}
}

func TestWriteMtimeStrictlyIncreasesWithinSameSecond(t *testing.T) {
	dir := t.TempDir()
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 700_000_000, time.UTC)
	w := NewWriter(dir, func() time.Time { return fixed })
	path := filepath.Join(dir, "storage.dev")
	mtime := func() time.Time {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime()
	}
	if err := w.Write(UPSStorage, monitor.OnLine); err != nil {
		t.Fatal(err)
	}
	first := mtime()
	if !first.Equal(fixed.Truncate(time.Second)) {
		t.Fatalf("first mtime %v", first)
	}
	if err := w.Write(UPSStorage, monitor.OnBattery); err != nil {
		t.Fatal(err)
	}
	if got := mtime(); !got.Equal(first.Add(time.Second)) {
		t.Fatalf("second mtime %v, want %v", got, first.Add(time.Second))
	}
}

func statMtime(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime()
}

// After the clock steps back an hour the mtime must follow the clock (not
// run an hour into the future), yet still differ from the previous one.
func TestWriteMtimeFollowsBackwardClockStep(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w := NewWriter(dir, func() time.Time { return now })
	path := filepath.Join(dir, "compute.dev")
	if err := w.Write(UPSCompute, monitor.OnLine); err != nil {
		t.Fatal(err)
	}
	prev := statMtime(t, path)
	now = now.Add(-time.Hour)
	if err := w.Write(UPSCompute, monitor.OnLine); err != nil {
		t.Fatal(err)
	}
	got := statMtime(t, path)
	if got.After(now.Add(2 * time.Second)) {
		t.Fatalf("mtime %v is more than 2 s ahead of now %v", got, now)
	}
	if got.Equal(prev) {
		t.Fatalf("mtime did not change: %v", got)
	}
}

// A burst of writes at the same instant: every mtime differs from the
// previous one and none runs more than 2 s ahead of the clock.
func TestWriteMtimeBurstStaysNearNow(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 300_000_000, time.UTC)
	w := NewWriter(dir, func() time.Time { return now })
	path := filepath.Join(dir, "storage.dev")
	var prev time.Time
	for i := 0; i < 100; i++ {
		if err := w.Write(UPSStorage, monitor.OnBattery); err != nil {
			t.Fatal(err)
		}
		got := statMtime(t, path)
		if got.After(now.Add(2 * time.Second)) {
			t.Fatalf("write %d: mtime %v more than 2 s ahead of %v", i, got, now)
		}
		if i > 0 && got.Equal(prev) {
			t.Fatalf("write %d: mtime unchanged %v", i, got)
		}
		prev = got
	}
}

func TestWriteFailsCleanlyWhenDirMissing(t *testing.T) {
	w := NewWriter(filepath.Join(t.TempDir(), "nope"), time.Now)
	if err := w.Write(UPSCompute, monitor.OnLine); err == nil {
		t.Fatal("expected error")
	}
}
