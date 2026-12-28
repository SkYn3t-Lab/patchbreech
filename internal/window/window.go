// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package window shows a page in a window of its own, whose title bar the page
// draws itself, with what the system has for that. Nothing is brought along.
//
// The page has these words with the window, over window.chrome.webview: it
// says "hello", "minimize", "maximize", "grow" and "close", and is told
// "normal" or "maximized". Any other word goes to whoever opened the window. What moves
// the window is marked app-region: drag.
package window

// Tray is an icon beside the clock.
type Tray struct {
	Icon func(name string) []byte // the .ico file of a name Watch gave
	// Watch runs beside it and says what to show: no name takes the icon
	// away, and tell shows a notification with the picture of a name,
	// which opens what Twice opens.
	Watch func(show func(name, tip string), tell func(name, title, words string))
	Click func()
	Twice func() // a double click; without one it is a click
	Menu  []Item
}

// clicks tells a click on the icon from a double click. The system tells of
// the first click of a double click as of any other, so a click waits as long
// as a second one may take before anything is done about it.
type clicks struct {
	waiting bool
	twiceAt int64 // when the last double click was, in milliseconds
	twice   bool
}

// What is done to the icon, and what to do about it.
const (
	iconClicked = iota
	iconClickedTwice
	iconWaitOver

	doNothing = iota
	doWait
	doClick
	doTwice
)

// on says what to do about something done to the icon at a time, given how
// long a double click may take.
func (c *clicks) on(what int, now, within int64) int {
	switch what {
	case iconClicked:
		if c.twice && now-c.twiceAt < within {
			return doNothing // the second click of the double click itself
		}
		c.waiting = true
		return doWait
	case iconClickedTwice:
		c.waiting, c.twice, c.twiceAt = false, true, now
		return doTwice
	case iconWaitOver:
		if c.waiting {
			c.waiting = false
			return doClick
		}
	}
	return doNothing
}

// Item is a line of the icon's menu. One without words is a line drawn
// between two; one with nothing to do takes the icon away.
type Item struct {
	Words string
	Do    func()
}

// Options is what a window is opened with.
type Options struct {
	Name    string // what kind of window: a second one of a kind is not opened
	Title   string // on the taskbar
	Address string // the page; the window goes to no other place
	Folder  string // where the page's cookies are kept, for this account alone
	Icon    []byte // an .ico file
	Width   int
	Height  int
	Corner  bool              // beside the taskbar's icons rather than in the middle
	Said    func(word string) // a word of the page that is not about the window itself
	Grown   [2]int            // the width and height it takes when the page says "grow"
}
