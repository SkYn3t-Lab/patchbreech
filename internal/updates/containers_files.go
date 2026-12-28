// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// Files that live only inside a container are lost with it. The label
// "copy-file" names the ones to carry over, which is what a Compose "config"
// made of "content" or "environment" needs: the engine records no trace of it.

const copyMost = 1 << 20 // the largest file carried over

// file is one file taken out of a container, with its owner and mode.
type file struct {
	head tar.Header
	data []byte
}

// takeFiles reads the files a container's label names. One that needs no
// carrying is left out and said; one that cannot be carried is an error, while
// the container still runs.
func takeFiles(ctx context.Context, d *Docker, c *Container) ([]file, error) {
	list, _ := label(textLabels(c.Config), "copy-file")
	var out []file
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !path.IsAbs(p) || path.Clean(p) != p || p == "/" {
			return nil, fmt.Errorf("the label copy-file names %q, which is not the whole path of a file", p)
		}
		if why := needless(c, p); why != "" {
			logs.Logf("info", "Not copying "+p+" of "+strings.TrimPrefix(c.Name, "/")+": "+why)
			continue
		}
		f, err := takeFile(ctx, d, c.ID, p)
		var ae *apiError
		if errors.As(err, &ae) && ae.Status == 404 {
			logs.Logf("info", "Not copying "+p+" of "+strings.TrimPrefix(c.Name, "/")+": it is not there")
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("the file %s, which the label copy-file names, cannot be carried over: %w", p, err)
		}
		out = append(out, *f)
	}
	return out, nil
}

// needless is why a file is not carried over: something else keeps it, or
// nothing can be written there.
func needless(c *Container, p string) string {
	if only, _ := c.HostConfig["ReadonlyRootfs"].(bool); only {
		return "nothing can be written into this container"
	}
	longest, only := "", false
	for _, m := range c.Mounts {
		if m.Destination == p {
			return "it is mounted, and stays"
		}
		if strings.HasPrefix(p, strings.TrimSuffix(m.Destination, "/")+"/") && len(m.Destination) > len(longest) {
			longest, only = m.Destination, !m.RW
		}
	}
	if only {
		return "it is in " + longest + ", which is mounted to be read only, and stays"
	}
	return ""
}

func takeFile(ctx context.Context, d *Docker, id, p string) (*file, error) {
	resp, err := d.do(ctx, "GET", "/containers/"+id+"/archive", url.Values{"path": {p}}, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	r := tar.NewReader(resp.Body)
	h, err := r.Next()
	if err != nil {
		return nil, err
	}
	switch {
	case h.Typeflag == tar.TypeSymlink:
		return nil, errors.New("it is a link to another file; name that one")
	case h.Typeflag != tar.TypeReg:
		return nil, errors.New("it is not a plain file")
	case h.Size > copyMost:
		return nil, fmt.Errorf("it has %d bytes, and the most is %d", h.Size, copyMost)
	}
	data, err := io.ReadAll(io.LimitReader(r, copyMost+1))
	if err != nil {
		return nil, err
	}
	if _, err := r.Next(); err != io.EOF {
		return nil, errors.New("the engine sent more than that one file")
	}
	// The whole path as its name has the engine make the folders above it that
	// the new image does not have.
	return &file{tar.Header{Typeflag: tar.TypeReg, Name: strings.TrimPrefix(p, "/"), Mode: h.Mode, Uid: h.Uid, Gid: h.Gid, ModTime: h.ModTime, Size: int64(len(data))}, data}, nil
}

// putFiles writes them into a container that has not been started.
func putFiles(ctx context.Context, d *Docker, id string, files []file) error {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		if err := w.WriteHeader(&f.head); err != nil {
			return err
		}
		if _, err := w.Write(f.data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := d.call(ctx, "PUT", "/containers/"+id+"/archive", url.Values{"path": {"/"}}, b.Bytes(), nil); err != nil {
		return fmt.Errorf("the files the label copy-file names could not be written into the new container: %w", err)
	}
	return nil
}
