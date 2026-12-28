// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	linkInDocument    = regexp.MustCompile(`(?:\]\(|href="|src=")([^)"\s]+)`)
	headingInDocument = regexp.MustCompile(`(?m)^#{1,6} (.+)$`)
	fenceInDocument   = regexp.MustCompile("(?ms)^```.*?^```")
	codeInDocument    = regexp.MustCompile("`[^`\n]*`")
	notInAnchor       = regexp.MustCompile(`[^\p{L}\p{N}_\- ]`)
)

// anchorsOf gives the anchors GitHub makes for a document's headings: lower
// case, punctuation dropped, spaces to hyphens.
func anchorsOf(text string) map[string]bool {
	anchors := map[string]bool{}
	for _, m := range headingInDocument.FindAllStringSubmatch(fenceInDocument.ReplaceAllString(text, ""), -1) {
		a := notInAnchor.ReplaceAllString(strings.ToLower(strings.TrimSpace(m[1])), "")
		anchors[strings.ReplaceAll(a, " ", "-")] = true
	}
	return anchors
}

// Every link from one document of the repository to another, to a heading or
// to a picture leads to something that is there.
func TestLinksInTheDocumentsLeadSomewhere(t *testing.T) {
	root := "../.."
	documents, _ := filepath.Glob(root + "/docs/*.md")
	documents = append(documents, root+"/README.md", root+"/SECURITY.md")
	checked := 0
	for _, d := range documents {
		b, err := os.ReadFile(d)
		if err != nil {
			t.Fatal(err)
		}
		body := codeInDocument.ReplaceAllString(fenceInDocument.ReplaceAllString(string(b), ""), "")
		for _, m := range linkInDocument.FindAllStringSubmatch(body, -1) {
			if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "mailto:") {
				continue
			}
			checked++
			path, anchor, _ := strings.Cut(m[1], "#")
			there := d
			if path != "" {
				there = filepath.Join(filepath.Dir(d), path)
			}
			text, err := os.ReadFile(there)
			if err != nil {
				t.Errorf("%s links to %s, which is not there", filepath.Base(d), m[1])
				continue
			}
			if anchor != "" && !anchorsOf(string(text))[anchor] {
				t.Errorf("%s links to %s, and that document has no such heading", filepath.Base(d), m[1])
			}
		}
	}
	if checked < 30 {
		t.Errorf("only %d links were looked at: the README alone has more", checked)
	}
}
