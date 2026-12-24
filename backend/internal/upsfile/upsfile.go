// Package upsfile writes the NUT dummy-ups state files that the NUT container
// serves to the servers.
package upsfile

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

// Virtual UPS names; the file for each is <dir>/<name>.dev.
const (
	UPSCompute = "compute"
	UPSStorage = "storage"
)

// Render returns the dummy-ups file content for s. It panics on a status
// other than OL, OB or OB LB: that is a programming error, not a runtime one.
func Render(s monitor.UPSStatus) []byte {
	var charge, runtime int
	switch s {
	case monitor.OnLine:
		charge, runtime = 100, 3600
	case monitor.OnBattery:
		charge, runtime = 50, 600
	case monitor.LowBattery:
		charge, runtime = 5, 0
	default:
		panic(fmt.Sprintf("upsfile: unknown UPS status %q", string(s)))
	}
	return []byte("device.type: ups\n" +
		"ups.mfr: power-sentinel\n" +
		"ups.model: Grid sentinel\n" +
		"device.mfr: power-sentinel\n" +
		"device.model: Grid sentinel\n" +
		fmt.Sprintf("ups.status: %s\nbattery.charge: %d\nbattery.runtime: %d\n", string(s), charge, runtime))
}

// maxBumpAhead bounds how far ahead of the clock a bumped mtime may run, so a
// file the backend stopped refreshing still looks stale to the NUT watchdog.
const maxBumpAhead = 2 * time.Second

// nextMtime returns the mtime for a write at now (whole seconds) given the
// previous mtime (zero if none). It always differs from prev, because
// dummy-ups only re-reads a file when its mtime changes: normally now; if
// prev >= now, prev+1s while prev is less than maxBumpAhead ahead of now,
// else now again (after a backward clock step or a burst of writes), so the
// mtime never runs more than maxBumpAhead into the future.
func nextMtime(now, prev time.Time) time.Time {
	if prev.IsZero() || now.After(prev) {
		return now
	}
	if prev.Sub(now) < maxBumpAhead {
		return prev.Add(time.Second)
	}
	return now
}

// Writer atomically writes state files and guarantees each name's mtime
// differs from its previous one (at 1 s resolution) while staying within
// maxBumpAhead of the clock, because dummy-ups only re-reads a file when its
// mtime changes. Safe for concurrent use.
type Writer struct {
	dir string
	now func() time.Time

	mu   sync.Mutex
	last map[string]time.Time
}

// NewWriter returns a Writer that writes into dir using now as its clock.
func NewWriter(dir string, now func() time.Time) *Writer {
	return &Writer{dir: dir, now: now, last: make(map[string]time.Time)}
}

// Write replaces <dir>/<name>.dev with the rendering of s. The temp file is
// removed on any error.
func (w *Writer) Write(name string, s monitor.UPSStatus) (err error) {
	content := Render(s)

	w.mu.Lock()
	defer w.mu.Unlock()

	f, err := os.CreateTemp(w.dir, name+".*.tmp")
	if err != nil {
		return fmt.Errorf("upsfile: create temp: %w", err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()

	if _, err = f.Write(content); err != nil {
		return fmt.Errorf("upsfile: write temp: %w", err)
	}
	// The NUT driver reads as another user; CreateTemp makes 0600.
	if err = f.Chmod(0o644); err != nil {
		return fmt.Errorf("upsfile: chmod temp: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("upsfile: close temp: %w", err)
	}
	dst := filepath.Join(w.dir, name+".dev")
	if err = os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("upsfile: rename: %w", err)
	}

	mt := nextMtime(w.now().Truncate(time.Second), w.last[name])
	// The file is already in place; remember mt only if it was applied, so a
	// failure does not skew the next write. (tmp no longer exists: the
	// deferred cleanup's Remove is a harmless no-op.)
	if err = os.Chtimes(dst, mt, mt); err != nil {
		return fmt.Errorf("upsfile: chtimes: %w", err)
	}
	w.last[name] = mt
	return nil
}
