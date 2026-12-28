// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
)

// What an agent of 26.12.12 or earlier sends about the machine's security
// settings, under the key this portal does not know.
const olderSettings = `"compliance":{"catalog":"linux-1","results":[{"id":"ssh-root-login","status":"failed"}]}`

// A report from an older agent is taken, and the key is ignored.
func TestAReportWithAnOlderAgentsKeyIsAccepted(t *testing.T) {
	defer logs.Reset()
	s := newSite(t)
	tok, _ := s.p.NewEnrollToken()
	id, secret, err := s.p.Enroll(tok, "web-01")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"hostname":"web-01","os":"linux","arch":"amd64","agent":"26.12.12","interval":3600,"providers":["apt"],"updates":[],` + olderSettings + `}`
	req, _ := http.NewRequest("POST", s.srv.URL+"/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+id+"."+secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the report was answered with %d", resp.StatusCode)
	}
}

// A backup made by an older portal holds the same key in a device's report.
// It is read, and nothing is counted for it. A view and a report of a page
// this portal does not have are left out.
func TestABackupOfAnOlderPortalIsRead(t *testing.T) {
	defer logs.Reset()
	file := filepath.Join(t.TempDir(), "b")
	os.WriteFile(file, []byte(strings.Join([]string{
		`{"patchbreech_backup":1,"program":"26.12.12","schema":20,"made":"2026-12-24T21:59:59Z"}`,
		`{"portal":{"admin_hash":"aa","enroll_tokens":null,"seeded":true,"settings":{}}}`,
		`{"device":{"id":"aaaaaaaaaaaa","secret_hash":"x","name":"web-01","enrolled":"2026-10-07T21:59:59Z","report":{"hostname":"web-01","os":"linux",` + olderSettings + `}}}`,
		`{"account":{"name":"ann","views":[{"name":"v","page":"/security-settings"}],"reports":[{"id":"aaaaaaaaaaaa","name":"r","page":"/security-settings"}]}}`,
		`{"end":{"lines":3}}`}, "\n")+"\n"), 0o600)
	e, err := readBackup(file)
	if err != nil {
		t.Fatal(err)
	}
	if d := e.Devices["aaaaaaaaaaaa"]; d == nil || d.Report == nil || d.Report.Hostname != "web-01" {
		t.Fatalf("the device of the backup: %+v", d)
	}
	if n := e.counts(); n["saved_views"] != 0 || n["reports"] != 0 || n["device_checks"] != 0 {
		t.Errorf("the backup counts rows for what it leaves out: %v", n)
	}
}
