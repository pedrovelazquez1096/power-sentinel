// Package statefile persists the monitor state as JSON, atomically.
package statefile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

// File is the on-disk state file.
type File struct{ Path string }

// Save writes p via a temp file in the same directory (fsync, mode 0600) and
// renames it over Path, so readers never see a partial file.
func (f File) Save(p monitor.Persisted) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), filepath.Base(f.Path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, f.Path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Load reads the state file. A missing file is found=false with a nil error;
// an unreadable or corrupt file is an error.
func (f File) Load() (p monitor.Persisted, found bool, err error) {
	data, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return monitor.Persisted{}, false, nil
	}
	if err != nil {
		return monitor.Persisted{}, false, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return monitor.Persisted{}, false, err
	}
	return p, true, nil
}
