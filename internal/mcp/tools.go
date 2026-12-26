// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// arg is one argument of a tool.
type arg struct {
	name, kind, about string // kind: string, integer, boolean, strings or items
	required          bool
	enum              []string
}

// tool is one tool and the request of the API it stands for. An argument
// named in the path fills it, one named in query goes into the address,
// and the others are the JSON body.
type tool struct {
	name, title, about string
	method, path       string
	query              []string
	paged              bool
	destructive        bool
	args               []arg
}

func text(name, about string) arg         { return arg{name: name, kind: "string", about: about} }
func number(name, about string) arg       { return arg{name: name, kind: "integer", about: about} }
func toggle(name, about string) arg       { return arg{name: name, kind: "boolean", about: about} }
func list(name, about string) arg         { return arg{name: name, kind: "strings", about: about} }
func need(a arg) arg                      { a.required = true; return a }
func one(a arg, of ...string) arg         { a.enum = of; return a }
func deviceID() arg                       { return need(text("id", "the device's ID, from list_devices")) }
func (t tool) writes() bool               { return t.method != "GET" }
func (t tool) takes(a string) (arg, bool) { return find(t.args, a) }

func find(args []arg, name string) (arg, bool) {
	at := slices.IndexFunc(args, func(a arg) bool { return a.name == name })
	if at < 0 {
		return arg{}, false
	}
	return args[at], true
}

// pageLimit is how many items a list is asked for when the caller does not
// say: far fewer than the portal's own 500, which would fill an assistant.
const pageLimit = 50

// read is a tool that changes nothing.
func read(name, title, about, path string, query []string, args ...arg) tool {
	return tool{name: name, title: title, about: about, method: "GET", path: path, query: query, args: args}
}

// pages is a read that answers a list a page at a time.
func pages(name, title, about, path string, query []string, args ...arg) tool {
	args = append(args, number("limit", "how many items, 50 unless said"), text("after", "where to go on: the next_after of the answer before, and nothing else"))
	t := read(name, title, about+" Answers total, the size of the whole list, and next_after when more follow.", path, append(query, "limit", "after"), args...)
	t.paged = true
	return t
}

func change(name, title, about, path string, destructive bool, args ...arg) tool {
	return tool{name: name, title: title, about: "CHANGES SOMETHING. " + about, method: "POST", path: path, destructive: destructive, args: args}
}

var devicesArg = one(text("devices", "count answers how many devices are under each item, which is far shorter than the list of them"), "list", "count")

var items = arg{name: "items", kind: "items", about: "exact updates, each with its provider (the update's kind) and name, in place of updates"}

var tools = []tool{
	read("key_info", "What this key may do", "The portal's version, whose key this is, its permissions and devices, and every endpoint with whether the key may use it.", "/api/v2", nil),
	read("overview", "Overview", "The counts of the Dashboard: devices, pending updates, security fixes, restarts needed and recent runs.", "/api/v2/overview", nil),
	read("daily_numbers", "Numbers of each day", "The numbers the Dashboard's charts are drawn from.", "/api/v2/numbers", []string{"days"}, number("days", "30, 90 or 365")),
	pages("list_devices", "Devices", "Every device with its system, tags, last report and counts of pending updates.", "/api/v2/devices", nil),
	read("get_device", "One device", "One device with its pending updates, the packages that did not finish installing and, if the key may see them, its hardware.", "/api/v2/devices/{id}", nil, deviceID()),
	pages("device_software", "A device's software", "Every installed package on one device.", "/api/v2/devices/{id}/software", nil, deviceID()),
	pages("search_software", "Find software", "Where a package is installed: every device and version whose package name holds the text.", "/api/v2/software", []string{"name"}, need(text("name", "part of a package's name"))),
	pages("list_containers", "Containers", "Every running container with its image, system and how many packages inside are out of date.", "/api/v2/containers", nil),
	read("device_containers", "A device's containers", "One device's running containers with the packages inside each.", "/api/v2/devices/{id}/containers", nil, deviceID()),
	pages("list_vulnerabilities", "Vulnerabilities", "Published vulnerabilities that a pending update fixes, with the devices that wait.", "/api/v2/vulnerabilities", []string{"rated", "devices"}, text("rated", "only this rating, such as important"), devicesArg),
	pages("list_patches", "Pending updates", "Every pending update across devices, security fixes first, with the devices that need it.", "/api/v2/patches", []string{"name", "devices"}, text("name", "only updates whose name holds this"), devicesArg),
	pages("list_not_covered", "Updates nothing installs", "Pending updates that no policy will install, with why, and software no package manager knows of.", "/api/v2/not-covered", []string{"why", "name"}, one(text("why", "only this reason"), "no-policy", "passed", "blocked", "unknown"), text("name", "only names that hold this")),
	pages("list_jobs", "Jobs", "Every job that is not a policy, with what it does and how its last run went.", "/api/v2/jobs", nil),
	pages("list_policies", "Policies", "Every policy, with what it does and whether it waits for approval.", "/api/v2/policies", nil),
	read("get_job", "A job and its results", "One job or policy with each device's run, its state and the output of each step.", "/api/v2/jobs/{id}", nil, need(text("id", "the job's ID"))),
	pages("list_tags", "Tags", "Every tag with its rule and devices.", "/api/v2/tags", []string{"group"}, text("group", "only the tags of this group, or - for those in none")),
	pages("list_activity", "Activity record", "Who did what, newest first.", "/api/v2/activity", []string{"q", "who", "since", "until"}, text("q", "only lines that hold this"), text("who", "only lines by this one"), text("since", "first day, as 2026-10-08"), text("until", "last day, as 2026-10-08")),

	change("check_device", "Check a device for updates", "Starts a job that has the device refresh its package lists and report what is pending. Follow it with get_job.", "/api/v2/devices/{id}/check", false, deviceID()),
	change("install_updates", "Install updates on a device", "Starts a job that INSTALLS software on one device now, and restarts it if restart says so. Follow it with get_job.", "/api/v2/devices/{id}/install", true,
		deviceID(), one(text("updates", "which pending updates; or give items"), "security", "all", "match"), text("match", "names to install when updates is match, such as openssl*"), items,
		one(text("only", "leave out what would need a restart or a person"), "routine", "no-hands"), one(text("restart", "never unless said"), "never", "if-required", "always")),
	change("restart_device", "Restart a device", "Starts a job that RESTARTS the machine now.", "/api/v2/devices/{id}/restart", true, deviceID()),
	change("create_job", "Make a job or policy", "Makes a job, which may install software or restart machines, now or on a schedule; with policy true, a standing policy. Name devices or tags.", "/api/v2/jobs", true,
		need(text("title", "what it is called")), list("devices", "device IDs"), list("tags", "tags of the devices"), list("exclude_tags", "tags to leave out"),
		one(text("updates", "which pending updates; none unless said"), "security", "all", "match", "none"), text("match", "names to install when updates is match"), list("kinds", "only these kinds of update, such as apt or container"),
		one(text("only", "leave out what would need a restart or a person"), "routine", "no-hands"), items, toggle("refresh", "refresh the package lists first"),
		one(text("when", "now unless said"), "now", "once", "recurring"), text("at", "the time when when is once, as 2026-10-08T03:00:00Z"), text("schedule", "five fields: minute, hour, day of month, month, weekday"),
		number("window_minutes", "a device that has not started within this long does not start"), one(text("rollout", "all at once when empty"), "", "serial", "canary"), list("order", "tags, first to last"),
		one(text("restart", "never unless said"), "never", "if-required", "always"), toggle("policy", "make it a policy"), number("min_age_days", "wait this many days after an update first appears"), list("exclude", "never install names matching these"), toggle("approve", "ask before each run")),
	change("job_action", "Act on a job or policy", "Runs a job or policy now, approves or skips a waiting policy, or turns one on or off.", "/api/v2/jobs/{id}/{action}", true,
		need(text("id", "the job's ID")), need(one(text("action", "what to do"), "run", "approve", "skip", "enable", "disable"))),
}

