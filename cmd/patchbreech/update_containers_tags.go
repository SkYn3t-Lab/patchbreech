// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"regexp"
	"strings"
)

// A container started from "nginx:1.30.1" never gets an update by its tag,
// because that tag always names the same version. The label
// "patchbreech.follow" says how far it may go: a line of versions such as
// "1.30" or "1", or "any". The newest tag of the line is then its update.

// tagVersion is a tag taken apart: the version, and what comes after it.
type tagVersion struct {
	v      string   // "v" when the tag begins with one
	parts  []string // the numbers of the version
	suffix string   // the rest, with each number in it replaced by a 0
	extra  []string // the numbers of the rest
}

var (
	tagShape   = regexp.MustCompile(`^(v?)(\d+(?:\.\d+)*)((?:[-_+.]?[A-Za-z].*|[-_+].*)?)$`)
	tagNumbers = regexp.MustCompile(`\d+(?:\.\d+)*`)
)

func parseTag(tag string) (tagVersion, bool) {
	m := tagShape.FindStringSubmatch(tag)
	if m == nil {
		return tagVersion{}, false
	}
	t := tagVersion{v: m[1], parts: strings.Split(m[2], "."), suffix: tagNumbers.ReplaceAllString(m[3], "0")}
	for _, n := range tagNumbers.FindAllString(m[3], -1) {
		t.extra = append(t.extra, strings.Split(n, ".")...)
	}
	return t, true
}

// alike reports whether two tags are of one sort, so that one can follow
// the other: as many numbers, and the same words after them. A release
// candidate is never the update of a release, nor "alpine" of "slim".
func (t tagVersion) alike(o tagVersion) bool {
	return t.v == o.v && len(t.parts) == len(o.parts) && t.suffix == o.suffix
}

func compareNumbers(a, b []string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := numberCompare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return len(a) - len(b)
}

func (t tagVersion) compare(o tagVersion) int {
	if c := compareNumbers(t.parts, o.parts); c != 0 {
		return c
	}
	return compareNumbers(t.extra, o.extra)
}

// on reports whether the version begins with the numbers of a line.
func (t tagVersion) on(line []string) bool {
	return len(line) <= len(t.parts) && compareNumbers(t.parts[:len(line)], line) == 0
}

var followShape = regexp.MustCompile(`^v?(\d+(?:\.\d+)*)(?:\.[x*])?$`)

// followLine reads the label. No numbers is "any".
func followLine(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "any" {
		return nil, nil
	}
	m := followShape.FindStringSubmatch(value)
	if m == nil {
		return nil, fmt.Errorf("its label patchbreech.follow is %q, which is neither a line of versions such as 1.30 nor the word any", value)
	}
	return strings.Split(m[1], "."), nil
}

// newestTag picks the newest tag on the line that is above the current one,
// or nothing. The second is the newest one that would take a database into
// another major version, which is never followed.
func newestTag(repo, current string, tags, line []string) (next, migration string, err error) {
	have, ok := parseTag(current)
	if !ok {
		return "", "", fmt.Errorf("its tag %q has no version to follow", current)
	}
	major := databaseMajor(repo)
	best, beyond := have, have
	for _, tag := range tags {
		t, ok := parseTag(tag)
		if !ok || !t.alike(have) || !t.on(line) {
			continue
		}
		if major > 0 && compareNumbers(t.parts[:min(major, len(t.parts))], have.parts[:min(major, len(have.parts))]) != 0 {
			if t.compare(beyond) > 0 {
				beyond, migration = t, tag
			}
			continue
		}
		if t.compare(best) > 0 {
			best, next = t, tag
		}
	}
	return next, migration, nil
}

// databases are the images that keep their data in a form that belongs to
// one major version, with how many numbers of the version make a major one.
// Started on the data of another, some refuse and some change it for good.
var databases = map[string]int{
	"postgres": 1, "postgresql": 1, "postgis": 1, "pgvector": 1, "timescaledb": 1,
	"mysql": 2, "mysql-server": 2, "percona": 2, "percona-server": 2, "mariadb": 2,
	"mongo": 2, "mongodb": 2, "mongodb-community-server": 2, "percona-server-mongodb": 2,
	"redis": 1, "valkey": 1, "elasticsearch": 1, "opensearch": 1, "influxdb": 1,
	"couchdb": 1, "cassandra": 2, "clickhouse": 2, "clickhouse-server": 2,
	"cockroach": 2, "neo4j": 1, "rabbitmq": 2, "etcd": 2,
}

func databaseMajor(repo string) int {
	return databases[repo[strings.LastIndex(repo, "/")+1:]]
}

// databaseVersions are the variables in which the database images, and what
// is built on them, say which major version is inside, with how many
// numbers of the value count. They hold where the tag says nothing, as
// "latest" does.
var databaseVersions = map[string]int{
	"PG_MAJOR": 1, "MYSQL_MAJOR": 2, "MARIADB_VERSION": 2, "MONGO_MAJOR": 2,
	"REDIS_VERSION": 1, "VALKEY_VERSION": 1,
}

// databaseInside reads those variables of an image's settings.
func databaseInside(config map[string]any) map[string]string {
	found := map[string]string{}
	env, _ := config["Env"].([]any)
	for _, e := range env {
		s, _ := e.(string)
		key, value, _ := strings.Cut(s, "=")
		n, known := databaseVersions[key]
		if !known || value == "" {
			continue
		}
		// MariaDB's has the Debian epoch before it: "1:11.4.2+maria~ubu2404".
		if _, after, ok := strings.Cut(value, ":"); ok {
			value = after
		}
		parts := strings.Split(value, ".")
		found[key] = strings.Join(parts[:min(n, len(parts))], ".")
	}
	return found
}

// crossesDatabase says from which major version to which an image would
// take a database, or nothing when it stays.
func crossesDatabase(old, fresh map[string]any) string {
	now := databaseInside(fresh)
	for key, was := range databaseInside(old) {
		if is := now[key]; is != "" && is != was {
			return was + " to " + is
		}
	}
	return ""
}

func containerMigration(what string) string {
	return "it would take a database across a major version (" + what + "), which needs its data migrated first, so it is never done by an update"
}
