// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/services"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
	"github.com/SkYn3t-Lab/patchbreech/internal/window"
)

// Shows is the icon a state is shown by, beside the clock and on the
// browser's tab, and what it says in words. nil is a service that does not
// answer. The page's own function tab() does the same.
func Shows(s *State) (icon, words string) {
	if s == nil {
		return "off", "patchbreech does not answer"
	}
	n, worst := 0, 0
	for _, u := range s.Updates {
		if u.Way != "excluded" && !u.Skipped && u.Blocked == "" && u.To != "" {
			n++
			worst = max(worst, u.Grade)
		}
	}
	available := fmt.Sprintf("%d updates available", n)
	if n == 1 {
		available = "1 update available"
	}
	switch {
	case s.Work != nil && !s.Work.Done:
		over, together := 0, 0
		title := ""
		for _, k := range s.Work.Keys {
			switch s.Work.State[k] {
			case "pending":
			case "installing":
				together++
				for _, u := range s.Work.Of {
					if u.Key == k {
						title = " " + u.Title
					}
				}
			default:
				over++
			}
		}
		if together > 1 {
			return "work", fmt.Sprintf("Installing %d updates together", together)
		}
		return "work", fmt.Sprintf("Installing%s, %d of %d", title, min(over+1, len(s.Work.Keys)), len(s.Work.Keys))
	case s.Removal != nil && s.Removal.Step == "desk":
		return "work", "The uninstaller of " + s.Removing + " waits for your answer"
	case s.Removal != nil && s.Removal.Why == "uninstall":
		return "work", "Uninstalling " + s.Removing
	case s.Removal != nil:
		return "work", "Installing " + s.Removing
	case s.Looking:
		return "work", "Checking for updates"
	case s.Restart:
		return "restart", "A restart is required to finish installing"
	case worst == 3 && n == 1:
		return "critical", available + " for a critical vulnerability"
	case worst == 3:
		return "critical", available + ", at least one for a critical vulnerability"
	case worst == 2 && n == 1:
		return "security", "1 security update available"
	case worst == 2:
		return "security", available + ", with security updates"
	case n > 0:
		return "update", available
	case s.Looked.IsZero():
		return "calm", "Not checked for updates yet"
	}
	return "calm", "This computer is up to date"
}

const turns = 8 // pictures of the thread going around the fox

// engage tells the service, which has no screen, what the person here is in
// the middle of: at once when that changes, and again each minute while it
// lasts.
func engage(folder string, port int) {
	if !window.Moments {
		return
	}
	var in *asker
	before, at := "", time.Time{}
	for ; ; time.Sleep(5 * time.Second) {
		now := []string{}
		if window.FullScreen() {
			now = append(now, "screen")
		}
		if window.Microphone() {
			now = append(now, "microphone")
		}
		said := strings.Join(now, " ")
		if said == before && (said == "" || time.Since(at) < time.Minute) {
			continue
		}
		if in == nil {
			var err error
			if in, err = enter(folder, port); err != nil {
				in = nil
				continue
			}
		}
		if in.ask("POST", "/api/engaged", asked{Reasons: now}, nil) != nil {
			in = nil // let in anew at the next turn
			continue
		}
		before, at = said, time.Now()
	}
}

// IconCommand is "patchbreech home icon": the fox beside the clock.
func IconCommand() {
	folder := flag.String("state", services.HomeFolder(), "folder the service keeps its things in")
	port := flag.Int("port", Port, "port of the page")
	flag.Parse()
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	if _, err := readKey(*folder); err != nil && runtime.GOOS != "windows" {
		return // the desktop starts it for everybody, and it is for one account
	}
	start := func(more ...string) func() {
		return func() {
			c := exec.Command(self, append([]string{"home", "open", "--state", *folder, "--port", strconv.Itoa(*port)}, more...)...)
			window.Quiet(c)
			c.Run()
		}
	}
	var older atomic.Bool
	mine := Build() // read now, before anything replaces the program
	menu := []window.Item{
		{Words: "Open patchbreech", Do: start()},
		{},
		{Words: "Hide this icon until the next sign-in"},
	}
	if runtime.GOOS == "linux" {
		// Ubuntu's tray opens the menu at a click, and no window.
		menu = slices.Insert(menu, 1, window.Item{Words: "Open the small window", Do: start("--small")})
	}
	err = window.ShowIcon(window.Tray{
		Icon: func(name string) []byte { b, _ := web.ReadFile("web/icon-" + name + ".ico"); return b },
		Watch: func(show func(name, tip string), tell func(name, title, words string)) {
			before, turn, asked := "", 0, false
			go engage(*folder, *port)
			var last *State
			for {
				s := stateAt(*port)
				if s != nil && !s.SetUp && !asked {
					// Nobody has said yet how updates are installed: the
					// first run opens by itself, once at each sign-in.
					asked = true
					go start()()
				}
				if title, words := News(last, s); title != "" {
					picture, _ := Shows(s)
					if picture == "work" {
						picture = "calm" // the thread has no picture of its own size
					}
					tell(picture, title, words)
				}
				if s != nil {
					last = s
				}
				if s != nil && (s.Version != version.Version || s.Build != "" && s.Build != mine) {
					// The program was replaced: the service starts the new icon.
					older.Store(true)
					show("", "")
					return
				}
				icon, words := Shows(s)
				again := 5 * time.Second
				if icon == "work" {
					// The thread goes around between one look and the next.
					for range 10 {
						show("work"+strconv.Itoa(turn%turns), words)
						turn++
						time.Sleep(200 * time.Millisecond)
					}
					before, again = "", 0
				} else if icon+words != before {
					show(icon, words)
					before = icon + words
				}
				time.Sleep(again)
			}
		},
		Click: start("--small"),
		Twice: func() {
			window.Minimize("small")
			start()()
		},
		Menu: menu,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
	}
	if older.Load() && runtime.GOOS == "linux" {
		// No service starts it again here: the new program takes its place,
		// after a moment, so that two that disagree do not chase each other.
		time.Sleep(5 * time.Second)
		err = syscall.Exec(self, []string{self, "home", "icon", "--state", *folder, "--port", strconv.Itoa(*port)}, os.Environ())
		fmt.Fprintln(os.Stderr, "The icon beside the clock could not be started again: "+err.Error())
	}
	if err != nil || older.Load() {
		os.Exit(1) // started again by the service, which it is not when it ends well
	}
}
