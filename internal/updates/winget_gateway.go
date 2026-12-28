// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"os"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// winget takes a gateway for one run only where an administrator has
// allowed that. "winget settings --enable ProxyCommandLineOptions" allows it
// for the account that runs it, so it is of no use for the people of a
// machine, who mostly are no administrators. The policy Microsoft has for
// the same thing holds for everybody. It lets a proxy be named on winget's
// command line and names none itself, so what people run by themselves goes
// where it went before.
const (
	wingetPolicyKey   = `HKLM\SOFTWARE\Policies\Microsoft\Windows\AppInstaller`
	wingetPolicyValue = "EnableWindowsPackageManagerProxyCommandLineOptions"
)

// wingetGatewayNote is the file that says the policy was set by an agent,
// which alone gives it the right to take it back.
func wingetGatewayNote(statePath string) string { return statePath + ".winget-gateway" }

// AllowGateway has winget on this machine take the gateway its providers
// were given, and takes that back when no provider has one any more. A
// policy somebody else set, either way, stays as it is.
func AllowGateway(ctx context.Context, x hostos.Executor, list []Provider, statePath string) {
	wanted := false
	for _, p := range list {
		if w, ok := p.(WingetProvider); ok && w.proxy != "" && w.Present(ctx) {
			wanted = true
		}
	}
	allowGateway(ctx, x, wanted, wingetGatewayNote(statePath))
}

func allowGateway(ctx context.Context, x hostos.Executor, wanted bool, note string) {
	_, err := os.Stat(note)
	ours := err == nil
	if !wanted && !ours {
		return
	}
	value := wingetPolicy(ctx, x)
	switch {
	case wanted && value == "":
		if err := os.WriteFile(note, []byte(wingetPolicyValue+"\n"), 0o600); err != nil {
			logs.Logf("warn", "winget is not allowed to go through the gateway: what was changed for it could not be noted", "why", err.Error())
			return
		}
		if _, err := x.Run(ctx, "reg", "add", wingetPolicyKey, "/v", wingetPolicyValue, "/t", "REG_DWORD", "/d", "1", "/f"); err != nil {
			os.Remove(note)
			logs.Logf("warn", "winget could not be allowed to go through the gateway", "why", err.Error())
			return
		}
		logs.Logf("info", "winget may be given a gateway on this machine from now on, by its policy "+wingetPolicyValue+". It is taken back when this agent has no gateway any more, or is uninstalled")
	case !wanted:
		if value == "1" {
			if _, err := x.Run(ctx, "reg", "delete", wingetPolicyKey, "/v", wingetPolicyValue, "/f"); err != nil {
				logs.Logf("warn", "winget's policy "+wingetPolicyValue+" could not be taken back", "why", err.Error())
				return
			}
			logs.Logf("info", "winget's policy "+wingetPolicyValue+" is taken back: this agent has no gateway")
		}
		os.Remove(note)
	}
}

// wingetPolicy is what the policy is set to, "0" or "1", and empty when it
// is not set.
func wingetPolicy(ctx context.Context, x hostos.Executor) string {
	out, err := x.Run(ctx, "reg", "query", wingetPolicyKey, "/v", wingetPolicyValue)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && strings.EqualFold(f[0], wingetPolicyValue) {
			return strings.TrimPrefix(strings.ToLower(f[2]), "0x")
		}
	}
	return ""
}
