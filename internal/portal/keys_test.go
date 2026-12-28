// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// oldRank is how the three roles were told apart before a role was a level
// in each area: by one number.
var oldRank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

// rol is the built-in role of a name, and no role for any other name.
func rol(name string) Role { return builtInRoles[name] }

// keyWith is a key with these levels, for every device.
func keyWith(grants map[string]string) APIKey {
	return APIKey{Label: "k", Scope: KeyScope{Grants: grants, Devices: devicesAll}}
}

func whyOf(no *refusal) (string, bool) {
	if no == nil {
		return "", false
	}
	return no.why, no.hidden
}

func TestKeyRefuses(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.Local)
	web := &Device{ID: "a", Name: "web-01", Tags: []string{"linux", "web"}}
	db := &Device{ID: "b", Name: "db-01", Tags: []string{"linux", "db"}}
	reads := keyWith(map[string]string{areaDevices: levelRead, areaJobs: levelRead})
	installs := keyWith(map[string]string{areaInstall: levelWrite})
	jobs := keyWith(map[string]string{areaJobs: levelWrite})
	webOnly := APIKey{Scope: KeyScope{Grants: map[string]string{areaDevices: levelWrite}, Devices: devicesTagged, Tags: []string{"web", "gone"}}}
	chosen := APIKey{Scope: KeyScope{Grants: map[string]string{areaDevices: levelWrite}, Devices: devicesChosen, IDs: []string{"a"}}}
	ended := keyWith(map[string]string{areaInstall: levelWrite})
	ended.Scope.Until = "2026-10-06"
	today := keyWith(map[string]string{areaDevices: levelRead})
	today.Scope.Until = "2026-10-07"
	nowhere := APIKey{Scope: KeyScope{Grants: map[string]string{areaDevices: levelWrite}}}
	noTags := APIKey{Scope: KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesTagged}}
	wrong := keyWith(map[string]string{areaInventory: levelWrite, areaInstall: levelRead, areaTags: "admin"})
	for _, c := range []struct {
		name        string
		key         APIKey
		role        string
		area, level string
		d           *Device
		want        string // "" for allowed
		hidden      bool
	}{
		{"what is granted at read is read", reads, "viewer", areaDevices, levelRead, db, "", false},
		{"and not written", reads, "admin", areaDevices, levelWrite, nil, "this key needs the permission devices at the level write, and has it at the level read", false},
		{"what is not granted is not read", reads, "admin", areaInventory, levelRead, nil, "this key needs the permission inventory at the level read, and has no access to it", false},
		{"nor is anything else", reads, "admin", areaActivity, levelRead, nil, "this key needs the permission activity at the level read, and has no access to it", false},
		{"nor done", reads, "admin", areaInstall, levelWrite, nil, "this key needs the permission install at the level write, and has no access to it", false},
		{"write includes read", jobs, "operator", areaJobs, levelRead, nil, "", false},
		{"and writes", jobs, "operator", areaJobs, levelWrite, nil, "", false},
		{"a key made to install installs", installs, "operator", areaInstall, levelWrite, web, "", false},
		{"and does not restart", installs, "operator", areaRestart, levelWrite, web, "this key needs the permission restart at the level write, and has no access to it", false},
		{"and reads no device", installs, "operator", areaDevices, levelRead, nil, "this key needs the permission devices at the level read, and has no access to it", false},
		{"its owner made a viewer, it does nothing", installs, "viewer", areaInstall, levelWrite, web, "this key's account has the role viewer, which does not have the permission install at the level write", false},
		{"a viewer's key with write still reads", jobs, "viewer", areaJobs, levelRead, nil, "", false},
		{"and does not write", jobs, "viewer", areaJobs, levelWrite, nil, "this key's account has the role viewer, which does not have the permission jobs at the level write", false},
		{"an account with no role reads nothing", reads, "", areaDevices, levelRead, nil, "this key's account has no role", false},
		{"every key knows what it is", installs, "viewer", areaKey, levelRead, nil, "", false},
		{"but there is nothing to write there", installs, "admin", areaKey, levelWrite, nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"a key for some tags sees a device with one", webOnly, "operator", areaDevices, levelRead, web, "", false},
		{"and acts on it", webOnly, "operator", areaDevices, levelWrite, web, "", false},
		{"another device does not exist for it", webOnly, "operator", areaDevices, levelRead, db, "there is nothing with that ID", true},
		{"nor to act on", webOnly, "operator", areaDevices, levelWrite, db, "there is nothing with that ID", true},
		{"what it lacks is said before any device is looked at", webOnly, "operator", areaInstall, levelWrite, db, "this key needs the permission install at the level write, and has no access to it", false},
		{"a key for chosen devices sees a chosen one", chosen, "operator", areaDevices, levelWrite, web, "", false},
		{"and no other", chosen, "operator", areaDevices, levelRead, db, "there is nothing with that ID", true},
		{"a device with the chosen one's name and another ID is another", chosen, "operator", areaDevices, levelRead, &Device{ID: "c", Name: "web-01"}, "there is nothing with that ID", true},
		{"a key for tags with no tag has no device", noTags, "admin", areaDevices, levelRead, web, "there is nothing with that ID", true},
		{"a key that has ended does nothing", ended, "admin", areaInstall, levelWrite, web, "this key ended on 2026-10-06", false},
		{"not even knowing what it is", ended, "admin", areaKey, levelRead, nil, "this key ended on 2026-10-06", false},
		{"a key works on its last day", today, "admin", areaDevices, levelRead, nil, "", false},
		{"a key that does not say which devices does nothing", nowhere, "admin", areaDevices, levelRead, nil, "this key does not say which devices it is for, so it is for none", false},
		{"not even knowing what it is", nowhere, "admin", areaKey, levelRead, nil, "this key does not say which devices it is for, so it is for none", false},
		{"a key with no scope at all does nothing", APIKey{}, "admin", areaKey, levelRead, nil, "this key does not say which devices it is for, so it is for none", false},
		{"an area that does not exist is refused", jobs, "admin", "everything", levelRead, nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"so is no area at all", jobs, "admin", "", "", nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"so is a level that does not exist", jobs, "admin", areaJobs, "admin", nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"so is a level the area does not have", reads, "admin", areaInventory, levelWrite, nil, "this part of the API does not say what it needs, so no key may use it", false},
		{"a level the area does not have, written into a key, is no access", wrong, "admin", areaInventory, levelRead, nil, "this key needs the permission inventory at the level read, and has no access to it", false},
		{"for an area with nothing to read too", wrong, "admin", areaInstall, levelWrite, nil, "this key needs the permission install at the level write, and has no access to it", false},
		{"and a level that is no level", wrong, "admin", areaTags, levelRead, nil, "this key needs the permission tags at the level read, and has no access to it", false},
	} {
		got, hidden := whyOf(apiGrant{Owner: "alex", Role: rol(c.role), Key: c.key}.refuses(c.area, c.level, c.d, now))
		if got != c.want || hidden != c.hidden {
			t.Errorf("%s: got %q (hidden %v), want %q (hidden %v)", c.name, got, hidden, c.want, c.hidden)
		}
	}
	if no := (apiGrant{Role: rol("admin"), Key: today}).refuses(areaDevices, levelRead, nil, now.Add(24*time.Hour)); no == nil || no.why != "this key ended on 2026-10-07" {
		t.Errorf("the day after its last day: got %v", no)
	}
}

