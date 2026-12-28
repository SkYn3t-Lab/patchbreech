// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// As the system account, with somebody signed in: PATCHBREECH_DESK=1. What is
// started for a person's screen has administrative rights when that person is
// an administrator. Nothing is shown there.
func TestRightsAtTheScreen(t *testing.T) {
	if os.Getenv("PATCHBREECH_DESK") == "" {
		t.Skip("nobody asks for it")
	}
	people, err := signedIn()
	if err != nil || len(people) == 0 {
		t.Fatalf("signed in: %v, %v", people, err)
	}
	for _, who := range people {
		tok, err := sessionToken(who.Session)
		if err != nil {
			t.Fatal(err)
		}
		full, whole := fullToken(tok)
		if whole {
			tok.Close()
			tok = full
		}
		out := filepath.Join(os.Getenv("SystemRoot"), "Temp", "pb-rights.txt")
		os.Remove(out)
		p, err := startShown(tok, `cmd.exe /c whoami /groups > "`+out+`"`)
		tok.Close()
		if err != nil {
			t.Fatal(err)
		}
		syscall.WaitForSingleObject(p.Process, 20000)
		syscall.CloseHandle(p.Process)
		b, _ := os.ReadFile(out)
		os.Remove(out)
		const high = "S-1-16-12288" // the integrity level of an administrator's programs
		t.Logf("session %d: the whole token is there: %v, started with administrative rights: %v", who.Session, whole, strings.Contains(string(b), high))
		if whole != strings.Contains(string(b), high) {
			t.Errorf("the rights are not what the token says: %s", b)
		}
	}
}

func TestWhatIsListed(t *testing.T) {
	if !listedAt(`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`) || listedAt(`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\There is none of this name`) || !listedAt("") {
		t.Error("a key that is there is not found, or one that is not is")
	}
}
