// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package support says how long a system is still supported by whoever
// publishes it, and holds the rules an administrator makes about software.
package support

import (
	"fmt"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Lifecycle: is the system on a device still supported by whoever
// publishes it, and for how long.
//
// Judge answers from the table in table.go and from what the
// inventory reports about the device: the name the system gives itself,
// its version and, for Windows, the edition in its name. It answers "not
// known" for anything it cannot place exactly, and says how old the
// reading of the publisher's page is once that is old.

// The states of a verdict.
const (
	Supported = "supported" // supported, and not ending soon
	Ending    = "ending"    // supported, and ends within the days asked about
	Ended     = "ended"     // ordinary support has ended
	Rolling   = "rolling"   // a rolling system: supported while it is kept up to date
	Unknown   = "unknown"   // not known
)

// Verdict is what is known about the support of one device's system.
type Verdict struct {
	State string `json:"state"`
	// System is the system and release the verdict is about, as the
	// publisher names it. Empty when the release could not be placed.
	System string `json:"system,omitempty"`
	// Ends is the last day of ordinary support. Zero when there is none
	// to give: a rolling system, a release whose publisher has set no end
	// yet, or not known.
	Ends time.Time `json:"ends,omitempty"`
	// MonthOnly says the publisher names only the month of Ends.
	MonthOnly bool `json:"month_only,omitempty"`
	// Expected says the publisher calls the end expected: it can move.
	Expected bool `json:"expected,omitempty"`
	// Days is how many days of ordinary support are left, below zero once
	// it has ended. Only meaningful when Ends is set.
	Days int `json:"days,omitempty"`
	// Extended is the last day of the longer support the publisher offers
	// after Ends, and ExtendedName what that is. ExtendedOpen says it has
	// not run out. The device may or may not have it.
	Extended     time.Time `json:"extended,omitempty"`
	ExtendedName string    `json:"extended_name,omitempty"`
	ExtendedOpen bool      `json:"extended_open,omitempty"`
	// Source is the publisher's page and Read the day it was read. Stale
	// says that was more than lifeStaleDays ago.
	Source string    `json:"source,omitempty"`
	Read   time.Time `json:"read,omitempty"`
	Stale  bool      `json:"stale,omitempty"`
	// Text says all of it in sentences.
	Text string `json:"text"`
}

// lifeDay reads a date of the table: a day, or a month, which counts to
// its last day. The second result says it was a month.
func lifeDay(s string) (time.Time, bool, error) {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, false, nil
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%q is neither a day nor a month", s)
	}
	return t.AddDate(0, 1, -1), true, nil
}

// lifeDate strips the time of day, so that days can be counted.
func lifeDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// lifeDaysBetween counts the days from one day to another.
func lifeDaysBetween(from, to time.Time) int {
	return int(lifeDate(to).Sub(lifeDate(from)).Hours() / 24)
}

// Say writes a day the way a person reads it: "31 May 2029", or
// "September 2026" when only the month is known.
func Say(t time.Time, monthOnly bool) string {
	if monthOnly {
		return t.Format("January 2006")
	}
	return t.Format("2 January 2006")
}

// lifeOn puts the right word before a date: "on 31 May 2029", "in
// September 2026".
func lifeOn(t time.Time, monthOnly bool) string {
	if monthOnly {
		return "in " + Say(t, true)
	}
	return "on " + Say(t, false)
}

// lifeDaysWord says a number of days: "1 day", "12 days".
func lifeDaysWord(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// lifeKey is the first parts dotted parts of a version: "3.20.10" with 2
// is "3.20". A version with fewer parts is returned whole. It is empty for
// anything that is not numbers joined by dots, which names no release.
func lifeKey(version string, parts int) string {
	f := strings.Split(strings.TrimSpace(version), ".")
	for _, p := range f {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return ""
		}
	}
	if len(f) > parts {
		f = f[:parts]
	}
	return strings.Join(f, ".")
}

