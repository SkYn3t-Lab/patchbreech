// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// What the compliance checks read out of the facts: the readers that turn a
// command's output into something a check can decide on. Each one says when
// it could not read, so that a check never mistakes silence for an answer.

// fileStat is what stat said about one path.
type fileStat struct {
	mode  uint32 // permission bits, with the sticky, setgid and setuid bits
	uid   int
	group string
	// absent means the path is not there; err is any other reason stat
	// could not say.
	absent bool
	err    string
}

// describe says a file's mode and owners in words.
func (s fileStat) describe(p string) string {
	return fmt.Sprintf("%s has mode %o, owner uid %d, group %s", p, s.mode, s.uid, s.group)
}

// parseStats reads the lines of `stat -c '%a %u %G %n'`, and the error lines
// stat prints for the paths it could not read.
func parseStats(out string) map[string]fileStat {
	m := map[string]fileStat{}
	for _, line := range strings.Split(out, "\n") {
		w := strings.SplitN(strings.TrimSpace(line), " ", 4)
		if len(w) == 4 && strings.HasPrefix(w[3], "/") {
			mode, err1 := strconv.ParseUint(w[0], 8, 32)
			uid, err2 := strconv.Atoi(w[1])
			if err1 == nil && err2 == nil {
				m[w[3]] = fileStat{mode: uint32(mode), uid: uid, group: w[2]}
				continue
			}
		}
		// An error line names the path between the last two quotes on it;
		// the opening one is a quote or a backquote, by the stat that
		// printed it. ("can't stat" has a quote of its own before them.)
		shut := strings.LastIndex(line, "'")
		if shut < 1 {
			continue
		}
		open := strings.LastIndexAny(line[:shut], "'`")
		if open < 0 {
			continue
		}
		p := line[open+1 : shut]
		if !strings.HasPrefix(p, "/") {
			continue
		}
		if strings.Contains(line[shut:], "No such file or directory") {
			m[p] = fileStat{absent: true}
		} else {
			m[p] = fileStat{err: strings.TrimSpace(line)}
		}
	}
	return m
}

// stats returns what is known about the files the script looked at.
func (f facts) stats(name string) map[string]fileStat {
	x, has := f.m[name]
	if !has {
		return map[string]fileStat{}
	}
	return parseStats(x.out)
}

