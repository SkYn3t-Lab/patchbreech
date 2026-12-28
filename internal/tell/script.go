// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func init() {
	makers["script"] = maker{make: script}
}

// script is script:///path/to/program. The program is run with the message
// on its standard input, and the title and level in its environment. No
// shell is involved, and nothing from a container is in its arguments. It is
// run once: a program that failed may already have done its work.
func script(u *url.URL, _ url.Values) (func(context.Context, message) error, error) {
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	if u.Host != "" || !filepath.IsAbs(path) {
		return nil, errors.New("it is script:///the/whole/path/to/a/program, with three slashes")
	}
	return func(ctx context.Context, m message) error {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, path)
		cmd.Stdin = strings.NewReader(m.body + "\n")
		cmd.Env = append(os.Environ(), "PATCHBREECH_NOTIFY_TITLE="+m.title, "PATCHBREECH_NOTIFY_LEVEL="+m.level)
		cmd.WaitDelay = 5 * time.Second
		err := cmd.Run()
		var exit *exec.ExitError
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return errors.New("the program did not end within a minute and was stopped")
		case errors.As(err, &exit):
			return fmt.Errorf("the program ended with status %d", exit.ExitCode())
		}
		return errors.New("the program cannot be run: it must be there and be executable")
	}, nil
}
