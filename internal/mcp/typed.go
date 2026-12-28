// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import "github.com/SkYn3t-Lab/patchbreech/internal/complete"

// Typed is "patchbreech api" with its commands and their options, for the
// Tab key: the table the commands themselves are made from.
func Typed() complete.Command {
	api := complete.Command{Name: "api", Then: []complete.Command{{Name: "help"}}}
	for _, t := range tools {
		one := complete.Command{Name: commandName(t.name)}
		for _, a := range t.args {
			one.Options = append(one.Options, complete.Option{Name: commandName(a.name), Takes: a.kind != "boolean", Of: a.enum})
		}
		if t.paged {
			one.Options = append(one.Options, complete.Option{Name: "all"})
		}
		one.Options = append(one.Options, complete.Option{Name: "portal", Takes: true}, complete.Option{Name: "api-key-file", Takes: true}, complete.Option{Name: "ca", Takes: true}, complete.Option{Name: "help"})
		api.Then = append(api.Then, one)
	}
	return api
}