// sysctl reads one kernel setting, named as its path under /proc/sys.
// absent says the kernel has no such setting.
func (f facts) sysctl(key string) (value int, ok, absent bool) {
	name := "sys." + key
	out, good := f.ok(name)
	if !good {
		return 0, false, f.absent(name)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	return n, err == nil, false
}

// ifaceSettings reads one per-interface network setting for every
// interface the kernel lists, with "all" and "default" among them.
func (f facts) ifaceSettings(family, setting string) map[string]int {
	m := map[string]int{}
	prefix := "sys.net/" + family + "/conf/"
	for name := range f.m {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		iface, s, ok := strings.Cut(rest, "/")
		if !ok || s != setting {
			continue
		}
		if n, good, _ := f.sysctl(strings.TrimPrefix(name, "sys.")); good {
			m[iface] = n
		} else {
			m[iface] = -1 // listed, but unreadable
		}
	}
	return m
}

// sortedKeys lists a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// mount is one mounted filesystem.
type mount struct {
	point   string
	options map[string]bool
	raw     string
}

// mountFor finds the filesystem a directory is on: the mount whose mount
// point is the longest one that holds the directory. Where two are mounted
// on the same point, the later one is the one in use.
func mountFor(mounts, dir string) (mount, bool) {
	var best mount
	found := false
	for _, line := range strings.Split(mounts, "\n") {
		w := strings.Fields(line)
		if len(w) < 4 {
			continue
		}
		point := strings.ReplaceAll(w[1], `\040`, " ")
		if point != "/" && dir != point && !strings.HasPrefix(dir, point+"/") {
			continue
		}
		if found && len(point) < len(best.point) {
			continue
		}
		best = mount{point: point, options: map[string]bool{}, raw: w[3]}
		for _, o := range strings.Split(w[3], ",") {
			best.options[o] = true
		}
		found = true
	}
	return best, found
}

// listeningPorts reads the port numbers out of lines such as
// "00000000:0016", which is how the kernel lists a socket's local end.
func listeningPorts(lines []string) map[int]bool {
	ports := map[int]bool{}
	for _, l := range lines {
		i := strings.LastIndex(l, ":")
		if i < 0 {
			continue
		}
		if n, err := strconv.ParseInt(l[i+1:], 16, 32); err == nil {
			ports[int(n)] = true
		}
	}
	return ports
}

// nftInput looks through what `nft list ruleset` printed for a chain that
// filters incoming traffic of one stack, "ip" or "ip6": one hooked to
// input, in that family or in inet, which is both, that either drops by
// default or holds at least one rule. It returns a description of each such
// chain.
func nftInput(ruleset, which string) []string {
	var filtering []string
	var stack []string // the kind of each open block
	var family, table, chain, policy string
	hooked := false
	rules := 0
	for _, raw := range strings.Split(ruleset, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		w := strings.Fields(line)
		inChain := len(stack) == 2 && stack[1] == "chain"
		switch {
		case line == "}":
			if inChain && hooked && (policy == "drop" || rules > 0) {
				filtering = append(filtering, fmt.Sprintf("table %s %s, chain %s (policy %s, %d rule(s))", family, table, chain, policy, rules))
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case len(stack) == 0 && len(w) == 4 && w[0] == "table" && w[3] == "{":
			family, table = w[1], w[2]
			stack = append(stack, "table")
		case len(stack) == 1 && len(w) == 3 && w[0] == "chain" && w[2] == "{":
			chain, policy, hooked, rules = w[1], "", false, 0
			stack = append(stack, "chain")
		case inChain && w[0] == "type" && strings.Contains(line, " hook "):
			hooked = (family == which || family == "inet") && w[1] == "filter" && strings.Contains(line, " hook input ")
			if _, rest, ok := strings.Cut(line, "policy "); ok {
				policy = strings.TrimSuffix(strings.Fields(rest)[0], ";")
			}
		case inChain:
			rules++
			if strings.HasSuffix(line, "{") {
				stack = append(stack, "other")
			}
		case strings.HasSuffix(line, "{"):
			stack = append(stack, "other")
		}
	}
	return filtering
}

// iptablesInput reads `iptables -S INPUT` and says whether the chain drops
// by default or holds a rule.
func iptablesInput(out string) (filtering bool, described string) {
	policy, rules := "", 0
	for _, line := range strings.Split(out, "\n") {
		w := strings.Fields(line)
		switch {
		case len(w) == 3 && w[0] == "-P" && w[1] == "INPUT":
			policy = w[2]
		case len(w) >= 2 && w[0] == "-A" && w[1] == "INPUT":
			rules++
		}
	}
	if policy == "" {
		return false, ""
	}
	return policy != "ACCEPT" || rules > 0, fmt.Sprintf("the INPUT chain (policy %s, %d rule(s))", policy, rules)
}

// pamFiles gathers the PAM service files the script printed, by path.
func (f facts) pamFiles() map[string]string {
	m := map[string]string{}
	for name, x := range f.m {
		// grep leaves 1 when every line of a file is a comment: an empty
		// stack, which is still a file that was read.
		if p, ok := strings.CutPrefix(name, "pam."); ok && (x.status == 0 || x.status == 1 && x.out == "") {
			m[p] = x.out
		}
	}
	return m
}

// pamDirs is where a service's file is looked for, in the order PAM does.
var pamDirs = []string{"/etc/pam.d", "/usr/etc/pam.d", "/usr/lib/pam.d"}

// pamModules lists the modules one kind of stack ("auth", "password") of
// one service calls, following the files it includes. ok is false when a
// file it includes was not among those read, so the list is not whole.
func pamModules(files map[string]string, service, kind string, depth int) (modules []string, ok bool) {
	if depth > 8 {
		return nil, false
	}
	body, found := "", false
	for _, dir := range pamDirs {
		if body, found = files[dir+"/"+service]; found {
			break
		}
	}
	if !found {
		return nil, false
	}
	ok = true
	follow := func(target string) {
		more, whole := pamModules(files, path.Base(target), kind, depth+1)
		modules = append(modules, more...)
		ok = ok && whole
	}
	for _, line := range strings.Split(body, "\n") {
		w := strings.Fields(line)
		if len(w) < 2 || strings.HasPrefix(w[0], "#") {
			continue
		}
		if w[0] == "@include" {
			follow(w[1])
			continue
		}
		if strings.TrimPrefix(w[0], "-") != kind || len(w) < 3 {
			continue
		}
		// The control is one word, or several inside square brackets.
		control, next := w[1], 2
		if strings.HasPrefix(control, "[") {
			for !strings.HasSuffix(w[next-1], "]") && next < len(w) {
				next++
			}
		}
		if next >= len(w) {
			continue
		}
		if control == "include" || control == "substack" {
			follow(w[next])
			continue
		}
		modules = append(modules, path.Base(w[next]))
	}
	return modules, ok
}

// pamService picks the first of some services that has a file, falling back
// to "other", which PAM itself uses for a service with none.
func pamService(files map[string]string, wanted ...string) string {
	for _, s := range append(wanted, "other") {
		for _, dir := range pamDirs {
			if _, ok := files[dir+"/"+s]; ok {
				return s
			}
		}
	}
	return ""
}

// settingValue reads `key "value";` lines, the way apt prints its
// configuration, and returns the value of one key.
func aptValue(lines []string, key string) (string, bool) {
	for _, l := range lines {
		k, v, ok := strings.Cut(l, " ")
		if ok && k == key {
			return strings.Trim(strings.TrimSuffix(strings.TrimSpace(v), ";"), `"`), true
		}
	}
	return "", false
}

// timer says whether a systemd timer is enabled and running. known is false
// when systemd could not be asked.
func (f facts) timer(unit string) (enabled, active, known bool) {
	e, hasE := f.m["timer."+unit+".enabled"]
	a, hasA := f.m["timer."+unit+".active"]
	if !hasE || !hasA || e.status == 127 || a.status == 127 {
		return false, false, false
	}
	return e.status == 0 && strings.TrimSpace(e.out) == "enabled", strings.TrimSpace(a.out) == "active", true
}
