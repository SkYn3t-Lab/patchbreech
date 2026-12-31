// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
//
// Released under the patchbreech License 1.0, WITHOUT ANY WARRANTY. See
// the LICENSE file for the full text.

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"
	_ "time/tzdata" // the container image carries no timezone database

	"github.com/SkYn3t-Lab/patchbreech/internal/agent"
	"github.com/SkYn3t-Lab/patchbreech/internal/complete"
	"github.com/SkYn3t-Lab/patchbreech/internal/cron"
	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/gateway"
	"github.com/SkYn3t-Lab/patchbreech/internal/home"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/mcp"
	"github.com/SkYn3t-Lab/patchbreech/internal/portal"
	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/tell"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// helpWords is what "patchbreech help" prints.
const helpWords = `patchbreech keeps a machine's software up to date.

  patchbreech home       this computer by itself, with a window: "patchbreech home help"
  patchbreech install    installs a part as a service: install home, agent, gateway or portal
  patchbreech uninstall  takes such a part off again
  patchbreech scan       prints what is out of date on this machine and changes nothing
  patchbreech agent      reports to a portal and carries out its work
  patchbreech portal     the portal that many machines report to
  patchbreech gateway    a proxy that agents reach the portal and their package sources through
  patchbreech api        a portal through its API, from a terminal or a script: "patchbreech api help"
  patchbreech mcp        the portal's tools for an AI assistant
  patchbreech run        updates this machine's containers on a schedule, with no portal;
                         patchbreech with no such word does the same, and takes any
                         other word for the name of a container
  patchbreech completion makes the Tab key finish these words in a shell: bash, zsh, fish or powershell
  patchbreech version    the version

Each part takes --help for its options.
`

// main picks the role. With no command, or with flags alone, it is the
// standalone updater, so a container image needs no command to run.
func main() {
	hostos.LeaveModulesOfPowerShell7()
	hostos.CompletePath()
	cmd := "run"
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "help", "--help", "-help", "-h":
			// Without this the word was a container's name to the updater below.
			fmt.Print(helpWords)
			return
		case "run", "scan", "agent", "portal", "gateway", "home", "api", "mcp", "completion", "version", "install", "uninstall", "service-recovery", "service-removed":
			cmd = os.Args[1]
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}
	switch cmd {
	case "scan":
		agent.ScanCommand()
	case "agent":
		if !services.AsService(agent.Command) {
			agent.Command()
		}
	case "portal":
		portal.Assistants = mcp.Answer
		if !services.AsService(portal.Command) {
			portal.Command()
		}
	case "gateway":
		if !services.AsService(gateway.Command) {
			gateway.Command()
		}
	case "home":
		if home.Helps(os.Args) {
			fmt.Print(home.HelpWords())
		} else if home.Opens(os.Args) {
			os.Args = append(os.Args[:1], os.Args[2:]...)
			home.OpenCommand()
		} else if home.UninstallsHere(os.Args) {
			home.UninstallerCommand(os.Args)
		} else if home.ShowsIcon(os.Args) {
			os.Args = append(os.Args[:1], os.Args[2:]...)
			home.IconCommand()
		} else if home.ServesTools(os.Args) {
			os.Args = append(os.Args[:1], os.Args[2:]...)
			home.McpCommand()
		} else if home.Asks(os.Args) {
			what := os.Args[1]
			os.Args = append(os.Args[:1], os.Args[2:]...)
			home.AskCommand(what)
		} else if !services.AsService(home.Command) {
			home.Command()
		}
	case "api":
		mcp.ApiCommand()
	case "mcp":
		mcp.Command()
	case "install", "uninstall":
		services.InstallCmd(cmd == "uninstall")
	case "service-recovery":
		services.RecoveryCmd()
	case "service-removed":
		services.RemovedCmd()
	case "completion":
		os.Exit(complete.Run(typed(), os.Args[1:], os.Stdout, os.Stderr))
	case "version":
		fmt.Println("patchbreech " + version.Version)
	default:
		runCmd()
	}
}

// typed is every word that may follow "patchbreech", for the Tab key.
func typed() complete.Command {
	parts := []complete.Command{{Name: "home"}, {Name: "agent"}, {Name: "gateway"}, {Name: "portal"}}
	return complete.Command{Name: "patchbreech", Then: []complete.Command{home.Typed(), {Name: "install", Then: parts}, {Name: "uninstall", Then: parts},
		{Name: "scan"}, {Name: "agent"}, {Name: "portal"}, {Name: "gateway"}, mcp.Typed(), {Name: "mcp"}, {Name: "run"},
		{Name: "completion", Words: complete.Shells}, {Name: "version"}, {Name: "help"}}}
}