// Every area at every level it can be given, asked for at every level it
// has: a key gets what it was given and nothing in any other area.
func TestEveryAreaAtEveryLevel(t *testing.T) {
	now := time.Now()
	rank := map[string]int{"": 0, levelRead: 1, levelWrite: 2}
	checked := 0
	for _, given := range keyAreas {
		for _, have := range []string{"", levelRead, levelWrite} {
			if have != "" && !given.has(have) {
				continue
			}
			g := apiGrant{Owner: "alex", Role: rol("admin"), Key: keyWith(map[string]string{given.ID: have})}
			for _, asked := range keyAreas {
				for _, need := range []string{levelRead, levelWrite} {
					if !asked.has(need) {
						continue
					}
					checked++
					allowed := g.refuses(asked.ID, need, nil, now) == nil
					if want := asked.ID == given.ID && rank[have] >= rank[need]; allowed != want {
						t.Errorf("a key with %s at %q, asked for %s at %s: allowed %v, want %v", given.ID, have, asked.ID, need, allowed, want)
					}
				}
			}
		}
	}
	if checked < 200 {
		t.Errorf("checked %d combinations: the areas are no longer read", checked)
	}
	// Each area says what its levels let a key do, and has at least one.
	seen := map[string]bool{}
	for _, a := range keyAreas {
		if a.ID == areaKey || a.ID == "" || a.Name == "" || seen[a.ID] || (a.Read == "" && a.Write == "") {
			t.Errorf("the area %+v is not one a key can be given", a)
		}
		seen[a.ID] = true
	}
}

