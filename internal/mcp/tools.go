// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// arg is one argument of a tool.
type arg struct {
	name, kind, about string // kind: string, integer, boolean, strings, items, software, levels or document
	required          bool
	enum              []string
	local             bool // for this program alone: never sent to the portal
	// from makes a local argument the name of a file whose first line is
	// sent as this field of the body: how a password reaches the portal
	// without being typed into a command or said in a conversation.
	from string
}

// fromFile is an argument that names a file on the machine this runs on,
// whose first line is sent as a field of the body.
func fromFile(name, field, about string) arg {
	return arg{name: name, kind: "string", about: about, local: true, from: field}
}

// levels is an argument that gives areas of permission a level each.
func levels(name, about string) arg {
	return arg{name: name, kind: "levels", about: about}
}

// document is an argument that is a whole JSON object and the body of the
// request by itself. A command is given the name of a file that holds it.
func document(name, about string) arg {
	return arg{name: name, kind: "document", about: about}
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
	onlyCommand        bool // a command of "patchbreech api" and no tool
	plain              bool // its answer is text and no JSON
	// secret names a field of the answer that is a secret. With the
	// argument "file" it is written there, for its owner alone, and
	// left out of the answer; an assistant has to give that file.
	secret string
	// sometimes says that the secret is in the answer only when a new one
	// was made. Without one, the file is not made and the answer stands.
	sometimes bool
	args      []arg
}

func text(name, about string) arg         { return arg{name: name, kind: "string", about: about} }
func number(name, about string) arg       { return arg{name: name, kind: "integer", about: about} }
func toggle(name, about string) arg       { return arg{name: name, kind: "boolean", about: about} }
func list(name, about string) arg         { return arg{name: name, kind: "strings", about: about} }
func need(a arg) arg                      { a.required = true; return a }
func kept(name, about string) arg         { return arg{name: name, kind: "string", about: about, local: true} }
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

// with is a tool whose request has another method than a change's POST.
func with(method string, t tool) tool {
	t.method = method
	return t
}

// asking is a tool some of whose arguments go into the address.
func asking(t tool, query ...string) tool {
	t.query = query
	return t
}

var devicesArg = one(text("devices", "count answers how many devices are under each item, which is far shorter than the list of them"), "list", "count")

var items = arg{name: "items", kind: "items", about: "exact updates, each with its provider (the update's kind) and name, in place of updates"}

