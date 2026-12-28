// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Patterns reads names that may be patterns, separated by commas or spaces. A
// pattern has to match the whole of a name: "web" is that container alone, and
// "web-.*" is every one that begins with "web-".
func Patterns(lists ...string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, list := range lists {
		for _, w := range words(list) {
			re, err := regexp.Compile("^(?:" + strings.TrimPrefix(w, "/") + ")$")
			if err != nil {
				return nil, fmt.Errorf("%q is no name and no pattern for one: %w (every container whose name begins with web- is web-.*)", w, err)
			}
			out = append(out, re)
		}
	}
	return out, nil
}

// Labels reads labels separated by commas or spaces.
func Labels(list string) []string { return words(list) }

func matches(list []*regexp.Regexp, s string) bool {
	return slices.ContainsFunc(list, func(re *regexp.Regexp) bool { return re.MatchString(s) })
}

func carries(labels map[string]string, list []string) bool {
	return slices.ContainsFunc(list, func(want string) bool {
		key, value, exact := strings.Cut(want, "=")
		have, ok := labels[key]
		return ok && (!exact || have == value)
	})
}

// scoped is a scope as it is compared: "none" is a word for having none.
func scoped(scope string) string {
	if scope == "none" {
		return ""
	}
	return scope
}

// cared reports whether a container is in this instance's care by its labels,
// whatever its name and state.
func cared(s Summary, o Options) bool {
	enable, has := label(s.Labels, "enable")
	if has && enable == "false" || o.LabelEnable && enable != "true" {
		return false
	}
	// A container that carries a scope belongs to the instance started
	// with that scope and to no other.
	scope, _ := label(s.Labels, "scope")
	return scoped(scope) == scoped(o.Scope)
}

// selected decides whether a run looks at a container.
func selected(s Summary, name string, o Options) bool {
	// A swarm service's containers are never touched one by one.
	if s.Labels[swarmService] != "" {
		return false
	}
	if len(o.Names) > 0 && !slices.Contains(o.Names, name) || len(o.Like) > 0 && !matches(o.Like, name) || matches(o.NotLike, name) {
		return false
	}
	if len(o.Labeled) > 0 && !carries(s.Labels, o.Labeled) || carries(s.Labels, o.NotLabeled) {
		return false
	}
	if len(o.Images)+len(o.NotImages) > 0 {
		image := s.Image
		if !strings.ContainsAny(image[strings.LastIndex(image, "/")+1:], ":@") {
			image += ":latest"
		}
		if len(o.Images) > 0 && !matches(o.Images, image) || matches(o.NotImages, image) {
			return false
		}
	}
	if !cared(s, o) || o.Only != nil && !o.Only(name, s.Image) {
		return false
	}
	switch s.State {
	case "running":
		return true
	case "restarting":
		return o.IncludeRestarting
	case "created", "exited":
		return o.IncludeStopped
	}
	return false
}

// wanted is whether something is to be done to a container that both an option
// and a label can ask for. Either of the two is enough, unless the labels were
// said to decide.
func wanted(labels map[string]string, key string, option bool, o Options) bool {
	v, has := label(labels, key)
	if has && o.LabelDecides {
		return v == "true"
	}
	return option || v == "true"
}
