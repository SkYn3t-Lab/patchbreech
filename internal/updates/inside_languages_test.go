// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func TestWhatLanguagesHaveOutOfDate(t *testing.T) {
	out := `#ask pip
[{"name": "requests", "version": "2.30.0", "latest_version": "2.34.0", "latest_filetype": "wheel"}]

#end pip 0
#ask npm
{
  "npm": {"current": "10.1.0", "wanted": "12.0.1", "latest": "12.0.1", "dependent": "lib"}
}

#end npm 1
#ask npm
{
  "express": {"current": "4.18.0", "wanted": "4.22.0", "latest": "5.2.0"},
  "absent": {"wanted": "1.0.0", "latest": "1.0.0"},
  "npm": {"current": "10.1.0", "wanted": "12.0.1", "latest": "12.0.1"}
}

#end npm 1
#ask gem
json (2.6.1 < 2.18.0)
default: something else

#end gem 0
`
	found, failed := parseLanguages(out)
	var got []string
	for _, u := range found {
		got = append(got, fmt.Sprintf("%s %s %s %s", u.Provider, u.Name, u.Current, u.Target))
	}
	if want := "gem json 2.6.1 2.18.0|npm express 4.18.0 5.2.0|npm npm 10.1.0 12.0.1|pip requests 2.30.0 2.34.0"; strings.Join(got, "|") != want || len(failed) != 0 {
		t.Errorf("%v, failed %v", got, failed)
	}
	for text, want := range map[string]int{
		"#ask npm\n\n#end npm 0\n":                                  0,
		"#ask pip\n[]\n#end pip 0\n":                                0,
		"#ask npm\n{\"error\": {\"code\": \"E1\"}}\n\n#end npm 1\n": 1,
		"#ask pip\n\n#end pip 1\n#ask gem\n\n#end gem 1\n":          2,
		"#ask npm\n\n#end npm 1\n":                                  1,
	} {
		if found, failed := parseLanguages(text); len(found) != 0 || len(failed) != want {
			t.Errorf("%q: %+v, failed %v", text, found, failed)
		}
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the script itself is not checked: no sh on this machine")
	}
	if out, err := exec.Command("sh", "-n", "-c", languageScript).CombinedOutput(); err != nil {
		t.Errorf("the script is not one: %v %s", err, out)
	}
}
