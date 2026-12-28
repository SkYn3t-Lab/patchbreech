// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

// Package environ reads the program's settings, PATCHBREECH_<name>.
package environ

import (
	"os"
	"strconv"
	"strings"
)

// Earlier is a name as it was spelled until 0.55.0, the British way, for
// the few names that are typed, sent or stored and so are still read under
// that spelling: an option, a variable, an address, a permission.
func Earlier(name string) string {
	r := strings.NewReplacer("ENROLLMENT", "ENROLMENT", "enrollment", "enrolment", "ENROLL", "ENROL", "enroll", "enrol", "canceled", "cancelled")
	return r.Replace(name)
}

// Get reads a setting from PATCHBREECH_<name>.
func Get(name, def string) string {
	if v, ok := os.LookupEnv("PATCHBREECH_" + name); ok {
		return v
	}
	return def
}

// Bool reads a setting that is true or false. Anything else is false.
func Bool(name string) bool {
	b, _ := strconv.ParseBool(Get(name, "false"))
	return b
}

// Int reads a setting that is a number.
func Int(name string, def int) int {
	// A bare number or a duration ("10s") are both accepted.
	v := strings.TrimSuffix(Get(name, ""), "s")
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return def
}
