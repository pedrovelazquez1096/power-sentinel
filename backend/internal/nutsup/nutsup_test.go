package nutsup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/upsfile"
)

func TestDecideTable(t *testing.T) {
	const stale = 30 * time.Second
	cases := []struct {
		running, exists bool
		age             time.Duration
		want            Decision
	}{
		{true, true, 10 * time.Second, Keep},
		{true, true, 31 * time.Second, Stop},
		{true, false, 0, Stop},
		{false, true, 5 * time.Second, Start},
		{false, true, 40 * time.Second, Keep},
		{false, false, 0, Keep},
		// Boundary: exactly staleAfter is still fresh.
		{true, true, stale, Keep},
		{false, true, stale, Start},
		// age < 0: mtime in the future. Up to MaxFutureMtime is clock jitter
		// (fresh); further ahead the file cannot be trusted (stale).
		{true, true, -2 * time.Second, Keep},
		{true, true, -MaxFutureMtime, Keep},
		{false, true, -MaxFutureMtime, Start},
		{true, true, -MaxFutureMtime - time.Second, Stop},
		{true, true, -time.Hour, Stop},
		{false, true, -time.Hour, Keep},
	}
	for _, c := range cases {
		if got := Decide(c.running, c.exists, c.age, stale); got != c.want {
			t.Errorf("Decide(%v,%v,%v,%v) = %v, want %v", c.running, c.exists, c.age, stale, got, c.want)
		}
	}
}

func TestDecisionString(t *testing.T) {
	if Keep.String() != "keep" || Start.String() != "start" || Stop.String() != "stop" {
		t.Fatalf("got %q %q %q", Keep, Start, Stop)
	}
}

func TestRenderUsers(t *testing.T) {
	got, err := RenderUsers("upsmon_remote", "s3cret!")
	if err != nil {
		t.Fatal(err)
	}
	want := "[upsmon_remote]\n\tpassword = \"s3cret!\"\n\tupsmon secondary\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRenderUsersRejectsUnsafe(t *testing.T) {
	for _, pw := range []string{`a"b`, "a b", "a\nb", "", `a\b`, "a[b", "a]b", "a#b", "a=b", "a\tb", "a\x7fb", "a\x00b", "\xff"} {
		if _, err := RenderUsers("upsmon_remote", pw); err == nil {
			t.Errorf("password %q: want error", pw)
		}
	}
	for _, u := range []string{"x]", "", "[x", "a b", "a=b"} {
		if _, err := RenderUsers(u, "ok"); err == nil {
			t.Errorf("user %q: want error", u)
		}
	}
}

func TestRenderUsersErrorDoesNotLeakPassword(t *testing.T) {
	_, err := RenderUsers("u", "hunter2 x")
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error leaks password: %v", err)
	}
}

// defaultUPSConf is byte-identical to the static deploy/nut/ups.conf that
// shipped before ups.conf was rendered from UPS_DIR.
const defaultUPSConf = "[compute]\n" +
	"\tdriver = dummy-ups\n" +
	"\tport = /var/run/ups-state/compute.dev\n" +
	"\tmode = dummy-once\n" +
	"\tdesc = \"Virtual UPS for Proxmox\"\n" +
	"[storage]\n" +
	"\tdriver = dummy-ups\n" +
	"\tport = /var/run/ups-state/storage.dev\n" +
	"\tmode = dummy-once\n" +
	"\tdesc = \"Virtual UPS for Unraid\"\n"

func TestRenderUPSConfDefault(t *testing.T) {
	got, err := RenderUPSConf("/var/run/ups-state")
	if err != nil {
		t.Fatal(err)
	}
	if got != defaultUPSConf {
		t.Fatalf("got %q\nwant %q", got, defaultUPSConf)
	}
}

func TestRenderUPSConfCustomDir(t *testing.T) {
	got, err := RenderUPSConf("/srv/ups/")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(defaultUPSConf, "/var/run/ups-state/", "/srv/ups/")
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestRenderUPSConfRejectsUnsafeDir(t *testing.T) {
	for _, dir := range []string{"", "ups", "./ups", "/a b", "/a\tb", "/a\nb", `/a"b`, "/a'b", `/a\b`, "/a#b", "/a\x00b"} {
		if _, err := RenderUPSConf(dir); err == nil {
			t.Errorf("dir %q: want error", dir)
		}
	}
}

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(env(map[string]string{"NUT_PASSWORD": "pw"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{User: "upsmon_remote", Password: "pw", StaleAfter: 30 * time.Second, UPSDir: "/var/run/ups-state"}
	if c != want {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	c, err := LoadConfig(env(map[string]string{
		"NUT_USER": "mon", "NUT_PASSWORD": "pw", "BACKEND_STALE_AFTER": "10s", "UPS_DIR": "/x",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{User: "mon", Password: "pw", StaleAfter: 10 * time.Second, UPSDir: "/x"}
	if c != want {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestLoadConfigErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"NUT_PASSWORD":         {},
		"NUT_PASSWORD ":        {"NUT_PASSWORD": ""},
		"NUT_PASSWORD  ":       {"NUT_PASSWORD": "   "},
		"BACKEND_STALE_AFTER":  {"NUT_PASSWORD": "pw", "BACKEND_STALE_AFTER": "soon"},
		"BACKEND_STALE_AFTER ": {"NUT_PASSWORD": "pw", "BACKEND_STALE_AFTER": "0s"},
	}
	for name, m := range cases {
		_, err := LoadConfig(env(m))
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(name)) {
			t.Errorf("%s: want error naming it, got %v", name, err)
		}
	}
}

func TestEnsureStateFileCreatesOnlineFile(t *testing.T) {
	dir := t.TempDir()
	created, err := EnsureStateFile(dir, upsfile.UPSCompute)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("want created=true")
	}
	path := filepath.Join(dir, "compute.dev")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(upsfile.Render(monitor.OnLine)) {
		t.Fatalf("content %q", b)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestEnsureStateFileKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.dev")
	if err := os.WriteFile(path, []byte("ups.status: OB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := EnsureStateFile(dir, upsfile.UPSStorage)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("want created=false")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "ups.status: OB\n" {
		t.Fatalf("existing file overwritten: %q", b)
	}
}

func TestEnsureStateFileMissingDir(t *testing.T) {
	if _, err := EnsureStateFile(filepath.Join(t.TempDir(), "nope"), "compute"); err == nil {
		t.Fatal("want error")
	}
}
