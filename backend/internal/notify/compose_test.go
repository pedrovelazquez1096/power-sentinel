package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func baseCtx() ComposeContext {
	return ComposeContext{Loc: time.UTC, PublicURL: "http://192.168.100.50:8080", StorageTargets: []string{"192.168.100.10:8006"}}
}

func TestComposeSubjects(t *testing.T) {
	cases := []struct {
		ev   monitor.Event
		want string
	}{
		{monitor.Event{Kind: monitor.EvOutageDetected, At: t0}, "[Power Sentinel] Power outage detected"},
		{monitor.Event{Kind: monitor.EvShutdownCompute, At: t0}, "[Power Sentinel] Shutting down Proxmox (and its VMs); NAS follows"},
		{monitor.Event{Kind: monitor.EvShutdownStorage, At: t0}, "[Power Sentinel] Proxmox is down; shutting down the NAS"},
		{monitor.Event{Kind: monitor.EvRestoredCancelled, At: t0}, "[Power Sentinel] Power restored, shutdown cancelled"},
		{monitor.Event{Kind: monitor.EvRestoredAfterShutdown, At: t0}, "[Power Sentinel] Power restored — servers were told to shut down; power them on"},
		{monitor.Event{Kind: monitor.EvSnoozed, At: t0}, "[Power Sentinel] Shutdown snoozed by you until the ESP32 is back"},
		{monitor.Event{Kind: monitor.EvSnoozed, At: t0, SnoozeUntil: time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)}, "[Power Sentinel] Shutdown snoozed by you until 2026-12-02 13:00 UTC"},
	}
	for _, c := range cases {
		if got := Compose(c.ev, baseCtx()).Subject; got != c.want {
			t.Errorf("%s: subject %q, want %q", c.ev.Kind, got, c.want)
		}
	}
}

func TestComposeOutageIncludesOverrideLinkAndShutdownTime(t *testing.T) {
	ev := monitor.Event{Kind: monitor.EvOutageDetected, At: t0, LastHeartbeat: t0.Add(-time.Minute), OutageStartedAt: t0.Add(-30 * time.Second), ShutdownAt: t0.Add(10 * time.Minute)}
	e := Compose(ev, baseCtx())
	for _, w := range []string{"http://192.168.100.50:8080/override", "2026-12-02 12:10 UTC", "2026-12-02 11:59 UTC"} {
		if !strings.Contains(e.Text, w) {
			t.Errorf("text missing %q:\n%s", w, e.Text)
		}
		if !strings.Contains(e.HTML, w) {
			t.Errorf("html missing %q", w)
		}
	}
}

func TestComposeOutageFromStartingSaysNoHeartbeat(t *testing.T) {
	e := Compose(monitor.Event{Kind: monitor.EvOutageDetected, At: t0, NoHeartbeatSinceStart: true}, baseCtx())
	if !strings.Contains(e.Text, "no heartbeat since the backend started") {
		t.Errorf("text: %s", e.Text)
	}
	e = Compose(monitor.Event{Kind: monitor.EvOutageDetected, At: t0, NoHeartbeatSinceStart: true, LastHeartbeat: t0.Add(-time.Hour)}, baseCtx())
	if !strings.Contains(e.Text, "no heartbeat since the backend started") || !strings.Contains(e.Text, "2026-12-02 11:00 UTC") {
		t.Errorf("want both phrases: %s", e.Text)
	}
}

func TestComposeUsesLocation(t *testing.T) {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skip(err)
	}
	c := baseCtx()
	c.Loc = loc
	e := Compose(monitor.Event{Kind: monitor.EvOutageDetected, At: t0, LastHeartbeat: t0}, c)
	// t0 is 12:00 UTC on 2 December: standard time in Chicago (UTC-6).
	if !strings.Contains(e.Text, "2026-12-02 06:00 CST") {
		t.Errorf("text: %s", e.Text)
	}
}

func TestComposeStorageMaxWaitSaysNotConfirmed(t *testing.T) {
	// Multi-target fixture (STORAGE_WAITS_FOR is configurable): every target is listed.
	multi := baseCtx()
	multi.StorageTargets = []string{"192.168.100.10:8006", "192.168.100.40:22"}
	e := Compose(monitor.Event{Kind: monitor.EvShutdownStorage, At: t0}, multi)
	for _, w := range []string{"did not confirm", "192.168.100.10:8006, 192.168.100.40:22"} {
		if !strings.Contains(e.Text, w) {
			t.Errorf("missing %q: %s", w, e.Text)
		}
	}
	e = Compose(monitor.Event{Kind: monitor.EvShutdownStorage, At: t0, StorageConfirmedDown: true}, baseCtx())
	if strings.Contains(e.Text, "did not confirm") {
		t.Errorf("unexpected: %s", e.Text)
	}
}

