// Command nut-supervisor is PID 1 of the NUT container: it renders the NUT
// config, runs one dummy-ups driver per virtual UPS plus upsd, and stops
// serving a UPS whose state file the backend has stopped refreshing.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/nutsup"
	"github.com/pedrovelazquez1096/power-sentinel/backend/internal/upsfile"
)

const (
	confDir   = "/etc/nut"
	stateDir  = "/var/run/nut"
	upsdBin   = "/usr/sbin/upsd"
	driverBin = "/usr/lib/nut/dummy-ups"

	tickEvery = 2 * time.Second
	stopGrace = 5 * time.Second // watchdog stop of a driver
	// exitGrace bounds shutdown (signal or upsd death): SIGTERM, then SIGKILL
	// after 3 s, well inside Docker's default 10 s stop timeout.
	exitGrace = 3 * time.Second
)

var log = slog.New(slog.NewJSONHandler(os.Stdout, nil))

func main() { os.Exit(run()) }

// driver is one virtual UPS; child is nil while its driver is not running.
type driver struct {
	name  string
	path  string
	child *nutsup.Child
}

func run() int {
	cfg, err := nutsup.LoadConfig(os.LookupEnv)
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	if err := prepare(cfg); err != nil {
		log.Error("prepare", "err", err)
		return 1
	}

	ctx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	reaper := nutsup.NewReaper(func(pid int, ws syscall.WaitStatus) {
		log.Info("reaped orphan", "pid", pid, "status", describe(ws))
	})
	reapCtx, stopReaper := context.WithCancel(context.Background())
	defer stopReaper()
	go reaper.Run(reapCtx)

	drivers := []*driver{
		{name: upsfile.UPSCompute, path: filepath.Join(cfg.UPSDir, upsfile.UPSCompute+".dev")},
		{name: upsfile.UPSStorage, path: filepath.Join(cfg.UPSDir, upsfile.UPSStorage+".dev")},
	}
	for _, d := range drivers {
		supervise(ctx, reaper, d, cfg.StaleAfter)
	}

	upsd, err := reaper.Start("upsd", command(upsdBin, "-F"))
	if err != nil {
		log.Error("start upsd", "err", err)
		stopAll(drivers, nil)
		return 1
	}
	log.Info("started upsd", "pid", upsd.Pid())

	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Info("signal received, stopping")
			stopAll(drivers, upsd)
			return 0
		case <-upsd.Done():
			log.Error("upsd exited", "status", describe(upsd.Status()))
			stopAll(drivers, nil)
			return 1
		case <-tick.C:
			// A signal interrupts a watchdog stop in progress (supervise
			// returns early), and the next iteration handles it.
			for _, d := range drivers {
				if ctx.Err() != nil {
					break
				}
				supervise(ctx, reaper, d, cfg.StaleAfter)
			}
		}
	}
}

// supervise applies nutsup.Decide to one driver. A watchdog stop returns
// early when ctx (the shutdown signal) ends, leaving the driver to stopAll.
func supervise(ctx context.Context, r *nutsup.Reaper, d *driver, staleAfter time.Duration) {
	if d.child != nil && d.child.Exited() {
		log.Warn("driver exited", "ups", d.name, "status", describe(d.child.Status()))
		d.child = nil
	}
	exists, age, statErr := fileAge(d.path)
	switch nutsup.Decide(d.child != nil, exists, age, staleAfter) {
	case nutsup.Stop:
		log.Warn("stopping driver: state file stale, missing or dated in the future",
			"ups", d.name, "exists", exists, "age", age.String(), "stale_after", staleAfter.String(), "stat_err", errString(statErr))
		if !d.child.Stop(ctx, stopGrace) {
			log.Info("driver stop interrupted by shutdown", "ups", d.name)
			return
		}
		log.Info("driver stopped", "ups", d.name, "status", describe(d.child.Status()))
		d.child = nil
	case nutsup.Start:
		c, err := r.Start("dummy-ups "+d.name, command(driverBin, "-a", d.name, "-F"))
		if err != nil {
			log.Error("start driver", "ups", d.name, "err", err)
			return
		}
		d.child = c
		log.Info("started driver", "ups", d.name, "pid", c.Pid(), "age", age.String())
	}
}