// Judge judges the system of one device on the day given. A release
// whose ordinary support ends within warnDays is "ending".
func Judge(a *model.Asset, today time.Time, warnDays int) Verdict {
	if a == nil || (a.SystemID == "" && a.System == "") {
		return Verdict{State: Unknown, Text: "Not known: the device has not reported which system it runs."}
	}
	id := strings.ToLower(strings.TrimSpace(a.SystemID))
	if id == "windows" {
		return lifeWindowsVerdict(a, today, warnDays)
	}
	if id == "chromeos" {
		return lifeChromebook(a, today, warnDays)
	}
	shown := strings.TrimSpace(a.System)
	if shown == "" {
		shown = strings.TrimSpace(id + " " + a.Version)
	}
	for i := range lifeSystems {
		s := &lifeSystems[i]
		if s.ID != id {
			continue
		}
		if s.Rolling {
			v := Verdict{State: Rolling, System: s.Name, Source: s.Source,
				Text: s.Name + " is a rolling system with no releases to run out: it is supported for as long as its updates are installed."}
			return lifeAge(v, s.Read, today)
		}
		key := lifeKey(a.Version, s.Parts)
		for _, r := range s.Releases {
			if key != "" && r.Release == key {
				return lifeJudge(s.Name+" "+r.Name, r.Ends, r.Expected, r.Extended, s.ExtendedName, s.Note, s.Source, s.Read, today, warnDays)
			}
		}
		v := Verdict{State: Unknown, Source: s.Source,
			Text: "Not known: " + shown + " is not a release of " + s.Name + " in the list of end dates this version of patchbreech carries. See " + s.Source + "."}
		return lifeAge(v, s.Read, today)
	}
	return Verdict{State: Unknown,
		Text: "Not known: this version of patchbreech carries no end dates for " + shown + "."}
}

// lifeWindowsVerdict places a Windows device by its build and edition.
func lifeWindowsVerdict(a *model.Asset, today time.Time, warnDays int) Verdict {
	shown := strings.TrimSpace(a.System)
	if shown == "" {
		shown = "Windows " + a.Version
	}
	unknown := func(why string) Verdict {
		return lifeAge(Verdict{State: Unknown, Source: lifeWindowsSource,
			Text: "Not known: " + why + " See " + lifeWindowsSource + "."}, lifeWindowsRead, today)
	}
	f := strings.Split(strings.TrimSpace(a.Version), ".")
	if len(f) < 3 || f[0] != "10" || f[1] != "0" || f[2] == "" || strings.Trim(f[2], "0123456789") != "" {
		return unknown(shown + " did not report a build that names a release of Windows.")
	}
	product, editions := lifeWindowsEdition(a.System)
	if product == "" {
		return unknown("the name " + shown + " does not say which edition of Windows this is, and editions end on different days.")
	}
	for _, r := range lifeWindows {
		if r.Build == f[2] && r.Product == product && r.Editions == editions {
			source := lifeWindowsSource
			switch product {
			case "Windows 10":
				source = lifeWindows10Source
			case "Windows Server":
				source = lifeWindowsServerSource
			case "Hyper-V Server":
				source = lifeHyperVSource
			}
			return lifeJudge(r.Name, r.Ends, false, "", "", r.Note, source, lifeWindowsRead, today, warnDays)
		}
	}
	return unknown(shown + ", build " + f[2] + ", is not in the list of end dates this version of patchbreech carries.")
}

// lifeWindowsEdition reads the product and the group of editions out of
// the name Windows gives itself, such as "Microsoft Windows 11 Pro". Both
// are empty when the name does not settle them.
func lifeWindowsEdition(name string) (product, editions string) {
	words := strings.Fields(name)
	has := func(w string) bool {
		for _, x := range words {
			if strings.EqualFold(x, w) {
				return true
			}
		}
		return false
	}
	if !has("Windows") {
		if has("Hyper-V") && has("Server") {
			return "Hyper-V Server", "hyper-v"
		}
		return "", ""
	}
	if has("Server") {
		return "Windows Server", "server"
	}
	switch {
	case has("11"):
		product = "Windows 11"
	case has("10"):
		product = "Windows 10"
	default:
		return "", ""
	}
	switch {
	case has("LTSC") || has("LTSB"):
		if !has("Enterprise") {
			return "", ""
		}
		if has("IoT") {
			return product, "iot-ltsc"
		}
		return product, "ltsc"
	case has("IoT"):
		// Not every version of Windows is supported on the IoT editions
		// outside long-term servicing, so they are left unplaced.
		return "", ""
	case has("Enterprise"):
		return product, "enterprise"
	case has("Pro"):
		// Pro, Pro Education and Pro for Workstations end with Home.
		return product, "home"
	case has("Education"):
		return product, "enterprise"
	case has("Home"):
		return product, "home"
	}
	return "", ""
}

