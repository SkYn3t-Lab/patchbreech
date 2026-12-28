// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// storeMachine is a Windows machine with three programs of the Store. What
// gives is what the Store installs of one when it is asked to, and fails is
// how it ends otherwise than well.
type storeMachine struct {
	has   map[string]string // by family, the version of the bundle
	gives map[string]string
	fails map[string]string
	who   map[string][]string // by family, the lines that say who has it
	gone  string              // the one that is gone once the Store was asked for it
	asked []string
}

func (m *storeMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	if name != "powershell" {
		return "", fmt.Errorf("not expected: %s", name)
	}
	out := ""
	if at := strings.Join(args, " "); strings.Contains(at, "-Want ") {
		m.asked = append(m.asked, args[len(args)-1])
		for _, one := range strings.Split(args[len(args)-1], ",") {
			family, _, _ := strings.Cut(one, "=")
			if v := m.gives[family]; v != "" {
				m.has[family] = v
			}
			if family == m.gone {
				delete(m.has, family)
			}
			if m.fails[family] == "files" {
				out += "ended\t" + family + "\tFiles\t0x80073cf9\tThe words of the Store.\r\n"
			} else if code := m.fails[family]; code != "" {
				out += "ended\t" + family + "\tError\t" + code + "\tThe words of the Store.\r\n"
			} else {
				out += "ended\t" + family + "\tCompleted\t0x00000000\t\r\n"
			}
			for _, line := range m.who[family] {
				out += line + "\r\n"
			}
		}
	}
	out += "windows\t10.0.26300.0\r\n"
	for family, v := range m.has {
		out += "package\t" + family + "\t" + v + "\tBundle\tNeutral\r\n" +
			"package\t" + family + "\t1.0.0.0\tMain\tX64\r\n"
	}
	return out + "package\tContoso.Plain_abcdefghjkmnp\t2.0.0.0\tMain\tX64\r\n", nil
}

const (
	calc  = "Contoso.Calculator_abcdefghjkmnp"
	notes = "Contoso.Notes_abcdefghjkmnp"
)

func newStore(t *testing.T, m *storeMachine) (storeProvider, *atomic.Int64) {
	t.Helper()
	// Several programs are asked about at once.
	lookups := &atomic.Int64{}
	pack := func(rank int, full, platform string, windows uint64) string {
		return fmt.Sprintf(`{"PackageRank":%d,"PackageFullName":%q,"PlatformDependencies":[{"PlatformName":%q,"MinVersion":%d}]}`, rank, full, platform, windows)
	}
	const win10, later = 2814750438195200, 2814750438195200 + 90000<<16
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v7.0/products/lookup" || r.URL.Query().Get("alternateId") != "PackageFamilyName" {
			t.Errorf("asked %s", r.URL)
		}
		lookups.Add(1)
		product, packs := "9PLAIN000003", []string(nil)
		switch r.URL.Query().Get("value") {
		case calc:
			product = "9CALC0000001"
			packs = []string{
				pack(30001, "Contoso.Calculator_2021.9.0.0_neutral_~_abcdefghjkmnp", "Windows.Universal", win10),
				pack(30011, "Contoso.Calculator_2021.10.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack(30011, "Contoso.Calculator_2021.10.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack(30021, "Contoso.Calculator_2021.11.0.0_neutral_~_abcdefghjkmnp", "Windows.Xbox", win10),
				pack(30031, "Contoso.Calculator_2022.1.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", later),
				pack(30041, "Contoso.Other_2030.1.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
			}
		case notes:
			product = "9NOTES000002" // whose versions began anew at 2.4
			packs = []string{
				pack(30001, "Contoso.Notes_2019.22031.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack(30021, "Contoso.Notes_2.5.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
				pack(30011, "Contoso.Notes_2.4.0.0_neutral_~_abcdefghjkmnp", "Windows.Desktop", win10),
			}
		case "Contoso.Plain_abcdefghjkmnp":
			packs = []string{
				pack(30001, "Contoso.Plain_2.0.0.0_x64__abcdefghjkmnp", "Windows.Desktop", win10),
				pack(30011, "Contoso.Plain_3.0.0.0_arm64__abcdefghjkmnp", "Windows.Desktop", win10),
			}
		}
		fmt.Fprintf(w, `{"Products":[{"ProductId":%q,"DisplaySkuAvailabilities":[{"Sku":{"Properties":{"Packages":[%s]}}}]}]}`, product, strings.Join(packs, ","))
	}))
	t.Cleanup(srv.Close)
	return storeProvider{m, "", srv.URL, &storeKept{File: filepath.Join(t.TempDir(), "notes")}}, lookups
}

func TestWhatTheStoreHasNewer(t *testing.T) {
	m := &storeMachine{has: map[string]string{calc: "2021.9.0.0", notes: "2.5.0.0"}, gives: map[string]string{calc: "2021.10.0.0"}}
	p, lookups := newStore(t, m)
	want := model.Update{Provider: "msstore", Name: "Contoso.Calculator", Current: "2021.9.0.0", Target: "2021.10.0.0"}
	for range 2 {
		found, err := p.Scan(context.Background())
		if err != nil || len(found) != 1 || fmt.Sprint(found[0]) != fmt.Sprint(want) {
			t.Fatalf("found %+v, %v", found, err)
		}
	}
	if lookups.Load() != 3 {
		t.Errorf("the catalog was asked %d times for three programs", lookups.Load())
	}
	if err := p.Apply(context.Background(), []model.Update{want}); err != nil {
		t.Error(err)
	}
	if len(m.asked) != 1 || m.asked[0] != calc+"=9CALC0000001" {
		t.Errorf("the Store was asked %v", m.asked)
	}
	if found, err := p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("afterward: %+v, %v", found, err)
	}
}

