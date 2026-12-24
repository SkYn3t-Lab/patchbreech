// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What is compiled into the programs that run in a container: the modules of
// a Go program, which Go writes into it, and the libraries packed in a jar.
// No package manager knows them, and an image of a single Go program has
// nothing else in it.
//
// The files are read out of the container through the engine, which writes
// nothing in it and starts nothing there. Only the programs that run are
// read, not every file the image has.

// library is one thing compiled in, in the words of the vulnerability
// database.
type library struct{ Ecosystem, Name, Version string }

const (
	compiledMost  = 400 << 20 // the largest program that is read
	compiledFiles = 8         // programs of one container
	jarMost       = 100 << 20 // a jar within a jar, which is read in memory
)

// running lists the command lines of a container's processes, and what its
// configuration says of where a program is looked for.
func (d *Docker) running(ctx context.Context, id string) (lines [][]string, dir string, search []string, err error) {
	var top struct {
		Titles    []string
		Processes [][]string
	}
	if err := d.call(ctx, "GET", "/containers/"+id+"/top", url.Values{"ps_args": {"-eo pid,args"}}, nil, &top); err != nil {
		return nil, "", nil, err
	}
	for _, p := range top.Processes {
		if len(p) > 1 {
			lines = append(lines, strings.Fields(p[len(p)-1]))
		}
	}
	var c struct {
		Path   string
		Args   []string
		Config struct {
			WorkingDir string
			Env        []string
		}
	}
	if err := d.call(ctx, "GET", "/containers/"+id+"/json", nil, nil, &c); err != nil {
		return nil, "", nil, err
	}
	lines = append(lines, append([]string{c.Path}, c.Args...))
	search = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}
	for _, e := range c.Config.Env {
		if p, is := strings.CutPrefix(e, "PATH="); is {
			search = strings.Split(p, ":")
		}
	}
	return lines, path.Join("/", c.Config.WorkingDir), search, nil
}

// programsOf is where the programs and jars of these command lines may be,
// each with the places to look for it in order.
func programsOf(lines [][]string, dir string, search []string) (all [][]string) {
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSuffix(name, ":")
		if name == "" || seen[name] || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "[") {
			return
		}
		seen[name] = true
		switch {
		case path.IsAbs(name):
			all = append(all, []string{path.Clean(name)})
		case strings.Contains(name, "/"):
			all = append(all, []string{path.Join(dir, name)})
		default:
			var places []string
			for _, in := range search {
				places = append(places, path.Join("/", in, name))
			}
			all = append(all, append(places, path.Join(dir, name)))
		}
	}
	for _, line := range lines {
		for i, word := range line {
			switch {
			case i == 0:
				add(word)
			case strings.HasSuffix(word, ".jar") && !strings.ContainsAny(word, "=:"):
				if !path.IsAbs(word) {
					word = "./" + word
				}
				add(word)
			}
		}
	}
	return all
}

var errNotThere = errors.New("there is no such file in the container")

// fileFrom copies one file out of a container, following links to it.
func (d *Docker) fileFrom(ctx context.Context, id, name, to string) error {
	for range 8 {
		resp, err := d.do(ctx, "GET", "/containers/"+id+"/archive", url.Values{"path": {name}}, nil, nil)
		if err != nil {
			var api *apiError
			if errors.As(err, &api) && api.Status == 404 {
				return errNotThere
			}
			return err
		}
		link, err := func() (string, error) {
			defer resp.Body.Close()
			t := tar.NewReader(resp.Body)
			h, err := t.Next()
			switch {
			case err != nil:
				return "", err
			case h.Typeflag == tar.TypeSymlink:
				return h.Linkname, nil
			case h.Typeflag != tar.TypeReg:
				return "", errNotThere
			case h.Size > compiledMost:
				return "", fmt.Errorf("%s is too large to be read", name)
			}
			f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(f, t)
			return "", errors.Join(err, f.Close())
		}()
		if err != nil || link == "" {
			return err
		}
		if !path.IsAbs(link) {
			link = path.Join(path.Dir(name), link)
		}
		name = link
	}
	return errNotThere
}