var software = arg{name: "software", kind: "software", about: "software to install, uninstall or roll back, each with do, source (where it comes from, such as apt, dnf, winget, or rpm and windows as a device's software list names them), name and, if wanted, version; the device's agent must have been started with --allow-software"}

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
	pages("list_vulnerabilities", "Vulnerabilities", "Published vulnerabilities that a pending update fixes, with how serious each is, whether attackers are known to use it, how likely it is to be attacked in the next 30 days (epss, from 0 to 1) and the devices that wait.", "/api/v2/vulnerabilities", []string{"rated", "by", "devices"}, text("rated", "only this rating, such as important, or exploited"), one(text("by", "likelihood puts the likeliest to be attacked first"), "likelihood"), devicesArg),
	pages("list_patches", "Pending updates", "Every pending update across devices, security fixes first, with the devices that need it.", "/api/v2/patches", []string{"name", "devices"}, text("name", "only updates whose name holds this"), devicesArg),
	read("patching_times", "Patching times", "How much of what fixes a vulnerability was installed by its deadline and how long it took, by how urgent the fix is and how important the device: the share by deadline, the mean and median days, and how many wait, are late, or are late because they are held.", "/api/v2/patching-times", []string{"days", "tag"},
		number("days", "count what was installed in this many days, 90 unless given"), text("tag", "only the devices with this tag")),
	pages("list_not_covered", "Updates nothing installs", "Pending updates that no policy will install, with why, and software no package manager knows of.", "/api/v2/not-covered", []string{"why", "name"}, one(text("why", "only this reason"), "no-policy", "passed", "blocked", "unknown"), text("name", "only names that hold this")),
	pages("list_jobs", "Jobs", "Every job that is not a policy, with what it does and how its last run went.", "/api/v2/jobs", nil),
	pages("list_policies", "Policies", "Every policy, with what it does and whether it waits for approval.", "/api/v2/policies", nil),
	read("get_job", "A job and its results", "One job or policy with each device's run, its state and the output of each step.", "/api/v2/jobs/{id}", nil, need(text("id", "the job's ID"))),
	pages("list_tags", "Tags", "Every tag with its rule and devices.", "/api/v2/tags", []string{"group"}, text("group", "only the tags of this group, or - for those in none")),
	pages("list_activity", "Activity record", "Who did what, newest first.", "/api/v2/activity", []string{"q", "who", "since", "until"}, text("q", "only lines that hold this"), text("who", "only lines by this one"), text("since", "first day, as 2026-10-08"), text("until", "last day, as 2026-10-08")),
	pages("list_scripts", "Saved scripts", "The saved scripts, without their text: each with its ID, its name, its shell and how long it is.", "/api/v2/scripts", nil),
	read("get_script", "One saved script", "A saved script with its text.", "/api/v2/scripts/{id}", nil, need(text("id", "the script's ID, from list_scripts"))),
	pages("list_held", "Held updates", "The names that nothing installs, each for every device, a tag or one device, and the limits on how new a thing may become.", "/api/v2/held", nil),
	pages("list_software_rules", "Rules about software", "The rules that say what software devices must have, must not have, or must have at a version or newer.", "/api/v2/software-rules", nil),
	pages("list_package_checks", "Checks tied to a package", "The checks that run a saved script after a package was updated, to say whether it still works, each with the script that repairs it.", "/api/v2/package-checks", nil),
	pages("list_vendor_releases", "Programs from a publisher's releases", "Where each program comes from that no package manager knows: its place on a device, its publisher's releases and how a download is held to them.", "/api/v2/vendor-releases", nil),
	pages("list_enrollment_tokens", "Tokens for adding devices", "The tokens in force that let machines join: who made each, how many machines it may still add, when it ends and the tags it gives. Never the token itself.", "/api/v2/enrollment-tokens", nil),
	read("list_settings", "The portal's settings", "Every setting of the portal: its key, what the Settings page calls it, its value, its default and what it can be.", "/api/v2/settings", nil),
	read("export_setup", "The portal's setup as one document", "What a person set up on the portal, as one JSON document that can be kept in a file and applied to this portal or another: the settings, the roles, the tags with their rules, the scripts with their text, the held names, the rules about software, the package checks, the programs from a publisher's releases, and the jobs and policies on a schedule. Everything goes by its name. No account, key, report or secret is in it.", "/api/v2/setup", nil),
	read("read_log", "A day of a log", "Lines of the portal's own log, or with of of one device's, oldest first: the day asked for, or the newest there is. For the portal, now is what it holds in memory, the last hour or so. The answer names the days there are.", "/api/v2/logs", []string{"of", "day", "level", "limit"},
		text("of", "a device's ID, from list_devices, for that device's log; the portal's own without"), text("day", "a day as 2026-10-08, or now for what the portal holds in memory"),
		one(text("level", "the least severe lines to give, info unless said"), "debug", "info", "warn", "error"), number("limit", "how many lines at most, the newest; 2000 unless said")),
	pages("list_reports", "Reports made on a schedule", "The reports the portal makes on a schedule, of the pages this key may read: whose each is, its page, when it is made and what it made. mine says which are of the account this key is of.", "/api/v2/reports", nil),
	pages("list_accounts", "Accounts", "The accounts of the portal: each one's role and address, whether it may sign in, whether it has a second factor, the sign-in providers it is connected to and how many keys it has. Never a password or a key. mine says which the account this key is of may change.", "/api/v2/accounts", nil),
	read("list_roles", "Roles", "Every role with what it holds, area by area, and how many accounts have it. viewer, operator and admin are built in.", "/api/v2/roles", nil),
	read("list_sign_in_providers", "Sign-in providers", "The identity providers people can sign in through, by OpenID Connect or SAML. secret is the name of a file in the portal's folder of secrets, never a secret.", "/api/v2/sign-in-providers", nil),
	read("get_account_provisioning", "Whether a provider makes accounts", "What a sign-in provider that is let make accounts by SCIM may do: the address its requests go to, the role a new account gets, whether the provider says the role, and how many accounts it keeps. Not found when it makes none. Never the token.", "/api/v2/sign-in-providers/{id}/accounts", nil,
		need(text("id", "the provider's ID, from list_sign_in_providers"))),
	pages("list_expected_devices", "Devices expected", "Names from device lists that no device has yet, with the tags each will get on enrolling.", "/api/v2/expected-devices", nil),
	pages("list_goals", "Goals with a date", "The goals with a due date and how far along each is: how many of the devices it is for are clear.", "/api/v2/goals", nil),
	read("list_webhooks", "Webhooks", "The addresses the portal calls when something happens: what each is told of, whether the last call was taken, and how many calls wait. file is the name of the file that holds the address, never the address.", "/api/v2/webhooks", nil),
	// For a program that reads descriptions, so a command and no tool: it
	// would fill an assistant with what tools/list has told it already.
	{name: "openapi", title: "The API's description", about: "The description of the API in OpenAPI 3.1: every request with its parameters, the permission it needs and the shape of its answer.", method: "GET", path: "/api/v2/openapi.json", onlyCommand: true},
	// The overview's own numbers in another form, so a command and no tool.
	{name: "metrics", title: "Numbers for a monitoring system", about: "The numbers of the overview and of the portal itself in the text format of Prometheus.", method: "GET", path: "/api/v2/metrics", onlyCommand: true, plain: true},

	change("check_device", "Check a device for updates", "Starts a job that has the device refresh its package lists and report what is pending. Follow it with get_job.", "/api/v2/devices/{id}/check", false, deviceID()),
	change("install_updates", "Install updates on a device", "Starts a job that INSTALLS software on one device now, and restarts it if restart says so. Follow it with get_job.", "/api/v2/devices/{id}/install", true,
		deviceID(), one(text("updates", "which pending updates; or give items"), "security", "all", "match"), text("match", "names to install when updates is match, such as openssl*"), items,
		one(text("only", "leave out what would need a restart or a person"), "routine", "no-hands"), one(text("restart", "never unless said"), "never", "if-required", "always")),
	change("restart_device", "Restart a device", "Starts a job that RESTARTS the machine now.", "/api/v2/devices/{id}/restart", true, deviceID()),
	change("create_job", "Make a job or policy", "Makes a job, which may install, uninstall or roll back software or restart machines, now or on a schedule; with policy true, a standing policy. Name devices or tags.", "/api/v2/jobs", true,
		need(text("title", "what it is called")), list("devices", "device IDs"), list("tags", "tags of the devices"), list("exclude_tags", "tags to leave out"),
		one(text("updates", "which pending updates; none unless said"), "security", "all", "match", "none"), text("match", "names to install when updates is match"), list("kinds", "only these kinds of update, such as apt or container"),
		one(text("only", "leave out what would need a restart or a person"), "routine", "no-hands"), items, toggle("refresh", "refresh the package lists first"), software,
		one(text("when", "now unless said"), "now", "once", "recurring"), text("at", "the time when when is once, as 2026-10-08T03:00:00Z"), text("schedule", "five fields: minute, hour, day of month, month, weekday"),
		number("window_minutes", "a device that has not started within this long does not start"), one(text("rollout", "all at once when empty"), "", "serial", "canary"), list("order", "tags, first to last"),
		number("step_first", "with rollout canary: how many devices go first, 1 unless said"), number("step_share", "with rollout canary: percent of the devices in each later step, all the rest unless said"), number("step_wait", "minutes to wait between steps"),
		text("after_job", "the ID of a job whose latest run must have finished before this one starts"), number("after_percent", "percent of that job's devices that must have succeeded, 100 unless said"),
		text("take_until", "also take in devices that join later or come back, until this time, as 2026-10-08T03:00:00Z"),
		toggle("spread", "give each device a start time of its own inside the window"), number("ahead_hours", "download the packages this many hours before the job is due"),
		number("warn_minutes", "warn a person signed in this many minutes before a restart"), number("defers", "how often that person may put the restart off by an hour"),
		number("max_changes", "one run installs at most this many updates"),
		list("tell_by_mail", "accounts to mail when a run starts and ends"), list("tell_webhooks", "webhooks to call when a run starts and ends, by name"), list("co_owners", "accounts that may also run, approve and stop it"),
		one(text("restart", "never unless said"), "never", "if-required", "always"), toggle("policy", "make it a policy"), number("min_age_days", "wait this many days after an update first appears"), list("exclude", "never install names matching these"), toggle("approve", "ask before each run")),
	change("job_action", "Act on a job or policy", "Runs a job or policy now, approves or skips a waiting policy, or turns one on or off.", "/api/v2/jobs/{id}/{action}", true,
		need(text("id", "the job's ID")), need(one(text("action", "what to do"), "run", "approve", "skip", "enable", "disable"))),
	with("PUT", change("set_job_people", "Say who is told of a job", "Says which accounts are mailed and which webhooks are called when a job or policy starts and ends, and which accounts co-own it. What is not given stays.", "/api/v2/jobs/{id}/people", false,
		need(text("id", "the job's ID")), list("tell_by_mail", "account names"), list("tell_webhooks", "webhook names"), list("co_owners", "account names"))),
	change("cancel_run", "Cancel a waiting run", "Calls off one device's run of a job that the device has not started yet. A run that has started cannot be called back.", "/api/v2/runs/{id}/cancel", false,
		need(text("id", "the run's ID, from get_job"))),

	change("create_tag", "Make a tag", "Makes a tag: one that is put on devices by hand, or with by_rule one that is on every device its rule fits. A policy aimed at a tag reaches the devices that carry it.", "/api/v2/tags", false,
		need(text("name", "the tag's name, such as site:berlin")), toggle("by_rule", "the tag is put on by a rule, made of the arguments that follow"),
		text("os", "the rule: runs this system, such as linux"), text("arch", "the rule: has this processor, such as arm64"), text("device_name", "the rule: is named like this, such as web-*"),
		text("kind", "the rule: has this kind of update, such as apt"), toggle("security", "the rule: has a security fix pending"), toggle("pending", "the rule: has anything pending"),
		toggle("restart", "the rule: needs a restart"), toggle("clean", "the rule: has reported and has nothing pending"),
		one(text("impact", "the rule: has an update pending of this class"), "routine", "restart", "hands", "restart-hands")),
	with("PUT", change("plan_tag", "Set a tag's importance and deadlines", "Says how important the devices with a tag are and in how many days each kind of security fix has to be in there. It installs nothing: patching_times counts by it. What is not given stays; 0 days goes back to the portal's own.", "/api/v2/tags/{name}", false,
		need(text("name", "the tag's name")), one(text("importance", "how much hangs on its devices"), "low", "moderate", "high"),
		number("days_exploited", "days for a vulnerability that attackers are known to use"), number("days_critical", "days for one rated critical"),
		number("days_high", "days for one rated high"), number("days_medium", "days for one rated medium"), number("days_low", "days for one rated low"))),
	with("DELETE", change("delete_tag", "Delete a tag", "DELETES a tag, which takes it off every device. A policy aimed at it reaches no device from then on.", "/api/v2/tags/{name}", true,
		need(text("name", "the tag's name")))),
	with("PUT", change("set_device_tags", "Set a device's tags", "Replaces the tags put on one device by hand with the ones given. A tag can put the device under a policy, which may install software on it.", "/api/v2/devices/{id}/tags", false,
		deviceID(), need(list("tags", "every tag the device is to carry by hand; an empty list takes all off")))),
	change("tag_devices", "Put a tag on devices or take it off", "Puts one tag on the devices named or takes it off them, and answers how many it changed. A tag can put a device under a policy, which may install software on it.", "/api/v2/tags/{name}/devices", false,
		need(text("name", "the tag's name")), need(list("devices", "device IDs")), need(toggle("on", "true puts the tag on, false takes it off"))),
	change("end_device", "End a device's access", "ENDS a device's access for good: its agent is refused from then on, and the machine has to be added again to come back. Its record stays.", "/api/v2/devices/{id}/end", true, deviceID()),
	// A token is a secret, and what an assistant reads stays in its
	// conversation: so a tool writes it to a file and answers the rest.
	func() tool {
		t := change("create_enrollment_token", "Make a token for adding devices", "Makes a token that lets machines join the portal. Without other arguments it adds one device. With file the token is written there and is not in the answer; without it, which only a command can do, it is answered this once.", "/api/v2/enrollment-tokens", false,
			text("label", "what the list of tokens calls it"), number("uses", "how many machines it may add, 1 unless said"), number("hours", "how long it lasts, the portal's setting unless said"), list("tags", "tags each machine it adds is given"),
			kept("file", "a file that does not exist yet, on the machine this runs on: the token is written there for its owner alone"))
		t.secret = "token"
		return t
	}(),
	with("DELETE", change("withdraw_enrollment_token", "Withdraw a token for adding devices", "Ends a token at once, so that it adds no more machines. Those it added stay.", "/api/v2/enrollment-tokens/{id}", true,
		need(text("id", "the token's ID, from list_enrollment_tokens")))),

	change("create_script", "Save a new script", "Saves a script. A job can run a saved script on devices with the rights of the agent, which is root or the system account.", "/api/v2/scripts", true,
		need(text("name", "what the script is called")), one(text("shell", "sh unless said"), "sh", "powershell"), need(text("body", "the script's text"))),
	with("PUT", change("update_script", "Change a saved script", "Replaces a saved script's name, shell and text. Every job and check that runs it runs the new text from then on.", "/api/v2/scripts/{id}", true,
		need(text("id", "the script's ID, from list_scripts")), need(text("name", "what the script is called")), one(text("shell", "sh unless said"), "sh", "powershell"), need(text("body", "the script's text")))),
	with("DELETE", change("delete_script", "Delete a saved script", "DELETES a saved script. Refused while a package check runs it.", "/api/v2/scripts/{id}", true,
		need(text("id", "the script's ID, from list_scripts")))),
	change("hold_updates", "Hold updates by name", "Keeps updates of a name, or of names that fit a pattern, from being installed: on every device, on devices with a tag or on one device. With limit_name and limit_device it holds only what is newer than that is on that device.", "/api/v2/held", false,
		need(text("pattern", "the name, where * stands for any run of characters")), text("tag", "only devices with this tag"), text("device", "or only this device, by its ID"),
		text("why", "the reason, shown where the update is held"), text("limit_name", "what the update must not be newer than"), text("limit_device", "the device that is read on, by its ID"),
		text("review", "the day somebody is to look at it again, such as 2027-03-31")),
	with("PUT", change("change_hold", "Say anew why something is held", "Changes the reason of a hold and the day somebody is to look at it again. What is not given stays.", "/api/v2/held/{id}", false,
		need(text("id", "the hold's ID, from list_held")), text("why", "the reason"), text("review", "the day, such as 2027-03-31, or empty for never"))),
	with("DELETE", change("release_hold", "Let go of a hold", "DELETES a hold, so that what it kept back is installed again by whatever installs updates.", "/api/v2/held/{id}", true,
		need(text("id", "the hold's ID, from list_held")))),
	change("create_software_rule", "Make a rule about software", "Makes a rule that says what software devices must have, must not have, or must have at a version or newer. A rule finds and reports, and changes no device.", "/api/v2/software-rules", false,
		text("name", "what the rule is called"), text("kind", "only this kind of package, such as apt"), need(text("pattern", "the package's name, where * stands for any run of characters")),
		need(one(text("must", "what has to hold"), "absent", "present", "atleast")), text("version", "for atleast, the version"), text("tag", "only devices with this tag")),
	with("DELETE", change("delete_software_rule", "Delete a rule about software", "DELETES a rule about software and what it found.", "/api/v2/software-rules/{id}", true,
		need(text("id", "the rule's ID, from list_software_rules")))),
	change("create_package_check", "Make a check tied to a package", "Makes a check: after the package is updated on a device, a saved script says whether it still works, and another may repair it. Both run with the rights of the agent. It runs at once on the devices that have the package.", "/api/v2/package-checks", true,
		need(text("name", "what the check is called")), need(text("package", "the package's name, or a pattern for names")), text("tag", "only devices with this tag"), text("device", "or only this device, by its ID"),
		need(text("script", "the ID of the saved script that says whether it holds")), text("repair", "the ID of the saved script that repairs it")),
	with("DELETE", change("delete_package_check", "Delete a check tied to a package", "DELETES a check tied to a package.", "/api/v2/package-checks/{id}", true,
		need(text("id", "the check's ID, from list_package_checks")))),
	change("run_package_check", "Run a check again", "Sends a check tied to a package to its devices again, which runs its script there.", "/api/v2/package-checks/{id}/run", false,
		need(text("id", "the check's ID, from list_package_checks"))),
	change("create_vendor_release", "Say where a program comes from", "Says where a program comes from that no package manager knows, so that agents update it from its publisher's releases. What it names is downloaded and installed on devices with the rights of the agent.", "/api/v2/vendor-releases", true,
		need(text("name", "what the program is called")), need(text("path", "where it is on a device")), list("version_args", "the arguments that make it print its version"),
		text("listed", "on Windows, the name it is listed under"), toggle("public", "fetch only from public addresses"), text("repo", "its repository on GitHub, as owner/name"),
		text("version_url", "or an address that answers its newest version"), toggle("links", "read the versions from the links of that page"), text("tags", "which tags count as versions"),
		text("line", "which line of the answer holds the version"), need(text("file", "the file to take, with {version} where the version stands")), text("sum", "the file of checksums beside it"),
		text("signer", "who has to have signed it"), text("key", "the publisher's public key"), text("sig", "the file of the signature beside it"), text("member", "the file inside an archive"),
		toggle("installer", "the file is an installer to run"), list("install_args", "the installer's arguments"), number("restart_code", "the exit status that means a restart is needed"),
		text("after", "a command to run afterward"), text("proof", "a command that has to succeed afterward"), text("tag", "only devices with this tag"), text("device", "or only this device, by its ID")),
	with("PUT", change("update_vendor_release", "Change where a program comes from", "Replaces the whole definition of where a program comes from. What it names is downloaded and installed on devices with the rights of the agent.", "/api/v2/vendor-releases/{id}", true,
		need(text("id", "the definition's ID, from list_vendor_releases")), need(text("name", "what the program is called")), need(text("path", "where it is on a device")), list("version_args", "the arguments that make it print its version"),
		text("listed", "on Windows, the name it is listed under"), toggle("public", "fetch only from public addresses"), text("repo", "its repository on GitHub, as owner/name"),
		text("version_url", "or an address that answers its newest version"), toggle("links", "read the versions from the links of that page"), text("tags", "which tags count as versions"),
		text("line", "which line of the answer holds the version"), need(text("file", "the file to take, with {version} where the version stands")), text("sum", "the file of checksums beside it"),
		text("signer", "who has to have signed it"), text("key", "the publisher's public key"), text("sig", "the file of the signature beside it"), text("member", "the file inside an archive"),
		toggle("installer", "the file is an installer to run"), list("install_args", "the installer's arguments"), number("restart_code", "the exit status that means a restart is needed"),
		text("after", "a command to run afterward"), text("proof", "a command that has to succeed afterward"), text("tag", "only devices with this tag"), text("device", "or only this device, by its ID"))),
	with("DELETE", change("delete_vendor_release", "Delete where a program comes from", "DELETES the definition, so that nothing updates that program any more. The program stays on the devices.", "/api/v2/vendor-releases/{id}", true,
		need(text("id", "the definition's ID, from list_vendor_releases")))),

	with("PUT", change("change_setting", "Change a setting", "Sets one setting of the portal, by its key, to a value given as text. It is in force at once and for everybody who uses the portal.", "/api/v2/settings/{key}", true,
		need(text("key", "the setting's key, from list_settings")), need(text("value", "the new value, as text")))),
	with("PUT", asking(change("apply_setup", "Apply a setup document", "Makes the portal hold what a document says, in the form export_setup gives: adds what is missing and CHANGES what differs, and with prune DELETES what the document's sections do not name. A section that is not in the document is left alone. All of it is looked over before anything is changed. Ask with dry_run first: the answer is each change, and what the portal has that the document does not name.", "/api/v2/setup", true,
		need(document("setup", "the document, whole")), toggle("dry_run", "change nothing, and say what would be"), toggle("prune", "delete what the document's sections do not name")), "dry_run", "prune")),
	change("reset_settings", "Put every setting back", "Puts EVERY setting of the portal back to its default, those of mail among them.", "/api/v2/settings/reset", true),
	change("send_test_mail", "Send a test message", "Sends a test message through the portal's mail settings to the address of the account this key is of.", "/api/v2/settings/mail-test", false),
	change("create_report", "Set up a report", "Sets up a report for the account this key is of: the spreadsheet of one page, made every day, week or month and kept in the portal.", "/api/v2/reports", false,
		need(text("name", "what the report is called")),
		need(one(text("page", "the page it is the spreadsheet of"), "/", "/patches", "/vulnerabilities", "/inventory", "/inventory/software", "/containers", "/activity", "/support")),
		text("query", "what the page is narrowed by, as its address has it after the question mark"), need(one(text("every", "how often it is made"), "day", "week", "month")),
		number("weekday", "for week: the day, 0 being Sunday and 6 Saturday"), number("day", "for month: the day, 1 to 28"), need(number("hour", "the hour of the portal's own clock it is made at, 0 to 23")),
		number("keep", "how many of what it made are kept, 14 unless said"), toggle("mail", "send the account mail each time it is made"), toggle("attach", "attach the spreadsheet to that mail")),
	change("apply_device_list", "Set tags from a list of devices", "Reads CSV text, one device to a line: its name, then its tags. Without apply it only says what would change and which lines could not be read. With apply it puts the tags on the devices that are there and keeps them for those that enroll later.", "/api/v2/tags/from-file", false,
		need(text("csv", "the list")), toggle("apply", "do it, and not only say what would change")),
	with("DELETE", change("forget_expected_device", "Forget a waiting name", "DELETES the tags that wait for a device of this name to enroll.", "/api/v2/expected-devices/{name}", true,
		need(text("name", "the device's name")))),
	change("create_goal", "Set a goal with a date", "Sets a goal such as no critical update pending by a day, for every device or for those with a tag. It installs nothing; list_goals says how far along it is.", "/api/v2/goals", false,
		need(text("name", "what the goal is called")), need(one(text("what", "which pending updates keep a device from being clear"), "critical", "security", "exploited")),
		text("tag", "only the devices with this tag"), need(text("due", "the last day, as 2027-03-01"))),
	with("DELETE", change("delete_goal", "Remove a goal", "DELETES a goal. No device is touched.", "/api/v2/goals/{id}", true,
		need(text("id", "the goal's ID, from list_goals")))),
	change("report_action", "Act on a report", "Makes a report of the account this key is of now, or turns it off or on.", "/api/v2/reports/{id}/{action}", false,
		need(text("id", "the report's ID, from list_reports")), need(one(text("action", "what to do"), "now", "off", "on"))),
	with("DELETE", change("delete_report", "Remove a report", "DELETES a report of the account this key is of, with everything it made.", "/api/v2/reports/{id}", true,
		need(text("id", "the report's ID, from list_reports")))),

	change("create_account", "Make an account", "Makes an account with a role that holds no more than the role of the account this key is of. Its password is the first line of a file on the machine this runs on, so that it is in no command and no conversation.", "/api/v2/accounts", true,
		need(text("name", "its name: 2 to 32 lower-case letters, digits, dots, dashes or underscores")), need(text("role", "its role, from list_roles")), text("email", "where the portal sends its mail"),
		need(fromFile("password_file", "password", "a file that holds its password on the first line, of 12 characters or more"))),
	change("change_account", "Change an account", "Changes one thing about an account: its role or its address, whether it may sign in, signs it out everywhere, or takes its second factor or its connections to sign-in providers away. Nobody changes their own rights, or an account whose role holds more than their own.", "/api/v2/accounts/{name}/{change}", true,
		need(text("name", "the account's name, from list_accounts")), need(one(text("change", "what to change"), "role", "email", "disable", "enable", "sign-out", "second-factor-off", "sso-off")),
		text("value", "for role: the role's name; for email: the address, or nothing to remove it")),
	change("sign_out_everybody", "Sign everybody out", "SIGNS EVERY BROWSER OUT, so that every person has to sign in again, those whose role holds more than that of the account this key is of excepted. API keys go on working.", "/api/v2/accounts/sign-out", true),
	with("PUT", change("set_account_password", "Set an account's password", "Sets an account's password to the first line of a file on the machine this runs on, and signs the account out everywhere.", "/api/v2/accounts/{name}/password", true,
		need(text("name", "the account's name, from list_accounts")), need(fromFile("password_file", "password", "a file that holds the new password on the first line, of 12 characters or more")))),
	with("DELETE", change("delete_account", "Delete an account", "DELETES an account, with its keys, its saved views and its reports.", "/api/v2/accounts/{name}", true,
		need(text("name", "the account's name, from list_accounts")))),
	change("create_role", "Make a role", "Makes a role that holds no more than the role of the account this key is of.", "/api/v2/roles", true,
		need(text("name", "its name: 2 to 32 lower-case letters, digits, dots, dashes or underscores")), text("about", "what it is for, in a sentence"),
		need(levels("grants", "what it holds: for each area, read or write, which includes reading"))),
	with("PUT", change("update_role", "Change a role", "Replaces what a role holds and its description. Every account that has it has the new rights at once.", "/api/v2/roles/{name}", true,
		need(text("name", "the role's name, from list_roles")), text("about", "what it is for, in a sentence"),
		need(levels("grants", "everything it holds from now on: for each area, read or write")))),
	func() tool {
		t := with("DELETE", change("delete_role", "Delete a role", "DELETES a role. The accounts that have it are given another in the same step.", "/api/v2/roles/{name}", true,
			need(text("name", "the role's name, from list_roles")), text("move_to", "the role its accounts are given instead; needed when any has it")))
		t.query = []string{"move_to"}
		return t
	}(),
	change("create_sign_in_provider", "Add a sign-in provider", "Adds an identity provider people can sign in through. OpenID Connect takes issuer, client and secret, which is the NAME of a file in the portal's folder of secrets; SAML takes metadata.", "/api/v2/sign-in-providers", true,
		need(text("id", "a short name that never changes: 2 to 24 lower-case letters, digits or dashes")), need(text("name", "what its button says after Sign in with")),
		need(one(text("kind", "its kind"), "oidc", "saml")), text("issuer", "OpenID Connect: the issuer's address"), text("client", "OpenID Connect: the portal's client ID there"),
		text("secret", "OpenID Connect: the name of the file that holds the client secret, never the secret"), text("metadata", "SAML: the address of the provider's metadata"),
		toggle("off", "kept, while nobody may use it")),
	with("PUT", change("update_sign_in_provider", "Change a sign-in provider", "Replaces a provider's settings. Pointing it at another issuer or metadata address ends every account's connection to it. Its kind cannot be changed.", "/api/v2/sign-in-providers/{id}", true,
		need(text("id", "the provider's ID, from list_sign_in_providers")), need(text("name", "what its button says after Sign in with")),
		text("issuer", "OpenID Connect: the issuer's address"), text("client", "OpenID Connect: the portal's client ID there"),
		text("secret", "OpenID Connect: the name of the file that holds the client secret, never the secret"), text("metadata", "SAML: the address of the provider's metadata"),
		toggle("off", "kept, while nobody may use it"))),
	with("PUT", change("set_group_roles", "Accounts at first sign-in, by group", "Says whether a sign-in provider's first sign-ins make accounts, and which of the provider's groups give which roles. A person in no listed group gets no access. All four are set together.", "/api/v2/sign-in-providers/{id}/group-roles", true,
		need(text("id", "the provider's ID, from list_sign_in_providers")), toggle("create", "make an account at a person's first sign-in"), text("groups_claim", "the claim or attribute that lists the groups; groups when empty"),
		text("group_roles", "lines of group = role; the first that fits counts"), toggle("group_administrators", "a group may give a role that manages accounts"))),
	with("DELETE", change("delete_sign_in_provider", "Remove a sign-in provider", "REMOVES a provider, and every account's connection to it.", "/api/v2/sign-in-providers/{id}", true,
		need(text("id", "the provider's ID, from list_sign_in_providers")))),
	func() tool {
		t := with("PUT", change("set_account_provisioning", "Let a provider make accounts", "Lets a sign-in provider make, turn off and remove accounts by SCIM 2.0, or changes what it may do. The first time, and with new_token, a token is made for the provider: with file it is written there and is not in the answer; without it, which only a command can do, it is answered this once.", "/api/v2/sign-in-providers/{id}/accounts", true,
			need(text("id", "the provider's ID, from list_sign_in_providers")), need(text("role", "the role a new account gets: none that holds more than your own")),
			toggle("says_role", "the provider may say the role instead"), toggle("new_token", "make a new token: the one before stops working at once"),
			kept("file", "a file that does not exist yet, on the machine this runs on: a token that is made is written there for its owner alone, and without a new one there is no file")))
		t.secret, t.sometimes = "token", true
		return t
	}(),
	with("DELETE", change("stop_account_provisioning", "Stop a provider making accounts", "Ends the provider's token, so that it makes and changes accounts no more. Those it made stay, and still sign in through it.", "/api/v2/sign-in-providers/{id}/accounts", true,
		need(text("id", "the provider's ID, from list_sign_in_providers")))),
	change("create_webhook", "Add a webhook", "Adds an address the portal calls when something happens. The address is a secret: whoever runs the portal puts it into a file in its folder of webhook addresses, and this names the file. Follow it with test_webhook.", "/api/v2/webhooks", false,
		need(text("name", "what to call it")), need(text("file", "the name of the file that holds the address, never the address")),
		one(text("form", "what the calls are made for, json unless said: a program, Slack or Mattermost, Microsoft Teams"), "json", "chat", "teams"),
		need(webhookTold()), toggle("off", "kept, while nothing is sent")),
	with("PUT", change("change_webhook", "Change a webhook", "Changes a webhook. What is not given stays. Turning it off drops the calls that wait for it.", "/api/v2/webhooks/{id}", false,
		need(text("id", "the webhook's ID, from list_webhooks")), text("name", "what to call it"), text("file", "the name of the file that holds the address, never the address"),
		one(text("form", "what the calls are made for"), "json", "chat", "teams"), webhookTold(), toggle("off", "kept, while nothing is sent"))),
	change("test_webhook", "Send a webhook a test", "Calls a webhook at once with a message that says it is a test, and says whether it was taken.", "/api/v2/webhooks/{id}/test", false,
		need(text("id", "the webhook's ID, from list_webhooks"))),
	with("DELETE", change("delete_webhook", "Delete a webhook", "DELETES a webhook, with the calls that wait for it.", "/api/v2/webhooks/{id}", true,
		need(text("id", "the webhook's ID, from list_webhooks")))),
}

