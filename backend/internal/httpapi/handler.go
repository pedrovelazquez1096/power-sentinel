// Package httpapi serves the ESP32 heartbeat endpoint, the status JSON and
// the small LAN override page.
package httpapi

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/app"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

const maxBody = 4 << 10

//go:embed override.html
var overrideFS embed.FS

var overrideTmpl = template.Must(template.ParseFS(overrideFS, "override.html"))

// Backend is what the handler needs from the application service.
type Backend interface {
	Heartbeat(monitor.Heartbeat)
	Override(monitor.OverrideRequest) error
	Status() app.StatusView
}

type handler struct {
	b   Backend
	now func() time.Time
	log *slog.Logger
}

// NewHandler builds the HTTP routes.
func NewHandler(b Backend, now func() time.Time, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &handler{b: b, now: now, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/heartbeat", h.heartbeat)
	mux.HandleFunc("GET /api/status", h.status)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /override", h.page)
	mux.HandleFunc("POST /api/override", h.override)
	return mux
}

type heartbeatBody struct {
	DeviceID  string `json:"device_id"`
	UptimeMs  int64  `json:"uptime_ms"`
	RSSI      int    `json:"rssi"`
	Seq       int64  `json:"seq"`
	FwVersion string `json:"fw_version"`
}

// heartbeat always counts: a bad body is logged and ignored, never rejected.
func (h *handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	var body heartbeatBody
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err == nil {
		err = json.Unmarshal(raw, &body)
	}
	if err != nil {
		h.log.Warn("heartbeat body unusable, counting anyway", "err", err)
		body = heartbeatBody{}
	}
	h.b.Heartbeat(monitor.Heartbeat{
		At: h.now(), DeviceID: body.DeviceID, RSSI: body.RSSI,
		UptimeMs: body.UptimeMs, FwVersion: body.FwVersion, Seq: body.Seq,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) status(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.b.Status())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// result codes shared by JSON errors and form redirects.
const (
	resOK         = "ok"
	resInvalid    = "invalid"
	resNotSnoozed = "not-snoozed"
	resForbidden  = "forbidden"
	resInternal   = "internal"
)

func httpCode(res string) int {
	switch res {
	case resOK:
		return http.StatusOK
	case resInvalid:
		return http.StatusBadRequest
	case resNotSnoozed:
		return http.StatusConflict
	case resForbidden:
		return http.StatusForbidden
	}
	return http.StatusInternalServerError
}

func buildRequest(action, duration string) (monitor.OverrideRequest, bool) {
	switch action {
	case "resume":
		// Resume must carry no duration; any the client sent is ignored.
		return monitor.OverrideRequest{Action: monitor.ActionResume}, true
	case "snooze":
		req := monitor.OverrideRequest{Action: monitor.ActionSnooze}
		switch duration {
		case "1h":
			req.Duration = time.Hour
		case "4h":
			req.Duration = 4 * time.Hour
		case "until-heartbeat":
			req.UntilHeartbeat = true
		default:
			return req, false
		}
		return req, true
	}
	return monitor.OverrideRequest{}, false
}

// crossOrigin reports whether the request carries an Origin header whose
// host:port differs from the request's Host (a form posted from another
// site). Requests without Origin (curl, older clients) are allowed.
func crossOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host)
}

func (h *handler) override(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	isJSON := strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	if crossOrigin(r) {
		h.log.Warn("cross-origin override refused", "origin", r.Header.Get("Origin"), "host", r.Host)
		if isJSON {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": resForbidden})
		} else {
			http.Redirect(w, r, "/override?result="+resForbidden, http.StatusSeeOther)
		}
		return
	}
	var action, duration string
	parsed := true
	if isJSON {
		var in struct {
			Action   string `json:"action"`
			Duration string `json:"duration"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			parsed = false
		}
		action, duration = in.Action, in.Duration
	} else {
		if err := r.ParseForm(); err != nil {
			parsed = false
		}
		action, duration = r.PostForm.Get("action"), r.PostForm.Get("duration")
	}

	res := resOK
	req, ok := buildRequest(action, duration)
	if !parsed || !ok {
		res = resInvalid
	} else if err := h.b.Override(req); err != nil {
		switch {
		case errors.Is(err, monitor.ErrInvalidOverride):
			res = resInvalid
		case errors.Is(err, monitor.ErrNotSnoozed):
			res = resNotSnoozed
		default:
			h.log.Error("override failed", "err", err)
			res = resInternal
		}
	}

	if !isJSON {
		http.Redirect(w, r, "/override?result="+res, http.StatusSeeOther)
		return
	}
	if res == resOK {
		writeJSON(w, http.StatusOK, struct {
			Status string `json:"status"`
			State  string `json:"state"`
		}{"ok", h.b.Status().State})
		return
	}
	writeJSON(w, httpCode(res), map[string]string{"error": res})
}

var resultMessages = map[string]string{
	resOK:         "Done.",
	resInvalid:    "That request was not valid.",
	resNotSnoozed: "Monitoring is not snoozed, so there is nothing to resume.",
	resForbidden:  "That request came from another site and was refused.",
	resInternal:   "Something went wrong on the server. Try again.",
}

const timeLayout = "2006-01-02 15:04:05 MST"

type pageData struct {
	State        string
	InShutdown   bool // SHUTDOWN_*: warn what a snooze does and does not do
	StorageGone  bool // SHUTDOWN_STORAGE: the NAS was told to shut down too
	Snoozed      bool
	UntilHBOK    bool // "until the ESP32 is back" makes sense: OUTAGE, SNOOZED or SHUTDOWN_*
	Message      string
	LastHB       string
	HBAge        string
	DeviceID     string
	OutageStart  string
	ShutdownAt   string
	SnoozeUntil  string
	UntilHB      bool
	StorageUntil string
}

func fmtTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(timeLayout)
}

func fmtAge(s *float64) string {
	if s == nil {
		return ""
	}
	return (time.Duration(*s) * time.Second).Round(time.Second).String() + " ago"
}

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	st := h.b.Status()
	inShutdown := st.State == string(monitor.ShutdownCompute) || st.State == string(monitor.ShutdownStorage)
	d := pageData{
		State:        st.State,
		InShutdown:   inShutdown,
		StorageGone:  st.State == string(monitor.ShutdownStorage),
		Snoozed:      st.State == string(monitor.Snoozed),
		UntilHBOK:    inShutdown || st.State == string(monitor.Outage) || st.State == string(monitor.Snoozed),
		Message:      resultMessages[r.URL.Query().Get("result")],
		LastHB:       fmtTime(st.LastHeartbeat),
		HBAge:        fmtAge(st.LastHeartbeatAgeS),
		DeviceID:     st.DeviceID,
		OutageStart:  fmtTime(st.OutageStartedAt),
		ShutdownAt:   fmtTime(st.ShutdownAt),
		SnoozeUntil:  fmtTime(st.SnoozeUntil),
		UntilHB:      st.SnoozeUntilHeartbeat,
		StorageUntil: fmtTime(st.StorageDeadline),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := overrideTmpl.Execute(w, d); err != nil {
		h.log.Error("render override page", "err", err)
	}
}