func TestKeyAndJobs(t *testing.T) {
	now := time.Now()
	devices := []Device{
		{ID: "a", Name: "web-01", Tags: []string{"linux", "web"}},
		{ID: "b", Name: "db-01", Tags: []string{"linux", "db"}},
	}
	g := func(areas []string, tags ...string) apiGrant {
		s := KeyScope{Grants: map[string]string{}, Devices: devicesAll}
		for _, a := range areas {
			s.Grants[a] = levelWrite
		}
		if len(tags) > 0 {
			s.Devices, s.Tags = devicesTagged, tags
		}
		return apiGrant{Owner: "alex", Role: rol("operator"), Key: APIKey{Scope: s}}
	}
	only := func(ids ...string) apiGrant {
		return apiGrant{Owner: "alex", Role: rol("operator"), Key: APIKey{Scope: KeyScope{Grants: map[string]string{areaJobs: levelWrite}, Devices: devicesChosen, IDs: ids}}}
	}
	lacks := func(area string) string {
		return "this key needs the permission " + area + " at the level write, and has no access to it"
	}
	install := &Job{Devices: []string{"a"}, Select: model.Selection{Mode: "security"}, Reboot: "never", Pre: []model.Action{{Kind: "refresh"}}}
	restarts := &Job{Devices: []string{"a"}, Select: model.Selection{Mode: "all"}, Reboot: "if-required"}
	check := &Job{Devices: []string{"a"}, Select: model.Selection{Mode: "none"}, Reboot: "never", Pre: []model.Action{{Kind: "refresh"}}}
	linux := &Job{Tags: []string{"linux"}, Select: model.Selection{Mode: "none"}, Reboot: "never"}
	for _, c := range []struct {
		name string
		g    apiGrant
		j    *Job
		want string
	}{
		{"jobs alone does not install", g([]string{areaJobs}), install, lacks(areaInstall)},
		{"jobs and install does", g([]string{areaJobs, areaInstall}), install, ""},
		{"but a restart is its own thing", g([]string{areaJobs, areaInstall}), restarts, lacks(areaRestart)},
		{"an install that refreshes first is an install", g([]string{areaInstall}), install, ""},
		{"a job that only refreshes is a check, which is writing to devices", g([]string{areaJobs}), check, lacks(areaDevices)},
		{"and reading devices is not enough for it", apiGrant{Role: rol("operator"), Key: keyWith(map[string]string{areaJobs: levelWrite, areaDevices: levelRead})}, check, "this key needs the permission devices at the level write, and has it at the level read"},
		{"a job with a script step needs scripts", g([]string{areaJobs, areaInstall, areaRestart, areaDevices}), &Job{Devices: []string{"a"}, Reboot: "never", Pre: []model.Action{{Kind: "script", Script: "s1"}}}, lacks(areaScripts)},
		{"and runs with it", g([]string{areaJobs, areaScripts}), &Job{Devices: []string{"a"}, Reboot: "never", Post: []model.Action{{Kind: "script", Script: "s1"}}}, ""},
		{"a restart that is a step is a restart", g([]string{areaJobs}), &Job{Devices: []string{"a"}, Reboot: "never", Post: []model.Action{{Kind: "reboot"}}}, lacks(areaRestart)},
		{"a step of an unknown kind needs everything", g([]string{areaJobs, areaDevices}), &Job{Devices: []string{"a"}, Reboot: "never", Pre: []model.Action{{Kind: "something-new"}}}, lacks(areaInstall)},
		{"a job within the key's devices", g(nil, "web"), &Job{Devices: []string{"a"}, Reboot: "never"}, ""},
		{"a job on a tag that reaches another device", g(nil, "web"), linux, "this key is for devices tagged web only, and this job would reach others"},
		{"a key for every device may reach them all", g(nil), linux, ""},
		{"a key for chosen devices sets going a job that names one", only("a"), &Job{Devices: []string{"a"}, Reboot: "never"}, ""},
		{"not one that names another as well", only("a"), &Job{Devices: []string{"a", "b"}, Reboot: "never"}, "this key is for chosen devices only, and this job would reach others"},
		{"nor one that chooses by tag, even a tag only its own device carries", only("a"), &Job{Tags: []string{"web"}, Reboot: "never"}, "this key is for chosen devices only, and this job chooses its devices by tag"},
		{"a key that has ended sets nothing going", apiGrant{Role: rol("operator"), Key: APIKey{Scope: KeyScope{Devices: devicesAll, Until: "2020-01-01"}}}, &Job{Devices: []string{"a"}, Reboot: "never"}, "this key ended on 2020-01-01"},
	} {
		if got, _ := whyOf(c.g.refusesJob(c.j, devices, now)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// A job held within some tags never touches a device without one,
	// whatever else it says.
	held := &Job{Tags: []string{"linux"}, Devices: []string{"b"}, Within: []string{"web"}}
	if got := held.targets(devices); len(got) != 1 || got[0].ID != "a" {
		t.Errorf("a job held within web touches %v", got)
	}
	web := g(nil, "web")
	if !web.seesJob(held, devices, now) {
		t.Error("a key does not see a job held to its own devices")
	}
	if web.seesJob(linux, devices, now) {
		t.Error("a key for web sees a job that reaches db-01")
	}
	if web.seesJob(&Job{Tags: []string{"nothing-has-this"}}, devices, now) {
		t.Error("a key for some devices sees a job that touches none and is held to nothing")
	}
	if !g(nil).seesJob(linux, devices, now) {
		t.Error("a key for every device does not see a job")
	}
	if !only("a").seesJob(&Job{Devices: []string{"a"}}, devices, now) || only("a").seesJob(linux, devices, now) || only("a").seesJob(held, devices, now) == false {
		t.Error("a key for chosen devices sees jobs other than those on its devices alone")
	}
	if only("a").seesJob(&Job{Tags: []string{"nothing-has-this"}, Within: []string{"web"}}, devices, now) {
		t.Error("a key for chosen devices sees a job that touches no device")
	}
}

func TestCheckScope(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.Local)
	tags := map[string]*Tag{"web": {Name: "web"}, "db": {Name: "db"}}
	devices := map[string]string{"a": "web-01", "b": "db-01"}
	read := map[string]string{areaDevices: levelRead}
	for _, c := range []struct {
		name  string
		scope KeyScope
		role  string
		ok    bool
	}{
		{"one thing to read, everywhere, no end", KeyScope{Grants: read, Devices: devicesAll}, "viewer", true},
		{"nothing granted", KeyScope{Devices: devicesAll}, "admin", false},
		{"nothing granted, said as none", KeyScope{Grants: map[string]string{areaDevices: "none", areaJobs: ""}, Devices: devicesAll}, "admin", false},
		{"a viewer's key cannot be made to write", KeyScope{Grants: map[string]string{areaDevices: levelWrite}, Devices: devicesAll}, "viewer", false},
		{"an operator's can", KeyScope{Grants: map[string]string{areaDevices: levelWrite, areaJobs: levelWrite}, Devices: devicesAll}, "operator", true},
		{"an area that does not exist", KeyScope{Grants: map[string]string{areaDevices: levelRead, "delete": levelWrite}, Devices: devicesAll}, "admin", false},
		{"even at no access", KeyScope{Grants: map[string]string{areaDevices: levelRead, "delete": "none"}, Devices: devicesAll}, "admin", false},
		{"the area every key has is not one to choose", KeyScope{Grants: map[string]string{areaKey: levelRead}, Devices: devicesAll}, "admin", false},
		{"a level that does not exist", KeyScope{Grants: map[string]string{areaDevices: "admin"}, Devices: devicesAll}, "admin", false},
		{"writing where there is only reading", KeyScope{Grants: map[string]string{areaInventory: levelWrite}, Devices: devicesAll}, "admin", false},
		{"reading where there is only doing", KeyScope{Grants: map[string]string{areaInstall: levelRead}, Devices: devicesAll}, "admin", false},
		{"devices not said", KeyScope{Grants: read}, "admin", false},
		{"devices said in a way that does not exist", KeyScope{Grants: read, Devices: "some"}, "admin", false},
		{"every device and a tag", KeyScope{Grants: read, Devices: devicesAll, Tags: []string{"web"}}, "admin", false},
		{"every device and a device", KeyScope{Grants: read, Devices: devicesAll, IDs: []string{"a"}}, "admin", false},
		{"tags with none", KeyScope{Grants: read, Devices: devicesTagged}, "admin", false},
		{"a tag that does not exist", KeyScope{Grants: read, Devices: devicesTagged, Tags: []string{"web", "nope"}}, "admin", false},
		{"tags that do", KeyScope{Grants: read, Devices: devicesTagged, Tags: []string{"web", "db", "web"}}, "admin", true},
		{"tags and a device", KeyScope{Grants: read, Devices: devicesTagged, Tags: []string{"web"}, IDs: []string{"a"}}, "admin", false},
		{"chosen devices with none", KeyScope{Grants: read, Devices: devicesChosen}, "admin", false},
		{"a device that does not exist", KeyScope{Grants: read, Devices: devicesChosen, IDs: []string{"a", "zzz"}}, "admin", false},
		{"a device named and not given by its ID", KeyScope{Grants: read, Devices: devicesChosen, IDs: []string{"web-01"}}, "admin", false},
		{"devices that do", KeyScope{Grants: read, Devices: devicesChosen, IDs: []string{"b", "a", "b"}}, "admin", true},
		{"chosen devices and a tag", KeyScope{Grants: read, Devices: devicesChosen, IDs: []string{"a"}, Tags: []string{"web"}}, "admin", false},
		{"a last day in the past", KeyScope{Grants: read, Devices: devicesAll, Until: "2026-10-06"}, "admin", false},
		{"today", KeyScope{Grants: read, Devices: devicesAll, Until: "2026-10-07"}, "admin", true},
		{"what is not a date", KeyScope{Grants: read, Devices: devicesAll, Until: "tomorrow"}, "admin", false},
	} {
		out, err := checkScope(c.scope, rol(c.role), tags, devices, now)
		if (err == nil) != c.ok {
			t.Errorf("%s: got %v", c.name, err)
		}
		if c.name == "tags that do" && strings.Join(out.Tags, ",") != "db,web" {
			t.Errorf("%s: kept %v", c.name, out.Tags)
		}
		if c.name == "devices that do" && strings.Join(out.IDs, ",") != "a,b" {
			t.Errorf("%s: kept %v", c.name, out.IDs)
		}
		if err == nil && out.From != "" {
			t.Errorf("%s: a new key is marked as made before: %q", c.name, out.From)
		}
	}
	// What is made is exactly what was asked for.
	out, err := checkScope(KeyScope{Grants: map[string]string{areaJobs: levelWrite, areaTags: levelRead, areaInstall: "none"}, Devices: devicesAll, Until: "2026-11-06", From: fromBeforeScopes}, rol("admin"), tags, devices, now)
	want := KeyScope{Grants: map[string]string{areaJobs: levelWrite, areaTags: levelRead}, Devices: devicesAll, Until: "2026-11-06"}
	if err != nil || !reflect.DeepEqual(out, want) {
		t.Errorf("made %+v (%v), want %+v", out, err, want)
	}
}

func TestKeyEnd(t *testing.T) {
	now := time.Date(2026, 10, 7, 23, 30, 0, 0, time.Local)
	for _, c := range []struct{ ends, date, want string }{
		{"7", "", "2026-10-14"},
		{"30", "", "2026-11-06"},
		{"60", "", "2026-12-06"},
		{"90", "", "2027-01-05"},
		{"date", "2026-12-24", "2026-12-24"},
		{"never", "", ""},
		{"", "", "refused"},
		{"45", "", "refused"},
		{"date", "", "refused"},
		{"30", "2026-12-24", "refused"},
		{"never", "2026-12-24", "refused"},
	} {
		got, err := keyEnd(c.ends, c.date, now)
		if err != nil {
			got = "refused"
		}
		if got != c.want {
			t.Errorf("ends %q with the date %q: got %q, want %q", c.ends, c.date, got, c.want)
		}
	}
	// How close to its end a key is, and what the account page says of it.
	names := map[string]string{"a": "web-01"}
	key := func(until string) APIKey {
		return APIKey{Scope: KeyScope{Grants: map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaTags: levelRead}, Devices: devicesChosen, IDs: []string{"a", "gone"}, Until: until}}
	}
	for _, c := range []struct{ until, want string }{
		{"", ""}, {"2026-10-06", ""}, {"2026-10-07", "ends today"}, {"2026-10-08", "ends in 1 day"}, {"2026-10-14", "ends in 7 days"}, {"2026-10-15", ""}, {"2026-11-06", ""},
	} {
		if got := keyRows([]APIKey{key(c.until)}, names, now)[0].Ends; got != c.want {
			t.Errorf("a key whose last day is %q is marked %q, want %q", c.until, got, c.want)
		}
	}
	row := keyRows([]APIKey{key("")}, names, now)[0]
	if row.Granted != "devices: read and write; install: write; tags: read" || row.Where != "only 1 chosen device, and 1 device removed since" || row.WhereOf != "key:"+row.ID || len(row.Permissions) != len(keyAreas) {
		t.Errorf("the account page says %q for %q with %d permissions", row.Granted, row.Where, len(row.Permissions))
	}
	levels := map[string]string{}
	for _, p := range row.Permissions {
		levels[p.Name] = p.Level
	}
	if levels["Devices and their updates"] != "read and write" || levels["Installing updates"] != "write" || levels["Tags"] != "read" || levels["Jobs and policies"] != "no access" || levels["Inventory"] != "no access" {
		t.Errorf("the account page lists the levels as %v", levels)
	}
}

