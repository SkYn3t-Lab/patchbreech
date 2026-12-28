// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// A container that Docker Compose made has its tag written in a file, and
// the next "docker compose up" goes by that file. So a container that moved
// to another tag has it written there as well, and one whose file cannot be
// changed is not moved at all: Compose would take it back.

const (
	composeFiles = "com.docker.compose.project.config_files"
	composeDir   = "com.docker.compose.project.working_dir"
	composeEnv   = "com.docker.compose.project.environment_file"
)

// tagEdit is the one change to one file that moves a container to its new
// tag in what Compose reads.
type tagEdit struct {
	path     string
	was, now string // the whole file, before and after
}

// planTagEdit finds where the tag of a container's image is written and
// works out the change, without making it. Nil and no error is a container
// that Compose did not make: there is no file.
func planTagEdit(labels map[string]string, image, next string) (*tagEdit, error) {
	service := labels[composeService]
	if service == "" || labels[composeProject] == "" {
		return nil, nil
	}
	if labels[composeFiles] == "" {
		return nil, errors.New("Docker Compose did not record which file it was made from")
	}
	// The last file that names an image for the service is the one Compose
	// goes by.
	files := strings.Split(labels[composeFiles], ",")
	for i := len(files) - 1; i >= 0; i-- {
		path := composePath(labels, files[i])
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("its compose file cannot be read: %w", err)
		}
		text := string(b)
		from, to, err := composeImageAt(text, service)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if from == to {
			continue
		}
		written := text[from:to]
		if written == image {
			moved, err := withTag(written, next)
			if err != nil {
				return nil, err
			}
			return &tagEdit{path, text, text[:from] + moved + text[to:]}, nil
		}
		return planVariableEdit(labels, path, text, from, to, image, next)
	}
	return nil, fmt.Errorf("no compose file names an image for the service %s", service)
}

func composePath(labels map[string]string, path string) string {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(labels[composeDir], path)
	}
	return path
}

// withTag puts another tag on an image's name.
func withTag(image, tag string) (string, error) {
	i := strings.LastIndex(image, ":")
	if i <= strings.LastIndex(image, "/") {
		return "", fmt.Errorf("%s names no tag", image)
	}
	return image[:i+1] + tag, nil
}

// composeVariable is ${NAME}, ${NAME:-default} or ${NAME-default}, and
// $NAME.
var composeVariable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^${}]*))?\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// planVariableEdit is for an image written with one variable in it, such as
// "postgres:${POSTGRES_TAG:-17.2}". The value is changed where it is
// written: in the project's environment file, or else as the default.
func planVariableEdit(labels map[string]string, path, text string, from, to int, image, next string) (*tagEdit, error) {
	written := text[from:to]
	found := composeVariable.FindAllStringSubmatchIndex(written, -1)
	if len(found) != 1 {
		return nil, fmt.Errorf("%s says %s, and the container runs %s", path, written, image)
	}
	m := found[0]
	name := written[m[0]:m[1]]
	if m[2] >= 0 {
		name = written[m[2]:m[3]]
	} else if m[6] >= 0 {
		name = written[m[6]:m[7]]
	}
	before, after := written[:m[0]], written[m[1]:]
	moved, err := withTag(image, next)
	if err != nil {
		return nil, err
	}
	// What the variable stands for now, and what it has to.
	if !strings.HasPrefix(image, before) || !strings.HasSuffix(image, after) || len(image) < len(before)+len(after) ||
		!strings.HasPrefix(moved, before) || !strings.HasSuffix(moved, after) || len(moved) < len(before)+len(after) {
		return nil, fmt.Errorf("%s says %s, which cannot be made to say %s by its variable alone", path, written, moved)
	}
	is, want := image[len(before):len(image)-len(after)], moved[len(before):len(moved)-len(after)]

	env := filepath.Join(labels[composeDir], ".env")
	if v := labels[composeEnv]; v != "" {
		if strings.Contains(v, ",") {
			return nil, errors.New("its project has more than one environment file")
		}
		env = composePath(labels, v)
	}
	b, err := os.ReadFile(env)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("its environment file cannot be read: %w", err)
	}
	vars := string(b)
	line := regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?` + name + `[ \t]*=[ \t]*(["']?)([^"'\r\n#]*?)(["']?)[ \t]*(?:#.*)?\r?$`)
	switch at := line.FindAllStringSubmatchIndex(vars, -1); {
	case len(at) == 1 && vars[at[0][4]:at[0][5]] == is:
		return &tagEdit{env, vars, vars[:at[0][4]] + want + vars[at[0][5]:]}, nil
	case len(at) > 0:
		// The value is never repeated: the file holds secrets as well.
		return nil, fmt.Errorf("%s does not set %s, once, to what the container runs", env, name)
	}
	if m[4] < 0 || written[m[4]:m[5]] != is {
		return nil, fmt.Errorf("%s says %s, and nothing that can be changed says what %s is", path, written, name)
	}
	return &tagEdit{path, text, text[:from+m[4]] + want + text[from+m[5]:]}, nil
}

