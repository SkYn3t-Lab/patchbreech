// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package window

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
)

//go:embed icon_linux.py
var iconScript string

// picture is one size of an icon: its width, its height and its points.
type picture [3]any

// sizes are the points of each picture of an icon file. first is the order of
// the four bytes of a point: with the transparency first for a tray, last for
// a notification.
func sizes(ico []byte, first bool) ([]picture, error) {
	files, err := pngs(ico)
	if err != nil {
		return nil, err
	}
	var out []picture
	for _, file := range files {
		one, err := png.Decode(bytes.NewReader(file))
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
	err := runIcon(exec.Command(python, "-I", "-c", iconScript), t,
		func(ico []byte) (any, error) { return sizes(ico, true) },
		func(ico []byte) (any, error) {
			p, err := sizes(ico, false)
			if err != nil || len(p) == 0 {
				return nil, errors.New("this icon has no picture")
			}
			return p[len(p)-1], nil
		})
	var ended *exec.ExitError
	if errors.As(err, &ended) && ended.ExitCode() == 3 {
		return errors.New("this session has no D-Bus, or Python has no GLib for it, which the icon beside the clock needs")
	}
	return err
}