// oldRefuses is what decided for a key in 0.33.0, before areas, kept here
// word for word in what it allows so that a key from then can be shown to
// be held to exactly the same now.
func oldRefuses(scoped bool, may, tags []string, until, role, need string, d *Device, now time.Time) (refused, hidden bool) {
	if until != "" && now.Format("2006-01-02") > until {
		return true, false
	}
	switch need {
	case "read":
		if oldRank[role] < oldRank["viewer"] {
			return true, false
		}
	case "check", "install", "restart", "scripts", "jobs":
		if oldRank[role] < oldRank["operator"] {
			return true, false
		}
		if scoped && !model.Has(may, need) {
			return true, false
		}
	default:
		return true, false
	}
	if d != nil && scoped && len(tags) > 0 {
		for _, t := range tags {
			if model.Has(d.Tags, t) {
				return false, false
			}
		}
		return true, true
	}
	return false, false
}

// A key kept as 0.33.0 and earlier kept them is read into today's terms
// and is held to exactly what it was: nothing more, nothing less.
func TestKeysFromBeforeAreHeldToTheSame(t *testing.T) {
	now := time.Date(2026, 10, 7, 12, 0, 0, 0, time.Local)
	allRead := map[string]string{areaDevices: levelRead, areaJobs: levelRead, areaInventory: levelRead, areaVulns: levelRead, areaTags: levelRead, areaActivity: levelRead, areaOverview: levelRead}
	with := func(more map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range allRead {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	// Each kind, as it lies in the file, and what it must become.
	for _, c := range []struct {
		name, kept string
		want       KeyScope
	}{
		{"from before keys had a scope", `{"id":"1","hash":"h","label":"old","created":"2026-10-01T10:00:00Z"}`,
			KeyScope{From: fromBeforeScopes, Devices: devicesAll, Grants: with(map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaRestart: levelWrite, areaScripts: levelWrite, areaJobs: levelWrite})}},
		{"made to read", `{"id":"2","hash":"h","label":"reads","scoped":true}`,
			KeyScope{From: fromActions, Devices: devicesAll, Grants: allRead}},
		{"made to install until a day", `{"id":"3","hash":"h","label":"installs","scoped":true,"may":["install"],"until":"2026-11-01"}`,
			KeyScope{From: fromActions, Devices: devicesAll, Until: "2026-11-01", Grants: with(map[string]string{areaInstall: levelWrite})}},
		{"made for tagged devices", `{"id":"4","hash":"h","label":"web","scoped":true,"may":["check","jobs"],"tags":["web"]}`,
			KeyScope{From: fromActions, Devices: devicesTagged, Tags: []string{"web"}, Grants: with(map[string]string{areaDevices: levelWrite, areaJobs: levelWrite})}},
		{"made for everything", `{"id":"5","hash":"h","label":"all","scoped":true,"may":["check","install","restart","scripts","jobs"]}`,
			KeyScope{From: fromActions, Devices: devicesAll, Grants: with(map[string]string{areaDevices: levelWrite, areaInstall: levelWrite, areaRestart: levelWrite, areaScripts: levelWrite, areaJobs: levelWrite})}},
	} {
		var k APIKey
		if err := json.Unmarshal([]byte(c.kept), &k); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(k.Scope, c.want) {
			t.Errorf("a key %s is read as %+v, want %+v", c.name, k.Scope, c.want)
		}
		if k.ID == "" || k.Hash != "h" || k.Label == "" {
			t.Errorf("a key %s lost what identifies it: %+v", c.name, k)
		}
		// Kept again, it is in today's terms, and reads back the same.
		again, err := json.Marshal(k)
		if err != nil || strings.Contains(string(again), `"may"`) || strings.Contains(string(again), `"scoped"`) || !strings.Contains(string(again), `"scope":{`) {
			t.Errorf("a key %s is kept again as %s (%v)", c.name, again, err)
		}
		var back APIKey
		if err := json.Unmarshal(again, &back); err != nil || !reflect.DeepEqual(back, k) {
			t.Errorf("a key %s reads back as %+v (%v), want %+v", c.name, back, err, k)
		}
	}
	// A scope that is in the file is taken as it is, whatever else is there.
	var both APIKey
	json.Unmarshal([]byte(`{"id":"6","scoped":true,"may":["install"],"scope":{"devices":"all","grants":{"tags":"read"}}}`), &both)
	if !reflect.DeepEqual(both.Scope, KeyScope{Devices: devicesAll, Grants: map[string]string{areaTags: levelRead}}) {
		t.Errorf("a key with a scope and the fields of before is read as %+v", both.Scope)
	}
	var empty APIKey
	json.Unmarshal([]byte(`{"id":"7","scope":{}}`), &empty)
	if (apiGrant{Role: rol("admin"), Key: empty}).refuses(areaKey, levelRead, nil, now) == nil {
		t.Error("a key whose scope is empty does something")
	}

	// Every key of before, at every role, for everything the API of then
	// could be asked: the answer now is the answer then.
	web := &Device{ID: "a", Name: "web-01", Tags: []string{"linux", "web"}}
	db := &Device{ID: "b", Name: "db-01", Tags: []string{"linux", "db"}}
	type ask struct{ area, level string }
	then := map[string][]ask{
		"read":  {{areaKey, levelRead}, {areaDevices, levelRead}, {areaJobs, levelRead}, {areaInventory, levelRead}, {areaVulns, levelRead}, {areaTags, levelRead}, {areaActivity, levelRead}, {areaOverview, levelRead}},
		"check": {{areaDevices, levelWrite}}, "install": {{areaInstall, levelWrite}}, "restart": {{areaRestart, levelWrite}},
		"scripts": {{areaScripts, levelWrite}}, "jobs": {{areaJobs, levelWrite}},
	}
	asked := 0
	for _, a := range keyAreas {
		for _, l := range []string{levelRead, levelWrite} {
			if a.has(l) {
				asked++
			}
		}
	}
	covered := 0
	for _, asks := range then {
		covered += len(asks)
	}
	// What a key can be given since: changing tags, adding and ending
	// devices, writing scripts, seeing and changing the settings and what
	// is arranged for the fleet, reading the logs, and seeing and setting
	// up reports. A key of before has none of them, whatever it was made
	// with.
	since := []ask{{areaTags, levelWrite}, {areaEnrollment, levelWrite}, {areaScriptEditing, levelWrite}, {areaSettings, levelRead},
		{areaSettings, levelWrite}, {areaLogs, levelRead}, {areaReports, levelRead}, {areaReports, levelWrite}, {areaAccounts, levelRead}, {areaAccounts, levelWrite}}
	// Seeing the saved scripts is new as well, and comes with running
	// them: a key of before sees them only when it could run them.
	const follows = 1
	if covered+len(since)+follows != asked+1 {
		t.Errorf("the API of before is compared in %d places, and there are %d levels to have: an area was added, and a key of before must be shown to have no access to it", covered+len(since)+follows, asked+1)
	}
	actions := []string{"check", "install", "restart", "scripts", "jobs"}
	var mays [][]string
	for bits := 0; bits < 1<<len(actions); bits++ {
		var may []string
		for i, a := range actions {
			if bits&(1<<i) != 0 {
				may = append(may, a)
			}
		}
		mays = append(mays, may)
	}
	compared := 0
	for _, scoped := range []bool{false, true} {
		for _, may := range mays {
			for _, tags := range [][]string{nil, {"web"}, {"db", "gone"}} {
				for _, until := range []string{"", "2026-10-06", "2026-10-07", "2026-12-01"} {
					k := APIKey{Scope: scopeFromBefore(scoped, may, tags, until)}
					if limited := scoped && len(tags) > 0; k.Scope.limited() != limited {
						t.Errorf("a key of before (scoped %v, tags %v) is for some devices only: %v, want %v", scoped, tags, k.Scope.limited(), limited)
					}
					for _, role := range []string{"", "viewer", "operator", "admin"} {
						compared++
						if k.Scope.level(areaScripts) == "" && (apiGrant{Role: rol(role), Key: k}).refuses(areaScripts, levelRead, nil, now) == nil {
							t.Errorf("scoped %v may %v tags %v until %q, role %q: a key of before that ran no scripts sees them", scoped, may, tags, until, role)
						}
						for _, a := range since {
							compared++
							if (apiGrant{Role: rol(role), Key: k}).refuses(a.area, a.level, nil, now) == nil {
								t.Errorf("scoped %v may %v tags %v until %q, role %q: a key of before has %s at %s", scoped, may, tags, until, role, a.area, a.level)
							}
						}
						for _, d := range []*Device{nil, web, db} {
							for need, asks := range then {
								wasRefused, wasHidden := oldRefuses(scoped, may, tags, until, role, need, d, now)
								for _, a := range asks {
									compared++
									no := apiGrant{Role: rol(role), Key: k}.refuses(a.area, a.level, d, now)
									if (no != nil) != wasRefused || (no != nil && no.hidden != wasHidden) {
										t.Errorf("scoped %v may %v tags %v until %q, role %q, %s on %v: then refused %v (hidden %v), now %v", scoped, may, tags, until, role, need, d, wasRefused, wasHidden, no)
									}
								}
							}
						}
					}
				}
			}
		}
	}
	if compared < 50000 {
		t.Errorf("compared %d answers: the comparison no longer runs", compared)
	}
}

// An area added to the portal is no access for every key that exists, of
// every kind, until a person makes a key with it.
func TestANewAreaIsNoAccessForEveryKey(t *testing.T) {
	now := time.Now()
	before, beforeKeys := areas, keyAreas
	defer func() { areas, keyAreas = before, beforeKeys }()
	every := map[string]string{}
	for _, a := range keyAreas {
		every[a.ID] = levelRead
		if a.has(levelWrite) {
			every[a.ID] = levelWrite
		}
	}
	keys := map[string]APIKey{
		"from before scopes":        {Scope: scopeFromBefore(false, nil, nil, "")},
		"made with every action":    {Scope: scopeFromBefore(true, []string{"check", "install", "restart", "scripts", "jobs"}, nil, "")},
		"made to read":              {Scope: scopeFromBefore(true, nil, nil, "")},
		"made with every area":      keyWith(every),
		"made with every area, old": {Scope: KeyScope{Devices: devicesAll, Grants: every, From: fromBeforeScopes}},
	}
	areas = append(append([]permArea{}, before...), permArea{"weather", "Weather", "see the weather", "make weather", true, true})
	keyAreas = keyAreasOf(areas)
	for name, k := range keys {
		// Its owner holds everything, the new area too: the key does not.
		g := apiGrant{Role: everything(), Key: k}
		for _, level := range []string{levelRead, levelWrite} {
			if got, _ := whyOf(g.refuses("weather", level, nil, now)); got != "this key needs the permission weather at the level "+level+", and has no access to it" {
				t.Errorf("a key %s, asked for the new area at %s: %q", name, level, got)
			}
		}
		if strings.Contains(k.Scope.GrantWords(), "weather") {
			t.Errorf("a key %s is described with the new area: %s", name, k.Scope.GrantWords())
		}
		for _, p := range keyRows([]APIKey{k}, nil, now)[0].Permissions {
			if p.Name == "Weather" && p.Level != "no access" {
				t.Errorf("a key %s is listed with the new area at %q", name, p.Level)
			}
		}
		// And it still has what it had.
		if g.refuses(areaDevices, levelRead, nil, now) != nil {
			t.Errorf("a key %s lost what it had", name)
		}
	}
}

func TestMakingAKey(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "alex", "operator", "a-long-password-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.AddAccount("administrator", "vera", "viewer", "a-long-password-2", ""); err != nil {
		t.Fatal(err)
	}
	token, _ := p.NewEnrollToken()
	id, _, err := p.Enroll(token, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	key, err := p.NewAPIKey("alex", " the  dashboard ", "shown on the wall", KeyScope{Grants: map[string]string{areaInstall: levelWrite, areaDevices: levelRead}, Devices: devicesChosen, IDs: []string{id}, Until: until})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "pb_") {
		t.Fatalf("not a key: %q", key)
	}
	p.mu.Lock()
	k := p.accounts["alex"].Keys[0]
	var said string
	for _, e := range p.events {
		if strings.Contains(e.What, "Made the API key") {
			said = e.What
		}
	}
	p.mu.Unlock()
	want := KeyScope{Grants: map[string]string{areaInstall: levelWrite, areaDevices: levelRead}, Devices: devicesChosen, IDs: []string{id}, Until: until}
	if !reflect.DeepEqual(k.Scope, want) || k.Label != "the dashboard" || k.About != "shown on the wall" || k.Ended() {
		t.Errorf("the new key was kept as %+v", k)
	}
	if want := `Made the API key "the dashboard" with devices: read; install: write, for only 1 chosen device, until ` + until; said != want {
		t.Errorf("the record says %q, want %q", said, want)
	}
	read := map[string]string{areaDevices: levelRead}
	for name, bad := range map[string]func() (string, error){
		"for a tag that does not exist": func() (string, error) {
			return p.NewAPIKey("alex", "x", "", KeyScope{Grants: read, Devices: devicesTagged, Tags: []string{"no-such-tag"}})
		},
		"for a device that does not exist": func() (string, error) {
			return p.NewAPIKey("alex", "x", "", KeyScope{Grants: read, Devices: devicesChosen, IDs: []string{"ffffffffffff"}})
		},
		"with no permission": func() (string, error) { return p.NewAPIKey("alex", "x", "", KeyScope{Devices: devicesAll}) },
		"with no name": func() (string, error) {
			return p.NewAPIKey("alex", " ", "", KeyScope{Grants: read, Devices: devicesAll})
		},
		"with markup in its description": func() (string, error) {
			return p.NewAPIKey("alex", "x", "<b>", KeyScope{Grants: read, Devices: devicesAll})
		},
		"with a description too long": func() (string, error) {
			return p.NewAPIKey("alex", "x", strings.Repeat("a", 201), KeyScope{Grants: read, Devices: devicesAll})
		},
		"that writes, for a viewer": func() (string, error) {
			return p.NewAPIKey("vera", "x", "", KeyScope{Grants: map[string]string{areaJobs: levelWrite}, Devices: devicesAll})
		},
	} {
		if _, err := bad(); err == nil {
			t.Errorf("a key %s was made", name)
		}
	}
	p.mu.Lock()
	made := len(p.accounts["alex"].Keys) + len(p.accounts["vera"].Keys)
	p.mu.Unlock()
	if made != 1 {
		t.Errorf("%d keys exist, want the one", made)
	}
}

