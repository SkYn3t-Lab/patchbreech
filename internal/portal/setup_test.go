// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// setupFile is a document with something in every section, each thing named
// by what goes before it.
const setupFile = `{
 "settings": {"session_hours": "8"},
 "roles": [{"name": "patcher", "about": "installs and restarts", "grants": {"devices": "write", "install": "write", "restart": "write"}}],
 "tags": [{"name": "site:berlin"}, {"name": "linux", "by_rule": true, "os": "linux"}],
 "scripts": [
  {"name": "nginx answers", "shell": "sh", "body": "curl -fsS http://127.0.0.1/\n"},
  {"name": "start nginx", "shell": "sh", "body": "systemctl start nginx\n"}
 ],
 "held": [{"pattern": "postgresql-*", "tag": "site:berlin", "why": "the upgrade is planned for March"}],
 "software_rules": [{"name": "no telnet", "pattern": "telnetd", "must": "absent"}],
 "package_checks": [{"name": "nginx still answers", "package": "nginx*", "tag": "linux", "script": "nginx answers", "repair": "start nginx"}],
 "vendor_releases": [{"name": "gh", "path": "/usr/local/bin/gh", "repo": "cli/cli", "file": "gh_{version}_linux_amd64.tar.gz", "sum": "gh_{version}_checksums.txt", "tag": "linux"}],
 "jobs": [{"title": "Security fixes, nightly", "policy": true, "schedule": "0 3 * * *", "tags": ["linux"], "exclude_tags": ["site:berlin"], "updates": "security", "min_age_days": 3,
   "exclude": ["linux-image-*"], "before": [{"do": "refresh"}], "after": [{"do": "script", "script": "nginx answers"}], "restart": "if-required"}]
}`

func setupKey(t *testing.T, s *site) func(method, path, body string) (int, string) {
	t.Helper()
	s.account("alex", "admin")
	grants := map[string]string{}
	for _, a := range areas {
		switch {
		case a.KeyWrite:
			grants[a.ID] = levelWrite
		case a.KeyRead:
			grants[a.ID] = levelRead
		}
	}
	ask := s.asker(s.key("alex", KeyScope{Grants: grants, Devices: devicesAll}))
	return func(method, path, body string) (int, string) { return ask(method, path, body, nil) }
}