// The rank is the order of versions. One that has none is newer than what the
// catalog names, or older, by its number.
func TestTheRankOfTheStoreIsTheOrder(t *testing.T) {
	for have, want := range map[string]string{
		"2019.22031.0.0": "2.5.0.0", // the numbers began anew
		"2.4.0.0":        "2.5.0.0",
		"2.5.0.0":        "",
		"2.6.0.0":        "", // handed out before the catalog names it
		"2.3.0.0":        "2.5.0.0",
	} {
		p, _ := newStore(t, &storeMachine{has: map[string]string{notes: have}})
		found, err := p.Scan(context.Background())
		got := ""
		if len(found) > 0 {
			got = found[0].Target
		}
		if err != nil || got != want || len(found) > 1 {
			t.Errorf("%s: found %+v, %v, want %q", have, found, err, want)
		}
	}
}

func TestWhatTheStoreDoesNotGiveIsNotListedAgain(t *testing.T) {
	m := &storeMachine{
		has:   map[string]string{calc: "2021.9.0.0", notes: "2.4.0.0"},
		gives: map[string]string{notes: "2.5.0.0"},
		fails: map[string]string{calc: "0x80073d02"},
	}
	p, _ := newStore(t, m)
	all, err := p.Scan(context.Background())
	if err != nil || len(all) != 2 {
		t.Fatalf("found %+v, %v", all, err)
	}
	// One is left out, and the Store is not asked for it. An error says
	// nothing of what this machine is given.
	if err := p.Apply(context.Background(), all[:1]); err == nil || !strings.Contains(err.Error(), "0x80073d02. The words of the Store.") || strings.Contains(err.Error(), "Notes") {
		t.Errorf("the Store fails: %v", err)
	}
	if len(m.asked) != 1 || m.asked[0] != calc+"=9CALC0000001" {
		t.Errorf("the Store was asked %v", m.asked)
	}
	if found, err := p.Scan(context.Background()); err != nil || len(found) != 2 {
		t.Fatalf("after an error: %+v, %v", found, err)
	}
	m.fails = nil
	for range 2 { // a retry says it again
		var not notInstalled
		if err := p.Apply(context.Background(), all); !errors.As(err, &not) || not["Contoso.Calculator"] != storeRefuses || len(not) != 1 {
			t.Errorf("not given: %v", err)
		}
	}
	if found, err := p.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Errorf("not given, and listed again: %+v, %v", found, err)
	}
}

// What is not there any more was not installed.
func TestAProgramOfTheStoreThatIsGone(t *testing.T) {
	m := &storeMachine{has: map[string]string{calc: "2021.9.0.0"}, gone: calc}
	p, _ := newStore(t, m)
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 1 {
		t.Fatalf("found %+v, %v", found, err)
	}
	if err := p.Apply(context.Background(), found); err == nil || !strings.Contains(err.Error(), "not on the machine any more") {
		t.Errorf("gone, and said to be installed: %v", err)
	}
}

// A program only somebody has ends in an error, because the system account
// cannot have one, and its files are here: who has it moves to them.
func TestAProgramOfTheStoreThatOnlySomebodyHas(t *testing.T) {
	const ana, ben = "S-1-5-21-1-2-3-1001", "S-1-5-21-1-2-3-1002"
	t.Cleanup(func() {
		HeldUpdates.drop(heldKey(ana, "Contoso.Calculator"))
		HeldUpdates.drop(heldKey(ben, "Contoso.Calculator"))
	})
	m := &storeMachine{
		has:   map[string]string{calc: "2021.9.0.0"},
		gives: map[string]string{calc: "2021.10.0.0"},
		fails: map[string]string{calc: "files"},
		who: map[string][]string{calc: {
			"account\t" + calc + "\t1.9.0.0\t" + ana + "\tana",
			"files\t" + calc + "\t1.9.0.0",
			"account\t" + calc + "\t1.10.0.0\t" + ben + "\tben",
			"files\t" + calc + "\t1.10.0.0",
		}},
	}
	p, _ := newStore(t, m)
	found, err := p.Scan(context.Background())
	if err != nil || len(found) != 1 {
		t.Fatalf("found %+v, %v", found, err)
	}
	if err := p.Apply(context.Background(), found); err != nil {
		t.Errorf("its files are here: %v", err)
	}
	held := heldNow()
	if h := held[heldKey(ana, "Contoso.Calculator")]; h.Family != calc || h.Who != "ana" || h.Target != "2021.10.0.0" || h.Ordinary {
		t.Errorf("held: %+v", held)
	}
	if h, is := held[heldKey(ben, "Contoso.Calculator")]; is {
		t.Errorf("held for somebody who has it: %+v", h)
	}
	if heldDetail(found[0]) != movesAtSignIn {
		t.Error("the job does not say that an account moves later")
	}
}

func TestACatalogThatDoesNotAnswerIsNotNothingNewer(t *testing.T) {
	p, _ := newStore(t, &storeMachine{has: map[string]string{calc: "2021.9.0.0"}})
	p.catalog = "http://127.0.0.1:1"
	if found, err := p.Scan(context.Background()); err == nil {
		t.Errorf("found %+v and no error", found)
	}
}
