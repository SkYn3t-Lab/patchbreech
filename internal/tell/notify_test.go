// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func run() *Report {
	return &Report{Containers: []Container{
		{Name: "web", ImageName: "nginx:1", CurrentImageID: "sha256:aaaaaaaaaaaaaaaa", LatestImageID: "sha256:bbbbbbbbbbbbbbbb", State: Updated},
		{Name: "db", ImageName: "postgres:16", State: Failed, Error: "no\nanswer"},
		{Name: "old", ImageName: "x@sha256:1", State: Skipped, Error: "pinned"},
		{Name: "idle", ImageName: "redis", State: Fresh},
	}}
}

func TestWhatIsToldDependsOnWhen(t *testing.T) {
	quiet := &Report{Containers: []Container{{Name: "idle", State: Fresh}}}
	updated := &Report{Containers: []Container{{Name: "web", State: Updated}}}
	for _, c := range []struct {
		when string
		each bool
		r    *Report
		want int
	}{
		{"always", false, quiet, 1}, {"changes", false, quiet, 0}, {"changes", false, updated, 1},
		{"failures", false, updated, 0}, {"failures", false, run(), 1},
		{"changes", true, run(), 2}, {"failures", true, run(), 1}, {"always", true, quiet, 1},
	} {
		n := &Notifier{when: c.when, each: c.each}
		if got := len(n.parts(c.r)); got != c.want {
			t.Errorf("when=%s each=%v: %d messages, want %d", c.when, c.each, got, c.want)
		}
	}
}

func TestTheDefaultAndAWatchtowerTemplate(t *testing.T) {
	// The report template of Watchtower's documentation, shortened.
	theirs := `{{- if .Report -}}{{- with .Report -}}{{len .Scanned}} Scanned, {{len .Updated}} Updated, {{len .Restarted}} Restarted, {{len .Failed}} Failed
{{- range .Updated}}
- {{.Name}} ({{.ImageName}}): {{.CurrentImageID.ShortID}} updated to {{.LatestImageID.ShortID}}{{with .Changelog}} {{.}}{{end}}
{{- end -}}{{- end -}}{{- end -}}`
	for text, want := range map[string]string{
		theirs:          "4 Scanned, 1 Updated, 0 Restarted, 1 Failed\n- web (nginx:1): aaaaaaaaaaaa updated to bbbbbbbbbbbb",
		defaultTemplate: "- db (postgres:16): failed: no\nanswer",
		`{{ToUpper .Host}} {{.Title | ToLower}}{{range .Entries}}x{{end}}`: "HOST1 updates",
	} {
		tmpl, err := parseTemplate(text)
		if err != nil {
			t.Fatal(err)
		}
		got, err := render(tmpl, templateData{Title: "Updates", Host: "host1", Report: run()})
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("%v: %q is not in %q", err, want, got)
		}
	}
	loop, _ := parseTemplate(`{{range .Report.All}}{{printf "%100000d" 1}}{{end}}`)
	if _, err := render(loop, templateData{Report: run()}); err == nil {
		t.Error("a message with no end was taken")
	}
}

func TestPorcelain(t *testing.T) {
	var b bytes.Buffer
	if err := Porcelain(&b, "v1", run()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "db (postgres:16): Failed Error: no answer\n") || strings.Count(b.String(), "\n") != 4 {
		t.Errorf("v1: %q", b.String())
	}
	b.Reset()
	Porcelain(&b, "json", run())
	if !strings.Contains(b.String(), `{"name":"web","image":"nginx:1","image_id":"aaaaaaaaaaaa","latest_image_id":"bbbbbbbbbbbb","state":"Updated","update_available":false}`) {
		t.Errorf("json: %s", b.String())
	}
}

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		text    string
		most    int
		inBytes bool
		parts   int
	}{{"", 10, false, 0}, {"short", 10, false, 1}, {"aaaa\nbbbb\ncccc", 9, false, 2}, {strings.Repeat("é", 25), 10, false, 3}, {strings.Repeat("é", 25), 10, true, 5}} {
		got := split(c.text, c.most, c.inBytes)
		if len(got) != c.parts {
			t.Errorf("%q: %q", c.text, got)
		}
		for _, p := range got {
			if !utf8.ValidString(p) || utf8.RuneCountInString(p) > c.most {
				t.Errorf("part %q", p)
			}
		}
	}
}

func TestWatchtowersOlderSettingsBecomeAddresses(t *testing.T) {
	env := map[string]string{
		"WATCHTOWER_NOTIFICATIONS":                      "email,slack msteams gotify",
		"WATCHTOWER_NOTIFICATION_EMAIL_FROM":            "a@example.com",
		"WATCHTOWER_NOTIFICATION_EMAIL_TO":              "b@example.com",
		"WATCHTOWER_NOTIFICATION_EMAIL_SERVER":          "mail.example.com",
		"WATCHTOWER_NOTIFICATION_EMAIL_SERVER_USER":     "u@example.com",
		"WATCHTOWER_NOTIFICATION_EMAIL_SERVER_PASSWORD": "p@ss",
		"WATCHTOWER_NOTIFICATION_SLACK_HOOK_URL":        "https://hooks.slack.com/services/A/B/C",
		"WATCHTOWER_NOTIFICATION_MSTEAMS_HOOK_URL":      "https://prod.example.com/w?sig=1",
		"WATCHTOWER_NOTIFICATION_GOTIFY_URL":            "http://gotify.example.com/",
		"WATCHTOWER_NOTIFICATION_GOTIFY_TOKEN":          "Atok",
	}
	got, err := fromWatchtower(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"smtp://u%40example.com:p%40ss@mail.example.com:25/?fromaddress=a%40example.com&toaddresses=b%40example.com",
		"slack://hook:A-B-C@webhook?botname=watchtower",
		"teams://?host=https%3A%2F%2Fprod.example.com%2Fw%3Fsig%3D1",
		"gotify://gotify.example.com/Atok?disabletls=yes",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%q", got)
	}
	for _, a := range got {
		if _, err := parseAddress(a); err != nil {
			t.Error(err)
		}
	}
	env = map[string]string{"WATCHTOWER_NOTIFICATIONS": "shoutrrr"}
	if _, err := fromWatchtower(func(k string) string { return env[k] }); err == nil {
		t.Error("an unknown kind was passed over")
	}
}

func TestOneFailingDoesNotStopTheOthers(t *testing.T) {
	e, at := listen(t)
	s, err := parseAddresses("# comment\n\ngeneric://127.0.0.1:1/x?disabletls=yes\ngeneric://" + at + "/y?disabletls=yes\n")
	if err != nil || len(s) != 2 {
		t.Fatal(s, err)
	}
	(&Notifier{senders: s}).send(context.Background(), message{body: "b"})
	if len(e.got) != 1 {
		t.Errorf("%d arrived", len(e.got))
	}
}
