package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/app"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/notify"
)

var fixedNow = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

type fakeBackend struct {
	mu          sync.Mutex
	heartbeats  []monitor.Heartbeat
	overrides   []monitor.OverrideRequest
	overrideErr error
	status      app.StatusView
}

func (f *fakeBackend) Heartbeat(h monitor.Heartbeat) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heartbeats = append(f.heartbeats, h)
}
func (f *fakeBackend) Override(r monitor.OverrideRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.overrides = append(f.overrides, r)
	return f.overrideErr
}
func (f *fakeBackend) Status() app.StatusView { return f.status }

func newTestHandler(f *fakeBackend) http.Handler {
	return NewHandler(f, func() time.Time { return fixedNow }, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func do(h http.Handler, method, path, ctype, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHeartbeatParsesBody(t *testing.T) {
	f := &fakeBackend{}
	rec := do(newTestHandler(f), "POST", "/api/heartbeat", "application/json", `{"device_id":"A3F2","rssi":-61,"seq":7,"uptime_ms":1234,"fw_version":"1.0"}`)
	if rec.Code != 204 {
		t.Fatalf("code %d", rec.Code)
	}
	if len(f.heartbeats) != 1 {
		t.Fatalf("calls %d", len(f.heartbeats))
	}
	h := f.heartbeats[0]
	if h.DeviceID != "A3F2" || h.RSSI != -61 || h.Seq != 7 || h.UptimeMs != 1234 || h.FwVersion != "1.0" || !h.At.Equal(fixedNow) {
		t.Fatalf("bad heartbeat %+v", h)
	}
}

func TestHeartbeatMalformedBodyStillCounts(t *testing.T) {
	for _, body := range []string{"{not json", "", strings.Repeat("x", 10000)} {
		f := &fakeBackend{}
		rec := do(newTestHandler(f), "POST", "/api/heartbeat", "", body)
		if rec.Code != 204 {
			t.Fatalf("body %.10q: code %d", body, rec.Code)
		}
		if len(f.heartbeats) != 1 {
			t.Fatalf("body %.10q: calls %d", body, len(f.heartbeats))
		}
		if h := f.heartbeats[0]; h.DeviceID != "" || !h.At.Equal(fixedNow) {
			t.Fatalf("unexpected %+v", h)
		}
	}
}

func TestHeartbeatGetIs405(t *testing.T) {
	f := &fakeBackend{}
	if rec := do(newTestHandler(f), "GET", "/api/heartbeat", "", ""); rec.Code != 405 {
		t.Fatalf("code %d", rec.Code)
	}
	if len(f.heartbeats) != 0 {
		t.Fatal("counted")
	}
}

func TestHealthz(t *testing.T) {
	rec := do(newTestHandler(&fakeBackend{}), "GET", "/healthz", "", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestStatusJSON(t *testing.T) {
	f := &fakeBackend{status: app.StatusView{State: "ONLINE", UPS: map[string]string{"compute": "OL"}}}
	rec := do(newTestHandler(f), "GET", "/api/status", "", "")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var v app.StatusView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.State != "ONLINE" {
		t.Fatalf("%v %+v", err, v)
	}
}

func jsonOverride(f *fakeBackend, body string) *httptest.ResponseRecorder {
	return do(newTestHandler(f), "POST", "/api/override", "application/json", body)
}

func TestOverrideJSONSnooze1h(t *testing.T) {
	f := &fakeBackend{status: app.StatusView{State: "SNOOZED"}}
	rec := jsonOverride(f, `{"action":"snooze","duration":"1h"}`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"ok","state":"SNOOZED"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(f.overrides) != 1 || f.overrides[0] != (monitor.OverrideRequest{Action: monitor.ActionSnooze, Duration: time.Hour}) {
		t.Fatalf("%+v", f.overrides)
	}
}

func TestOverrideJSON4h(t *testing.T) {
	f := &fakeBackend{}
	jsonOverride(f, `{"action":"snooze","duration":"4h"}`)
	if f.overrides[0].Duration != 4*time.Hour {
		t.Fatalf("%+v", f.overrides)
	}
}

func TestOverrideJSONUntilHeartbeat(t *testing.T) {
	f := &fakeBackend{}
	jsonOverride(f, `{"action":"snooze","duration":"until-heartbeat"}`)
	if len(f.overrides) != 1 || f.overrides[0] != (monitor.OverrideRequest{Action: monitor.ActionSnooze, UntilHeartbeat: true}) {
		t.Fatalf("%+v", f.overrides)
	}
}

func TestOverrideResumeIgnoresDuration(t *testing.T) {
	f := &fakeBackend{}
	rec := jsonOverride(f, `{"action":"resume","duration":"1h"}`)
	if rec.Code != 200 || len(f.overrides) != 1 || f.overrides[0] != (monitor.OverrideRequest{Action: monitor.ActionResume}) {
		t.Fatalf("%d %+v", rec.Code, f.overrides)
	}
}

func TestOverrideJSONBadInput(t *testing.T) {
	for _, body := range []string{
		`{"action":"snooze","duration":"90m"}`,
		`{"action":"snooze"}`,
		`{"action":"explode","duration":"1h"}`,
		`{bad`,
	} {
		f := &fakeBackend{}
		rec := jsonOverride(f, body)
		if rec.Code != 400 || strings.TrimSpace(rec.Body.String()) != `{"error":"invalid"}` {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
		if len(f.overrides) != 0 {
			t.Fatalf("%s: backend called", body)
		}
	}
}

func TestOverrideErrorMapping(t *testing.T) {
	cases := []struct {
		err  error
		code int
		body string
	}{
		{monitor.ErrNotSnoozed, 409, `{"error":"not-snoozed"}`},
		{monitor.ErrInvalidOverride, 400, `{"error":"invalid"}`},
		{errors.New("boom"), 500, `{"error":"internal"}`},
	}
	for _, c := range cases {
		rec := jsonOverride(&fakeBackend{overrideErr: c.err}, `{"action":"snooze","duration":"1h"}`)
		if rec.Code != c.code || strings.TrimSpace(rec.Body.String()) != c.body {
			t.Fatalf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}

func TestOverrideFormRedirects(t *testing.T) {
	f := &fakeBackend{}
	form := url.Values{"action": {"snooze"}, "duration": {"4h"}}.Encode()
	rec := do(newTestHandler(f), "POST", "/api/override", "application/x-www-form-urlencoded", form)
	if rec.Code != 303 || rec.Header().Get("Location") != "/override?result=ok" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
	}
	if f.overrides[0].Duration != 4*time.Hour {
		t.Fatalf("%+v", f.overrides)
	}
}

func TestOverrideFormErrorRedirects(t *testing.T) {
	cases := map[string]struct {
		err  error
		form string
	}{
		"not-snoozed": {monitor.ErrNotSnoozed, "action=resume"},
		"invalid":     {nil, "action=snooze&duration=nope"},
		"internal":    {errors.New("x"), "action=snooze&duration=1h"},
	}
	for want, c := range cases {
		rec := do(newTestHandler(&fakeBackend{overrideErr: c.err}), "POST", "/api/override", "application/x-www-form-urlencoded", c.form)
		if rec.Code != 303 || rec.Header().Get("Location") != "/override?result="+want {
			t.Fatalf("%s: %d %q", want, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestOverridePageGetDoesNotMutate(t *testing.T) {
	f := &fakeBackend{status: app.StatusView{State: "ONLINE"}}
	rec := do(newTestHandler(f), "GET", "/override", "", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Snooze 1 h") {
		t.Fatalf("%d", rec.Code)
	}
	if len(f.overrides) != 0 || len(f.heartbeats) != 0 {
		t.Fatal("mutated")
	}
	if strings.Contains(rec.Body.String(), "Resume monitoring") {
		t.Fatal("resume shown when not snoozed")
	}
}

const resumeHint = "Resuming without heartbeats starts a new outage (servers shut down again after the shutdown delay)."

func TestOverridePageSnoozedShowsResume(t *testing.T) {
	until := fixedNow.Add(time.Hour)
	f := &fakeBackend{status: app.StatusView{State: "SNOOZED", SnoozeUntil: &until}}
	body := do(newTestHandler(f), "GET", "/override", "", "").Body.String()
	if !strings.Contains(body, "Resume monitoring") || !strings.Contains(body, "11:00") {
		t.Fatalf("missing resume or snooze time")
	}
	if !strings.Contains(body, resumeHint) {
		t.Fatalf("missing resume hint:\n%s", body)
	}
	for _, state := range []string{"STARTING", "ONLINE", "OUTAGE", "SHUTDOWN_COMPUTE", "SHUTDOWN_STORAGE"} {
		b := do(newTestHandler(&fakeBackend{status: app.StatusView{State: state}}), "GET", "/override", "", "").Body.String()
		if strings.Contains(b, resumeHint) {
			t.Errorf("%s: resume hint shown", state)
		}
	}
}

const (
	noteStorage = "The servers have already been told to shut down. Snoozing will not stop a shutdown in progress, but servers you power on afterwards will stay up."
	noteCompute = "Proxmox (and its VMs) have already been told to shut down; the NAS has not, and while snoozed it will not be."
	noteBattery = "Only snooze if the power is really back: while snoozed nothing shuts down, so if the grid is still out the servers run until the backup battery dies."
)

// Once shutdown has begun the snooze buttons stay usable (power back, ESP32
// not: snoozing prevents a boot loop), with a warning above them that says
// who was already told to shut down and that nothing shuts down while snoozed.
func TestOverridePageDuringShutdownOffersSnooze(t *testing.T) {
	cases := map[string]struct{ want, notWant string }{
		"SHUTDOWN_COMPUTE": {noteCompute, noteStorage},
		"SHUTDOWN_STORAGE": {noteStorage, noteCompute},
	}
	for state, c := range cases {
		f := &fakeBackend{status: app.StatusView{State: state}}
		body := do(newTestHandler(f), "GET", "/override", "", "").Body.String()
		if strings.Count(body, "<button") < 3 {
			t.Fatalf("%s: want 1 h, 4 h and until-heartbeat buttons:\n%s", state, body)
		}
		if strings.Contains(body, "disabled") {
			t.Fatalf("%s: a button is disabled", state)
		}
		for _, w := range []string{"Snooze 1 h", "Snooze 4 h", "Snooze until the ESP32 is back", c.want, noteBattery} {
			if !strings.Contains(body, w) {
				t.Fatalf("%s: missing %q:\n%s", state, w, body)
			}
		}
		if strings.Contains(body, c.notWant) {
			t.Fatalf("%s: wrong variant %q shown", state, c.notWant)
		}
		// Warning styling (.msg), above the buttons.
		warn, note, btn := strings.Index(body, `<div class="msg"`), strings.Index(body, c.want), strings.Index(body, "<button")
		if warn < 0 || !(warn < note && note < btn) || strings.Index(body, noteBattery) > btn {
			t.Fatalf("%s: warning not in a .msg block above the buttons:\n%s", state, body)
		}
	}
	for _, state := range []string{"STARTING", "ONLINE", "OUTAGE", "SNOOZED"} {
		b := do(newTestHandler(&fakeBackend{status: app.StatusView{State: state}}), "GET", "/override", "", "").Body.String()
		if strings.Contains(b, "already been told to shut down") || strings.Contains(b, noteBattery) {
			t.Errorf("%s: shutdown warning shown", state)
		}
	}
}

func TestOverridePageResultMessage(t *testing.T) {
	h := newTestHandler(&fakeBackend{status: app.StatusView{State: "ONLINE"}})
	if b := do(h, "GET", "/override?result=not-snoozed", "", "").Body.String(); !strings.Contains(b, "not snoozed") {
		t.Fatal("no message")
	}
	if b := do(h, "GET", "/override?result=%3Cscript%3Ealert(1)%3C/script%3E", "", "").Body.String(); strings.Contains(b, "<script>alert") {
		t.Fatal("unknown code reflected")
	}
}

func TestOverridePageEscapesDeviceID(t *testing.T) {
	f := &fakeBackend{status: app.StatusView{State: "ONLINE", DeviceID: "<b>x</b>"}}
	if b := do(newTestHandler(f), "GET", "/override", "", "").Body.String(); strings.Contains(b, "<b>x</b>") {
		t.Fatal("unescaped")
	}
}

func doWithOrigin(f *fakeBackend, host, origin, ctype, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/override", strings.NewReader(body))
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Content-Type", ctype)
	rec := httptest.NewRecorder()
	newTestHandler(f).ServeHTTP(rec, req)
	return rec
}

func TestOverrideAllowsNoOriginAndSameOrigin(t *testing.T) {
	const host = "192.168.100.50:8080"
	for _, origin := range []string{"", "http://192.168.100.50:8080", "HTTP://192.168.100.50:8080"} {
		f := &fakeBackend{status: app.StatusView{State: "SNOOZED"}}
		rec := doWithOrigin(f, host, origin, "application/json", `{"action":"snooze","duration":"1h"}`)
		if rec.Code != 200 || len(f.overrides) != 1 {
			t.Fatalf("json origin %q: %d %s", origin, rec.Code, rec.Body.String())
		}
		f = &fakeBackend{}
		rec = doWithOrigin(f, host, origin, "application/x-www-form-urlencoded", "action=snooze&duration=4h")
		if rec.Code != 303 || rec.Header().Get("Location") != "/override?result=ok" || len(f.overrides) != 1 {
			t.Fatalf("form origin %q: %d %q", origin, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestOverrideRejectsCrossOrigin(t *testing.T) {
	const host = "192.168.100.50:8080"
	for _, origin := range []string{"http://evil.example", "http://192.168.100.50", "http://192.168.100.50:9090", "null", "http://192.168.100.50.evil.example:8080"} {
		f := &fakeBackend{}
		rec := doWithOrigin(f, host, origin, "application/json", `{"action":"snooze","duration":"1h"}`)
		if rec.Code != 403 || strings.TrimSpace(rec.Body.String()) != `{"error":"forbidden"}` {
			t.Fatalf("json origin %q: %d %s", origin, rec.Code, rec.Body.String())
		}
		rec = doWithOrigin(f, host, origin, "application/x-www-form-urlencoded", "action=snooze&duration=1h")
		if rec.Code != 303 || rec.Header().Get("Location") != "/override?result=forbidden" {
			t.Fatalf("form origin %q: %d %q", origin, rec.Code, rec.Header().Get("Location"))
		}
		if len(f.overrides) != 0 {
			t.Fatalf("origin %q: backend called", origin)
		}
	}
}

func TestOverridePageForbiddenMessage(t *testing.T) {
	b := do(newTestHandler(&fakeBackend{status: app.StatusView{State: "ONLINE"}}), "GET", "/override?result=forbidden", "", "").Body.String()
	if !strings.Contains(b, "another site") {
		t.Fatal("no forbidden message")
	}
}

// "Snooze until the ESP32 is back" only makes sense while heartbeats are
// missing: shown in OUTAGE, SNOOZED and SHUTDOWN_* only.
func TestOverridePageUntilHeartbeatButtonOnlyWhileHeartbeatsMissing(t *testing.T) {
	const label = "Snooze until the ESP32 is back"
	for state, want := range map[string]bool{
		"STARTING": false, "ONLINE": false, "OUTAGE": true, "SNOOZED": true,
		"SHUTDOWN_COMPUTE": true, "SHUTDOWN_STORAGE": true,
	} {
		b := do(newTestHandler(&fakeBackend{status: app.StatusView{State: state}}), "GET", "/override", "", "").Body.String()
		if got := strings.Contains(b, label); got != want {
			t.Errorf("%s: button shown = %v, want %v", state, got, want)
		}
	}
}

type nopUPS struct{}

func (nopUPS) Write(string, monitor.UPSStatus) error { return nil }

type nopSaver struct{}

func (nopSaver) Save(monitor.Persisted) error { return nil }

type nopMail struct{}

func (nopMail) Enqueue(notify.Email)      {}
func (nopMail) LastResult() notify.Result { return notify.Result{} }

type nopProbe struct{}

func (nopProbe) AllDown() bool { return false }

// With the real service and machine: an until-heartbeat snooze while ONLINE
// is refused as invalid (400), and nothing changes.
func TestOverrideUntilHeartbeatWhileOnlineIsInvalid(t *testing.T) {
	timers := monitor.Timers{OutageAfter: 30 * time.Second, ShutdownAfter: 10 * time.Minute,
		StartupGrace: 60 * time.Second, StorageMaxWait: 6 * time.Minute, StorageMargin: 30 * time.Second}
	now := func() time.Time { return fixedNow }
	svc := app.NewService(app.Deps{
		Machine: monitor.New(timers, fixedNow), UPS: nopUPS{}, State: nopSaver{}, Mail: nopMail{}, Probe: nopProbe{},
		Compose: func(ev monitor.Event) notify.Email { return notify.Email{} },
		Now:     now, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	svc.Heartbeat(monitor.Heartbeat{At: fixedNow})
	h := NewHandler(svc, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := do(h, "POST", "/api/override", "application/json", `{"action":"snooze","duration":"until-heartbeat"}`)
	if rec.Code != 400 || strings.TrimSpace(rec.Body.String()) != `{"error":"invalid"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if st := svc.Status().State; st != "ONLINE" {
		t.Fatalf("state %s", st)
	}
}

// realServiceInShutdown builds the real service and machine and drives them
// into SHUTDOWN_COMPUTE (storage=false) or SHUTDOWN_STORAGE (storage=true)
// with no heartbeat since: power back but the ESP32 is not.
func realServiceInShutdown(t *testing.T, storage bool) (*app.Service, func() time.Time) {
	t.Helper()
	timers := monitor.Timers{OutageAfter: 30 * time.Second, ShutdownAfter: 10 * time.Minute,
		StartupGrace: 60 * time.Second, StorageMaxWait: 6 * time.Minute, StorageMargin: 30 * time.Second}
	var mu sync.Mutex
	clk := fixedNow
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clk }
	advance := func(d time.Duration) { mu.Lock(); defer mu.Unlock(); clk = clk.Add(d) }
	svc := app.NewService(app.Deps{
		Machine: monitor.New(timers, fixedNow), UPS: nopUPS{}, State: nopSaver{}, Mail: nopMail{}, Probe: nopProbe{},
		Compose: func(ev monitor.Event) notify.Email { return notify.Email{} },
		Now:     now, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	svc.Heartbeat(monitor.Heartbeat{At: fixedNow})
	steps := []time.Duration{30 * time.Second, 10 * time.Minute}
	want := "SHUTDOWN_COMPUTE"
	if storage {
		steps, want = append(steps, 6*time.Minute), "SHUTDOWN_STORAGE"
	}
	for _, d := range steps {
		advance(d)
		svc.Tick()
	}
	if st := svc.Status().State; st != want {
		t.Fatalf("setup: state %s, want %s", st, want)
	}
	advance(time.Minute)
	return svc, now
}

// With the real service and machine: a snooze once shutdown has begun is
// accepted (JSON 200, form 303 result=ok) and moves to SNOOZED with OL/OL.
func TestOverrideSnoozeDuringShutdownAccepted(t *testing.T) {
	for _, storage := range []bool{false, true} {
		for _, duration := range []string{"1h", "4h", "until-heartbeat"} {
			svc, now := realServiceInShutdown(t, storage)
			h := NewHandler(svc, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
			rec := do(h, "POST", "/api/override", "application/json", `{"action":"snooze","duration":"`+duration+`"}`)
			if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"ok","state":"SNOOZED"}` {
				t.Fatalf("storage=%v %s json: %d %s", storage, duration, rec.Code, rec.Body.String())
			}
			if v := svc.Status(); v.UPS["compute"] != "OL" || v.UPS["storage"] != "OL" {
				t.Fatalf("storage=%v %s: ups %+v", storage, duration, v.UPS)
			}

			svc, now = realServiceInShutdown(t, storage)
			h = NewHandler(svc, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
			form := url.Values{"action": {"snooze"}, "duration": {duration}}.Encode()
			rec = do(h, "POST", "/api/override", "application/x-www-form-urlencoded", form)
			if rec.Code != 303 || rec.Header().Get("Location") != "/override?result=ok" {
				t.Fatalf("storage=%v %s form: %d %q", storage, duration, rec.Code, rec.Header().Get("Location"))
			}
			if st := svc.Status().State; st != "SNOOZED" {
				t.Fatalf("storage=%v %s form: state %s", storage, duration, st)
			}
		}
	}
}

// The shutdown-in-progress result code no longer exists; an old link with it
// shows no message.
func TestOverridePageOldShutdownResultShowsNoMessage(t *testing.T) {
	b := do(newTestHandler(&fakeBackend{status: app.StatusView{State: "SNOOZED"}}), "GET", "/override?result=shutdown-in-progress", "", "").Body.String()
	if strings.Contains(b, `class="msg"`) {
		t.Fatalf("message shown:\n%s", b)
	}
}
