// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const composeSample = `# image: nginx:1.30.1
name: shop
x-common: &common
  image: nginx:1.30.1
services:
  # the front
  web:
    build:
      image: not/this:1
    environment:
      - image=nginx:1.30.1
    image: nginx:1.30.1   # follow 1.30
    labels:
      patchbreech.follow: "1.30"
  "web-two":
    image: "nginx:1.30.1"
  db:
    image: 'postgres:${PG_TAG:-17.2}'
  cache:
    image: ${CACHE}
  plain:
    build: .
volumes:
  web:
    image: nginx:1.30.1
`

func composeProjectOn(t *testing.T, compose, env string) (string, func(service string) map[string]string) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte(compose), 0o640)
	if env != "" {
		os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600)
	}
	return dir, func(service string) map[string]string {
		return map[string]string{composeProject: "shop", composeService: service, composeDir: dir, composeFiles: filepath.Join(dir, "compose.yml")}
	}
}

func TestTheNewTagIsWrittenIntoTheComposeFile(t *testing.T) {
	for _, c := range []struct {
		service, image, next, env string
		file, old, new            string // the only change
	}{
		{"web", "nginx:1.30.1", "1.30.9", "", "compose.yml", "    image: nginx:1.30.1   # follow 1.30", "    image: nginx:1.30.9   # follow 1.30"},
		{"web-two", "nginx:1.30.1", "1.30.9", "", "compose.yml", `image: "nginx:1.30.1"`, `image: "nginx:1.30.9"`},
		{"db", "postgres:17.2", "17.4", "", "compose.yml", "${PG_TAG:-17.2}", "${PG_TAG:-17.4}"},
		{"db", "postgres:17.2", "17.4", "SECRET=17.2\nPG_TAG=17.2 # follow\nX=1\n", ".env", "PG_TAG=17.2 # follow", "PG_TAG=17.4 # follow"},
		{"cache", "valkey/valkey:8.0.1", "8.0.3", "CACHE=\"valkey/valkey:8.0.1\"\n", ".env", "valkey:8.0.1", "valkey:8.0.3"},
	} {
		dir, labels := composeProjectOn(t, composeSample, c.env)
		e, err := planTagEdit(labels(c.service), c.image, c.next)
		if err != nil || e == nil {
			t.Errorf("%s: %v, %v", c.service, e, err)
			continue
		}
		if err := e.writable(); err != nil {
			t.Error(err)
		}
		path := filepath.Join(dir, c.file)
		was, _ := os.ReadFile(path)
		mode, _ := os.Stat(path)
		if err := e.Write(); err != nil {
			t.Error(err)
		}
		now, _ := os.ReadFile(path)
		if want := strings.Replace(string(was), c.old, c.new, 1); string(now) != want || want == string(was) {
			t.Errorf("%s: %s reads\n%s", c.service, c.file, now)
		}
		if after, _ := os.Stat(path); after.Mode() != mode.Mode() {
			t.Errorf("%s: permissions %v, were %v", c.service, after.Mode(), mode.Mode())
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".patchbreech-*")); len(left) > 0 {
			t.Errorf("left behind: %v", left)
		}
	}
}

func TestAComposeFileThatIsNotUnderstoodIsNotGuessedAt(t *testing.T) {
	for _, c := range []struct{ service, image, compose, env, want string }{
		{"web", "nginx:1.29.0", composeSample, "", "the container runs nginx:1.29.0"},
		{"plain", "nginx:1.30.1", composeSample, "", "names an image"},
		{"db", "postgres:17.2", composeSample, "PG_TAG=16.1\n", "does not set PG_TAG"},
		{"db", "postgres:17.2", composeSample, "PG_TAG=17.2\nPG_TAG=17.2\n", "does not set PG_TAG, once"},
		{"cache", "valkey:8.0.1", composeSample, "", "nothing that can be changed says what CACHE is"},
		{"web", "nginx:1.30.1", "services:\n  web: {image: nginx:1.30.1}\n", "", "one setting to a line"},
		{"web", "nginx:1.30.1", "services: {web: {image: nginx:1.30.1}}\n", "", "one below the other"},
		{"web", "nginx:1.30.1", "services:\n  web:\n    image: *common\n", "", "not understood"},
		{"web", "nginx:1.30.1", "services:\n  web:\n    image: nginx:1.30.1\n    image: nginx:1.30.1\n", "", "not understood"},
	} {
		_, labels := composeProjectOn(t, c.compose, c.env)
		e, err := planTagEdit(labels(c.service), c.image, "1.30.9")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s in %.40q: %v, %v; want %q", c.service, c.compose, e, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "16.1") {
			t.Errorf("a value of the environment file is shown: %v", err)
		}
	}
	if e, err := planTagEdit(map[string]string{}, "nginx:1.30.1", "1.30.9"); e != nil || err != nil {
		t.Errorf("a container Compose did not make: %v, %v", e, err)
	}
}

func TestAFileChangedInTheMeantimeIsLeftAlone(t *testing.T) {
	dir, labels := composeProjectOn(t, composeSample, "")
	e, err := planTagEdit(labels("web"), "nginx:1.30.1", "1.30.9")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "compose.yml")
	os.WriteFile(path, []byte(composeSample+"# mine\n"), 0o640)
	if err := e.Write(); err == nil {
		t.Error("written over somebody's change")
	}
	if b, _ := os.ReadFile(path); string(b) != composeSample+"# mine\n" {
		t.Error("the file was changed")
	}
}

func TestTheLastFileThatNamesAnImageCounts(t *testing.T) {
	dir, labels := composeProjectOn(t, composeSample, "")
	over := filepath.Join(dir, "override.yml")
	os.WriteFile(over, []byte("services:\n  web:\n    image: nginx:1.30.1\n"), 0o644)
	l := labels("web")
	l[composeFiles] += "," + over
	if e, err := planTagEdit(l, "nginx:1.30.1", "1.30.9"); err != nil || e.path != over {
		t.Errorf("%v, %v", e, err)
	}
	os.WriteFile(over, []byte("services:\n  web:\n    restart: always\n"), 0o644)
	if e, err := planTagEdit(l, "nginx:1.30.1", "1.30.9"); err != nil || e.path == over {
		t.Errorf("%v, %v", e, err)
	}
}
