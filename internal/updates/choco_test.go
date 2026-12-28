// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// chocoRan stands for choco: what it prints and the status it ends with.
type chocoRan struct {
	out   string
	code  int
	lines []string
}

type chocoStatus int

func (s chocoStatus) Error() string { return "exit status" }
func (s chocoStatus) ExitCode() int { return int(s) }

func (r *chocoRan) Run(_ context.Context, _ string, args ...string) (string, error) {
	r.lines = append(r.lines, strings.Join(args, " "))
	if r.code != 0 {
		return r.out, chocoStatus(r.code)
	}
	return r.out, nil
}

func fakeChoco(r *chocoRan) chocoProvider {
	return chocoProvider{x: r, path: "choco", safe: func(...string) error { return nil }}
}

func TestChocolateyScanReadsTheLimitedOutput(t *testing.T) {
	r := &chocoRan{code: 2, out: "Warning: something\r\n7zip|22.1|23.1|false\r\ngit|2.40.0|2.41.0|true\r\ngone|1.0|1.0|false\r\n-x|1|2|false\r\n"}
	got, err := fakeChoco(r).Scan(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].Name != "7zip" || got[0].Current != "22.1" || got[0].Target != "23.1" || got[0].Blocked != "" || got[1].Blocked != chocoPinned {
		t.Errorf("%+v", got)
	}
	for _, word := range []string{"outdated", "--yes", "--limit-output"} {
		if !strings.Contains(r.lines[0], word) {
			t.Errorf("%q lacks %s", r.lines[0], word)
		}
	}
}

func TestChocolateyExitStatuses(t *testing.T) {
	for _, c := range []struct {
		code int
		says string
	}{
		{0, ""}, {2, ""}, {1641, ""}, {3010, ""},
		{1, "Chocolatey failed"}, {350, "restart waiting"}, {1604, "suspended"}, {1605, "Chocolatey failed"},
	} {
		r := &chocoRan{code: c.code}
		err := fakeChoco(r).Apply(context.Background(), []model.Update{{Name: "git"}, {Name: "7zip"}})
		if (c.says == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%d: %v", c.code, err)
		}
		if len(r.lines) != 2 || !strings.HasPrefix(r.lines[0], "upgrade git --skip-if-not-installed --yes") {
			t.Errorf("%d: %q", c.code, r.lines)
		}
	}
}

func TestChocolateyRefusesWhatIsNoPackageOrNotAdministrators(t *testing.T) {
	for _, name := range []string{"all", "ALL", "--source=x", "a b", ""} {
		r := &chocoRan{}
		if fakeChoco(r).Apply(context.Background(), []model.Update{{Name: name}}) == nil || len(r.lines) != 0 {
			t.Errorf("%q was passed to choco", name)
		}
	}
	r := &chocoRan{}
	p := fakeChoco(r)
	p.safe = func(...string) error { return errors.New("belongs to somebody") }
	if _, err := p.Scan(context.Background()); err == nil || len(r.lines) != 0 {
		t.Errorf("choco was run though it is not the administrators': %v", err)
	}
}
