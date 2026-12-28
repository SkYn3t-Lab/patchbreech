// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"testing"
)

// TestPgLiveStoreNumbers writes numbers of a day the three ways there are
// on a real server and reads them back: written over, added to, kept as the
// greater; several of one name in one change; and nothing of a change that
// was given up.
func TestPgLiveStoreNumbers(t *testing.T) {
	s := pgLiveStore(t, pgLiveDatabase(t))
	if _, err := s.load(); err != nil {
		t.Fatal(err)
	}
	write := func(ops ...numberOp) {
		t.Helper()
		for _, op := range ops {
			if err := s.noteNumbers(op); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.commit(); err != nil {
			t.Fatal(err)
		}
	}
	read := func(from, to string, tags bool) map[dayNumber]int64 {
		t.Helper()
		rows, err := s.numbers(from, to, tags)
		if err != nil {
			t.Fatal(err)
		}
		out := map[dayNumber]int64{}
		for i, r := range rows {
			if i > 0 && rows[i-1].Day > r.Day {
				t.Errorf("the days are not oldest first: %s before %s", rows[i-1].Day, r.Day)
			}
			v := r.Value
			r.Value = 0
			if _, twice := out[r]; twice {
				t.Errorf("%+v was read twice", r)
			}
			out[r] = v
		}
		return out
	}
	const one, two = "2026-10-01", "2026-10-02"
	write(
		numberOp{numberSet, []dayNumber{{one, "", "devices", 10}, {one, "", "current", 4}, {one, "tag:site:north", "devices", 6}}},
		numberOp{numberAdd, []dayNumber{{one, "", "installed", 3}, {one, "", "installed", 2}, {one, "", "left:critical:7", 1}}},
		numberOp{numberMax, []dayNumber{{one, "", "left_longest:critical", 5}, {one, "", "left_longest:critical", 9}}},
	)
	got := read(one, one, true)
	for key, want := range map[dayNumber]int64{
		{Day: one, Name: "devices"}:                          10,
		{Day: one, Name: "current"}:                          4,
		{Day: one, Scope: "tag:site:north", Name: "devices"}: 6,
		{Day: one, Name: "installed"}:                        5,
		{Day: one, Name: "left:critical:7"}:                  1,
		{Day: one, Name: "left_longest:critical"}:            9,
	} {
		if v, ok := got[key]; !ok || v != want {
			t.Errorf("%+v is %d (there: %v), want %d", key, v, ok, want)
		}
	}
	if len(got) != 6 {
		t.Errorf("the day holds %d numbers, want 6: %v", len(got), got)
	}

	// Later the same day, and on the next.
	write(
		numberOp{numberSet, []dayNumber{{one, "", "devices", 11}, {two, "", "devices", 12}}},
		numberOp{numberAdd, []dayNumber{{one, "", "installed", 4}, {two, "", "installed", 1}}},
		numberOp{numberMax, []dayNumber{{one, "", "left_longest:critical", 7}, {one, "", "left_longest:low", 2}}},
	)
	got = read(one, two, false)
	for key, want := range map[dayNumber]int64{
		{Day: one, Name: "devices"}:               11,
		{Day: one, Name: "current"}:               4,
		{Day: one, Name: "installed"}:             9,
		{Day: one, Name: "left_longest:critical"}: 9,
		{Day: one, Name: "left_longest:low"}:      2,
		{Day: two, Name: "devices"}:               12,
		{Day: two, Name: "installed"}:             1,
	} {
		if v, ok := got[key]; !ok || v != want {
			t.Errorf("after a second change %+v is %d (there: %v), want %d", key, v, ok, want)
		}
	}
	for key := range got {
		if key.Scope != "" {
			t.Errorf("asked for the fleet alone and was given %+v", key)
		}
	}
	if only := read(two, two, true); len(only) != 2 {
		t.Errorf("the second day alone holds %d numbers, want 2: %v", len(only), only)
	}

	// How things stand is written in place of the day's tags, and over the
	// fleet's numbers; another day's tags and what happened are left.
	write(numberOp{numberSet, []dayNumber{{two, "tag:site:north", "devices", 6}, {two, "tag:site:gone", "devices", 2}}})
	write(numberOp{numberStand, []dayNumber{{two, "", "devices", 13}, {two, "tag:site:north", "devices", 7}}})
	got = read(one, two, true)
	for key, want := range map[dayNumber]int64{
		{Day: two, Name: "devices"}:                          13,
		{Day: two, Name: "installed"}:                        1,
		{Day: two, Scope: "tag:site:north", Name: "devices"}: 7,
		{Day: one, Scope: "tag:site:north", Name: "devices"}: 6,
	} {
		if v, ok := got[key]; !ok || v != want {
			t.Errorf("after how things stand was written %+v is %d (there: %v), want %d", key, v, ok, want)
		}
	}
	if _, there := got[dayNumber{Day: two, Scope: "tag:site:gone", Name: "devices"}]; there {
		t.Error("a tag with no device any more is left standing for the day")
	}

	// A name with what a text column cannot hold is kept all the same.
	write(numberOp{numberSet, []dayNumber{{two, "tag:site:a\x00b", "devices", 1}}})
	if n := pgLiveCount(t, s, "SELECT count(*) FROM daily_numbers WHERE day = '2026-10-02' AND scope LIKE 'tag:site:a%'"); n != 1 {
		t.Errorf("a tag with a zero byte in its name: %d rows", n)
	}
}
