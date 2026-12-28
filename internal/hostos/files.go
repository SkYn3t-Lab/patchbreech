// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package hostos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// WriteJSON replaces a file in one step, readable by its owner alone.
func WriteJSON(path string, v any) error {
	err := func() error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}()
	if err != nil {
		logs.Logf("error", "A file could not be written", "file", path, "why", err.Error())
	}
	return err
}

// RunScript runs a script from the portal and returns its exit status and
// its output. The longest a script may run is fifteen minutes.
func RunScript(ctx context.Context, shell, body string) (int, string) {
	pattern, argv := "patchbreech-*.sh", []string{"/bin/sh"}
	if shell == "powershell" {
		pattern, argv = "patchbreech-*.ps1", []string{"powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	}
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return 1, "The script could not be written to a temporary file: " + err.Error()
	}
	defer os.Remove(f.Name())
	f.Chmod(0o700)
	f.WriteString(body)
	f.Close()

	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], append(argv[1:], f.Name())...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	text := out.String()
	if len(text) > 16000 {
		text = "[earlier output cut]\n" + text[len(text)-15900:]
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, text
	case ctx.Err() != nil:
		return 1, text + "\nThe script was stopped after fifteen minutes."
	case errors.As(err, &exit):
		return exit.ExitCode(), text
	}
	return 1, text + "\n" + err.Error()
}

func Pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// ShellWord writes one argument so that sh reads it back as it was.
func ShellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=,@+") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ShellWords writes arguments for sh, a space between.
func ShellWords(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = ShellWord(a)
	}
	return strings.Join(out, " ")
}

func HashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
