// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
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
// database. A jar that does not say what it is has unnamedJar for an
// ecosystem, its checksum for a name and its file's name for a version,
// until it is looked up.
type library struct{ Ecosystem, Name, Version string }

const unnamedJar = "jar"

const (
	compiledMost  = 400 << 20 // the largest program that is read
	compiledFiles = 8         // programs of one container
	jarMost       = 100 << 20 // a jar within a jar, which is read in memory
	folderMost    = 2 << 30   // a folder on a class path, with all that is in it
)

// running lists the command lines of a container's processes, and what its
// configuration says of where a program is looked for.
func (d *Docker) running(ctx context.Context, id string) (lines [][]string, dir string, search []string, classes string, err error) {
	var top struct {
		Titles    []string
		Processes [][]string
	}
	if err := d.call(ctx, "GET", "/containers/"+id+"/top", url.Values{"ps_args": {"-eo pid,args"}}, nil, &top); err != nil {
		return nil, "", nil, "", err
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
		return nil, "", nil, "", err
	}
	lines = append(lines, append([]string{c.Path}, c.Args...))
	search = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}
	for _, e := range c.Config.Env {
		if p, is := strings.CutPrefix(e, "PATH="); is {
			search = strings.Split(p, ":")
		}
		if p, is := strings.CutPrefix(e, "CLASSPATH="); is {
			classes = p
		}
	}
	return lines, path.Join("/", c.Config.WorkingDir), search, classes, nil
}

// javaValued are the options of java whose value is the word after them.
var javaValued = []string{"-cp", "-classpath", "--class-path", "-p", "--module-path", "--upgrade-module-path", "--add-modules",
	"--add-reads", "--add-exports", "--add-opens", "--limit-modules", "--enable-native-access"}

// classPath is the jars the Java programs among these command lines are told
// to take their libraries from: by folder, the names of the jars, or none
// for all the folder has. classes is the path the environment gives, which
// counts for a program that names none itself.
func classPath(lines [][]string, dir, classes string) map[string][]string {
	all := map[string][]string{}
	whole := func(folder string) { all[path.Join("/", folder)] = nil }
	add := func(list string, modules bool) {
		for _, one := range strings.Split(list, ":") {
			if one == "" {
				continue
			}
			if !path.IsAbs(one) {
				one = path.Join(dir, one)
			}
			folder, name := path.Split(path.Clean(one))
			folder = path.Clean(folder)
			names, there := all[folder]
			switch {
			case name == "*":
				whole(folder)
			case !strings.HasSuffix(name, ".jar"):
				if modules {
					whole(one)
				}
			case !there || names != nil && !slices.Contains(names, name):
				all[folder] = append(names, name)
			}
		}
	}
	for _, line := range lines {
		if len(line) == 0 || path.Base(line[0]) != "java" {
			continue
		}
		list, modules := classes, "" // the last one named counts
		// What follows the main class or the jar is the program's own.
		for i := 1; i < len(line) && strings.ContainsAny(line[i][:1], "-@"); i++ {
			if line[i] == "-jar" {
				list = "" // java heeds no class path then
				break
			}
			flag, value, joined := strings.Cut(line[i], "=")
			if !joined && slices.Contains(javaValued, flag) && i+1 < len(line) {
				i++
				value = line[i]
			}
			switch flag {
			case "-cp", "-classpath", "--class-path":
				list = value
			case "-p", "--module-path":
				modules = value
			}
		}
		add(list, false)
		add(modules, true)
	}
	return all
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
			case (strings.HasSuffix(word, ".jar") || strings.HasSuffix(word, ".war")) && !strings.ContainsAny(word, "=:"):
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

// jarsOf reads the jars of one folder of a container, those of these names
// or all of them. The engine sends the folder as one archive.
func (d *Docker) jarsOf(ctx context.Context, id, folder string, names []string, file string) (all []library, failed error) {
	resp, err := d.do(ctx, "GET", "/containers/"+id+"/archive", url.Values{"path": {strings.TrimSuffix(folder, "/") + "/."}}, nil, nil)
	if err != nil {
		var api *apiError
		if errors.As(err, &api) && api.Status == 404 {
			return nil, nil // java passes over what is not there
		}
		return nil, err
	}
	defer resp.Body.Close()
	var links []string
	root := ""
	t := tar.NewReader(io.LimitReader(resp.Body, folderMost))
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return all, errors.Join(failed, fmt.Errorf("%s could not be read to its end: %w", folder, err))
		}
		if root == "" { // the folder itself, before what is in it
			root = path.Clean(h.Name)
			continue
		}
		name := path.Base(h.Name)
		if path.Dir(path.Clean(h.Name)) != root || !strings.HasSuffix(name, ".jar") || names != nil && !slices.Contains(names, name) {
			continue
		}
		switch {
		case h.Typeflag == tar.TypeSymlink:
			links = append(links, name)
		case h.Typeflag == tar.TypeReg && h.Size > jarMost:
			failed = errors.Join(failed, fmt.Errorf("%s is too large to be read", path.Join(folder, name)))
		case h.Typeflag == tar.TypeReg:
			b, err := io.ReadAll(t)
			if err != nil {
				return all, errors.Join(failed, err)
			}
			found, err := jarLibraries(bytes.NewReader(b), int64(len(b)), 1, name)
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", path.Join(folder, name), err))
			}
			all = append(all, found...)
		}
	}
	for _, name := range links {
		err := d.fileFrom(ctx, id, path.Join(folder, name), file)
		if errors.Is(err, errNotThere) {
			continue
		}
		var found []library
		if err == nil {
			found, err = librariesIn(file, name)
		}
		failed, all = errors.Join(failed, err), append(all, found...)
	}
	return all, failed
}

