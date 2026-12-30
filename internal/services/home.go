// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package services

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// The part "home" looks after one computer without a portal. It keeps its
// things in a folder of its own, because one file in it, the key to its page,
// is read by the account that installed it, and nothing beside an agent's
// identity may be.

// HomeFolder is where the part "home" keeps its things.
func HomeFolder() string {
	switch runtime.GOOS {
	case "windows":
		return windowsData() + "-home"
	case "darwin":
		return macData + "-home"
	}
	return "/var/lib/patchbreech-home"
}

// HomeKey is the file with the key to the page.
func HomeKey(folder string) string { return filepath.Join(folder, "key") }

// HomeAccount is the file that names the account the page is for: its number,
// or on Windows its SID.
func HomeAccount(folder string) string { return filepath.Join(folder, "account") }

// installer is the account that installs: on Linux the one that used sudo or
// pkexec, by its number; on Windows the one signed in, by its SID. An
// administrator who installs with their own name is that account too.
func installer(get func(string) string) (string, error) {
	for _, name := range []string{"SUDO_UID", "PKEXEC_UID"} {
		if id := get(name); id != "" {
			return id, nil
		}
	}
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Uid, nil
}

// PrepareHome makes the folder and the key, and lets one account read the
// key. A key that is there is kept, so that a browser that was let in stays
// so. who is an account's name or its SID, or nothing for whoever installs.
func PrepareHome(folder, who string) error {
	id, err := installer(os.Getenv)
	if who != "" {
		// Windows Installer knows who installs by the SID alone.
		find := user.Lookup
		if strings.HasPrefix(who, "S-1-") {
			find = user.LookupId
		}
		var u *user.User
		if u, err = find(who); err == nil {
			id = u.Uid
		}
	}
	if err != nil {
		return errors.New("The account that may use the page was not found: " + err.Error())
	}
	windows := runtime.GOOS == "windows"
	// Others may go through the folder to a file they may read, and may
	// not list it. Everything else in it is for its owner alone.
	if err := os.MkdirAll(folder, 0o711); err != nil {
		return err
	}
	if windows {
		if err := icacls(folder, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"); err != nil {
			return err
		}
	} else if err := os.Chmod(folder, 0o711); err != nil {
		return err
	}
	key := HomeKey(folder)
	if b, err := os.ReadFile(key); err != nil || len(strings.TrimSpace(string(b))) < 64 {
		raw := make([]byte, 32)
		rand.Read(raw)
		if err := os.WriteFile(key, []byte(hex.EncodeToString(raw)+"\n"), 0o400); err != nil {
			return err
		}
	}
	if err := os.WriteFile(HomeAccount(folder), []byte(id+"\n"), 0o600); err != nil {
		return err
	}
	if windows {
		return icacls(key, "/inheritance:r", "/grant:r", "*S-1-5-18:F", "*S-1-5-32-544:F", "*"+id+":R")
	}
	uid, err := strconv.Atoi(id)
	if err != nil {
		return err
	}
	if err := os.Chown(key, uid, -1); err != nil {
		return err
	}
	return os.Chmod(key, 0o400)
}

func icacls(path string, words ...string) error {
	if out, err := exec.Command("icacls", append([]string{path}, words...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("the permissions of %s could not be set: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}
