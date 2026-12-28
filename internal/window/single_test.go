// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build darwin || linux

package window

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestASecondStartSpeaksToTheFirst(t *testing.T) {
	dir, err := os.MkdirTemp("", "pb") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "in", "home.sock")
	if tellRunning(path, "show") == nil {
		t.Fatal("nobody listens yet")
	}
	// What a program that was killed leaves behind.
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, nil, 0o600)
	if tellRunning(path, "show") == nil {
		t.Fatal("a file left behind is nobody")
	}
	heard := make(chan string, 1)
	l, err := listenAt(path, func(word string) { heard <- word })
	if err != nil {
		t.Fatal(err)
	}
	if err := tellRunning(path, "show"); err != nil {
		t.Fatal(err)
	}
	select {
	case word := <-heard:
		if word != "show" {
			t.Fatalf("heard %q", word)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was heard")
	}
	l.Close()
	if tellRunning(path, "show") == nil {
		t.Fatal("a closed one hears nothing")
	}
}