func webhookTold() arg {
	return list("events", "what it is told of: job.finished, job.waiting, update.critical, fix.late, attention, device.added, signin.paused")
}

func (a arg) schema() map[string]any {
	s := map[string]any{"type": a.kind, "description": a.about}
	switch a.kind {
	case "strings":
		s["type"], s["items"] = "array", map[string]any{"type": "string"}
	case "items":
		s["type"], s["items"] = "array", map[string]any{"type": "object", "additionalProperties": false, "required": []string{"provider", "name"},
			"properties": map[string]any{"provider": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}}}
	case "software":
		text := map[string]any{"type": "string"}
		s["type"], s["items"] = "array", map[string]any{"type": "object", "additionalProperties": false, "required": []string{"do", "source", "name"},
			"properties": map[string]any{"do": map[string]any{"type": "string", "enum": []string{"install", "uninstall", "rollback"}}, "source": text, "name": text, "version": text}}
	case "levels":
		s["type"], s["additionalProperties"] = "object", map[string]any{"type": "string", "enum": []string{"read", "write"}}
	case "document":
		s["type"] = "object"
	}
	if a.enum != nil {
		s["enum"] = a.enum
	}
	return s
}

// forAssistants are the tools an assistant is given. One whose answer
// holds a secret has to be told the file the secret goes to, so that it
// never reaches the conversation, and is marked as one to ask about.
func forAssistants() []tool {
	out := slices.DeleteFunc(slices.Clone(tools), func(t tool) bool { return t.onlyCommand })
	for i, t := range out {
		if t.secret == "" {
			continue
		}
		t.args = slices.Clone(t.args)
		for j := range t.args {
			if t.args[j].local {
				t.args[j].required = true
			}
		}
		t.destructive = true
		out[i] = t
	}
	return out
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
			want := map[string]string{"string": "a string", "integer": "a whole number", "boolean": "true or false", "strings": "a list of strings", "items": "a list of objects with provider and name", "software": "a list of objects with do, source, name and, if wanted, version",
				"levels": "an object that gives areas the level read or write", "document": "a JSON object"}[a.kind]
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

// softwareNamed reports whether an object names a piece of software and
// what to do with it.
func softwareNamed(e map[string]any) bool {
	for key, v := range e {
		if s, _ := v.(string); s == "" || !slices.Contains([]string{"do", "source", "name", "version"}, key) {
			return false
		}
	}
	return e["do"] != nil && e["source"] != nil && e["name"] != nil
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
				if a.kind == "software" {
					if !softwareNamed(e) {
						return false
					}
					continue
				}
				p, _ := e["provider"].(string)
				n, _ := e["name"].(string)
				if a.kind != "items" || p == "" || n == "" || len(e) != 2 {
					return false
				}
			default:
				return false
			}
		}
		return a.kind == "strings" || a.kind == "items" || a.kind == "software"
	case map[string]any:
		if a.kind == "document" {
			return true
		}
		for _, level := range v {
			if l, _ := level.(string); l != "read" && l != "write" {
				return false
			}
		}
		return a.kind == "levels"
	}
	return false
}