// compiledInto lists what is compiled into the programs that run in a
// container. An error says that some of it could not be read.
func compiledInto(ctx context.Context, d *Docker, id string) ([]library, error) {
	lines, dir, search, classes, err := d.running(ctx, id)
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
			found, err := librariesIn(file, name)
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", name, err))
			}
			all = append(all, found...)
			break
		}
	}
	for folder, names := range classPath(lines, dir, classes) {
		found, err := d.jarsOf(ctx, id, folder, names, filepath.Join(work, "program"))
		failed, all = errors.Join(failed, err), append(all, found...)
	}
	slices.SortFunc(all, libraryOrder)
	return slices.Compact(all), failed
}

// librariesIn reads one program: a Go program, a jar, or something else,
// which has none that can be read.
func librariesIn(file, name string) ([]library, error) {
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
		return jarLibraries(f, at.Size(), 2, path.Base(filepath.ToSlash(name)))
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
// inside it. Other tools than Maven leave nothing: such a jar is known by
// its checksum.
func jarLibraries(r io.ReaderAt, size int64, deeper int, name string) ([]library, error) {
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
	named := false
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
				named = true
			}
		case strings.HasSuffix(f.Name, ".jar") && deeper > 0:
			b, err := read(f, jarMost)
			if err != nil {
				failed = errors.Join(failed, err)
				continue
			}
			found, err := jarLibraries(bytes.NewReader(b), int64(len(b)), deeper-1, path.Base(f.Name))
			failed = errors.Join(failed, err)
			all = append(all, found...)
		}
	}
	if !named {
		h := sha1.New()
		if _, err := io.Copy(h, io.NewSectionReader(r, 0, size)); err != nil {
			return all, errors.Join(failed, err)
		}
		all = append(all, library{unnamedJar, fmt.Sprintf("%x", h.Sum(nil)), name})
	}
	return all, failed
}

func libraryOrder(a, b library) int {
	return strings.Compare(a.Ecosystem+"\x00"+a.Name+"\x00"+a.Version, b.Ecosystem+"\x00"+b.Name+"\x00"+b.Version)
}
