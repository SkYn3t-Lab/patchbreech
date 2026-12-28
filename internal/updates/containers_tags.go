// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// A container started from "nginx:1.30.1" never gets an update by its tag,
// because that tag always names the same version. The label
// "patchbreech.follow" says how far it may go: a line of versions such as
// "1.30" or "1", or "any". The newest tag of the line is then its update.

const followLabel = "patchbreech.follow"

// tagMove is what following came to: the tag to move to and the change
// where Compose has it written, or why it is not done. All empty is a
// container on the newest tag of its line.
type tagMove struct {
	tag     string
	edit    *tagEdit
	blocked string
}

// followTags looks for the tag a container is to move to. A tag that has
// no image for this machine is passed over for the next one below it.
func followTags(ctx context.Context, d *Docker, c *Container, old *Image, ref Ref, cred *Cred, label string) (tagMove, error) {
	line, err := followLine(label)
	if err != nil {
		return tagMove{blocked: err.Error()}, nil
	}
	if _, ok := parseTag(ref.Tag); !ok {
		return tagMove{blocked: fmt.Sprintf("it is to follow version tags, and its tag %q names no version", ref.Tag)}, nil
	}
	tags, err := RemoteTags(ctx, ref, cred)
	if err != nil {
		return tagMove{}, err
	}
	migration, across := "", ""
	for range 10 {
		next, beyond, err := newestTag(ref.Repo, ref.Tag, tags, line)
		if err != nil {
			return tagMove{}, err
		}
		if beyond != "" && migration == "" {
			migration, across = beyond, ref.Tag+" to "+beyond
		}
		if next == "" {
			if migration != "" {
				return tagMove{tag: migration, blocked: containerMigration(across)}, nil
			}
			return tagMove{}, nil
		}
		to := ref
		to.Tag = next
		config, err := RemoteConfig(ctx, to, cred, d.arch)
		if err != nil {
			return tagMove{}, err
		}
		crossed := ""
		if config != nil {
			crossed = crossesDatabase(old.Config, config)
		}
		if config == nil || crossed != "" {
			if crossed != "" && migration == "" {
				migration, across = next, crossed
			}
			tags = slices.DeleteFunc(tags, func(t string) bool { return t == next })
			continue
		}
		labels := map[string]string{}
		if all, ok := c.Config["Labels"].(map[string]any); ok {
			for k, v := range all {
				labels[k], _ = v.(string)
			}
		}
		image, _ := c.Config["Image"].(string)
		edit, err := planTagEdit(labels, image, next)
		if err == nil && edit != nil && d.away {
			err = errComposeAway
		}
		if err == nil && edit != nil {
			err = edit.writable()
		}
		if err != nil {
			return tagMove{tag: next, blocked: "its new tag cannot be written where Docker Compose reads it: " + err.Error()}, nil
		}
		return tagMove{tag: next, edit: edit}, nil
	}
	return tagMove{}, fmt.Errorf("the ten newest tags of %s have no image this machine can take", ref.Repo)
}

const pinKind = "sha256:"

// followPin looks for what the tag of a pinned image leads to by now: a
// container whose image is written "name:tag@sha256:..." stays on that very
// image until the pin is written anew.
func followPin(ctx context.Context, d *Docker, c *Container, old *Image, ref Ref, cred *Cred) (tagMove, error) {
	tag := ref
	tag.Digest = ""
	now, err := RemoteDigest(ctx, tag, cred)
	if err != nil {
		return tagMove{}, fmt.Errorf("cannot ask the registry what %s:%s is now: %w", ref.Familiar(), ref.Tag, err)
	}
	if now == ref.Digest {
		return tagMove{}, nil
	}
	pin, ok := strings.CutPrefix(now, pinKind)
	if !ok || !strings.HasPrefix(ref.Digest, pinKind) {
		return tagMove{blocked: "its pin is of a kind that is not known here"}, nil
	}
	config, err := RemoteConfig(ctx, tag, cred, d.arch)
	if err != nil {
		return tagMove{}, err
	}
	if config == nil {
		return tagMove{tag: pin, blocked: "the newer image is not made for this machine"}, nil
	}
	if across := crossesDatabase(old.Config, config); across != "" {
		return tagMove{tag: pin, blocked: containerMigration(across)}, nil
	}
	image, _ := c.Config["Image"].(string)
	edit, err := planTagEdit(textLabels(c.Config), image, pin)
	if err == nil && edit != nil {
		err = edit.writable()
	}
	if err != nil {
		return tagMove{tag: pin, blocked: "its new pin cannot be written where Docker Compose reads it: " + err.Error()}, nil
	}
	return tagMove{tag: pin, edit: edit}, nil
}

// moveToTag replaces a container with one on the new tag. The file Compose
// reads is changed last, when the new container has proved itself, and when
// that fails the old container is put back, so that the two always agree.
func moveToTag(ctx context.Context, d *Docker, c *Container, old *Image, ref Ref, cred *Cred, move tagMove, o Options) (string, error) {
	was, _ := c.Config["Image"].(string)
	image, err := withTag(was, move.tag)
	if err != nil {
		return "", err
	}
	ref.Tag = move.tag
	if ref.Digest != "" {
		ref.Tag, ref.Digest = pinKind+move.tag, "" // the engine takes a digest in the place of a tag
	}
	if err := d.Pull(ctx, ref, cred); err != nil {
		return "", err
	}
	fresh, err := d.Image(ctx, image)
	if err != nil {
		return "", err
	}
	if across := crossesDatabase(old.Config, fresh.Config); across != "" {
		return "", fmt.Errorf("%s", containerMigration(across))
	}
	logs.Logf("info", "Moving /"+strings.TrimPrefix(c.Name, "/")+" from "+was+" to "+image)
	err = recreate(ctx, d, c, old, fresh, image, o, func() error {
		if move.edit == nil {
			return nil
		}
		if err := move.edit.Write(); err != nil {
			return fmt.Errorf("the new tag could not be written where Docker Compose reads it: %w", err)
		}
		logs.Logf("info", "Wrote "+image+" into "+move.edit.path)
		return nil
	})
	if err != nil {
		return "", err
	}
	cleanup(ctx, d, old, was, o)
	return "updated", nil
}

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

func (t tagVersion) compare(o tagVersion) int {
	if c := model.CompareNumbers(t.parts, o.parts); c != 0 {
		return c
	}
	return model.CompareNumbers(t.extra, o.extra)
}

// on reports whether the version begins with the numbers of a line.
func (t tagVersion) on(line []string) bool {
	return len(line) <= len(t.parts) && model.CompareNumbers(t.parts[:len(line)], line) == 0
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
		if major > 0 && model.CompareNumbers(t.parts[:min(major, len(t.parts))], have.parts[:min(major, len(have.parts))]) != 0 {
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
