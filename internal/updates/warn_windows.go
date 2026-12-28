// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var procWTSSendMessage = wtsapi32.NewProc("WTSSendMessageW")

// The styles and answers of WTSSendMessageW, by Microsoft's page of it.
const (
	mbOK          = 0x0
	mbYesNo       = 0x4
	mbIconWarning = 0x30
	mbSystemModal = 0x1000
	idYes         = 6
	idNo          = 7
)

// askSignedIn shows everybody signed in a message box in their session. One
// "later" is enough to put the restart off, and it is made at once only if
// everybody says so.
func askSignedIn(ctx context.Context, words string, wait time.Duration, mayPutOff bool) (bool, string, error) {
	people, err := signedIn()
	if err != nil || len(people) == 0 {
		return false, "", err
	}
	style := uintptr(mbOK | mbIconWarning | mbSystemModal)
	if mayPutOff {
		style = mbYesNo | mbIconWarning | mbSystemModal
		words += " Restart now? Choose No to put it off."
	}
	title, err := syscall.UTF16FromString("Restart required")
	if err != nil {
		return true, "", err
	}
	message, err := syscall.UTF16FromString(words)
	if err != nil {
		return true, "", err
	}
	answers := make([]int32, len(people))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed error
	for i, who := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The lengths are in bytes, without the ending zero.
			r, _, e := procWTSSendMessage.Call(0, uintptr(who.Session),
				uintptr(unsafe.Pointer(&title[0])), uintptr(2*(len(title)-1)),
				uintptr(unsafe.Pointer(&message[0])), uintptr(2*(len(message)-1)),
				style, uintptr(wait/time.Second), uintptr(unsafe.Pointer(&answers[i])), 1)
			if r == 0 {
				mu.Lock()
				failed = e
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	now := mayPutOff
	for _, a := range answers {
		if a == idNo {
			return true, answerLater, nil
		}
		now = now && a == idYes
	}
	if now {
		return true, answerNow, nil
	}
	return true, "", failed
}
