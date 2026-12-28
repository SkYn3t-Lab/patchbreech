// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build darwin || linux

package window

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"time"
)

// macOS gives a script neither of what tells the other systems that a window
// or an icon is there already, so the program that runs it listens on a socket
// in the account's own cache folder, and a second start says a word there.

// socketOf is where the window or icon of a name listens.
func socketOf(name string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "patchbreech", name+".sock"), nil
}

// tellRunning says a word to whoever listens at path. It fails where nobody
// does.
func tellRunning(path, word string) error {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = c.Write([]byte(word + "\n"))
	return err
}

// listenAt hands every word said at path to hear until the listener is
// closed. A socket that was left behind by a program that ended is replaced.
//
// skinflint: two starts within the same instant can both get one; a lock file
// would settle that.
func listenAt(path string, hear func(word string)) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			if s := bufio.NewScanner(c); s.Scan() {
				hear(s.Text())
			}
			c.Close()
		}
	}()
	return l, nil
}
