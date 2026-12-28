// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build darwin || linux

package window

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Icons says whether this system has an icon beside the clock.
const Icons = true

// twiceWithin is how long a double click may take. A tray tells of each click
// by itself and does not say.
const twiceWithin = 400

// pngs takes the pictures out of an .ico file whose pictures are PNGs, as
// tools/home-icons.py writes them.
func pngs(ico []byte) ([][]byte, error) {
	var out [][]byte
	if len(ico) < 6 {
		return nil, errors.New("this is no icon")
	}
	for i := range int(binary.LittleEndian.Uint16(ico[4:])) {
		at := 6 + 16*i
		if at+16 > len(ico) {
			return nil, errors.New("this icon is cut short")
		}
		size, from := int(binary.LittleEndian.Uint32(ico[at+8:])), int(binary.LittleEndian.Uint32(ico[at+12:]))
		if from < 0 || size < 0 || from+size > len(ico) {
			return nil, errors.New("this icon is cut short")
		}
		out = append(out, ico[from:from+size])
	}
	return out, nil
}

// runIcon starts the helper that holds the icon and speaks with it until its
// menu takes it away, Watch says so, or the session ends. A line of JSON goes
// to it for the menu, each picture and each notification, and a word on a
// line comes back for what was done. draw is what the helper is given to show
// an icon file, and small, where a notification has a picture, to show it in
// one.
func runIcon(c *exec.Cmd, t Tray, draw, small func(ico []byte) (any, error)) error {
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	var one sync.Mutex
	say := func(what any) {
		one.Lock()
		defer one.Unlock()
		json.NewEncoder(in).Encode(what) // a line; nobody hears it once the icon is gone
	}
	words := make([]string, len(t.Menu))
	for i, m := range t.Menu {
		words[i] = m.Words
	}
	say(map[string]any{"menu": words})

	// The helper ends when nothing more is said to it.
	end := func() {
		in.Close()
		time.AfterFunc(5*time.Second, func() { c.Process.Kill() })
	}

	drawn := map[string]any{}
	show := func(name, tip string) {
		if name == "" {
			end()
			return
		}
		if drawn[name] == nil {
			p, err := draw(t.Icon(name))
			if err != nil {
				fmt.Fprintln(os.Stderr, "The icon "+name+" cannot be drawn: "+err.Error())
				return
			}
			drawn[name] = p
		}
		say(map[string]any{"show": drawn[name], "tip": tip})
	}
	tell := func(name, title, words string) {
		note := map[string]any{"title": title, "words": words}
		if small != nil {
			p, err := small(t.Icon(name))
			if err != nil {
				return
			}
			note["picture"] = p
		}
		say(map[string]any{"tell": note})
	}
	go t.Watch(show, tell)

	var clicked clicks
	var lock sync.Mutex
	done := func(what int) {
		lock.Lock()
		if what == iconClicked && clicked.waiting {
			what = iconClickedTwice // the second click of two
		}
		do := clicked.on(what, time.Now().UnixMilli(), twiceWithin)
		lock.Unlock()
		switch do {
		case doClick:
			go t.Click()
		case doTwice:
			go t.Twice()
		}
	}
	for lines := bufio.NewScanner(out); lines.Scan(); {
		word, n, _ := strings.Cut(lines.Text(), " ")
		switch word {
		case "click":
			done(iconClicked)
			time.AfterFunc(twiceWithin*time.Millisecond, func() { done(iconWaitOver) })
		case "twice":
			go t.Twice()
		case "menu":
			if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < len(t.Menu) {
				if t.Menu[i].Do == nil {
					end()
				} else {
					go t.Menu[i].Do()
				}
			}
		}
	}
	return c.Wait()
}
