// Package nutsup holds the testable parts of the NUT container supervisor:
// the driver start/stop decision, config rendering and child-process reaping.
package nutsup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/upsfile"
)

// Decision is what the supervisor does with one UPS driver on a tick.
type Decision int

const (
	Keep Decision = iota
	Start
	Stop
)

func (d Decision) String() string {
	switch d {
	case Keep:
		return "keep"
	case Start:
		return "start"
	case Stop:
		return "stop"
	}
	return fmt.Sprintf("Decision(%d)", int(d))
}

// MaxFutureMtime is how far in the future a state file's mtime may be and
// still count as fresh. The backend never bumps an mtime more than 2 s ahead
// of its clock; anything further means a clock step or a bug, and treating it
// as fresh would blind the watchdog to a dead backend.
const MaxFutureMtime = 5 * time.Second

// Decide says whether to start or stop a driver given whether it is running,
// whether its state file exists and how old the file is (now minus mtime;
// negative when the mtime is in the future). A file aged exactly staleAfter
// is still fresh; one whose mtime is more than MaxFutureMtime in the future
// is stale.
func Decide(running, exists bool, age, staleAfter time.Duration) Decision {
	fresh := exists && age <= staleAfter && age >= -MaxFutureMtime
	switch {
	case running && !fresh:
		return Stop
	case !running && fresh:
		return Start
	}
	return Keep
}

// RenderUsers returns the upsd.users content for one upsmon secondary user.
// Values that could break out of upsd's config syntax are rejected; errors
// never echo the value (it may be the password).
func RenderUsers(user, password string) (string, error) {
	if err := checkToken(user); err != nil {
		return "", fmt.Errorf("nutsup: NUT_USER %w", err)
	}
	if err := checkToken(password); err != nil {
		return "", fmt.Errorf("nutsup: NUT_PASSWORD %w", err)
	}
	return "[" + user + "]\n\tpassword = \"" + password + "\"\n\tupsmon secondary\n", nil
}

func checkToken(s string) error {
	if s == "" {
		return errors.New("is empty")
	}
	if !utf8.ValidString(s) {
		return errors.New("is not valid UTF-8")
	}
	for _, r := range s {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) || strings.ContainsRune("\"\\[]#=", r) {
			return errors.New("contains whitespace, a non-printable character or one of \" \\ [ ] # =")
		}
	}
	return nil
}

// upsDescs lists the virtual UPSes in ups.conf order with their descriptions.
var upsDescs = []struct{ name, desc string }{
	{upsfile.UPSCompute, "Virtual UPS for Proxmox"},
	{upsfile.UPSStorage, "Virtual UPS for Unraid"},
}

// RenderUPSConf returns ups.conf with one dummy-ups section per virtual UPS
// reading <upsDir>/<name>.dev, so the drivers read exactly the files the
// supervisor watches. upsDir must be absolute and free of whitespace,
// quotes, backslashes, '#' and non-printable characters.
func RenderUPSConf(upsDir string) (string, error) {
	if !filepath.IsAbs(upsDir) {
		return "", errors.New("nutsup: UPS_DIR must be an absolute path")
	}
	for _, r := range upsDir {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) || strings.ContainsRune("\"'\\#", r) {
			return "", errors.New("nutsup: UPS_DIR contains whitespace, a quote, a backslash, '#' or a non-printable character")
		}
	}
	if !utf8.ValidString(upsDir) {
		return "", errors.New("nutsup: UPS_DIR is not valid UTF-8")
	}
	var b strings.Builder
	for _, u := range upsDescs {
		fmt.Fprintf(&b, "[%s]\n\tdriver = dummy-ups\n\tport = %s\n\tmode = dummy-once\n\tdesc = \"%s\"\n",
			u.name, filepath.Join(upsDir, u.name+".dev"), u.desc)
	}
	return b.String(), nil
}

// Config is the NUT container's environment.
type Config struct {
	User       string
	Password   string
	StaleAfter time.Duration
	UPSDir     string
}

// LoadConfig reads the NUT container env through lookup (os.LookupEnv in
// production). Unset or empty values take their defaults; NUT_PASSWORD is
// required.
func LoadConfig(lookup func(string) (string, bool)) (Config, error) {
	get := func(k, def string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return def
	}
	c := Config{
		User:     get("NUT_USER", "upsmon_remote"),
		Password: get("NUT_PASSWORD", ""),
		UPSDir:   get("UPS_DIR", "/var/run/ups-state"),
	}
	if strings.TrimSpace(c.Password) == "" {
		return Config{}, errors.New("nutsup: NUT_PASSWORD is required: set it in deploy/.env (the password your servers' NUT clients log in with)")
	}
	d, err := time.ParseDuration(get("BACKEND_STALE_AFTER", "30s"))
	if err != nil {
		return Config{}, fmt.Errorf("nutsup: BACKEND_STALE_AFTER: %w", err)
	}
	if d <= 0 {
		return Config{}, errors.New("nutsup: BACKEND_STALE_AFTER must be positive")
	}
	c.StaleAfter = d
	return c, nil
}

// EnsureStateFile writes an OL state file <dir>/<name>.dev (mode 0644) if
// none exists, because dummy-ups exits when its file is missing. It never
// overwrites an existing file and reports whether it created one.
func EnsureStateFile(dir, name string) (created bool, err error) {
	path := filepath.Join(dir, name+".dev")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("nutsup: create %s: %w", path, err)
	}
	_, err = f.Write(upsfile.Render(monitor.OnLine))
	if err == nil {
		err = f.Chmod(0o644) // undo the umask: the driver reads as user nut
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return false, fmt.Errorf("nutsup: write %s: %w", path, err)
	}
	return true, nil
}
