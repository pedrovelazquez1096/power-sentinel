// Command sentinel is the Power Sentinel backend.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // so TZ works in the alpine image

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/app"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/config"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/httpapi"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/monitor"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/notify"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/probe"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/statefile"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/upsfile"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.LookupEnv, nil); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// run wires everything and blocks until ctx ends and all goroutines stopped.
// If ready is non-nil it receives the bound listen address.
func run(ctx context.Context, lookup func(string) (string, bool), ready chan<- string) error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	if time.Local != cfg.Location { // write only on change: run may be called more than once (tests)
		time.Local = cfg.Location
	}

	if err := os.MkdirAll(cfg.UPSDir, 0o755); err != nil {
		log.Warn("cannot create UPS dir", "dir", cfg.UPSDir, "err", err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.StateFile), 0o700); err != nil {
		log.Warn("cannot create state dir", "file", cfg.StateFile, "err", err)
	}

	timers := monitor.Timers{
		OutageAfter:    cfg.OutageAfter,
		ShutdownAfter:  cfg.ShutdownAfter,
		StartupGrace:   cfg.StartupGrace,
		StorageMaxWait: cfg.StorageMaxWait,
		StorageMargin:  cfg.StorageMargin,
	}
	sf := statefile.File{Path: cfg.StateFile}
	now := time.Now()
	var machine *monitor.Machine
	p, found, err := sf.Load()
	switch {
	case err != nil:
		log.Warn("state file unreadable, starting fresh", "err", err)
		machine = monitor.New(timers, now)
	case found:
		machine = monitor.Restore(timers, now, p)
		log.Info("restored state", "state", p.State, "last_heartbeat", p.LastHeartbeat, "outage_started_at", p.OutageStartedAt)
	default:
		machine = monitor.New(timers, now)
		log.Info("no saved state, starting fresh")
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	bgCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	spawn := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}

	tr := probe.NewTracker(cfg.StorageWaitsFor, 3)
	spawn(func() {
		probe.Run(bgCtx, tr, (&net.Dialer{}).DialContext, 5*time.Second, 2*time.Second)
	})

	var sender notify.Sender
	if cfg.DryRunEmail {
		sender = notify.LogSender{Log: log}
	} else {
		sender, err = notify.NewSESSender(bgCtx, cfg.AWSRegion, cfg.EmailFrom, cfg.EmailTo)
		if err != nil {
			return err
		}
	}
	disp := notify.NewDispatcher(sender, log, notify.DefaultBackoff, nil, nil)
	spawn(func() { disp.Run(bgCtx) })

	cc := notify.ComposeContext{Loc: cfg.Location, PublicURL: cfg.PublicURL, StorageTargets: cfg.StorageWaitsFor}
	svc := app.NewService(app.Deps{
		Machine: machine,
		UPS:     upsfile.NewWriter(cfg.UPSDir, time.Now),
		State:   sf,
		Mail:    disp,
		Probe:   tr,
		Compose: func(ev monitor.Event) notify.Email { return notify.Compose(ev, cc) },
		Now:     time.Now,
		Log:     log,
	})
	if found {
		svc.SaveState() // record a restore grace as used before anything else can happen
	}
	svc.RefreshUPS() // files exist before we report ready
	spawn(func() { svc.Run(bgCtx) })

	ln, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(cfg.HTTPPort)))
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           httpapi.NewHandler(svc, time.Now, log),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Info("listening", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shCancel()
	if err := srv.Shutdown(shCtx); err != nil {
		log.Warn("http shutdown", "err", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	cancel()
	return nil
}