// compiledInto lists what is compiled into the programs that run in a
// container. An error says that some of it could not be read.
func compiledInto(ctx context.Context, d *Docker, id string) ([]library, error) {
	lines, dir, search, err := d.running(ctx, id)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "patchbreech-inside-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	var all []library
	var failed error
	programs := programsOf(lines, dir, search)
	if len(programs) > compiledFiles {
		programs = programs[:compiledFiles]
	}
	for _, places := range programs {
		for _, name := range places {
			file := filepath.Join(work, "program")
			err := d.fileFrom(ctx, id, name, file)
			if errors.Is(err, errNotThere) {
				continue
			}
			if err != nil {
				failed = errors.Join(failed, err)
				break
			}
			found, err := librariesIn(file)
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", name, err))
			}
			all = append(all, found...)
			break
		}
	}
	slices.SortFunc(all, func(a, b library) int {
		return strings.Compare(a.Ecosystem+"\x00"+a.Name+"\x00"+a.Version, b.Ecosystem+"\x00"+b.Name+"\x00"+b.Version)
	})
	return slices.Compact(all), failed
}

// librariesIn reads one program: a Go program, a jar, or something else,
// which has none that can be read.
func librariesIn(file string) ([]library, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, 4)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, nil // shorter than any program
	}
	if string(head) == "PK\x03\x04" {
		at, err := f.Stat()
		if err != nil {
			return nil, err
		}
		return jarLibraries(f, at.Size(), 2)
	}
	info, err := buildinfo.Read(f)
	if err != nil {
		return nil, nil // no Go program
	}
	version, _, _ := strings.Cut(strings.TrimPrefix(info.GoVersion, "go"), " ")
	all := []library{{"Go", "stdlib", version}}
	for _, m := range info.Deps {
		if m.Replace != nil {
			m = m.Replace
		}
		if v, is := strings.CutPrefix(m.Version, "v"); is {
			all = append(all, library{"Go", m.Path, v})
		}
	}
	return all, nil
}

var pomLine = regexp.MustCompile(`(?m)^(groupId|artifactId|version)\s*=\s*(\S+)\s*$`)

// jarLibraries reads what Maven leaves in each jar, and goes into the jars
// inside it.
func jarLibraries(r io.ReaderAt, size int64, deeper int) ([]library, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	var all []library
	read := func(f *zip.File, most int64) ([]byte, error) {
		if int64(f.UncompressedSize64) > most {
			return nil, fmt.Errorf("%s is too large to be read", f.Name)
		}
		in, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer in.Close()
		return io.ReadAll(io.LimitReader(in, most))
	}
	var failed error
	for _, f := range z.File {
		switch {
		case strings.HasPrefix(f.Name, "META-INF/maven/") && path.Base(f.Name) == "pom.properties":
			b, err := read(f, 64<<10)
			if err != nil {
				failed = errors.Join(failed, err)
				continue
			}
			is := map[string]string{}
			for _, m := range pomLine.FindAllStringSubmatch(strings.ReplaceAll(string(b), "\r", ""), -1) {
				is[m[1]] = m[2]
			}
			if is["groupId"] != "" && is["artifactId"] != "" && is["version"] != "" {
				all = append(all, library{"Maven", is["groupId"] + ":" + is["artifactId"], is["version"]})
			}
		case strings.HasSuffix(f.Name, ".jar") && deeper > 0:
			b, err := read(f, jarMost)
			if err != nil {
				failed = errors.Join(failed, err)
				continue
			}
			found, err := jarLibraries(bytes.NewReader(b), int64(len(b)), deeper-1)
			failed = errors.Join(failed, err)
			all = append(all, found...)
		}
	}
	return all, failed
}