// The API itself, asked over HTTP: every endpoint with a key of every
// single permission at every level, what a refusal says, and what an
// answer leaves out for a key without the area it belongs to.
func TestKeysOverHTTP(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	p.api(mux)
	endpoints := p.webAPI(mux)
	call := func(method, path, bearer, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if err := p.AddAccount("administrator", "alex", "operator", "a-long-password-1", ""); err != nil {
		t.Fatal(err)
	}
	enroll := func(name, report string) string {
		token, _ := p.NewEnrollToken()
		id, secret, err := p.Enroll(token, name)
		if err != nil {
			t.Fatal(err)
		}
		if code, body := call("POST", "/api/v1/report", id+"."+secret, report); code != 200 {
			t.Fatalf("the report of %s: %d %s", name, code, body)
		}
		return id
	}
	web := enroll("web-01", `{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.33.0","interval":3600,"providers":["apt"],"updates":[{"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true,"cves":["CVE-2026-0002"],"severity":"high"}],"asset":{"maker":"Dell Inc.","serial":"ABC1234"},"software":[{"kind":"apt","name":"openssl","version":"3.0.13"}]}`)
	db := enroll("db-01", `{"hostname":"db-01","os":"linux","arch":"amd64","agent":"0.33.0","interval":3600,"providers":["apt"],"updates":[],"software":[{"kind":"apt","name":"openssl","version":"3.0.99"}]}`)
	if err := p.SaveTag("administrator", Tag{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetDeviceTags("administrator", web, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	job := &Job{Title: "Nightly", Devices: []string{web}, When: "recurring", Cron: "0 3 * * *", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}}
	if err := p.SaveJob("administrator", job); err != nil {
		t.Fatal(err)
	}
	// A run that waits, for the request that calls one off.
	check := &Job{Title: "Check", Devices: []string{web}, When: "now", Reboot: "never", Enabled: true, Select: model.Selection{Mode: "none"}, Pre: []model.Action{{Kind: "refresh"}}}
	if err := p.SaveJob("administrator", check); err != nil {
		t.Fatal(err)
	}
	run := ""
	_, waiting, _, _, _ := p.snapshot()
	for _, w := range waiting {
		if w.JobID == check.ID {
			run = w.ID
		}
	}
	if run == "" {
		t.Fatal("the check made no run")
	}
	made := 0
	mk := func(s KeyScope) string {
		// More keys are made here than an account may have: each makes room.
		p.mu.Lock()
		p.accounts["alex"].Keys = nil
		p.mu.Unlock()
		made++
		key, err := p.NewAPIKey("alex", "key "+strconv.Itoa(made), "", s)
		if err != nil {
			t.Fatalf("making a key with %+v: %v", s, err)
		}
		return key
	}
	path := func(e apiEndpoint) (method, url, body string) {
		method, url, _ = strings.Cut(e.Request, " ")
		url = strings.ReplaceAll(url, "/devices/{id}", "/devices/"+web)
		url = strings.ReplaceAll(url, "/jobs/{id}", "/jobs/"+job.ID)
		url = strings.ReplaceAll(url, "{action}", "disable")
		url = strings.ReplaceAll(url, "/runs/{id}", "/runs/"+run)
		// The tag made by the request before is the one deleted, and the
		// site's own tag the one that is put on.
		url = strings.ReplaceAll(url, "/tags/{name}/devices", "/tags/web/devices")
		url = strings.ReplaceAll(url, "/tags/{name}", "/tags/fresh")
		if url == "/api/v2/software" {
			url += "?name=openssl"
		}
		// A job that does nothing to its devices, so that making it needs
		// the jobs area alone; an install says what to install.
		switch {
		case method == "POST" && url == "/api/v2/tags":
			body = `{"name":"fresh"}`
		case strings.HasSuffix(url, "/tags/web/devices"):
			body = `{"devices":["` + web + `"],"on":true}`
		case method == "PUT":
			body = `{"tags":["web"]}`
		case strings.HasSuffix(url, "/install"):
			body = `{"updates":"security"}`
		case method == "POST":
			body = `{"title":"x","devices":["` + web + `"]}`
		}
		return method, url, body
	}
	rank := map[string]int{"": 0, levelRead: 1, levelWrite: 2}
	// What an operator's role does not have, so that no key of one may:
	// TestWhoMayChangeTheFleetThroughTheAPI,
	// TestWhoMayArrangeThroughTheAPI and
	// TestWhoMayReachSettingsLogsAndReports ask those requests as an admin.
	notAnOperators := map[string]bool{areaEnrollment: true, areaScriptEditing: true, areaSettings: true, areaLogs: true, areaAccounts: true}
	// What an administrator arranges is asked here with nothing to act
	// on, so a key that may is answered that there is no such thing or
	// that the request says too little: anything but a refusal.
	arranged := func(url string) bool {
		for _, part := range []string{"/scripts", "/held", "/software-rules", "/package-checks", "/vendor-releases", "/reports", "/goals", "/tags/from-file", "/expected-devices"} {
			if strings.HasPrefix(url, "/api/v2"+part) {
				return true
			}
		}
		return false
	}
	asked := 0
	for _, given := range keyAreas {
		for _, have := range []string{levelRead, levelWrite} {
			if !given.has(have) {
				continue
			}
			// These keys are an operator's.
			if notAnOperators[given.ID] {
				continue
			}
			key := mk(KeyScope{Grants: map[string]string{given.ID: have}, Devices: devicesAll})
			for _, e := range endpoints {
				asked++
				method, url, body := path(e)
				code, answer := call(method, url, key, body)
				allowed := e.Permission == areaKey || e.Permission == given.ID && rank[have] >= rank[e.Level]
				switch {
				case allowed && arranged(url) && code != 401 && code != 403:
				case allowed && (code < 200 || code > 299):
					t.Errorf("a key with %s at %s, asking %s: %d %s", given.ID, have, e.Request, code, answer)
				case !allowed:
					has := "has no access to it"
					if e.Permission == given.ID {
						has = "has it at the level " + have
					}
					want := `{"error":"this key needs the permission ` + e.Permission + ` at the level ` + e.Level + `, and ` + has + `"}`
					if notAnOperators[e.Permission] {
						want = `{"error":"this key's account has the role operator, which does not have the permission ` + e.Permission + ` at the level ` + e.Level + `"}`
					}
					if code != 403 || answer != want {
						t.Errorf("a key with %s at %s, asking %s: %d %s, want 403 %s", given.ID, have, e.Request, code, answer, want)
					}
				}
			}
		}
	}
	if len(endpoints) < 15 || asked < 200 {
		t.Errorf("asked %d times of %d endpoints: the API is no longer read", asked, len(endpoints))
	}
	// Every level an area offers is one something needs: an endpoint, or a
	// job that does it. An area that can only be read offers no write.
	needed := map[keyNeed]bool{{areaInstall, levelWrite}: true, {areaDevices, levelWrite}: true, {areaRestart, levelWrite}: true, {areaScripts, levelWrite}: true}
	for _, e := range endpoints {
		needed[keyNeed{e.Permission, e.Level}] = true
	}
	for _, a := range keyAreas {
		for _, l := range []string{levelRead, levelWrite} {
			if a.has(l) && !needed[keyNeed{a.ID, l}] {
				t.Errorf("the area %s offers the level %s, and nothing needs it", a.ID, l)
			}
		}
	}

	// What belongs to another area is left out of an answer.
	var d apiDevice
	_, answer := call("GET", "/api/v2/devices/"+web, mk(KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}), "")
	json.Unmarshal([]byte(answer), &d)
	if d.Name != "web-01" || len(d.Updates) != 1 || d.Asset != nil || d.Updates[0].Fixes != nil || d.Updates[0].Rated != "" || strings.Contains(answer, "ABC1234") || strings.Contains(answer, "CVE-") {
		t.Errorf("a key for devices alone is told of the hardware or of what an update fixes: %s", answer)
	}
	_, answer = call("GET", "/api/v2/patches", mk(KeyScope{Grants: map[string]string{areaDevices: levelRead}, Devices: devicesAll}), "")
	if !strings.Contains(answer, `"curl"`) || strings.Contains(answer, "CVE-") || strings.Contains(answer, "rated") {
		t.Errorf("a key for devices alone is told what a patch fixes: %s", answer)
	}
	d = apiDevice{}
	_, answer = call("GET", "/api/v2/devices/"+web, mk(KeyScope{Grants: map[string]string{areaDevices: levelRead, areaInventory: levelRead, areaVulns: levelRead}, Devices: devicesAll}), "")
	json.Unmarshal([]byte(answer), &d)
	if d.Asset == nil || d.Asset.Serial != "ABC1234" || len(d.Updates) != 1 || len(d.Updates[0].Fixes) != 1 || d.Updates[0].Rated != "high" {
		t.Errorf("a key with inventory and vulnerabilities is not told of them: %s", answer)
	}

	// The three ways of choosing devices.
	all := map[string]string{}
	for _, a := range keyAreas {
		if notAnOperators[a.ID] {
			continue // not an operator's to have
		}
		all[a.ID] = levelRead
		if a.has(levelWrite) {
			all[a.ID] = levelWrite
		}
	}
	names := func(key string) string {
		var out []apiDevice
		_, answer := call("GET", "/api/v2/devices", key, "")
		json.Unmarshal([]byte(answer), &out)
		var n []string
		for _, d := range out {
			n = append(n, d.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(mk(KeyScope{Grants: all, Devices: devicesAll})); got != "db-01,web-01" {
		t.Errorf("a key for every device has %q", got)
	}
	for which, s := range map[string]KeyScope{
		"tagged web":    {Grants: all, Devices: devicesTagged, Tags: []string{"web"}},
		"chosen web-01": {Grants: all, Devices: devicesChosen, IDs: []string{web}},
	} {
		key := mk(s)
		if got := names(key); got != "web-01" {
			t.Errorf("a key for devices %s has %q", which, got)
		}
		codeOther, gone := call("GET", "/api/v2/devices/"+db, key, "")
		codeNone, none := call("GET", "/api/v2/devices/ffffffffffff", key, "")
		if codeOther != 404 || codeNone != 404 || gone != none || gone != `{"error":"there is nothing with that ID"}` {
			t.Errorf("a key for devices %s, asking for another device: %d %s; for one that does not exist: %d %s", which, codeOther, gone, codeNone, none)
		}
		for _, ask := range []struct{ method, url string }{
			{"GET", "/api/v2/devices/" + db + "/software"}, {"POST", "/api/v2/devices/" + db + "/check"},
			{"POST", "/api/v2/devices/" + db + "/restart"}, {"POST", "/api/v2/devices/" + db + "/install"},
		} {
			if code, answer := call(ask.method, ask.url, key, `{"updates":"all"}`); code != 404 || answer != none {
				t.Errorf("a key for devices %s, %s %s: %d %s", which, ask.method, ask.url, code, answer)
			}
		}
		if code, answer := call("GET", "/api/v2/software?name=openssl", key, ""); code != 200 || strings.Contains(answer, "db-01") || !strings.Contains(answer, "web-01") {
			t.Errorf("a key for devices %s finds software on %s", which, answer)
		}
		want := `{"error":"this key is for ` + s.only() + ` only, and the activity record is about every device"}`
		if code, answer := call("GET", "/api/v2/activity", key, ""); code != 403 || answer != want {
			t.Errorf("a key for devices %s reads the activity record: %d %s", which, code, answer)
		}
		if code, answer := call("POST", "/api/v2/devices/"+web+"/check", key, ""); code != 201 {
			t.Errorf("a key for devices %s may not check its own device: %d %s", which, code, answer)
		}
	}
	chosen := mk(KeyScope{Grants: all, Devices: devicesChosen, IDs: []string{web}})
	if code, answer := call("POST", "/api/v2/jobs", chosen, `{"title":"x","tags":["web"],"refresh":true}`); code != 403 || answer != `{"error":"this key is for chosen devices only, and this job chooses its devices by tag"}` {
		t.Errorf("a key for chosen devices makes a job by tag: %d %s", code, answer)
	}
	if code, answer := call("POST", "/api/v2/jobs", chosen, `{"title":"x","devices":["`+db+`"],"refresh":true}`); code != 400 || !strings.Contains(answer, "there is no device with the ID") {
		t.Errorf("a key for chosen devices makes a job on another device: %d %s", code, answer)
	}
	// A device given the tag later is the tagged key's, and never the chosen key's.
	tagged := mk(KeyScope{Grants: all, Devices: devicesTagged, Tags: []string{"web"}})
	p.mu.Lock()
	p.accounts["alex"].Keys = append(p.accounts["alex"].Keys, APIKey{ID: "0123456789ab", Hash: hostos.HashOf("s"), Label: "chosen", Scope: KeyScope{Grants: all, Devices: devicesChosen, IDs: []string{web}}})
	p.mu.Unlock()
	if err := p.SetDeviceTags("administrator", db, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	if got := names(tagged) + " " + names("pb_0123456789ab_s"); got != "db-01,web-01 web-01" {
		t.Errorf("after the other device was given the tag, the tagged key and the chosen key have %q", got)
	}

	// What a key is told of itself.
	var me struct {
		You string
		Key struct {
			Name, Description string
			Permissions       map[string]string
			Devices           struct {
				Which string
				Tags  []string
				IDs   []string
			}
			Ends *string
		}
		Endpoints []apiEndpoint
	}
	p.mu.Lock()
	p.accounts["alex"].Keys = nil
	p.mu.Unlock()
	until := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	key, err := p.NewAPIKey("alex", "the dashboard", "on the wall", KeyScope{Grants: map[string]string{areaJobs: levelWrite, areaTags: levelRead, areaInstall: levelWrite}, Devices: devicesChosen, IDs: []string{web}, Until: until})
	if err != nil {
		t.Fatal(err)
	}
	about := func() {
		me.Key.Permissions, me.Endpoints, me.Key.Ends = nil, nil, nil
		code, answer := call("GET", "/api/v2", key, "")
		if err := json.Unmarshal([]byte(answer), &me); code != 200 || err != nil {
			t.Fatalf("GET /api/v2: %d %s (%v)", code, answer, err)
		}
	}
	about()
	wantLevels := map[string]string{areaDevices: "none", areaInstall: levelWrite, areaRestart: "none", areaScripts: "none", areaJobs: levelWrite, areaInventory: "none", areaVulns: "none", areaTags: levelRead, areaActivity: "none", areaOverview: "none", areaEnrollment: "none", areaScriptEditing: "none", areaSettings: "none", areaLogs: "none", areaReports: "none", areaAccounts: "none"}
	if me.You != "alex" || me.Key.Name != "the dashboard" || me.Key.Description != "on the wall" || !reflect.DeepEqual(me.Key.Permissions, wantLevels) ||
		me.Key.Devices.Which != devicesChosen || !reflect.DeepEqual(me.Key.Devices.IDs, []string{web}) || me.Key.Ends == nil || *me.Key.Ends != until {
		t.Errorf("a key is told it is %+v", me)
	}
	allowed := map[string]bool{}
	for _, e := range me.Endpoints {
		allowed[e.Request] = e.Allowed
	}
	if len(me.Endpoints) != len(endpoints) || !allowed["GET /api/v2"] || !allowed["POST /api/v2/jobs"] || !allowed["GET /api/v2/jobs"] || !allowed["GET /api/v2/tags"] || !allowed["POST /api/v2/devices/{id}/install"] || allowed["GET /api/v2/devices"] || allowed["POST /api/v2/devices/{id}/restart"] {
		t.Errorf("a key is told it may use %v", allowed)
	}
	// Its owner is made a viewer: what it has at this moment is less.
	if err := p.ChangeAccount("administrator", "alex", "role", "viewer"); err != nil {
		t.Fatal(err)
	}
	about()
	wantLevels[areaInstall], wantLevels[areaJobs] = "none", levelRead
	if !reflect.DeepEqual(me.Key.Permissions, wantLevels) {
		t.Errorf("a viewer's key is told it has %v", me.Key.Permissions)
	}
	if code, answer := call("POST", "/api/v2/jobs/"+job.ID+"/disable", key, ""); code != 403 || answer != `{"error":"this key's account has the role viewer, which does not have the permission jobs at the level write"}` {
		t.Errorf("a viewer's key turns a job off: %d %s", code, answer)
	}
}

// docs/API.md names, for every endpoint, the permission and the level it
// needs, and they are the ones the endpoint is registered with.
func TestTheReferenceNamesEveryEndpointsPermission(t *testing.T) {
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]string{}
	for _, e := range p.webAPI(http.NewServeMux()) {
		registered[e.Request] = e.Permission + ": " + e.Level
	}
	doc, err := os.ReadFile("../../docs/API.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| `((?:GET|POST|PUT|DELETE) /api/v2[^`]*)`[^|]*\\| ([^|]*) \\|")
	action := regexp.MustCompile(`/jobs/\{id\}/(run|approve|skip|enable|disable)$`)
	written := map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(string(doc), -1) {
		request, _, _ := strings.Cut(m[1], "?")
		request = action.ReplaceAllString(request, "/jobs/{id}/{action}")
		needs, _, _ := strings.Cut(m[2], ",")
		needs = strings.ReplaceAll(needs, "`", "")
		if needs == "every key" {
			needs = areaKey + ": " + levelRead
		}
		switch want, ok := registered[request]; {
		case !ok:
			t.Errorf("docs/API.md has a row for %s, which the API does not serve", m[1])
		case needs != want:
			t.Errorf("docs/API.md says %s needs %q, and it is registered with %q", m[1], needs, want)
		}
		written[request] = true
	}
	for request := range registered {
		if !written[request] {
			t.Errorf("docs/API.md has no row for %s", request)
		}
	}
	// And a row for every area, with the levels it has.
	for _, a := range keyAreas {
		levels := "read"
		switch {
		case a.Read != "" && a.Write != "":
			levels = "read, write"
		case a.Write != "":
			levels = "write"
		}
		if !strings.Contains(string(doc), "| `"+a.ID+"` | "+a.Name+" | "+levels+" |") {
			t.Errorf("docs/API.md has no row for the permission %s (%s) with the levels %s", a.ID, a.Name, levels)
		}
	}
}

// Every endpoint of the API must name its area and the level it needs
// there, and must read the portal only as its key may see it. This reads
// the source, so that an endpoint added without either fails here and not
// in front of somebody.
func TestEveryEndpointSaysWhatItNeeds(t *testing.T) {
	areas := map[string]bool{"areaKey": true, "areaDevices": true, "areaInstall": true, "areaRestart": true, "areaScripts": true, "areaJobs": true,
		"areaInventory": true, "areaVulns": true, "areaTags": true, "areaActivity": true, "areaOverview": true, "areaEnrollment": true,
		"areaScriptEditing": true, "areaSettings": true, "areaLogs": true, "areaReports": true, "areaAccounts": true}
	levels := map[string]bool{"levelRead": true, "levelWrite": true}
	fset := token.NewFileSet()
	//lint:ignore SA1019 the package that replaces it is not in the standard library
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	endpoints := 0
	for _, pkg := range pkgs {
		for name, file := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					lit := ""
					if len(x.Args) > 0 {
						if b, ok := x.Args[0].(*ast.BasicLit); ok && b.Kind == token.STRING {
							lit, _ = strconv.Unquote(b.Value)
						}
					}
					if !strings.Contains(lit, "/api/v2") {
						return true
					}
					where := fset.Position(x.Pos()).String()
					switch fn := x.Fun.(type) {
					case *ast.Ident:
						if fn.Name != "handle" {
							return true
						}
						endpoints++
						if len(x.Args) != 4 {
							t.Errorf("%s: the endpoint %q does not name its area and its level", where, lit)
							return true
						}
						area, isArea := x.Args[1].(*ast.Ident)
						level, isLevel := x.Args[2].(*ast.Ident)
						if !isArea || !areas[area.Name] {
							t.Errorf("%s: the endpoint %q does not name its area with one of the area constants", where, lit)
						}
						if !isLevel || !levels[level.Name] {
							t.Errorf("%s: the endpoint %q does not name its level with levelRead or levelWrite", where, lit)
						}
						if isArea && isLevel && area.Name == "areaKey" && lit != "GET /api/v2" && lit != "GET /api/v2/openapi.json" {
							t.Errorf("%s: the endpoint %q is for every key: only GET /api/v2, which tells a key what it is, and the description of the API, which holds nothing of this portal's, may be", where, lit)
						}
					case *ast.SelectorExpr:
						// Registered past handle, where nothing is decided: only
						// the answer for what does not exist may be.
						if (fn.Sel.Name == "HandleFunc" || fn.Sel.Name == "Handle") && lit != "/api/v2/" {
							t.Errorf("%s: %q is served without saying what it needs: register it with handle", where, lit)
						}
					}
				case *ast.SelectorExpr:
					// The endpoints live in api.go, below the keys.
					if name != "api.go" {
						return true
					}
					if id, ok := x.X.(*ast.Ident); ok && id.Name == "p" {
						switch x.Sel.Name {
						case "Devices", "snapshot", "softwareOf", "JobAction", "JobActionIf", "devices", "jobs", "tasks", "tags", "events":
							if fset.Position(x.Pos()).Line > apiEndpointsFrom(t, fset, file) {
								t.Errorf("%s: an endpoint reads p.%s itself: read through its apiView, which shows a key its own devices only", fset.Position(x.Pos()), x.Sel.Name)
							}
						}
					}
				}
				return true
			})
		}
	}
	if endpoints < 15 {
		t.Errorf("found %d endpoints: this test no longer reads the API's source", endpoints)
	}
	// The constants this test knows are the areas there are.
	if len(areas) != len(keyAreas)+1 {
		t.Errorf("this test knows %d areas, and there are %d and the one every key has", len(areas), len(keyAreas))
	}
}

// apiEndpointsFrom is the line webAPI starts on.
func apiEndpointsFrom(t *testing.T, fset *token.FileSet, file *ast.File) int {
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "webAPI" {
			return fset.Position(fn.Pos()).Line
		}
	}
	t.Fatal("api.go has no webAPI")
	return 0
}
