// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

func TestInitialsAndTint(t *testing.T) {
	for in, want := range map[string]string{"alex": "A", "Alex Rivera": "AR", "sam.jones": "SJ", "Maria de la Cruz": "MC", "": "?", "---": "?", "x9": "X"} {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
	if first := tint("alex"); first != tint("alex") || first < 0 || first > 7 {
		t.Error("a name does not always get the same one of eight colors")
	}
}

func picture(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120, 255})
		}
	}
	return img
}

func TestShrinkAvatar(t *testing.T) {
	var wide, photo bytes.Buffer
	png.Encode(&wide, picture(640, 200))
	jpeg.Encode(&photo, picture(900, 1200), nil)
	for name, data := range map[string][]byte{"a wide PNG": wide.Bytes(), "a tall JPEG": photo.Bytes()} {
		out, err := shrinkAvatar(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img, kind, err := image.Decode(bytes.NewReader(out))
		if err != nil || kind != "png" || img.Bounds().Dx() != avatarSide || img.Bounds().Dy() != avatarSide {
			t.Errorf("%s came out as %s %v, %v", name, kind, img.Bounds(), err)
		}
	}
	// The middle square of a wide picture: its left edge is a third of the way across.
	out, _ := shrinkAvatar(wide.Bytes())
	img, _ := png.Decode(bytes.NewReader(out))
	if r, _, _, _ := img.At(0, 80).RGBA(); r>>8 < 70 || r>>8 > 110 {
		t.Errorf("the left edge of the kept square has red %d, so it is not the middle of the picture", r>>8)
	}

	var tiny, huge bytes.Buffer
	png.Encode(&tiny, picture(8, 8))
	png.Encode(&huge, image.NewGray(image.Rect(0, 0, 7000, 20)))
	for name, data := range map[string][]byte{"text": []byte("<svg onload=alert(1)>"), "a tiny picture": tiny.Bytes(), "a huge picture": huge.Bytes(), "nothing": nil} {
		if _, err := shrinkAvatar(data); err == nil {
			t.Errorf("%s was accepted as a picture", name)
		}
	}
}

func TestProfile(t *testing.T) {
	defer logs.Reset()
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "alex", "viewer", "a-long-enough-password", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.SetProfile("alex", "  Alex   Rivera ", "light"); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	a := *p.accounts["alex"]
	p.mu.Unlock()
	if a.Display != "Alex Rivera" || a.Theme != "light" {
		t.Errorf("the profile is %q, %q", a.Display, a.Theme)
	}
	for _, bad := range []string{strings.Repeat("x", 61), "<b>alex</b>", "alex\x00"} {
		if err := p.SetProfile("alex", bad, ""); err == nil {
			t.Errorf("the name %q was accepted", bad)
		}
	}
	if err := p.SetProfile("alex", "Alex", "neon"); err == nil {
		t.Error("a theme that does not exist was accepted")
	}
	if err := p.SetProfile("nobody", "x", ""); err == nil {
		t.Error("an account that does not exist was changed")
	}

	var pic bytes.Buffer
	png.Encode(&pic, picture(300, 300))
	if err := p.SetAvatar("alex", pic.Bytes()); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(p.dir, "avatars", "alex.png")); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the picture's file: %v", err)
	}
	if err := p.SetAvatar("../alex", pic.Bytes()); err == nil {
		t.Error("a name that is not an account's was used for a file")
	}
	if err := p.SetAvatar("alex", []byte("not a picture")); err == nil {
		t.Error("something that is not a picture was stored")
	}
	if err := p.SetAvatar("alex", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "avatars", "alex.png")); err == nil {
		t.Error("the picture's file was left behind")
	}

	// Signing out elsewhere keeps the session that asked.
	here, there := &session{User: "alex", Expires: a.Created.AddDate(1, 0, 0)}, &session{User: "alex", Expires: a.Created.AddDate(1, 0, 0)}
	other := &session{User: "sam", Expires: a.Created.AddDate(1, 0, 0)}
	p.mu.Lock()
	p.sessions["a"], p.sessions["b"], p.sessions["c"] = here, there, other
	p.mu.Unlock()
	if n := p.sessionsOf("alex"); n != 2 {
		t.Errorf("alex is signed in on %d browsers", n)
	}
	if n := p.SignOutOthers("alex", here); n != 1 || p.sessionsOf("alex") != 1 || p.sessionsOf("sam") != 1 {
		t.Errorf("signing out elsewhere ended %d sessions", n)
	}
}
