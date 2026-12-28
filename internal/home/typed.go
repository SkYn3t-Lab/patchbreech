// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"flag"
	"slices"

	"github.com/SkYn3t-Lab/patchbreech/internal/complete"
	"github.com/SkYn3t-Lab/patchbreech/internal/mcp"
)

// Typed is "patchbreech home" with its commands and their options, for the
// Tab key. The options are the commands' own, and the words one of them may
// be are those its tool names.
func Typed() complete.Command {
	home := complete.Command{Name: "home", Then: []complete.Command{{Name: "help"}}}
	for _, name := range everyWord() {
		one := complete.Command{Name: name}
		if name == "open" {
			one.Options = []complete.Option{{Name: "small"}}
		}
		var args []mcp.Arg
		if at := slices.IndexFunc(homeTools, func(t mcp.Tool) bool { return t.Name == name }); at >= 0 {
			args = homeTools[at].Args
		}
		if slices.Contains(asks, name) {
			options, _ := optionsFor(name, "")
			for _, a := range args {
				if options.Lookup(a.Name) == nil {
					one.Words = append(one.Words, a.Enum...) // typed without an option
				}
			}
			options.VisitAll(func(f *flag.Flag) {
				o := complete.Option{Name: f.Name, Takes: true}
				if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
					o.Takes = false
				}
				if at := slices.IndexFunc(args, func(a mcp.Arg) bool { return a.Name == f.Name }); at >= 0 && o.Takes {
					o.Of = args[at].Enum
				}
				one.Options = append(one.Options, o)
			})
			one.Options = append(one.Options, complete.Option{Name: "help"})
		}
		home.Then = append(home.Then, one)
	}
	return home
}