func applied(t *testing.T, code int, said string) setupAnswer {
	t.Helper()
	var a setupAnswer
	if code != 200 {
		t.Fatalf("%d %s", code, said)
	}
	if err := json.Unmarshal([]byte(said), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a setupAnswer) says() string {
	var out []string
	for _, c := range a.Changes {
		out = append(out, fmt.Sprintf("%s %s %s %v", c.Did, c.Section, c.Name, c.Fields))
	}
	return strings.Join(out, "\n")
}

func TestASetupDocumentIsAppliedOnceAndSaysTheSameWhenRead(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ask := setupKey(t, s)

	// Looked at first: nothing is made, and every change is named.
	before := func() string { _, said := ask("GET", setupPath, ""); return said }
	was := before()
	code, said := ask("PUT", setupPath+"?dry_run=true", setupFile)
	dry := applied(t, code, said)
	// The site has the tag linux already, by that same rule.
	if !dry.DryRun || len(dry.Changes) != 10 {
		t.Fatalf("a dry run names %d changes:\n%s", len(dry.Changes), dry.says())
	}
	if before() != was {
		t.Fatal("a dry run changed something")
	}

	code, said = ask("PUT", setupPath, setupFile)
	did := applied(t, code, said)
	if did.DryRun || did.says() != dry.says() {
		t.Fatalf("it did\n%s\nand had said\n%s", did.says(), dry.says())
	}

	// A second time there is nothing to do, and neither is there with what
	// the portal itself writes of it, which makes no difference pruned.
	code, said = ask("PUT", setupPath, setupFile)
	if again := applied(t, code, said); len(again.Changes) != 0 {
		t.Errorf("applied again it changes\n%s", again.says())
	}
	whole := before()
	code, said = ask("PUT", setupPath+"?prune=true", whole)
	if again := applied(t, code, said); len(again.Changes) != 0 || len(again.NotInFile) != 0 {
		t.Errorf("its own document changes\n%s\nand leaves %v", again.says(), again.NotInFile)
	}
	for _, want := range []string{`"script": "nginx answers"`, `"schedule": "0 3 * * *"`, `"session_hours": "8"`, `"os": "linux"`} {
		if !strings.Contains(whole, want) {
			t.Errorf("the document does not hold %s", want)
		}
	}

	// It fits another portal, where every ID is another one.
	other := newSite(t)
	askOther := setupKey(t, other)
	code, said = askOther("PUT", setupPath, whole)
	applied(t, code, said)
	if _, there := askOther("GET", setupPath, ""); there != whole {
		t.Errorf("another portal says of the same document\n%s\nand not\n%s", there, whole)
	}
}

func TestASetupDocumentChangesInPlaceAndDeletesOnlyWhenAsked(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ask := setupKey(t, s)
	code, said := ask("PUT", setupPath, setupFile)
	applied(t, code, said)
	jobs := func() []Job {
		jobs, _, _, _, _ := s.p.snapshot()
		return slices.DeleteFunc(jobs, func(j Job) bool { return j.Title != "Security fixes, nightly" })
	}
	was := jobs()

	changed := strings.NewReplacer(`"0 3 * * *"`, `"0 4 * * *"`, `"os": "linux"`, `"os": "linux", "arch": "amd64"`, `"why": "the upgrade is planned for March"`, `"why": "April"`,
		`"name": "no telnet"`, `"name": "never telnet"`, `systemctl start nginx`, `service nginx start`, `"repair": "start nginx"`, `"repair": "nginx answers"`,
		`"about": "installs and restarts"`, `"about": "patches"`, `"sum": "gh_{version}_checksums.txt"`, `"sum": "sums.txt"`).Replace(setupFile)
	code, said = ask("PUT", setupPath, changed)
	did := applied(t, code, said)
	want := `change roles patcher [about]
change tags linux [arch]
change scripts start nginx [body]
change held postgresql-* on the tag site:berlin [why]
change software_rules packages named telnetd must not be installed [name]
change package_checks nginx still answers [repair]
change vendor_releases gh on the tag linux [sum]
change jobs Security fixes, nightly [schedule]`
	if did.says() != want {
		t.Errorf("it did\n%s\nwant\n%s", did.says(), want)
	}
	now := jobs()
	if len(now) != 1 || now[0].ID != was[0].ID || !now[0].Created.Equal(was[0].Created) || now[0].Cron != "0 4 * * *" || now[0].LastRun.IsZero() {
		t.Errorf("the job is another one, or does not count from now: %+v", now)
	}

	// What the document does not name stays, and is named in the answer: the
	// job and the script, and the site's own Nightly and tidy.
	small := `{"scripts": [{"name": "nginx answers", "body": "curl -fsS http://127.0.0.1/\n"}], "jobs": []}`
	code, said = ask("PUT", setupPath, small)
	left := applied(t, code, said)
	if len(left.Changes) != 0 || len(left.NotInFile) != 4 {
		t.Errorf("it did %q and names as left %v", left.says(), left.NotInFile)
	}
	// A script that a check still runs cannot go: the check is in no section
	// of this document, so it stays. What went before it is done.
	code, said = ask("PUT", setupPath+"?prune=true", strings.Replace(small, `"scripts": [{"name": "nginx answers", "body": "curl -fsS http://127.0.0.1/\n"}]`, `"scripts": []`, 1))
	if code != 409 || !strings.Contains(said, "nginx still answers") || len(jobs()) != 0 {
		t.Errorf("%d %s, and %d jobs", code, said, len(jobs()))
	}
	// With the check gone too, the scripts go, after it.
	code, said = ask("PUT", setupPath+"?prune=true", `{"scripts": [], "package_checks": []}`)
	if gone := applied(t, code, said); gone.says() != "delete package_checks nginx still answers []\ndelete scripts nginx answers []\ndelete scripts start nginx []\ndelete scripts tidy []" {
		t.Errorf("it did\n%s", gone.says())
	}
	// Settings are never deleted, whatever is asked.
	code, said = ask("PUT", setupPath+"?prune=true", `{"settings": {}}`)
	if none := applied(t, code, said); len(none.Changes)+len(none.NotInFile) != 0 {
		t.Errorf("%s %v", none.says(), none.NotInFile)
	}
	if s.p.Cfg().SessionHours != 8 {
		t.Error("the setting is not what the document said")
	}
}

func TestASetupDocumentIsLookedOverBeforeAnythingIsChanged(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	ask := setupKey(t, s)
	_, was := ask("GET", setupPath, "")
	for _, c := range []struct{ name, body, want string }{
		{"no JSON", `tags:`, "send a document"},
		{"two documents", `{} {}`, "after the end"},
		{"a misspelled section", `{"tag": []}`, "unknown field"},
		{"a misspelled field", `{"tags": [{"name": "a", "by_rules": true}]}`, "unknown field"},
		{"a setting there is not", `{"tags": [{"name": "new"}], "settings": {"no_such": "1"}}`, "there is no such setting"},
		{"a setting out of bounds", `{"tags": [{"name": "new"}], "settings": {"session_hours": "0"}}`, "between"},
		{"the same twice", `{"tags": [{"name": "new"}, {"name": "New"}]}`, "twice"},
		{"something without a name", `{"scripts": [{"body": "x"}]}`, "no name"},
		{"a built-in role", `{"roles": [{"name": "admin", "grants": {}}]}`, "built in"},
		{"a permission there is not", `{"roles": [{"name": "patcher", "grants": {"everything": "write"}}]}`, "no permission named"},
		{"a rule on a tag put on by hand", `{"tags": [{"name": "new", "os": "linux"}]}`, "by_rule"},
		{"a tag nobody makes", `{"tags": [{"name": "new"}], "held": [{"pattern": "x", "tag": "gone"}]}`, "there is no tag called \"gone\""},
		{"a device there is not", `{"tags": [{"name": "new"}], "held": [{"pattern": "x", "device": "nowhere"}]}`, "there is no device called"},
		{"a tag and a device", `{"held": [{"pattern": "x", "tag": "a", "device": "b"}]}`, "not both"},
		{"half a limit", `{"held": [{"pattern": "x", "limit_name": "y"}]}`, "go together"},
		{"a script nobody makes", `{"package_checks": [{"name": "c", "package": "p", "script": "none"}]}`, "there is no script called"},
		{"a step there is not", `{"jobs": [{"title": "j", "schedule": "0 3 * * *", "tags": ["new"], "before": [{"do": "dance"}]}], "tags": [{"name": "new"}]}`, "a step does"},
		{"a schedule that is none", `{"jobs": [{"title": "j", "schedule": "at night", "tags": ["new"], "updates": "all"}], "tags": [{"name": "new"}]}`, "schedule"},
		{"a job for no device", `{"jobs": [{"title": "j", "schedule": "0 3 * * *", "updates": "all"}]}`, "at least one device or tag"},
		{"a policy's field on a job", `{"jobs": [{"title": "j", "schedule": "0 3 * * *", "tags": ["new"], "updates": "all", "approve": true}], "tags": [{"name": "new"}]}`, "for a policy"},
		{"a definition with an ID", `{"vendor_releases": [{"id": "x", "name": "gh", "path": "/usr/local/bin/gh", "file": "f"}]}`, "has no ID"},
	} {
		if code, said := ask("PUT", setupPath, c.body); code != 400 || !strings.Contains(strings.ReplaceAll(said, `\"`, `"`), c.want) {
			t.Errorf("%s: %d %s, want %q", c.name, code, said, c.want)
		}
	}
	if code, said := ask("PUT", setupPath+"?dry_run=yes", `{}`); code != 400 {
		t.Errorf("a dry run that is neither true nor false: %d %s", code, said)
	}
	// Everything that is wrong is said at once.
	if _, said := ask("PUT", setupPath, `{"held": [{"pattern": "x", "tag": "gone"}, {"pattern": "y", "device": "nowhere"}]}`); !strings.Contains(said, "gone") || !strings.Contains(said, "nowhere") {
		t.Errorf("not all of it is said: %s", said)
	}
	if _, now := ask("GET", setupPath, ""); now != was {
		t.Errorf("a refused document changed something:\n%s", now)
	}
}

// A document is no way around a permission: each section needs what its page
// needs, and a job what the job does.
func TestASetupDocumentNeedsWhatItsSectionsNeed(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	s.account("alex", "admin")
	key := func(grants map[string]string) func(string, string, string, any) (int, string) {
		return s.asker(s.key("alex", KeyScope{Grants: grants, Devices: devicesAll}))
	}
	settings := map[string]string{areaSettings: levelWrite}
	settingsAlone := key(settings)
	_, said := settingsAlone("GET", setupPath, "", nil)
	var doc map[string]json.RawMessage
	json.Unmarshal([]byte(said), &doc)
	var left []string
	json.Unmarshal(doc["left_out"], &left)
	slices.Sort(left)
	if want := []string{"held", "jobs", "package_checks", "roles", "scripts", "software_rules", "tags", "vendor_releases"}; doc["settings"] == nil || !slices.Equal(left, want) {
		t.Errorf("a key for the settings reads %s", said)
	}
	for _, body := range []string{`{"roles": []}`, `{"tags": []}`, `{"scripts": []}`, `{"held": []}`, `{"software_rules": []}`, `{"package_checks": []}`, `{"vendor_releases": []}`, `{"jobs": []}`} {
		if code, said := settingsAlone("PUT", setupPath+"?dry_run=true", body, nil); code != 403 {
			t.Errorf("%s with a key for the settings alone: %d %s", body, code, said)
		}
	}
	jobs := map[string]string{areaSettings: levelWrite, areaJobs: levelWrite, areaTags: levelWrite}
	job := `{"tags": [{"name": "new"}], "jobs": [{"title": "j", "schedule": "0 3 * * *", "tags": ["new"], "updates": "all"}]}`
	if code, said := key(jobs)("PUT", setupPath, job, nil); code == 200 || !strings.Contains(said, "install") {
		t.Errorf("a job that installs, with a key that may not: %d %s", code, said)
	}
	if code, said := s.asker(s.key("alex", KeyScope{Grants: settings, Devices: devicesTagged, Tags: []string{"linux"}}))("GET", setupPath, "", nil); code != 403 {
		t.Errorf("a key for some devices reads it: %d %s", code, said)
	}
}
