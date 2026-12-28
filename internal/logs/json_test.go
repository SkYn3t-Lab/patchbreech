// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package logs

import (
	"encoding/json"
	"testing"
)

func TestALineAsJSON(t *testing.T) {
	Reset()
	defer Reset()
	if SetFormat("xml") == nil {
		t.Fatal("xml was taken")
	}
	if err := SetFormat("JSON"); err != nil {
		t.Fatal(err)
	}
	line := logFormat("warn", `say "this"`, "Failed", 2, "token", "password=hunter2")
	var got map[string]string
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("%v: %s", err, line)
	}
	if got["level"] != "warn" || got["msg"] != `say "this"` || got["Failed"] != "2" || got["token"] != "password=[hidden]" || lineLevel(line) != "warn" {
		t.Errorf("%s", line)
	}
}
