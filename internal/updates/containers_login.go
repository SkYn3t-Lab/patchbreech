// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
package updates

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// dockerConfigDir is the folder of Docker's client: DOCKER_CONFIG, or
// .docker in the home folder (Docker CLI, "Change the .docker directory").
func dockerConfigDir() string {
	if dir := os.Getenv("DOCKER_CONFIG"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".docker")
}

// helperName is what may follow "docker-credential-": a name, never a path.
var helperName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// LoadCred returns the login for a registry, or nil when there is none: the
// one given in files for that registry, or what Docker's configuration file
// says, a credential helper before the file's own "auths".
func LoadCred(registry string) *Cred {
	if Registries.User != "" && registry == Registries.LoginHost {
		return &Cred{User: Registries.User, Pass: Registries.Password}
	}
	b, err := os.ReadFile(filepath.Join(dockerConfigDir(), "config.json"))
	if err != nil {
		return nil
	}
	var cfg struct {
		Auths map[string]struct {
			Auth     string `json:"auth"`
			Identity string `json:"identitytoken"`
		} `json:"auths"`
		CredsStore  string            `json:"credsStore"`
		CredHelpers map[string]string `json:"credHelpers"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		logs.Logf("warn", "Docker's config.json is not understood, so no login is taken from it")
		return nil
	}
	helper, server := cfg.CredsStore, registry
	if registry == "docker.io" {
		// The name Docker keeps Docker Hub's login under.
		server = "https://index.docker.io/v1/"
	}
	for _, key := range []string{registry, server} {
		if h, ok := cfg.CredHelpers[key]; ok {
			helper = h
		}
	}
	if helper != "" {
		if cred := askHelper(helper, server); cred != nil {
			return cred
		}
	}
	for key, a := range cfg.Auths {
		host := strings.TrimPrefix(strings.TrimPrefix(key, "https://"), "http://")
		host, _, _ = strings.Cut(host, "/")
		if host == "index.docker.io" {
			host = "docker.io"
		}
		if host != registry {
			continue
		}
		if a.Identity != "" {
			return &Cred{Identity: a.Identity}
		}
		raw, err := base64.StdEncoding.DecodeString(a.Auth)
		if err != nil {
			return nil
		}
		if user, pass, ok := strings.Cut(string(raw), ":"); ok {
			return &Cred{User: user, Pass: pass}
		}
	}
	return nil
}

// helperSaid keeps a helper's trouble from being told at every container.
var helperSaid sync.Map

// askHelper runs "docker-credential-<name> get" with the server's address on
// its standard input, as Docker does (docker login, "Credential helper
// protocol"). What it prints holds the secret and is never logged.
func askHelper(name, server string) *Cred {
	say := func(msg string) *Cred {
		if _, told := helperSaid.LoadOrStore(name+" "+server+" "+msg, true); !told {
			logs.Logf("warn", "No login for "+server+" from a credential helper: "+msg)
		}
		return nil
	}
	if !helperName.MatchString(name) {
		return say("Docker's config.json names a helper that is not a program's name")
	}
	program, err := exec.LookPath("docker-credential-" + name)
	if err != nil {
		return say("docker-credential-" + name + " is not on the PATH: install it, or take it out of config.json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "get")
	cmd.Stdin = strings.NewReader(server)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return say(err.Error())
	}
	if err := cmd.Start(); err != nil {
		return say("docker-credential-" + name + " could not be started: " + err.Error())
	}
	said, _ := io.ReadAll(io.LimitReader(out, 64<<10))
	io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		// A helper with nothing stored says so in these words, and that is
		// no trouble: the registry may need no login.
		if strings.Contains(string(said), "credentials not found") {
			return nil
		}
		var exit *exec.ExitError
		why := err.Error()
		if errors.As(err, &exit) {
			// On failure the helper prints its error, and no secret.
			why = err.Error() + ": " + text.FirstLine(strings.TrimSpace(string(said)))
		}
		return say("docker-credential-" + name + " failed: " + why)
	}
	var got struct{ Username, Secret string }
	if json.Unmarshal(said, &got) != nil || got.Secret == "" {
		return say("the answer of docker-credential-" + name + " was not understood")
	}
	if got.Username == "<token>" {
		return &Cred{Identity: got.Secret}
	}
	return &Cred{User: got.Username, Pass: got.Secret}
}
