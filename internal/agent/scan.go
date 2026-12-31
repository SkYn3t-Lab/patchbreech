// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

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
	"github.com/SkYn3t-Lab/patchbreech/internal/guests"
	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// nothingAsked is said of a machine none of whose software could be asked
// about. With no word of it, its empty list reads as up to date.
const nothingAsked = "patchbreech found no package manager or update tool that it knows here, so nothing was checked."

func sayNothingAsked(r *model.Report) {
	if len(r.Providers) == 0 && len(r.Errors) == 0 {
		r.Errors["updates"] = nothingAsked
	}
}

// Scan asks every provider present on this machine what is pending.
func Scan(ctx context.Context, list []updates.Provider) model.Report {
	host, _ := os.Hostname()
	r := model.Report{Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH, Agent: version.Version, Updates: []model.Update{}, Errors: map[string]string{}}
	r.RebootRequired = updates.RebootRequired()
	r.Asset, r.Software = updates.Inventory(ctx, hostos.Local{}, true)
	for _, p := range list {
		if w, ok := p.(updates.WingetProvider); ok && w.Present(ctx) {
			r.Software = w.MarkNoSource(ctx, r.Software)
		}
	}
	r.Inside = updates.InsideScan(ctx, list)
	r.Guests = guests.Seen(ctx, hostos.Local{}, guests.Local())
	for _, p := range list {
		if !p.Present(ctx) {
			continue
		}
		r.Providers = append(r.Providers, p.Name())
		found, err := updates.ScanOf(ctx, p)
		r.Updates = append(r.Updates, found...)
		if err != nil {
			r.Errors[p.Name()] = err.Error()
		}
		if l, ok := p.(updates.SoftwareLister); ok {
			r.Software = append(r.Software, l.Software(ctx)...)
		}
		if _, ok := p.(updates.WingetPeopleProvider); ok {
			r.Software = append(r.Software, updates.PeoplePrograms()...)
		}
	}
	sayNothingAsked(&r)
	return r
}

// ScanCommand prints what is pending on this machine and changes nothing.
func ScanCommand() {
	sock := hostos.DockerSocket()
	flag.StringVar(&sock, "host", sock, "path of the Docker engine socket")
	asJSON := flag.Bool("json", false, "print the report as JSON")
	proxy := flag.String("proxy", environ.Get("PROXY", ""), "gateway to ask the package repositories through, such as http://gateway.example:8481")
	refresh := flag.Bool("refresh", false, "bring the lists of what can be updated up to date first, as the agent does; it needs an administrator")
	updates.InsideFlag()
	updates.InsideUpdatesFlag()
	olderFlags(flag.CommandLine)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	list := updates.Providers(sock, updates.Options{}, *proxy)
	scan := func(ctx context.Context, list []updates.Provider) model.Report {
		if *refresh {
			updates.Lists.Keep(ctx, "", list, time.Now())
		}
		r := Scan(ctx, list)
		updates.Lists.Say(ctx, "", list, &r, time.Now())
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
func scanPrinted(ctx context.Context, list []updates.Provider, asJSON bool, scan func(context.Context, []updates.Provider) model.Report) model.Report {
	logs.ToStandardError()
	updates.TellGateway(ctx, list)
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
		updates.PrintInside(r.Inside)
	}
	return r
}
