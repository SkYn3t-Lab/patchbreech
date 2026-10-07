// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/xml"
	"errors"
	"sort"
)

// zypperProvider covers openSUSE and SUSE Linux Enterprise.
type zypperProvider struct{ x Executor }

func (zypperProvider) Name() string { return "zypper" }

func (p zypperProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "zypper", "--version")
	return err == nil
}

// Scan reads zypper's own machine-readable list. It works from the package
// lists as they stand and does not refresh them.
func (p zypperProvider) Scan(ctx context.Context) ([]Update, error) {
	out, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "--no-refresh", "--xmlout", "list-updates")
	if err != nil {
		return nil, err
	}
	return parseZypper(out)
}

func parseZypper(out string) ([]Update, error) {
	var doc struct {
		Updates []struct {
			Kind string `xml:"kind,attr"`
			Name string `xml:"name,attr"`
			New  string `xml:"edition,attr"`
			Old  string `xml:"edition-old,attr"`
		} `xml:"update-status>update-list>update"`
	}
	if err := xml.Unmarshal([]byte(out), &doc); err != nil {
		return nil, errors.New("zypper's list could not be read: " + err.Error())
	}
	var found []Update
	for _, u := range doc.Updates {
		if u.Kind == "package" && u.Name != "" {
			found = append(found, Update{Provider: "zypper", Name: u.Name, Current: u.Old, Target: u.New})
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p zypperProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "zypper", "--non-interactive", "--quiet", "refresh")
	return err
}

func (p zypperProvider) Apply(ctx context.Context, updates []Update) error {
	args := append([]string{"--non-interactive", "--quiet", "update"}, names(updates)...)
	_, err := p.x.Run(ctx, "zypper", args...)
	return err
}