// runCmd is the standalone updater: one machine, a schedule, no portal.
func runCmd() {
	var o updates.Options
	engines := engineFlags()
	runOnce := flag.Bool("run-once", environ.Bool("RUN_ONCE"), "check once and exit")
	schedule := flag.String("schedule", environ.Get("SCHEDULE", ""), "six-field cron expression")
	interval := flag.Int("interval", environ.Int("POLL_INTERVAL", 86400), "seconds between checks when no schedule is set")
	flag.BoolVar(&o.Cleanup, "cleanup", environ.Bool("CLEANUP"), "remove the old image after an update")
	flag.BoolVar(&o.MonitorOnly, "monitor-only", environ.Bool("MONITOR_ONLY"), "report available updates without applying them")
	flag.BoolVar(&o.NoPull, "no-pull", environ.Bool("NO_PULL"), "never contact a registry; act only on images already on the host")
	flag.BoolVar(&o.LabelEnable, "label-enable", environ.Bool("LABEL_ENABLE"), "only touch containers labeled enable=true")
	flag.BoolVar(&o.IncludeStopped, "include-stopped", environ.Bool("INCLUDE_STOPPED"), "also update created and exited containers")
	flag.BoolVar(&o.IncludeRestarting, "include-restarting", environ.Bool("INCLUDE_RESTARTING"), "also update restarting containers")
	flag.StringVar(&o.Scope, "scope", environ.Get("SCOPE", ""), "only touch containers labeled with this scope; none, or nothing, for those without one")
	flag.BoolVar(&o.LabelDecides, "label-take-precedence", environ.Bool("LABEL_TAKE_PRECEDENCE"), "let a container's labels monitor-only and no-pull win over the options of the same name")
	not := flag.String("disable-containers", environ.Get("DISABLE_CONTAINERS", ""), "never touch these containers: names or patterns, separated by commas or spaces")
	labeled := flag.String("enable-containers-by-label", environ.Get("ENABLE_CONTAINERS_BY_LABEL", ""), "only touch containers with one of these labels, each name=value or name")
	notLabeled := flag.String("disable-containers-by-label", environ.Get("DISABLE_CONTAINERS_BY_LABEL", ""), "never touch containers with one of these labels")
	images := flag.String("monitor-image-names", environ.Get("MONITOR_IMAGE_NAMES", ""), "only touch containers of these images: names with their tag, or patterns")
	notImages := flag.String("skip-image-names", environ.Get("SKIP_IMAGE_NAMES", ""), "never touch containers of these images")
	flag.BoolVar(&o.NoRestart, "no-restart", environ.Bool("NO_RESTART"), "make the new container and leave starting it to something else")
	flag.BoolVar(&o.ReviveStopped, "revive-stopped", environ.Bool("REVIVE_STOPPED"), "start a stopped container that was updated; needs --include-stopped")
	flag.BoolVar(&o.RemoveVolumes, "remove-volumes", environ.Bool("REMOVE_VOLUMES"), "delete a container's unnamed volumes with it, and what is in them, instead of carrying them over")
	flag.StringVar(&o.HostBefore, "host-pre-update", environ.Get("HOST_PRE_UPDATE", ""), "a program of this machine to run before a container is updated; status 75 puts the update off, any other failure cancels it")
	flag.StringVar(&o.HostAfter, "host-post-update", environ.Get("HOST_POST_UPDATE", ""), "a program of this machine to run after a container was updated")
	replace := flag.String("replace-container", "", "replace this one container by the image its name leads to now, and exit; what patchbreech starts to update its own container")
	flag.IntVar(&o.StopTimeout, "stop-timeout", environ.Int("TIMEOUT", 10), "seconds to wait for a container to stop")
	flag.IntVar(&o.Settle, "settle", environ.Int("SETTLE", 10), "seconds a new container without a health check must stay up before the old one is discarded")
	flag.IntVar(&o.HealthTimeout, "health-timeout", environ.Int("HEALTH_TIMEOUT", 300), "longest wait, in seconds, for a new container's health check")
	settings := reachFlags()
	preflight := flag.Bool("preflight", false, "build, compare and discard the replacement of every selected container without starting it; changes nothing that runs")
	health := flag.Bool("health-check", false, "exit 0 if a running patchbreech's scheduler is alive, 1 if not")
	telling, api := tell.Flags(), servingFlags()
	atStart := flag.Bool("run-at-start", environ.Bool("RUN_AT_START"), "check once as soon as it starts, and then on the schedule")
	flag.Parse()
	for _, p := range []struct {
		to   *[]*regexp.Regexp
		from []string
	}{{&o.Like, flag.Args()}, {&o.NotLike, []string{*not}}, {&o.Images, []string{*images}}, {&o.NotImages, []string{*notImages}}} {
		var err error
		if *p.to, err = updates.Patterns(p.from...); err != nil {
			logs.Logf("fatal", err.Error())
			os.Exit(2)
		}
	}
	o.Labeled, o.NotLabeled = updates.Labels(*labeled), updates.Labels(*notLabeled)
	if o.ReviveStopped && !o.IncludeStopped {
		logs.Logf("fatal", "--revive-stopped starts stopped containers after their update, and without --include-stopped none is updated: give both")
		os.Exit(2)
	}
	// One that runs once ends by itself, and is not there to be replaced.
	o.Self = !*runOnce
	if *health {
		if err := hostos.HealthCheck(); err != nil {
			fmt.Println("unhealthy: " + err.Error())
			os.Exit(1)
		}
		fmt.Println("healthy")
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	notify, err := telling()
	if err != nil {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	list, err := settings.apply(&o, engines)
	if err != nil {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	logs.Logf("info", "patchbreech "+version.Version)
	// A single engine that cannot be reached ends the program. With several,
	// one that is away does not keep the others from being looked after.
	for _, e := range list {
		if err := e.connect(ctx); err != nil && len(list) == 1 {
			logs.Logf("fatal", "Cannot reach "+e.what()+": "+err.Error())
			os.Exit(1)
		}
	}

	if *replace != "" {
		if list[0].d == nil {
			logs.Logf("fatal", "--replace-container is for a container of a Docker engine")
			os.Exit(2)
		}
		if err := updates.ReplaceOne(ctx, list[0].d, *replace, o); err != nil {
			logs.Logf("error", "Could not replace the container: "+err.Error())
			os.Exit(1)
		}
		return
	}
	o.Progress = func() { hostos.Beat("running", time.Now()) }
	if *preflight {
		checked, differing, lost := 0, 0, 0
		for _, e := range list {
			if err := e.connect(ctx); err != nil {
				logs.Logf("error", "Cannot reach the engine "+e.name+": "+err.Error())
				lost++
				continue
			}
			if e.d == nil {
				logs.Logf("info", "Preflight is for Docker and Podman engines; "+e.address+" is left out")
				continue
			}
			c, n := updates.Preflight(ctx, e.d, o)
			checked, differing = checked+c, differing+n
		}
		fmt.Printf("time=%q level=info msg=\"Preflight done\" Checked=%d Identical=%d Differing=%d\n",
			time.Now().Format(time.RFC3339), checked, checked-differing, differing)
		if differing > 0 || lost > 0 {
			os.Exit(1)
		}
		return
	}
	session := func() updates.Result {
		r, _ := round(ctx, list, o, notify, false)
		return r
	}
	if *runOnce && (api.at != "" || api.noSchedule) {
		logs.Logf("fatal", "--run-once ends after one run, and --api-listen and --no-schedule are for one that keeps running: give one or the other")
		os.Exit(2)
	}
	if *runOnce {
		if session().Failed > 0 {
			os.Exit(1)
		}
		return
	}

	next := func(t time.Time) time.Time { return t.Add(time.Duration(*interval) * time.Second) }
	if *schedule != "" {
		c, err := cron.Parse(*schedule)
		if err != nil {
			logs.Logf("fatal", err.Error())
			os.Exit(1)
		}
		next = c.Next
	}
	if api.noSchedule {
		// Nothing is ever due; the wait below still shows that it is alive.
		next = func(t time.Time) time.Time { return t.Add(time.Hour) }
	}
	server, err := api.serve(ctx, list, o, notify, map[string]any{
		"version": version.Version, "schedule": *schedule, "interval": *interval, "no_schedule": api.noSchedule, "scope": o.Scope,
		"monitor_only": o.MonitorOnly, "no_pull": o.NoPull, "no_restart": o.NoRestart, "cleanup": o.Cleanup, "remove_volumes": o.RemoveVolumes,
		"label_enable": o.LabelEnable, "label_take_precedence": o.LabelDecides, "include_stopped": o.IncludeStopped,
		"include_restarting": o.IncludeRestarting, "revive_stopped": o.ReviveStopped, "stop_timeout": o.StopTimeout, "containers": o.Names,
	})
	if err != nil {
		logs.Logf("fatal", err.Error())
		os.Exit(1)
	}
	if server != nil {
		session = func() updates.Result {
			r, _ := server.Scheduled(ctx)
			return r.Result
		}
		logs.Logf("info", "Answering HTTP requests on "+api.at)
	}
	if *atStart {
		session()
	}
	if at := next(time.Now()); !at.IsZero() && !api.noSchedule {
		notify.Started(ctx, version.Version, at.Format("2006-01-02 15:04 MST"))
	}
	first := true
	for {
		at := next(time.Now())
		if at.IsZero() {
			logs.Logf("fatal", "The schedule never matches a real date")
			os.Exit(1)
		}
		word := "next"
		if first {
			word, first = "first", false
		}
		if !api.noSchedule {
			logs.Logf("info", "Scheduling "+word+" run: "+at.Format("2006-01-02 15:04:05 -0700 MST"))
		}
		// Wait in short steps against the wall clock. One long timer runs on
		// the monotonic clock, which stands still while a virtual machine is
		// suspended, and would fire late or not at all after a snapshot.
		for time.Now().Round(0).Before(at) {
			hostos.Beat("idle", at)
			wait := at.Sub(time.Now().Round(0))
			if wait > 30*time.Second {
				wait = 30 * time.Second
			}
			select {
			case <-ctx.Done():
				logs.Logf("info", "Stopping on signal")
				return
			case <-time.After(wait):
			}
		}
		if !api.noSchedule {
			session()
		}
	}
}
