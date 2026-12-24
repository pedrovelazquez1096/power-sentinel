// Package config loads the backend configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Config holds every backend setting.
type Config struct {
	HTTPPort        int // 0..65535; 0 = ephemeral (tests)
	PublicURL       string
	OutageAfter     time.Duration
	ShutdownAfter   time.Duration
	StartupGrace    time.Duration
	StorageMaxWait  time.Duration
	StorageMargin   time.Duration
	StorageWaitsFor []string // "host:port"
	Location        *time.Location
	EmailFrom       string
	EmailTo         []string
	AWSRegion       string
	DryRunEmail     bool
	StateFile       string
	UPSDir          string
}

// Load reads the configuration. lookup has os.LookupEnv semantics: an unset
// or empty variable takes its default. PUBLIC_URL and STORAGE_WAITS_FOR have
// no default and are required.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, def string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}
	var c Config
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if p, err := strconv.Atoi(get("HTTP_PORT", "8080")); err != nil || p < 0 || p > 65535 {
		fail("HTTP_PORT must be an integer between 0 and 65535")
	} else {
		c.HTTPPort = p
	}

	c.PublicURL = strings.TrimRight(get("PUBLIC_URL", ""), "/")
	if c.PublicURL == "" {
		fail("PUBLIC_URL is required: the backend URL as reachable from your phone, e.g. http://192.168.1.20:8080")
	}

	dur := func(key, def string, dst *time.Duration) {
		d, err := time.ParseDuration(get(key, def))
		if err != nil || d <= 0 {
			fail("%s must be a positive duration (e.g. 30s), got %q", key, get(key, def))
			return
		}
		*dst = d
	}
	dur("OUTAGE_AFTER", "30s", &c.OutageAfter)
	dur("SHUTDOWN_AFTER", "3m", &c.ShutdownAfter)
	dur("STARTUP_GRACE", "60s", &c.StartupGrace)
	dur("STORAGE_MAX_WAIT", "3m", &c.StorageMaxWait)
	dur("STORAGE_MARGIN", "30s", &c.StorageMargin)

	// With no targets the NAS would be released StorageMargin after Proxmox
	// is told to shut down, without waiting for Proxmox to be down.
	targets := splitList(get("STORAGE_WAITS_FOR", ""))
	if len(targets) == 0 {
		fail("STORAGE_WAITS_FOR is required: host:port of your Proxmox web UI, e.g. 192.168.1.10:8006")
	}
	for _, t := range targets {
		host, port, err := net.SplitHostPort(t)
		n, perr := strconv.Atoi(port)
		if err != nil || host == "" || perr != nil || n < 1 || n > 65535 {
			fail("STORAGE_WAITS_FOR entry %q must be host:port", t)
			continue
		}
		c.StorageWaitsFor = append(c.StorageWaitsFor, t)
	}

	loc, err := time.LoadLocation(get("TZ", "UTC"))
	if err != nil {
		fail("TZ invalid: %v", err)
	}
	c.Location = loc

	dry, err := strconv.ParseBool(get("DRY_RUN_EMAIL", "false"))
	if err != nil {
		fail("DRY_RUN_EMAIL must be a boolean")
	}
	c.DryRunEmail = dry

	c.EmailFrom = get("EMAIL_FROM", "")
	c.EmailTo = splitList(get("EMAIL_TO", ""))
	c.AWSRegion = get("AWS_REGION", "")
	if !c.DryRunEmail {
		if c.EmailFrom == "" {
			fail("EMAIL_FROM is required unless DRY_RUN_EMAIL=true")
		}
		if len(c.EmailTo) == 0 {
			fail("EMAIL_TO is required unless DRY_RUN_EMAIL=true")
		}
		if c.AWSRegion == "" {
			fail("AWS_REGION is required unless DRY_RUN_EMAIL=true")
		}
	}

	c.StateFile = get("STATE_FILE", "/data/state.json")
	c.UPSDir = get("UPS_DIR", "/var/run/ups-state")

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
