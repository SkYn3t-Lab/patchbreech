// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Names come from outside: from whoever runs a repository, publishes a
// program or starts a container. They are handed to the machine's own tools
// as arguments, never through a shell, by a program with the rights of an
// administrator. What is left to guard against is a name that a tool would
// not read as a name: one that begins with a dash is an option to most of
// them, and one with a line's end in it is two lines to the rest.

const oddName = "its name or version is not one a package can have, so it is given to no tool: "

// ScanOf is what a kind of update found, with every update whose name cannot
// be handed on held back. Everything that scans goes through it.
func ScanOf(ctx context.Context, p Provider) ([]model.Update, error) {
	found, err := p.Scan(ctx)
	for i, u := range found {
		why := odd(u.Name)
		if why == "" {
			why = odd(u.Target)
		}
		if why != "" && u.Blocked == "" {
			found[i].Blocked = oddName + why
		}
	}
	return found, err
}

// odd says what is wrong with a word that goes to a tool, or nothing.
func odd(word string) string {
	switch {
	case strings.HasPrefix(word, "-"):
		return "it begins with a dash"
	case strings.ContainsFunc(word, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return "it holds a character that ends a line or cannot be seen"
	}
	return ""
}
