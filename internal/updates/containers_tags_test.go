// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"strings"
	"testing"
)

func TestNewestTag(t *testing.T) {
	nginx := strings.Fields("latest 1 1.30 1.30.1 1.30.2 1.30.10 1.31.0 2.0.0 1.30.11-rc1 1.30.12-alpine stable 1.30.9-alpine3.20 1.30.9-alpine3.21 1.30.99.1 sha-1234567")
	for _, c := range []struct {
		repo, current, follow, next, migration string
	}{
		{"library/nginx", "1.30.1", "1.30", "1.30.10", ""},
		{"library/nginx", "1.30.1", "1.30.x", "1.30.10", ""},
		{"library/nginx", "1.30.1", "1", "1.31.0", ""},
		{"library/nginx", "1.30.1", "any", "2.0.0", ""},
		{"library/nginx", "1.30.10", "1.30", "", ""},
		{"library/nginx", "1.31.0", "1.30", "", ""}, // never back
		{"library/nginx", "1.30.9-alpine3.20", "1.30", "1.30.9-alpine3.21", ""},
		{"library/nginx", "1.30.9-alpine", "1.30", "1.30.12-alpine", ""},
		{"library/nginx", "1.30", "any", "", ""}, // two numbers follow two
		{"library/postgres", "1.30.1", "any", "1.31.0", "2.0.0"},
		{"library/mariadb", "1.30.1", "any", "1.30.10", "2.0.0"},
		{"library/mariadb", "1.30.1", "1.31", "", "1.31.0"},
	} {
		line, err := followLine(c.follow)
		if err != nil {
			t.Fatal(err)
		}
		next, migration, err := newestTag(c.repo, c.current, nginx, line)
		if err != nil || next != c.next || migration != c.migration {
			t.Errorf("%s:%s on %s: %q and %q (%v), want %q and %q", c.repo, c.current, c.follow, next, migration, err, c.next, c.migration)
		}
	}
	if _, _, err := newestTag("library/nginx", "latest", nginx, nil); err == nil {
		t.Error("latest has no version to follow")
	}
	for tag, want := range map[string]string{"v2.1.0-ls45": "v2.1.0-ls112", "2024.06.9": "2024.10.1"} {
		all := strings.Fields("v2.1.0-ls45 v2.1.0-ls112 v2.1.0-ls99 2.2.0-ls1 2024.06.9 2024.10.1 2024.9.30")
		if next, _, err := newestTag("x/app", tag, all, nil); err != nil || next != want {
			t.Errorf("%s: %q (%v), want %q", tag, next, err, want)
		}
	}
}

func TestFollowLineRefusesWhatIsNoLine(t *testing.T) {
	for _, bad := range []string{"", "latest", "1.30-alpine", "^1.30", "1..2"} {
		if line, err := followLine(bad); err == nil {
			t.Errorf("%q was read as %q", bad, line)
		}
	}
}

func TestDatabaseMajorVersionInsideAnImage(t *testing.T) {
	image := func(env ...any) map[string]any { return map[string]any{"Env": env} }
	for _, c := range []struct {
		old, fresh map[string]any
		want       string
	}{
		{image("PATH=/bin", "PG_MAJOR=17"), image("PG_MAJOR=18"), "17 to 18"},
		{image("PG_MAJOR=17", "PG_VERSION=17.2"), image("PG_MAJOR=17", "PG_VERSION=17.4"), ""},
		{image("MARIADB_VERSION=1:11.4.2+maria~ubu2404"), image("MARIADB_VERSION=1:11.4.9+maria~ubu2404"), ""},
		{image("MARIADB_VERSION=1:11.4.2+maria~ubu2404"), image("MARIADB_VERSION=1:11.8.1+maria~ubu2404"), "11.4 to 11.8"},
		{image("MYSQL_MAJOR=8.4"), image("MYSQL_MAJOR=9.5"), "8.4 to 9.5"},
		{image("REDIS_VERSION=7.4.1"), image("REDIS_VERSION=7.4.2"), ""},
		{image("PATH=/bin"), image("PATH=/bin"), ""},
		{map[string]any{}, map[string]any{}, ""},
	} {
		if got := crossesDatabase(c.old, c.fresh); got != c.want {
			t.Errorf("%v to %v: %q, want %q", c.old, c.fresh, got, c.want)
		}
	}
}
