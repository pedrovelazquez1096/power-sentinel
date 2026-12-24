// Package notify composes the user's emails and delivers them
// asynchronously so that email can never delay a state transition.
package notify

import (
	"html/template"
	"strings"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
)

const (
	subjectPrefix = "[Power Sentinel] "
	timeLayout    = "2006-01-02 15:04 MST"
)

// Email is a composed message.
type Email struct{ Subject, Text, HTML string }

// ComposeContext carries deployment settings used in message bodies.
type ComposeContext struct {
	Loc            *time.Location
	PublicURL      string
	StorageTargets []string
}

var htmlTmpl = template.Must(template.New("email").Parse(
	`<html><body><h2>{{.Title}}</h2>{{range .Lines}}<p>{{.}}</p>{{end}}</body></html>`))

// Compose builds the email for an event.
func Compose(ev monitor.Event, c ComposeContext) Email {
	loc := c.Loc
	if loc == nil {
		loc = time.UTC
	}
	fmtT := func(t time.Time) string { return t.In(loc).Format(timeLayout) }
	overrideLine := "Snooze the shutdown here: " + c.PublicURL + "/override"
	lastHB := func() string {
		switch {
		case ev.NoHeartbeatSinceStart && !ev.LastHeartbeat.IsZero():
			return "Last heartbeat: " + fmtT(ev.LastHeartbeat) + " (before a restart; no heartbeat since the backend started)."
		case ev.NoHeartbeatSinceStart || ev.LastHeartbeat.IsZero():
			return "Last heartbeat: no heartbeat since the backend started."
		}
		return "Last heartbeat: " + fmtT(ev.LastHeartbeat) + "."
	}
	outageStart := func() []string {
		if ev.OutageStartedAt.IsZero() {
			return nil
		}
		return []string{"Outage started: " + fmtT(ev.OutageStartedAt) + "."}
	}

	var subject string
	var lines []string
	switch ev.Kind {
	case monitor.EvOutageDetected:
		subject = "Power outage detected"
		lines = append(lines, "The ESP32 stopped sending heartbeats, so the power appears to be out.",
			"Detected at: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
		lines = append(lines, lastHB())
		if !ev.ShutdownAt.IsZero() {
			lines = append(lines, "Servers will be told to shut down at: "+fmtT(ev.ShutdownAt)+" unless power returns.")
		}
		lines = append(lines, overrideLine)
	case monitor.EvShutdownCompute:
		subject = "Shutting down Proxmox (and its VMs); NAS follows"
		lines = append(lines, "The outage has lasted too long. Proxmox (and its VMs) are being told to shut down; the NAS follows once they are down.",
			"Time: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
		lines = append(lines, lastHB())
	case monitor.EvShutdownStorage:
		subject = "Proxmox is down; shutting down the NAS"
		targets := strings.Join(c.StorageTargets, ", ")
		if ev.StorageConfirmedDown {
			lines = append(lines, "The storage dependents ("+targets+") are confirmed down; the NAS is being told to shut down now.")
		} else {
			lines = append(lines, "The maximum wait elapsed and the backend did not confirm the storage dependents ("+targets+") are down; the NAS is being told to shut down anyway.")
		}
		lines = append(lines, "Time: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
	case monitor.EvRestoredCancelled:
		subject = "Power restored, shutdown cancelled"
		lines = append(lines, "Power is back before any server was told to shut down. Nothing to do.",
			"Restored at: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
		lines = append(lines, lastHB())
	case monitor.EvRestoredAfterShutdown:
		subject = "Power restored — servers were told to shut down; power them on"
		if ev.StorageReleased {
			lines = append(lines, "Power is back, but both servers were already told to shut down. Please power the servers back on.")
		} else {
			lines = append(lines, "Power is back, but Proxmox (and its VMs) were told to shut down; the NAS was not. Please power Proxmox back on.")
		}
		lines = append(lines, "Restored at: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
		lines = append(lines, lastHB())
	case monitor.EvSnoozed:
		until := "the ESP32 is back"
		if !ev.SnoozeUntil.IsZero() {
			until = fmtT(ev.SnoozeUntil)
		}
		subject = "Shutdown snoozed by you until " + until
		lines = append(lines, "You snoozed the automatic shutdown until "+until+".")
		if ev.DuringShutdown {
			if ev.StorageReleased {
				lines = append(lines, "The servers had already been told to shut down, and the snooze does not stop that; "+
					"any server you power on now will stay up while the snooze lasts.")
			} else {
				lines = append(lines, "Proxmox (and its VMs) had already been told to shut down, and the snooze does not stop that. "+
					"The NAS had not, and while snoozed it will not be. Meanwhile any server you power on now will stay up while the snooze lasts.")
			}
			lines = append(lines, "Only snooze if the power is really back: while snoozed nothing shuts down, "+
				"so if the grid is still out the servers run until the backup battery dies.")
		}
		lines = append(lines, "Snoozed at: "+fmtT(ev.At)+".")
		lines = append(lines, outageStart()...)
		lines = append(lines, overrideLine)
	default:
		subject = string(ev.Kind)
		lines = append(lines, "Event at: "+fmtT(ev.At)+".")
	}

	var hb strings.Builder
	_ = htmlTmpl.Execute(&hb, struct {
		Title string
		Lines []string
	}{subject, lines})
	return Email{
		Subject: subjectPrefix + subject,
		Text:    strings.Join(lines, "\n") + "\n",
		HTML:    hb.String(),
	}
}