// lifeJudge turns one row of a table into a verdict for the day given.
func lifeJudge(name, ends string, expected bool, extended, extendedName, note, source, read string, today time.Time, warnDays int) Verdict {
	v := Verdict{System: name, Source: source}
	if ends == "" {
		v.State = Supported
		v.Text = name + " is supported, and its publisher has not yet said when that ends."
		if note != "" {
			v.Text += " " + note
		}
		v = lifeAge(v, read, today)
		if v.Stale {
			// Supported with no end is only true on the day it was read.
			v.State = Unknown
			v.Text = "Not known: " + name + " was supported with no end set when its publisher's page was read on " +
				Say(v.Read, false) + ", which is too long ago to answer from. See " + source + "."
		}
		return v
	}
	end, monthOnly, err := lifeDay(ends)
	if err != nil {
		return Verdict{State: Unknown, Text: "Not known: the end date patchbreech carries for " + name + " cannot be read."}
	}
	v.Ends, v.MonthOnly, v.Expected = end, monthOnly, expected
	v.Days = lifeDaysBetween(today, end)
	if extended != "" {
		if x, _, err := lifeDay(extended); err == nil {
			v.Extended, v.ExtendedName = x, extendedName
			v.ExtendedOpen = lifeDaysBetween(today, x) >= 0
		}
	}
	switch {
	case v.Days < 0:
		v.State = Ended
		v.Text = "Support for " + name + " ended " + lifeOn(end, monthOnly) + "."
		if monthOnly {
			v.Text = "Support for " + name + " ended " + lifeOn(end, true) + "; its publisher names only the month."
		}
	case v.Days <= warnDays:
		v.State = Ending
		left := "in " + lifeDaysWord(v.Days)
		if v.Days == 0 {
			left = "today"
		}
		v.Text = "Support for " + name + " ends " + left + ", " + lifeOn(end, monthOnly) + "."
	default:
		v.State = Supported
		v.Text = name + " is supported until " + Say(end, monthOnly) + "."
	}
	if expected && v.Days >= 0 {
		v.Text += " Its publisher calls that date expected, so it can move."
	}
	if !v.Extended.IsZero() {
		switch {
		case v.ExtendedOpen && v.State == Ended:
			v.Text += " Its publisher still offers " + extendedName + ", until " + Say(v.Extended, false) + "; whether this device has it is not known here."
		case v.ExtendedOpen:
			v.Text += " After that its publisher offers " + extendedName + ", until " + Say(v.Extended, false) + "."
		default:
			v.Text += " The longer support its publisher offered (" + extendedName + ") ended on " + Say(v.Extended, false) + "."
		}
	}
	if note != "" {
		v.Text += " " + note
	}
	return lifeAge(v, read, today)
}

// lifeAge records when the publisher's page was read and, once that is
// too long ago, says so in the verdict.
func lifeAge(v Verdict, read string, today time.Time) Verdict {
	t, err := time.Parse("2006-01-02", read)
	if err != nil {
		v.Stale = true
		v.Text += " When this was read from the publisher is not recorded, so check it there."
		return v
	}
	v.Read = t
	if age := lifeDaysBetween(t, today); age > lifeStaleDays {
		v.Stale = true
		v.Text += fmt.Sprintf(" This was read from the publisher on %s, %d days ago, and may have changed since: a newer version of patchbreech carries a newer reading.", Say(t, false), age)
	}
	return v
}

// TableRead is the day of the oldest reading in the table, for a page
// to show beside the verdicts.
func TableRead() time.Time {
	oldest, _ := time.Parse("2006-01-02", lifeWindowsRead)
	for _, s := range lifeSystems {
		if t, err := time.Parse("2006-01-02", s.Read); err == nil && t.Before(oldest) {
			oldest = t
		}
	}
	return oldest
}

// TableStale says whether any reading in the table is old on the day
// given.
func TableStale(today time.Time) bool {
	return lifeDaysBetween(TableRead(), today) > lifeStaleDays
}

// A Chromebook's end is its own: Google's Directory API gives each device's
// autoUpdateThrough, which the agent writes into the system's name.
const lifeChromeSource = "https://developers.google.com/workspace/admin/directory/reference/rest/v1/chromeosdevices"

func lifeChromebook(a *model.Asset, today time.Time, warnDays int) Verdict {
	_, ends, found := strings.Cut(a.System, "updates from Google until ")
	if _, _, err := lifeDay(ends); !found || err != nil {
		return Verdict{State: Unknown, Source: lifeChromeSource,
			Text: "Not known: the management service did not say until when Google updates this Chromebook."}
	}
	return lifeJudge("This Chromebook's ChromeOS", ends, false, "", "", "", lifeChromeSource, today.Format("2006-01-02"), today, warnDays)
}
