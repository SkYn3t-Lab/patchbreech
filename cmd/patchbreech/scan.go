// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Report is everything one scan of one device found.
type Report struct {
	Hostname       string `json:"hostname"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Agent          string `json:"agent"`
	RebootRequired bool   `json:"reboot_required"`
	// Interval is how often, in seconds, the agent means to report.
	Interval  int      `json:"interval,omitempty"`
	Providers []string `json:"providers"`
	Updates   []Update `json:"updates"`
	// Sum, ListSum and Listless are a portal's own (portal_summary.go) and
	// no part of what an agent sends: the counts it keeps of Updates, a
	// sum of the list by which the same list is known again, and whether
	// the list has been let go, to be read from the store when wanted.
	Sum      *pendingSum `json:"sum,omitempty"`
	ListSum  string      `json:"list_sum,omitempty"`
	Listless bool        `json:"listless,omitempty"`
	// Errors names each provider that could not finish its scan, and why.
	Errors map[string]string `json:"errors,omitempty"`
	// Asset is the machine as a thing that is owned, and Software every
	// package installed on it.
	Asset    *Asset    `json:"asset,omitempty"`
	Software []Package `json:"software,omitempty"`
	// Compliance is how the machine's security settings were found to be.
	Compliance *Compliance `json:"compliance,omitempty"`
	// Log is the agent's own recent log, newest last, for the portal to show.
	Log []string `json:"log,omitempty"`
	// Targets holds the devices this agent looks after on their behalf.
	Targets []TargetReport `json:"targets,omitempty"`
	// Lists is how old the list is that each kind's updates were found in:
	// when its publisher made it, where the list says so, or else when this
	// agent last refreshed it. A kind that is not in it has no list, or it
	// is not known.
	Lists map[string]time.Time `json:"lists,omitempty"`
	// Inside is what is installed inside the running containers.
	Inside *Inside `json:"inside,omitempty"`
	// Guests is the virtual machines that run on this one.
	Guests []GuestSeen `json:"guests,omitempty"`
}

// Scan asks every provider present on this machine what is pending.
func Scan(ctx context.Context, list []Provider) Report {
	host, _ := os.Hostname()
	r := Report{Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH, Agent: version, Updates: []Update{}, Errors: map[string]string{}}
	r.RebootRequired = rebootRequired()
	r.Asset, r.Software = inventory(ctx, Local{}, true)
	for _, p := range list {
		if w, ok := p.(wingetProvider); ok && w.Present(ctx) {
			r.Software = w.markNoSource(ctx, r.Software)
		}
	}
	r.Compliance = compliance(ctx, Local{}, true)
	r.Inside = insideScan(ctx, list)
	r.Guests = guestsSeen(ctx, Local{}, localGuests())
	for _, p := range list {
		if !p.Present(ctx) {
			continue
		}
		r.Providers = append(r.Providers, p.Name())
		found, err := p.Scan(ctx)
		r.Updates = append(r.Updates, found...)
		if err != nil {
			r.Errors[p.Name()] = err.Error()
		}
		if _, ok := p.(wingetPeopleProvider); ok {
			r.Software = append(r.Software, peoplePrograms()...)
		}
	}
	return r
}

// scanCmd prints what is pending on this machine and changes nothing.
func scanCmd() {
	sock := dockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	asJSON := flag.Bool("json", false, "print the report as JSON")
	proxy := flag.String("proxy", environ.Get("PROXY", ""), "gateway to ask the package repositories through, such as http://gateway.example:8481")
	refresh := flag.Bool("refresh", false, "bring the lists of what can be updated up to date first, as the agent does; it needs an administrator")
	complianceFlag()
	insideFlag()
	insideUpdatesFlag()
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	list := providers(sock, Options{}, *proxy)
	scan := func(ctx context.Context, list []Provider) Report {
		if *refresh {
			lists.keep(ctx, "", list, time.Now())
		}
		r := Scan(ctx, list)
		lists.say(ctx, "", list, &r, time.Now())
		return r
	}
	if r := scanPrinted(ctx, list, *asJSON, scan); len(r.Errors) > 0 {
		os.Exit(1)
	}
}

// scanPrinted scans with scan and prints the report on standard output.
// Standard output is the report's alone: whatever the log writes meanwhile,
// an error from inside the scan or a word about the gateway before it,
// goes to standard error, so that a report asked for as JSON can be read
// by a program whatever happened. The log stays quiet to the end, so the
// routine lines of a scan are not written at all.
func scanPrinted(ctx context.Context, list []Provider, asJSON bool, scan func(context.Context, []Provider) Report) Report {
	logs.ToStandardError()
	tellGateway(ctx, list)
	logs.Quiet = true
	r := scan(ctx, list)

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
	} else {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "TYPE\tNAME\tCURRENT\tAVAILABLE\tNOTE")
		for _, u := range r.Updates {
			note := u.Blocked
			if u.Security {
				note = "security " + note
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", u.Provider, u.Name, u.Current, u.Target, note)
		}
		w.Flush()
		// A package whose installation did not finish is in the list, with
		// its note, and is counted as what it is and not as an update.
		unfinished := 0
		for _, u := range r.Updates {
			if u.Unfinished {
				unfinished++
			}
		}
		fmt.Printf("\n%d pending on %s; checked: %v", len(r.Updates)-unfinished, r.Hostname, r.Providers)
		if unfinished > 0 {
			fmt.Printf("; the installation of %s did not finish", text.Plural(unfinished, "package"))
		}
		if r.RebootRequired {
			fmt.Print("; a reboot is required")
		}
		fmt.Println()
		for name, msg := range r.Errors {
			fmt.Printf("%s scan incomplete: %s\n", name, msg)
		}
		printCompliance(r.Compliance)
		printInside(r.Inside)
	}
	return r
}
