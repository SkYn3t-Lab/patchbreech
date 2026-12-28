// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"runtime"
	"slices"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// Removal names a program to take off the machine, or to put back on it.
type Removal struct {
	Kind    string // as the software of a scan has it
	Name    string
	ID      string // what winget calls it, when winget knows it
	Version string
	// For is the account a program of Windows is installed for, and nothing
	// for one that everybody has.
	For string
	// Desk is the account, by its SID, on whose screen an uninstaller of
	// Windows that asks questions is opened.
	Desk string
	// Told hears how it goes on: "desk" once an uninstaller is open there.
	Told func(step string)
}

// Remover is a kind of update whose programs can also be taken off.
type Remover interface {
	Provider
	// Removes reports whether programs of this kind are this one's.
	Removes(kind string) bool
	// Remove takes the program off and returns what was printed.
	Remove(ctx context.Context, r Removal) (string, error)
	// PutBack installs anew a program that was taken off, from where its
	// updates come from.
	PutBack(ctx context.Context, r Removal) (string, error)
}

// Removers are the kinds of this machine that can take programs off.
func Removers(ctx context.Context, list []Provider) []Remover {
	var out []Remover
	for _, p := range list {
		if r, ok := p.(Remover); ok && r.Present(ctx) {
			out = append(out, r)
		}
	}
	// Without winget, by what Windows wrote down of each program.
	if runtime.GOOS == "windows" && !slices.ContainsFunc(out, func(r Remover) bool { return r.Removes("windows") }) {
		out = append(out, windowsRemover{hostos.Local{}})
	}
	// An application of the Store is taken off by Windows itself, on a Windows
	// that came without the Store too.
	if runtime.GOOS == "windows" && !slices.ContainsFunc(out, func(r Remover) bool { return r.Removes(StoreKind) }) {
		out = append(out, storeProvider{x: hostos.Local{}, catalog: storeCatalog, kept: StoreSeen})
	}
	return out
}

var errNoRemover = errors.New("nothing on this machine takes off programs of this kind")

// Remove takes a program off the machine.
func Remove(ctx context.Context, list []Remover, r Removal) (string, error) {
	for _, p := range list {
		if p.Removes(r.Kind) {
			if r.Kind == "windows" && r.For == "" {
				return removeHere(ctx, r, p.Remove)
			}
			return p.Remove(ctx, r)
		}
	}
	return "", errNoRemover
}

// PutBack installs anew a program that was taken off.
func PutBack(ctx context.Context, list []Remover, r Removal) (string, error) {
	for _, p := range list {
		if p.Removes(r.Kind) {
			return p.PutBack(ctx, r)
		}
	}
	return "", errNoRemover
}
