// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT
//
// Released under the MIT License, WITHOUT ANY WARRANTY. See the LICENSE
// file for the full text.

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the container image carries no timezone database
)

const version = "26.12.3"

// env reads a setting from PATCHBREECH_<name>.
// earlier is a name as it was spelled until 0.55.0, the British way, for
// the few names that are typed, sent or stored and so are still read under
// that spelling: an option, a variable, an address, a permission.
func earlier(name string) string {
	r := strings.NewReplacer("ENROLLMENT", "ENROLMENT", "enrollment", "enrolment", "ENROLL", "ENROL", "enroll", "enrol", "canceled", "cancelled")
	return r.Replace(name)
}

func env(name, def string) string {
	if v, ok := os.LookupEnv("PATCHBREECH_" + name); ok {
		return v
	}
	return def
}

func envBool(name string) bool {
	b, _ := strconv.ParseBool(env(name, "false"))
	return b
}

func envInt(name string, def int) int {
	// A bare number or a duration ("10s") are both accepted.
	v := strings.TrimSuffix(env(name, ""), "s")
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return def
}

// The heartbeat file is how "--health-check", run as a separate process by
// the container's health check, learns whether the scheduler is still alive:
// a process can sit there, up and silent, long after its timer has died.
var heartbeatPath = env("HEARTBEAT", filepath.Join(os.TempDir(), "patchbreech.heartbeat"))

// beat records the time, the state ("idle" or "running") and the next run.
func beat(state string, next time.Time) {
	tmp := heartbeatPath + ".tmp"
	line := fmt.Sprintf("%d %s %d\n", time.Now().Unix(), state, next.Unix())
	if os.WriteFile(tmp, []byte(line), 0o644) == nil {
		os.Rename(tmp, heartbeatPath)
	}
}

// healthCheck reports whether a scheduler has shown signs of life lately:
// within 90 seconds while waiting, within 15 minutes while updating, and
// never with a run that should have started and did not.
func healthCheck() error {
	b, err := os.ReadFile(heartbeatPath)
	if err != nil {
		return fmt.Errorf("no heartbeat: %w", err)
	}
	var at, next int64
	var state string
	if _, err := fmt.Sscanf(string(b), "%d %s %d", &at, &state, &next); err != nil {
		return fmt.Errorf("unreadable heartbeat: %w", err)
	}
	now := time.Now().Unix()
	limit := int64(90)
	if state == "running" {
		limit = 900
	}
	if age := now - at; age > limit {
		return fmt.Errorf("the scheduler last showed life %ds ago while %s", age, state)
	}
	if state == "idle" && now-next > 90 {
		return fmt.Errorf("a run was due %ds ago and has not started", now-next)
	}
	return nil
}

func dockerSocket() string {
	if sock := strings.TrimPrefix(os.Getenv("DOCKER_HOST"), "unix://"); sock != "" {
		return sock
	}
	return "/var/run/docker.sock"
}

// serviceStop is closed when the machine's service manager tells the
// program to stop, where that is an order and not a signal (Windows).
var serviceStop = make(chan struct{})

// untilStopped is the context a part that runs until it is stopped works
// under: ended by an interrupt, by a request to end, and by the service
// manager's order to stop.
func untilStopped() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case <-serviceStop:
			stop()
		case <-ctx.Done():
		}
	}()
	return ctx, stop
}

// main picks the role. With no command, or with flags alone, it is the
// standalone updater, so a container image needs no command to run.
func main() {
	cmd := "run"
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "run", "scan", "agent", "portal", "gateway", "version", "install", "uninstall", "service-recovery":
			cmd = os.Args[1]
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}
	switch cmd {
	case "scan":
		scanCmd()
	case "agent":
		if !asService(agentCmd) {
			agentCmd()
		}
	case "portal":
		if !asService(portalCmd) {
			portalCmd()
		}
	case "gateway":
		if !asService(gatewayCmd) {
			gatewayCmd()
		}
	case "install", "uninstall":
		installCmd(cmd == "uninstall")
	case "service-recovery":
		recoveryCmd()
	case "version":
		fmt.Println("patchbreech " + version)
	default:
		runCmd()
	}
}

