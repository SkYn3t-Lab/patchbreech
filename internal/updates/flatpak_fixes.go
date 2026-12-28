// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What a flatpak update fixes is what its publisher wrote in the AppStream
// data of the remote: each release may carry <issues> with
// <issue type="cve">, and the releases stand newest first (the AppStream
// specification, "Releases"). flatpak keeps the data at
// appstream/REMOTE/ARCH/active/appstream.xml.gz of its installation
// (flatpak's source, common/flatpak-dir.c). Many publishers write no issues,
// and then nothing is said.

// flatpakHome is the system-wide installation, and another folder in a test.
var flatpakHome = "/var/lib/flatpak"

// appstreamMost is the most that is read of one remote's data.
const appstreamMost = 512 << 20

type appstreamComponent struct {
	Bundles []struct {
		Type string `xml:"type,attr"`
		Ref  string `xml:",chardata"`
	} `xml:"bundle"`
	Releases []struct {
		Version string `xml:"version,attr"`
		Issues  []struct {
			Type string `xml:"type,attr"`
			ID   string `xml:",chardata"`
		} `xml:"issues>issue"`
	} `xml:"releases>release"`
}

// between are the CVEs of the releases after the installed version, up to the
// one the update brings. When either version is not among the releases,
// nothing is claimed.
func (c appstreamComponent) between(installed, target string) (ids []string) {
	if installed == target {
		return nil
	}
	var taken []string
	in := false
	for _, r := range c.Releases {
		switch {
		case r.Version == installed:
			if in {
				return taken
			}
			return nil
		case r.Version == target:
			in = true
		}
		if !in {
			continue
		}
		for _, i := range r.Issues {
			if id := strings.TrimSpace(i.ID); i.Type == "cve" && id != "" && cveID.FindString(id) == id {
				taken = append(taken, id)
			}
		}
	}
	return nil
}

// appstreamFixes reads one remote's data and adds, for every pending ref it
// describes, what its update fixes.
func appstreamFixes(r io.Reader, pending map[flatpakRef]model.Update, list fixList) {
	d := xml.NewDecoder(io.LimitReader(r, appstreamMost))
	for {
		t, err := d.Token()
		if err != nil {
			return
		}
		start, ok := t.(xml.StartElement)
		if !ok || start.Name.Local != "component" {
			continue
		}
		var c appstreamComponent
		if d.DecodeElement(&c, &start) != nil {
			return
		}
		for _, b := range c.Bundles {
			f := strings.Split(strings.TrimSpace(b.Ref), "/")
			if b.Type != "flatpak" || len(f) != 4 {
				continue
			}
			if u, is := pending[flatpakRef{f[1], f[2], f[3]}]; is {
				if ids := c.between(u.Current, u.Target); len(ids) > 0 {
					list.add(u.Name, ids, "")
				}
			}
		}
	}
}

// Refresh brings the AppStream data of the remotes up to date ("flatpak
// update --appstream"). What is there serves when it cannot be.
func (p flatpakProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "flatpak", "update", "--appstream", "--system")
	return err
}

// fixed marks the pending flatpaks with what the AppStream data of their
// remotes says their updates fix.
func (p flatpakProvider) fixed(found []model.Update, pending map[flatpakRef]model.Update) {
	list := fixList{}
	files, _ := filepath.Glob(flatpakHome + "/appstream/*/*/active/appstream.xml.gz")
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		if z, err := gzip.NewReader(f); err == nil {
			appstreamFixes(z, pending, list)
		}
		f.Close()
	}
	list.mark(found, byName)
}
