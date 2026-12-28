// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An engine removes an image with its last name, so an old image that
// somebody gave a name of their own is left alone, and one that has none, or
// only the name the container had, goes.
func TestAnOldImageWithAnotherNameIsKept(t *testing.T) {
	for _, c := range []struct {
		what   string
		tags   []string
		was    string
		status int
		goes   bool
	}{
		{"no name is left", nil, "team/app:1", 200, true},
		{"the name it moved on from", []string{"team/app:1"}, "team/app:1", 200, true},
		{"the same name written out", []string{"docker.io/library/app:latest"}, "app", 200, true},
		{"a name to go back to", []string{"app:before-the-move"}, "app", 200, false},
		{"both", []string{"team/app:1", "team/app:1.0.3"}, "team/app:1", 200, false},
		{"gone already", nil, "app", 404, false},
		{"the engine does not say", nil, "app", 500, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			removed := false
			sock := engineSocket(t)
			l, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			s := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/version"):
					w.Write([]byte(`{"ApiVersion":"1.44","Arch":"amd64"}`))
				case r.Method == "DELETE":
					removed = true
				case c.status != 200:
					w.WriteHeader(c.status)
				default:
					json.NewEncoder(w).Encode(map[string]any{"Id": "sha256:old", "RepoTags": c.tags})
				}
			})}}
			s.Start()
			defer s.Close()
			d, err := NewDocker(context.Background(), sock)
			if err != nil {
				t.Fatal(err)
			}
			cleanup(context.Background(), d, &Image{ID: "sha256:old"}, c.was, Options{})
			if removed {
				t.Fatal("an image was removed without being asked to")
			}
			cleanup(context.Background(), d, &Image{ID: "sha256:old"}, c.was, Options{Cleanup: true})
			if removed != c.goes {
				t.Errorf("removed: %v, want %v", removed, c.goes)
			}
		})
	}
}

// engineSocket is where a stand-in for the engine listens. The path of a
// socket has little more than a hundred characters, which a folder named
// after the test can use up by itself.
func engineSocket(t *testing.T) string {
	dir, err := os.MkdirTemp("", "pb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "engine.sock")
}