// runCmd is the standalone updater: one machine, a schedule, no portal.
func runCmd() {
	var o Options
	sock := dockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	runOnce := flag.Bool("run-once", envBool("RUN_ONCE"), "check once and exit")
	schedule := flag.String("schedule", env("SCHEDULE", ""), "six-field cron expression")
	interval := flag.Int("interval", envInt("POLL_INTERVAL", 86400), "seconds between checks when no schedule is set")
	flag.BoolVar(&o.Cleanup, "cleanup", envBool("CLEANUP"), "remove the old image after an update")
	flag.BoolVar(&o.MonitorOnly, "monitor-only", envBool("MONITOR_ONLY"), "report available updates without applying them")
	flag.BoolVar(&o.NoPull, "no-pull", envBool("NO_PULL"), "never contact a registry; act only on images already on the host")
	flag.BoolVar(&o.LabelEnable, "label-enable", envBool("LABEL_ENABLE"), "only touch containers labeled enable=true")
	flag.BoolVar(&o.IncludeStopped, "include-stopped", envBool("INCLUDE_STOPPED"), "also update created and exited containers")
	flag.BoolVar(&o.IncludeRestarting, "include-restarting", envBool("INCLUDE_RESTARTING"), "also update restarting containers")
	flag.StringVar(&o.Scope, "scope", env("SCOPE", ""), "only touch containers labeled with this scope")
	flag.IntVar(&o.StopTimeout, "stop-timeout", envInt("TIMEOUT", 10), "seconds to wait for a container to stop")
	flag.IntVar(&o.Settle, "settle", envInt("SETTLE", 10), "seconds a new container without a health check must stay up before the old one is discarded")
	flag.IntVar(&o.HealthTimeout, "health-timeout", envInt("HEALTH_TIMEOUT", 300), "longest wait, in seconds, for a new container's health check")
	preflight := flag.Bool("preflight", false, "build, compare and discard the replacement of every selected container without starting it; changes nothing that runs")
	health := flag.Bool("health-check", false, "exit 0 if a running patchbreech's scheduler is alive, 1 if not")
	flag.Parse()
	o.Names = flag.Args()
	if *health {
		if err := healthCheck(); err != nil {
			fmt.Println("unhealthy: " + err.Error())
			os.Exit(1)
		}
		fmt.Println("healthy")
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	d, err := NewDocker(ctx, sock)
	if err != nil {
		logf("fatal", "Cannot reach the Docker engine at "+sock+": "+err.Error())
		os.Exit(1)
	}
	logf("info", "patchbreech "+version+", engine API "+d.ver)

	o.Progress = func() { beat("running", time.Now()) }
	if *preflight {
		checked, differing := Preflight(ctx, d, o)
		fmt.Printf("time=%q level=info msg=\"Preflight done\" Checked=%d Identical=%d Differing=%d\n",
			time.Now().Format(time.RFC3339), checked, checked-differing, differing)
		if differing > 0 {
			os.Exit(1)
		}
		return
	}
	session := func() Result {
		o.Progress()
		r := Session(ctx, d, o)
		fmt.Printf("time=%q level=info msg=\"Session done\" Failed=%d Scanned=%d Updated=%d Available=%d Skipped=%d\n",
			time.Now().Format(time.RFC3339), r.Failed, r.Scanned, r.Updated, r.Available, r.Skipped)
		return r
	}
	if *runOnce {
		if session().Failed > 0 {
			os.Exit(1)
		}
		return
	}

	next := func(t time.Time) time.Time { return t.Add(time.Duration(*interval) * time.Second) }
	if *schedule != "" {
		c, err := ParseCron(*schedule)
		if err != nil {
			logf("fatal", err.Error())
			os.Exit(1)
		}
		next = c.Next
	}
	first := true
	for {
		at := next(time.Now())
		if at.IsZero() {
			logf("fatal", "The schedule never matches a real date")
			os.Exit(1)
		}
		word := "next"
		if first {
			word, first = "first", false
		}
		logf("info", "Scheduling "+word+" run: "+at.Format("2006-01-02 15:04:05 -0700 MST"))
		// Wait in short steps against the wall clock. One long timer runs on
		// the monotonic clock, which stands still while a virtual machine is
		// suspended, and would fire late or not at all after a snapshot.
		for time.Now().Round(0).Before(at) {
			beat("idle", at)
			wait := at.Sub(time.Now().Round(0))
			if wait > 30*time.Second {
				wait = 30 * time.Second
			}
			select {
			case <-ctx.Done():
				logf("info", "Stopping on signal")
				return
			case <-time.After(wait):
			}
		}
		session()
	}
}