// fileAge stats path; any stat error counts as a missing file. The age is
// negative when the mtime is in the future (nutsup.Decide judges how far).
func fileAge(path string) (exists bool, age time.Duration, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return false, 0, err
	}
	return true, time.Since(fi.ModTime()), nil
}

// stopAll stops the drivers and upsd (if non-nil) in parallel, so shutdown
// takes at most exitGrace plus the SIGKILL.
func stopAll(drivers []*driver, upsd *nutsup.Child) {
	var wg sync.WaitGroup
	stop := func(c *nutsup.Child) {
		wg.Add(1)
		go func() { defer wg.Done(); c.Stop(context.Background(), exitGrace) }()
	}
	for _, d := range drivers {
		if d.child != nil {
			stop(d.child)
		}
	}
	if upsd != nil {
		stop(upsd)
	}
	wg.Wait()
}

// command builds a child that logs to our stdout/stderr and does not inherit
// our environment (it holds NUT_PASSWORD).
func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	return cmd
}

// prepare writes ups.conf and upsd.users, fixes config ownership and creates the state
// directories and missing UPS state files.
func prepare(cfg nutsup.Config) error {
	users, err := nutsup.RenderUsers(cfg.User, cfg.Password)
	if err != nil {
		return err
	}
	upsConf, err := nutsup.RenderUPSConf(cfg.UPSDir)
	if err != nil {
		return err
	}
	uid, gid, err := nutIDs()
	if err != nil {
		return err
	}
	usersPath := filepath.Join(confDir, "upsd.users")
	for path, content := range map[string]string{filepath.Join(confDir, "ups.conf"): upsConf, usersPath: users} {
		if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	confs, err := filepath.Glob(filepath.Join(confDir, "*.conf"))
	if err != nil {
		return err
	}
	for _, p := range append(confs, usersPath) {
		if err := os.Chown(p, 0, gid); err != nil {
			return fmt.Errorf("chown %s: %w", p, err)
		}
		if err := os.Chmod(p, 0o640); err != nil {
			return fmt.Errorf("chmod %s: %w", p, err)
		}
	}

	if err := os.MkdirAll(stateDir, 0o770); err != nil {
		return fmt.Errorf("mkdir %s: %w", stateDir, err)
	}
	if err := os.Chown(stateDir, uid, gid); err != nil {
		return fmt.Errorf("chown %s: %w", stateDir, err)
	}
	if err := os.Chmod(stateDir, 0o770); err != nil {
		return fmt.Errorf("chmod %s: %w", stateDir, err)
	}

	if err := os.MkdirAll(cfg.UPSDir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", cfg.UPSDir, err)
	}
	for _, name := range []string{upsfile.UPSCompute, upsfile.UPSStorage} {
		created, err := nutsup.EnsureStateFile(cfg.UPSDir, name)
		if err != nil {
			return err
		}
		if created {
			log.Info("wrote default OL state file", "ups", name)
		}
	}
	return nil
}

func nutIDs() (uid, gid int, err error) {
	u, err := user.Lookup("nut")
	if err != nil {
		return 0, 0, fmt.Errorf("lookup user nut: %w", err)
	}
	g, err := user.LookupGroup("nut")
	if err != nil {
		return 0, 0, fmt.Errorf("lookup group nut: %w", err)
	}
	if uid, err = strconv.Atoi(u.Uid); err != nil {
		return 0, 0, fmt.Errorf("user nut uid %q: %w", u.Uid, err)
	}
	if gid, err = strconv.Atoi(g.Gid); err != nil {
		return 0, 0, fmt.Errorf("group nut gid %q: %w", g.Gid, err)
	}
	return uid, gid, nil
}

func describe(ws syscall.WaitStatus) string {
	switch {
	case ws.Exited():
		return "exit " + strconv.Itoa(ws.ExitStatus())
	case ws.Signaled():
		return "signal " + ws.Signal().String()
	}
	return fmt.Sprintf("wait status %#x", uint32(ws))
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
