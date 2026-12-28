// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// runAsOwner runs a program as this one's own account: Windows gives
// nobody's account without a password. Git refuses by itself to work in a
// folder that belongs to somebody else, and says so.
func runAsOwner(ctx context.Context, _ string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok && lastLine(string(exit.Stderr)) != "" {
		return string(out), fmt.Errorf("%s: %s", name, lastLine(string(exit.Stderr)))
	}
	return string(out), err
}
