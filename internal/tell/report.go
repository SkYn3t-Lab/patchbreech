// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package tell says what a run of the container updater did: to services
// given as addresses, and on standard output in a form a program reads.
package tell

import (
	"strings"
	"time"
)

// The states a container can be in after a run, in the words the Watchtower
// documentation uses in its report templates and its porcelain output.
const (
	Updated = "Updated" // replaced by a newer image
	Failed  = "Failed"  // an update was tried or looked for and went wrong
	Skipped = "Skipped" // cannot be updated; Error says why
	Stale   = "Stale"   // an update waits, and nothing was changed
	Fresh   = "Fresh"   // nothing to do
)

// ImageID is an image's ID as the engine writes it.
type ImageID string

// ShortID is the ID as it is read by a person: the first twelve characters
// after the name of the hash.
func (i ImageID) ShortID() string {
	_, id, found := strings.Cut(string(i), ":")
	if !found {
		id = string(i)
	}
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// Container is one container of a run. The names of the fields are the ones
// a Watchtower report template uses, so that a template is carried over.
type Container struct {
	Name           string
	ImageName      string
	CurrentImageID ImageID // what it ran when the run began
	LatestImageID  ImageID // what it was moved to, or what waits for it; empty when not known
	State          string  // Updated, Failed, Skipped, Stale or Fresh
	Error          string  // why it failed or was skipped
	Changelog      string  // where its release notes are, when the image says so
}

// Report is one run. Whoever runs it fills in When, Host and Containers, one
// entry for each container the run took up; the lists a template asks for
// are made from them.
type Report struct {
	When       time.Time
	Host       string
	Containers []Container
}

func (r *Report) in(state string) []Container {
	var out []Container
	for _, c := range r.Containers {
		if c.State == state {
			out = append(out, c)
		}
	}
	return out
}

// Scanned is every container the run took up, and All is the same.
func (r *Report) Scanned() []Container { return r.Containers }
func (r *Report) All() []Container     { return r.Containers }
func (r *Report) Updated() []Container { return r.in(Updated) }
func (r *Report) Failed() []Container  { return r.in(Failed) }
func (r *Report) Skipped() []Container { return r.in(Skipped) }
func (r *Report) Stale() []Container   { return r.in(Stale) }
func (r *Report) Waiting() []Container { return r.in(Stale) }
func (r *Report) Fresh() []Container   { return r.in(Fresh) }

// Restarted is empty: a container restarted for what it depends on is
// reported as Fresh. It is here so that a Watchtower template still runs.
func (r *Report) Restarted() []Container { return nil }