func (a arg) schema() map[string]any {
	s := map[string]any{"type": a.kind, "description": a.about}
	switch a.kind {
	case "strings":
		s["type"], s["items"] = "array", map[string]any{"type": "string"}
	case "items":
		s["type"], s["items"] = "array", map[string]any{"type": "object", "additionalProperties": false, "required": []string{"provider", "name"},
			"properties": map[string]any{"provider": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}}}
	}
	if a.enum != nil {
		s["enum"] = a.enum
	}
	return s
}

// toolList is the answer of tools/list, in the same order every time.
func toolList(tools []tool) []any {
	out := []any{}
	for _, t := range tools {
		properties, required := map[string]any{}, []string{}
		for _, a := range t.args {
			properties[a.name] = a.schema()
			if a.required {
				required = append(required, a.name)
			}
		}
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		hints := map[string]any{"readOnlyHint": !t.writes(), "openWorldHint": false}
		if t.writes() {
			hints["destructiveHint"] = t.destructive
		}
		out = append(out, map[string]any{"name": t.name, "title": t.title, "description": t.about, "inputSchema": schema, "annotations": hints})
	}
	return out
}

// check holds the arguments of a call to what the tool takes.
func (t tool) check(args map[string]any) error {
	for name, v := range args {
		a, ok := t.takes(name)
		if !ok {
			return fmt.Errorf("%s takes no argument %q", t.name, name)
		}
		if !a.accepts(v) {
			want := map[string]string{"string": "a string", "integer": "a whole number", "boolean": "true or false", "strings": "a list of strings", "items": "a list of objects with provider and name"}[a.kind]
			return fmt.Errorf("%s is %s", name, want)
		}
		if a.enum != nil && !slices.Contains(a.enum, v.(string)) {
			return fmt.Errorf("%s is one of: %s", name, strings.Join(a.enum, ", "))
		}
	}
	for _, a := range t.args {
		if _, ok := args[a.name]; a.required && !ok {
			return fmt.Errorf("%s needs the argument %q", t.name, a.name)
		}
	}
	return nil
}

func (a arg) accepts(v any) bool {
	switch v := v.(type) {
	case string:
		return a.kind == "string"
	case bool:
		return a.kind == "boolean"
	case json.Number:
		_, err := v.Int64()
		return a.kind == "integer" && err == nil
	case []any:
		for _, e := range v {
			switch e := e.(type) {
			case string:
				if a.kind != "strings" {
					return false
				}
			case map[string]any:
				p, _ := e["provider"].(string)
				n, _ := e["name"].(string)
				if a.kind != "items" || p == "" || n == "" || len(e) != 2 {
					return false
				}
			default:
				return false
			}
		}
		return a.kind == "strings" || a.kind == "items"
	}
	return false
}
