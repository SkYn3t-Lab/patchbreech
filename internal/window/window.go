// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

// Package window shows a page in a window of its own, whose title bar the page
// draws itself, with what the system has for that. Nothing is brought along.
//
// The page has these words with the window, over window.chrome.webview: it
// says "hello", "minimize", "maximize" and "close", and is told "normal" or
// "maximized". What moves the window is marked app-region: drag.
package window

// Tray is an icon beside the clock.
type Tray struct {
	Icon  func(name string) []byte          // the .ico file of a name Watch gave
	Watch func(show func(name, tip string)) // runs beside it and says what to show; no name takes the icon away
	Click func()
	Menu  []Item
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
	Corner  bool // beside the taskbar's icons rather than in the middle
}