var (
	yamlKey   = regexp.MustCompile(`^( *)(?:"([^"]+)"|'([^']+)'|([^\s"'#][^:#]*?)) *:(?: +(.*))?$`)
	yamlImage = regexp.MustCompile(`^( *image *: +)(?:"([^"]*)"|'([^']*)'|([^\s"'#&*!|>{\[][^\s#]*)) *(?:#.*)?$`)
)

// composeImageAt finds the value of "image" of one service in a compose
// file: where it begins and ends. Both the same is a file that names none.
// It reads lines and not YAML as a whole, so what is written in a way it
// does not know is an error and never a guess.
func composeImageAt(text, service string) (from, to int, err error) {
	services, mine, child := false, -1, -1 // in "services:", and the depth of the service and of its settings
	depth, offset := -1, 0
	for _, raw := range strings.SplitAfter(text, "\n") {
		start := offset
		offset += len(raw)
		line := strings.TrimRight(raw, "\r\n \t")
		bare := strings.TrimLeft(line, " ")
		if bare == "" || bare[0] == '#' {
			continue
		}
		indent := len(line) - len(bare)
		if bare[0] == '\t' {
			return 0, 0, errors.New("it is indented with tabs")
		}
		if indent == 0 {
			services, mine, child, depth = strings.HasPrefix(bare, "services:"), -1, -1, -1
			if services && strings.TrimSpace(strings.SplitN(strings.TrimPrefix(bare, "services:"), "#", 2)[0]) != "" {
				return 0, 0, errors.New("its services are not written one below the other")
			}
			continue
		}
		if !services {
			continue
		}
		if depth < 0 {
			depth = indent
		}
		if indent <= depth {
			mine, child = -1, -1
			k := yamlKey.FindStringSubmatch(line)
			if indent == depth && k != nil && k[2]+k[3]+k[4] == service {
				if v := strings.TrimSpace(k[5]); v != "" && v[0] != '#' {
					return 0, 0, fmt.Errorf("the service %s is not written one setting to a line", service)
				}
				mine = indent
			}
			continue
		}
		if mine < 0 {
			continue
		}
		if child < 0 {
			child = indent
		}
		if indent != child || !strings.HasPrefix(bare, "image") {
			continue
		}
		if k := yamlKey.FindStringSubmatch(line); k == nil || k[2]+k[3]+k[4] != "image" {
			continue
		}
		m := yamlImage.FindStringSubmatchIndex(line)
		if m == nil || to > 0 {
			return 0, 0, fmt.Errorf("how the image of %s is written there is not understood", service)
		}
		for _, g := range []int{4, 6, 8} {
			if m[g] >= 0 {
				from, to = start+m[g], start+m[g+1]
			}
		}
	}
	return from, to, nil
}

// Write makes the change, unless the file is no longer what it was when
// the change was worked out. The new file takes the old one's place in one
// step, with its owner and its permissions.
func (e *tagEdit) Write() error {
	path, err := filepath.EvalSymlinks(e.path)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(b) != e.was {
		return fmt.Errorf("%s was changed by somebody else in the meantime", e.path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".patchbreech-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(e.now)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), info.Mode().Perm())
	}
	if err == nil {
		err = hostos.SameOwner(f.Name(), info)
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// writable says beforehand whether write can be expected to work.
func (e *tagEdit) writable() error {
	path, err := filepath.EvalSymlinks(e.path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".patchbreech-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}
