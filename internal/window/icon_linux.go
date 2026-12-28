// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed icon_linux.py
var iconScript string

// Icons says whether this system has an icon beside the clock.
const Icons = true

// twiceWithin is how long a double click may take. A tray tells of each click
// by itself and does not say.
const twiceWithin = 400

// picture is one size of an icon: its width, its height and its points.
type picture [3]any

// sizes takes the pictures out of an .ico file whose pictures are PNGs, as
// tools/home-icons.py writes them. first is the order of the four bytes of a
// point: with the transparency first for a tray, last for a notification.
func sizes(ico []byte, first bool) ([]picture, error) {
	var out []picture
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
		one, err := png.Decode(bytes.NewReader(ico[from : from+size]))
		if err != nil {
			return nil, err
		}
		out = append(out, picture{one.Bounds().Dx(), one.Bounds().Dy(), points(one, first)})
	}
	return out, nil
}

func points(p image.Image, first bool) []byte {
	b := p.Bounds()
	out := make([]byte, 0, 4*b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(p.At(x, y)).(color.NRGBA)
			if first {
				out = append(out, c.A, c.R, c.G, c.B)
			} else {
				out = append(out, c.R, c.G, c.B, c.A)
			}
		}
	}
	return out
}

// ShowIcon shows the icon until its menu takes it away, Watch says so, or the
// session ends.
func ShowIcon(t Tray) error {
	if _, err := os.Stat(python); err != nil {
		return errors.New("there is no " + python + ", which the icon beside the clock needs")
	}
	c := exec.Command(python, "-I", "-c", iconScript)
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

	drawn := map[string][]picture{}
	show := func(name, tip string) {
		if name == "" {
			end()
			return
		}
		if drawn[name] == nil {
			p, err := sizes(t.Icon(name), true)
			if err != nil {
				fmt.Fprintln(os.Stderr, "The icon "+name+" cannot be drawn: "+err.Error())
				return
			}
			drawn[name] = p
		}
		say(map[string]any{"show": drawn[name], "tip": tip})
	}
	tell := func(name, title, words string) {
		p, err := sizes(t.Icon(name), false)
		if err != nil || len(p) == 0 {
			return
		}
		say(map[string]any{"tell": map[string]any{"title": title, "words": words, "picture": p[len(p)-1]}})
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
	err = c.Wait()
	var ended *exec.ExitError
	if errors.As(err, &ended) && ended.ExitCode() == 3 {
		return errors.New("this session has no D-Bus, or Python has no GLib for it, which the icon beside the clock needs")
	}
	return err
}
