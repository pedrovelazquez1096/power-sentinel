package statefile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

func sample() monitor.Persisted {
	t0 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	return monitor.Persisted{
		Version: 1, State: monitor.Snoozed,
		LastHeartbeat: t0, OutageStartedAt: t0.Add(time.Second), ComputeReleasedAt: t0.Add(2 * time.Second),
		SnoozeStartedAt: t0.Add(3 * time.Second), SnoozeUntil: t0.Add(time.Hour), SnoozeUntilHeartbeat: true,
		RestoreGraceUsed: true,
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "state.json")}
	want := sample()
	if err := f.Save(want); err != nil {
		t.Fatal(err)
	}
	got, found, err := f.Load()
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if got.State != want.State || got.Version != want.Version || got.SnoozeUntilHeartbeat != want.SnoozeUntilHeartbeat ||
		got.RestoreGraceUsed != want.RestoreGraceUsed ||
		!got.LastHeartbeat.Equal(want.LastHeartbeat) || !got.OutageStartedAt.Equal(want.OutageStartedAt) ||
		!got.ComputeReleasedAt.Equal(want.ComputeReleasedAt) || !got.SnoozeStartedAt.Equal(want.SnoozeStartedAt) ||
		!got.SnoozeUntil.Equal(want.SnoozeUntil) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLoadMissingIsNotFound(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "nope.json")}
	_, found, err := f.Load()
	if found || err != nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestLoadCorruptReturnsError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, found, err := File{Path: p}.Load()
	if err == nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestSaveIsAtomic(t *testing.T) {
	dir := t.TempDir()
	f := File{Path: filepath.Join(dir, "state.json")}
	for i := 0; i < 2; i++ { // second save replaces the first
		if err := f.Save(sample()); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Fatalf("unexpected directory contents: %v", entries)
	}
	fi, err := os.Stat(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
}

func TestSaveToMissingDirFails(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "missing", "state.json")}
	if err := f.Save(sample()); err == nil {
		t.Fatal("expected error")
	}
}
