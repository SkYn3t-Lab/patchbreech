// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package home

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

// recorded is a computer whose scan was written down by "patchbreech scan
// --json", and on which every installation takes a few seconds.
type recorded struct{ r model.Report }

func (m *recorded) Scan(context.Context) model.Report {
	time.Sleep(3 * time.Second)
	r := m.r
	r.Updates, r.Software = slices.Clone(r.Updates), slices.Clone(r.Software)
	return r
}

func (m *recorded) Removable(kind string) bool { return kind == "windows" }

func (m *recorded) Remove(ctx context.Context, r updates.Removal, back bool) (string, error) {
	time.Sleep(4 * time.Second)
	if r.Name == "Git" && !back { // one that asks
		r.Told("desk")
		<-ctx.Done()
		return "", updates.ErrCanceled
	}
	if back {
		m.r.Software = append(m.r.Software, model.Package{Kind: r.Kind, Name: r.Name, ID: r.ID, Version: "1"})
		return "", nil
	}
	if strings.Contains(r.Name, "VMware") {
		return "The uninstaller ended with exit code 1603.", errors.New("exit status 1603")
	}
	m.r.Software = slices.DeleteFunc(m.r.Software, func(s model.Package) bool { return s.Name == r.Name })
	return "", nil
}

func (m *recorded) Leftovers(names, _, _ []string) []updates.Leftover {
	home := `C:\Users\Ann`
	return []updates.Leftover{{Place: home, Within: `AppData\Roaming\` + names[0], Files: 14, Size: 48_213}, {Place: home, Within: `AppData\Local\` + names[0], Files: 312, Size: 81_400_000}}
}

func (m *recorded) Rollback(_ context.Context, r updates.Removal) (string, error) {
	time.Sleep(4 * time.Second)
	for i, s := range m.r.Software {
		if s.ID == r.ID {
			m.r.Software[i].Version = r.Version
		}
	}
	return "", nil
}

func (m *recorded) Run(_ context.Context, t model.Task) (string, []model.StepResult) {
	time.Sleep(4 * time.Second)
	r := model.StepResult{Kind: t.Steps[0].Kind, Status: "ok"}
	if t.Steps[0].Select == nil {
		return "done", []model.StepResult{r}
	}
	for _, i := range t.Steps[0].Select.Items {
		item := model.ItemResult{Provider: i.Provider, Name: i.Name, Status: "installed"}
		if strings.Contains(i.Name, "PowerShell") {
			item.Status, item.Detail, r.Status, r.Output = "failed", "The installer ended with exit code 1603.", "failed", "MainEngineThread is returning 1603"
		} else {
			m.r.Updates = slices.DeleteFunc(m.r.Updates, func(u model.Update) bool { return u.Provider == i.Provider && u.Name == i.Name })
		}
		r.Items = append(r.Items, item)
	}
	return "done", []model.StepResult{r}
}

// FindSource finds a made-up version on every page but one.
func (m *recorded) FindSource(_ context.Context, name, address string) (updates.Source, error) {
	if strings.Contains(address, "nothing") {
		return updates.Source{}, errors.New("The page links to no installer for Windows that has its version in its name. Give the page where the publisher offers the download itself.")
	}
	return updates.Source{Program: updates.VendorProgram{Name: name, Listed: name}, Version: "9.4", Installed: "9.1", Signer: "Example Software, Inc."}, nil
}

func (m *recorded) Follow([]updates.VendorProgram) {}

// TestShowThePage serves the page of a recorded computer, to be looked at in
// a browser: PATCHBREECH_SHOW names the scan, and the way in is printed.
func TestShowThePage(t *testing.T) {
	file := os.Getenv("PATCHBREECH_SHOW")
	if file == "" {
		t.Skip("PATCHBREECH_SHOW names no scan")
	}
	b, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		t.Fatal(err)
	}
	m := &recorded{}
	if err := json.Unmarshal(b, &m.r); err != nil {
		t.Fatal(err)
	}
	// What a scan does not write down: what winget calls a program. A computer
	// that was made up says it beside the scan.
	var beside struct {
		IDs map[string]string `json:"ids"`
	}
	if err := json.Unmarshal(b, &beside); err != nil {
		t.Fatal(err)
	}
	for i, s := range m.r.Software {
		m.r.Software[i].ID = beside.IDs[s.Name]
		for name, id := range map[string]string{"PowerShell 7": "Microsoft.PowerShell", "(x64) - 14.": "Microsoft.VCRedist.2015+.x64", "(x86) - 14.": "Microsoft.VCRedist.2015+.x86"} {
			if strings.Contains(s.Name, name) {
				m.r.Software[i].ID = id
			}
		}
	}
	h, err := Open(filepath.Join(t.TempDir(), "home.json"), m, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PATCHBREECH_SHOW_FIRST") == "" {
		h.SetUp()
	}
	key := []byte(strings.Repeat("k", 32))
	p := NewPage(context.Background(), h, key, Port)
	go h.Look(context.Background())
	fmt.Println("KEY " + hex.EncodeToString(key))
	t.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", Port), p.Handler()))
}
