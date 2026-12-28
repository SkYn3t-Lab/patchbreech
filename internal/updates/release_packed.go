// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// packed reports whether a file is one program made smaller, and no archive
// with files in it: tool.gz and not tool.tar.gz.
func packed(file string) bool {
	name := strings.ToLower(filepath.Base(file))
	for _, end := range []string{".gz", ".bz2"} {
		if rest, is := strings.CutSuffix(name, end); is {
			return !strings.HasSuffix(rest, ".tar")
		}
	}
	return false
}

// unpacker reads what was made smaller with gzip or bzip2.
func unpacker(name string, in io.Reader) (io.Reader, error) {
	if name = strings.ToLower(name); strings.HasSuffix(name, ".bz2") || strings.HasSuffix(name, ".tbz") {
		return bzip2.NewReader(in), nil
	}
	gz, err := gzip.NewReader(in)
	if err != nil {
		return nil, fmt.Errorf("the file is no archive this can open (.zip, .tar.gz, .tar.bz2): %w", err)
	}
	return gz, nil
}

// unpackAll puts everything in an archive into a new folder, for an
// installer that needs the files beside it. Nothing is ever written outside
// that folder: it is opened as a root, which no name and no link leaves.
func unpackAll(archive, to string) error {
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer root.Close()
	left := int64(releaseMost)
	put := func(name string, mode fs.FileMode, link string, from io.Reader) error {
		name = filepath.FromSlash(strings.TrimSuffix(name, "/"))
		if name == "." || name == "" {
			return nil
		}
		if !filepath.IsLocal(name) {
			return errors.New("the archive has a file outside itself (" + name + "), so nothing was installed")
		}
		if mode.IsDir() {
			return root.MkdirAll(name, 0o700)
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		if mode&fs.ModeSymlink != 0 {
			return root.Symlink(link, name)
		}
		if !mode.IsRegular() {
			return errors.New("the archive has something that is no file (" + name + "), so nothing was installed")
		}
		out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600|mode.Perm()&0o111)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(from, left+1))
		if left -= n; left < 0 {
			err = errors.New("the archive is larger than any this installs")
		}
		return errors.Join(err, out.Close())
	}
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				return err
			}
			link := ""
			if f.Mode()&fs.ModeSymlink != 0 {
				b, err := io.ReadAll(io.LimitReader(r, 4096))
				if err != nil {
					return errors.Join(err, r.Close())
				}
				link = string(b)
			}
			if err := errors.Join(put(f.Name, f.Mode(), link, r), r.Close()); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	plain, err := unpacker(archive, in)
	if err != nil {
		return err
	}
	for t := tar.NewReader(plain); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if err := put(h.Name, h.FileInfo().Mode(), h.Linkname, t); err != nil {
			return err
		}
	}
}
