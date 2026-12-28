// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// policyMachine is a machine's registry, as far as reg.exe is asked for
// winget's policy.
type policyMachine struct {
	value   string
	refuses bool
}

func (m *policyMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	if name != "reg" || args[1] != wingetPolicyKey || args[3] != wingetPolicyValue {
		return "", errors.New("not expected")
	}
	switch args[0] {
	case "query":
		if m.value == "" {
			return "ERROR: The system was unable to find the specified registry key or value.\r\n", errors.New("exit status 1")
		}
		return "\r\nHKEY_LOCAL_MACHINE\\SOFTWARE\\Policies\\Microsoft\\Windows\\AppInstaller\r\n    " + wingetPolicyValue + "    REG_DWORD    0x" + m.value + "\r\n\r\n", nil
	case "add":
		if m.refuses {
			return "ERROR: Access is denied.\r\n", errors.New("exit status 1")
		}
		m.value = "1"
	case "delete":
		m.value = ""
	}
	return "The operation completed successfully.\r\n", nil
}

// The agent allows winget a gateway where nobody has said anything about
// it, takes back what it set itself, and leaves everybody else's word.
func TestWingetIsAllowedTheGatewayAndItIsTakenBack(t *testing.T) {
	defer logs.Reset()
	for _, c := range []struct {
		what         string
		value        string // before
		refuses      bool
		with, noted  string // while there is a gateway, and whether it is noted
		after        string // once there is none
		stillThereBy string // somebody set it to this in between
	}{
		{what: "nobody has said anything", with: "1", noted: "yes"},
		{what: "allowed by somebody else", value: "1", with: "1", after: "1"},
		{what: "forbidden by somebody else", value: "0", with: "0", after: "0"},
		{what: "it cannot be set", refuses: true},
		{what: "forbidden after the agent allowed it", with: "1", noted: "yes", stillThereBy: "0", after: "0"},
	} {
		ctx := context.Background()
		note := wingetGatewayNote(filepath.Join(t.TempDir(), "agent.json"))
		m := &policyMachine{value: c.value, refuses: c.refuses}
		allowGateway(ctx, m, true, note)
		allowGateway(ctx, m, true, note) // the next start
		noted := ""
		if _, err := os.Stat(note); err == nil {
			noted = "yes"
		}
		if m.value != c.with || noted != c.noted {
			t.Errorf("%s: with a gateway the policy is %q, noted %q", c.what, m.value, noted)
		}
		if c.stillThereBy != "" {
			m.value = c.stillThereBy
		}
		allowGateway(ctx, m, false, note)
		if _, err := os.Stat(note); m.value != c.after || err == nil {
			t.Errorf("%s: without a gateway the policy is %q, the note is left: %v", c.what, m.value, err == nil)
		}
	}
}
