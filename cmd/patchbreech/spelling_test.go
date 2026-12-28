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

// Everything here is spelled the American way: the pages, the messages,
// the options, the code and its comments, the tests and the documents. A
// word spelled the British way fails this test, wherever it is written.
//
// The few names that were typed, sent or stored under the earlier spelling
// are still read under it, and those places are listed here and nowhere
// else: a table and a column of the database, the earlier option,
// variable and address, and the field an earlier agent sends.
func TestSpelledTheAmericanWay(t *testing.T) {
	british := regexp.MustCompile(`(?i)enrol(?:[^l]|$)|colour|catalogue|[a-z]is(?:ation|ations)\b|` +
		`(?:synchron|organ|recogn|author|summar|optim|custom|minim|priorit|initial|normal|serial|standard|special|capital|local|util|final|categor|item|memor|visual|general|central|character|critic|maxim|equal|stabil|modern|neutral|apolog)is(?:e|ed|es|ing)\b|` +
		`cancell(?:ed|ing)|labell(?:ed|ing)|levell(?:ed|ing)|modell(?:ed|ing)|travell|diall(?:ed|ing)|marshall(?:ed|ing)|signall(?:ed|ing)|channell(?:ed|ing)|tunnell(?:ed|ing)|fuell(?:ed|ing)|` +
		`behaviour|favour|honour|neighbour|\bcentre|\bgrey|\blicence|\bdefence|\boffence|\bjudgement|\bfulfil\b|\bfulfilment|\bartefact|\blearnt\b|\bspelt\b|\bwhilst\b|\bamongst\b|` +
		`\btowards\b|\bafterwards\b|\bbackwards\b|\bupwards\b|\bdownwards\b|\bonwards\b|\bprogramme|\bsceptic|\bageing\b|\bskilful|\bwilful|\binstalment|\bmould`)
	// What is still read under its earlier spelling, as it is written.
	kept := []string{`"enrol-file"`, "--enrol-file", "--enrol", "PATCHBREECH_ENROL_FILE", "PATCHBREECH_ENROL_TOKEN", "/api/v1/enrol", "enrol_tokens", "enrol_hours", `"POST /api/v1/enrol"`,
		`"ENROLMENT"`, `"enrolment"`, `"ENROL"`, `"enrol"`, `"cancelled"`,
		// The Model Context Protocol names its notice this way.
		"notifications/cancelled"}
	root := filepath.Join("..", "..")
	found := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			// The steps of the schema are kept as they were taken.
			if name == ".git" || name == "assets" || name == "migrations" {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(name) {
		case ".go", ".html", ".md", ".sh", ".py", ".css", ".js", ".txt":
		default:
			if name != "Dockerfile" {
				return nil
			}
		}
		// A license is kept in its author's words.
		if name == "spelling_test.go" || name == "earlier_test.go" || strings.HasSuffix(name, "-OFL.txt") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for n, line := range strings.Split(string(b), "\n") {
			for _, k := range kept {
				line = strings.ReplaceAll(line, k, "")
			}
			if m := british.FindString(line); m != "" {
				found++
				if found <= 25 {
					t.Errorf("%s:%d spells %q the British way", strings.TrimPrefix(path, root+string(filepath.Separator)), n+1, strings.TrimSpace(m))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found > 25 {
		t.Errorf("and %d more", found-25)
	}
}