func TestComposeRestoredAfterShutdownSaysPowerOn(t *testing.T) {
	e := Compose(monitor.Event{Kind: monitor.EvRestoredAfterShutdown, At: t0, OutageStartedAt: t0.Add(-time.Hour), LastHeartbeat: t0.Add(-time.Hour), StorageReleased: true}, baseCtx())
	if !strings.Contains(e.Text, "power the servers back on") || !strings.Contains(e.Text, "both servers") {
		t.Errorf("text: %s", e.Text)
	}
	if strings.Contains(e.Text, "the NAS was not") {
		t.Errorf("storage was released: %s", e.Text)
	}
}

// Power back during SHUTDOWN_COMPUTE: only Proxmox (and its VMs) were told to
// shut down; the email must not say the NAS was.
func TestComposeRestoredAfterComputeOnlySaysNASWasNot(t *testing.T) {
	e := Compose(monitor.Event{Kind: monitor.EvRestoredAfterShutdown, At: t0, OutageStartedAt: t0.Add(-time.Hour), LastHeartbeat: t0.Add(-time.Hour)}, baseCtx())
	if e.Subject != "[Power Sentinel] Power restored — servers were told to shut down; power them on" {
		t.Errorf("subject %q", e.Subject)
	}
	for _, w := range []string{"Proxmox (and its VMs) were told to shut down; the NAS was not", "power Proxmox back on"} {
		if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
			t.Errorf("missing %q: %s", w, e.Text)
		}
	}
	if strings.Contains(e.Text, "both servers") {
		t.Errorf("says both: %s", e.Text)
	}
}

func TestComposeSnoozedHasOverrideLink(t *testing.T) {
	e := Compose(monitor.Event{Kind: monitor.EvSnoozed, At: t0}, baseCtx())
	if !strings.Contains(e.Text, "http://192.168.100.50:8080/override") {
		t.Errorf("text: %s", e.Text)
	}
}

const batteryWarning = "Only snooze if the power is really back: while snoozed nothing shuts down, so if the grid is still out the servers run until the backup battery dies."

// A snooze taken once shutdown had begun says who was already told to shut
// down (state-dependent), that servers powered on now stay up, and warns that
// nothing shuts down while snoozed. The subject is the usual one. A normal
// snooze says none of it.
func TestComposeSnoozedDuringShutdown(t *testing.T) {
	const stayUp = "any server you power on now will stay up while the snooze lasts"
	until := time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		storageReleased bool
		want, notWant   []string
	}{
		"SHUTDOWN_STORAGE": {true,
			[]string{"The servers had already been told to shut down, and the snooze does not stop that", stayUp, batteryWarning},
			[]string{"the NAS had not"}},
		"SHUTDOWN_COMPUTE": {false,
			[]string{"Proxmox (and its VMs) had already been told to shut down, and the snooze does not stop that",
				"The NAS had not, and while snoozed it will not be.", stayUp, batteryWarning},
			[]string{"The servers had already been told"}},
	}
	for name, c := range cases {
		e := Compose(monitor.Event{Kind: monitor.EvSnoozed, At: t0, SnoozeUntil: until, DuringShutdown: true, StorageReleased: c.storageReleased}, baseCtx())
		if e.Subject != "[Power Sentinel] Shutdown snoozed by you until 2026-12-02 13:00 UTC" {
			t.Errorf("%s: subject %q", name, e.Subject)
		}
		for _, w := range c.want {
			if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
				t.Errorf("%s: missing %q:\n%s", name, w, e.Text)
			}
		}
		for _, w := range c.notWant {
			if strings.Contains(e.Text, w) {
				t.Errorf("%s: unexpected %q:\n%s", name, w, e.Text)
			}
		}
	}
	e := Compose(monitor.Event{Kind: monitor.EvSnoozed, At: t0, SnoozeUntil: until}, baseCtx())
	for _, w := range []string{"already been told to shut down", stayUp, batteryWarning} {
		if strings.Contains(e.Text, w) {
			t.Errorf("normal snooze mentions %q:\n%s", w, e.Text)
		}
	}
}

func TestComposeHTMLEscapes(t *testing.T) {
	c := baseCtx()
	c.PublicURL = "http://x/<b>"
	e := Compose(monitor.Event{Kind: monitor.EvOutageDetected, At: t0}, c)
	if !strings.Contains(e.HTML, "&lt;b&gt;") || strings.Contains(e.HTML, "<b>") {
		t.Errorf("html not escaped: %s", e.HTML)
	}
}
