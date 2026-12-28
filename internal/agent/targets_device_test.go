// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"crypto/sha1"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

func TestATargetIsReachedOneWayWithWhatThatWayNeeds(t *testing.T) {
	for _, c := range []struct {
		t    Target
		good bool
	}{
		{Target{Name: "a", SSH: "root@192.0.2.1"}, true},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "ios"}, true},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "toaster"}, false},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "ios", AllowReboot: true}, false},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "esxi", Depot: "d", Profile: "p"}, true},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "esxi", Depot: "d"}, false},
		{Target{Name: "a", SSH: "root@192.0.2.1", Type: "esxi", Depot: "-x", Profile: "p"}, false},
		{Target{Name: "a"}, false},
		{Target{Name: "a", SSH: "root@192.0.2.1", SNMP: "192.0.2.1"}, false},
		{Target{Name: "a", SNMP: "192.0.2.1", User: "u", PasswordFile: "f"}, true},
		{Target{Name: "a", SNMP: "192.0.2.1"}, false},
		{Target{Name: "a", SNMP: "192.0.2.1", CommunityFile: "f"}, false},
		{Target{Name: "a", SNMP: "192.0.2.1", CommunityFile: "f", SNMPVersion: "2c"}, true},
		{Target{Name: "a", SNMP: "192.0.2.1", User: "u", PasswordFile: "f", Auth: "md5"}, false},
		{Target{Name: "a", WinRM: "host1.example.com", User: "u", PasswordFile: "f"}, true},
		{Target{Name: "a", WinRM: "host1.example.com", Cert: "c", Key: "k"}, true},
		{Target{Name: "a", WinRM: "host1.example.com", Cert: "c"}, false},
		{Target{Name: "a", WinRM: "host1.example.com"}, false},
	} {
		if err := c.t.check(); (err == nil) != c.good {
			t.Errorf("%+v: %v", c.t, err)
		}
	}
}

func TestNetworkGearIsSentTheCommandAsItIs(t *testing.T) {
	a := appliance{SSH{Target{Type: "ios"}}}
	if got := a.line("show", []string{"version"}); got != "show version" {
		t.Error(got)
	}
	a.t.Type = "esxi"
	if got := a.line("esxcli", []string{"-d", "a b"}); !strings.Contains(got, `'a b'`) {
		t.Error(got)
	}
}

func TestAJobForADeviceThatIsOnlyReportedOnRunsNoScript(t *testing.T) {
	h := targetHost(Target{Name: "sw", SSH: "a@192.0.2.1", Type: "ios"}, model.Caps{Scripts: true, Reboot: true})
	if exit, said := h.Script(context.Background(), "sh", "id"); exit == 0 || said != reportOnlyScript {
		t.Error(exit, said)
	}
	if h.Reboot != nil || len(h.List) != 1 || h.List[0].Name() != updates.ApplianceKind {
		t.Error("can restart, or has the wrong kinds")
	}
}

// RFC 3414, appendix A.3.2: the SHA key of "maplesyrup" at engine
// 000000000000000000000002.
func TestTheSNMPKeyIsTheOneTheRFCPrints(t *testing.T) {
	engine, _ := hex.DecodeString("000000000000000000000002")
	if got := hex.EncodeToString(snmpKey(sha1.New, "maplesyrup", engine)); got != "6695febc9288e36282235fc7151f128497b38f3f" {
		t.Error(got)
	}
}

// fakeSNMP answers as RFC 3414 has a device answer: a Report that names it
// to whoever does not know it, then signed (and encrypted) responses.
func fakeSNMP(t *testing.T, device snmpLogin, late bool) snmpExchange {
	engine := snmpEngine{id: []byte{0x80, 0, 0x1f, 0x88, 0x04, 'h'}, boots: 3, time: 1000}
	respond := func(msgID int32, authed bool, tag byte, id int64, binds ...[]byte) []byte {
		pdu := ber(tag, berNumber(id), berNumber(0), berNumber(0), ber(berSeq, binds...))
		b, err := device.message3(msgID, engine, authed, 7, pdu)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bind := func(oid string, value []byte) []byte { return ber(berSeq, berName(oid), value) }
	return func(request []byte) ([]byte, error) {
		msgID, _, authed, a, err := device.open3(request)
		if err != nil {
			// Signed with another password.
			return respond(1, false, pduReport, 0, bind(usmStats+"5.0", ber(0x41, []byte{1}))), nil
		}
		if !authed {
			return respond(int32(msgID), false, pduReport, a.id, bind(usmStats+"4.0", ber(0x41, []byte{1}))), nil
		}
		if late {
			late = false
			return respond(int32(msgID), true, pduReport, a.id, bind(usmStats+"2.0", ber(0x41, []byte{1}))), nil
		}
		return respond(int32(msgID), true, pduResponse, a.id,
			bind(oidSysDescr, ber(berOctets, []byte("Example OS 4.2, made up\r\nfor this test"))),
			bind(oidSysName, ber(berOctets, []byte("host1"))),
			bind(oidSysObjectID, berName("1.3.6.1.4.1.99999.1"))), nil
	}
}

func TestADeviceIsReadOverSNMPVersion3(t *testing.T) {
	for name, l := range map[string]snmpLogin{
		"encrypted SHA-256": {user: "u", auth: snmpAuths["sha256"], password: "authpassword", privacy: "privpassword"},
		"signed SHA-1":      {user: "u", auth: snmpAuths["sha1"], password: "authpassword"},
		"SHA-512":           {user: "u", auth: snmpAuths["sha512"], password: "authpassword", privacy: "privpassword"},
	} {
		for _, late := range []bool{false, true} {
			got, err := snmpGet(l, []string{oidSysDescr, oidSysName, oidSysObjectID}, fakeSNMP(t, l, late))
			if err != nil || got[oidSysName] != "host1" || got[oidSysObjectID] != "1.3.6.1.4.1.99999.1" {
				t.Errorf("%s: %v %v", name, got, err)
			}
		}
		wrong := l
		wrong.password = "another password"
		if _, err := snmpGet(wrong, []string{oidSysDescr}, fakeSNMP(t, l, false)); err == nil {
			t.Errorf("%s: a wrong password was not noticed", name)
		}
	}
}

func TestAnSNMPReportIsNeverCalledUpToDate(t *testing.T) {
	l := snmpLogin{user: "u", auth: snmpAuths["sha256"], password: "authpassword"}
	r := model.Report{Errors: map[string]string{}}
	readSNMP(l, fakeSNMP(t, l, false), &r)
	if r.Asset == nil || r.Asset.System != "Example OS 4.2, made up for this test" || r.Errors[updates.ApplianceKind] == "" {
		t.Errorf("%+v", r)
	}
}

func FuzzSNMPAnswer(f *testing.F) {
	l := snmpLogin{user: "u", auth: snmpAuths["sha1"], password: "authpassword"}
	b, _ := l.message3(1, snmpEngine{id: []byte("engine")}, true, 1, snmpPDU(1, []string{oidSysDescr}))
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) < 4096 {
			l.open3(append([]byte(nil), b...))
		}
	})
}

// winRMServer answers as MS-WSMV's examples do, and keeps the script.
func winRMServer(t *testing.T, script *string, exit string) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		if user, pass, ok := r.BasicAuth(); !ok || user != "admin" || pass != "sesame" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reply := func(s string) {
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell" xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd"><s:Body>`+s+`</s:Body></s:Envelope>`)
		}
		switch {
		case strings.Contains(body, "transfer/Create"):
			reply(`<x:ResourceCreated xmlns:x="t"><w:ReferenceParameters><w:SelectorSet><w:Selector Name="ShellId">S1</w:Selector></w:SelectorSet></w:ReferenceParameters></x:ResourceCreated>`)
		case strings.Contains(body, "shell/Command<"):
			reply(`<rsp:CommandResponse><rsp:CommandId>C1</rsp:CommandId></rsp:CommandResponse>`)
		case strings.Contains(body, "shell/Send<"):
			_, after, _ := strings.Cut(body, `End="true">`)
			data, _, _ := strings.Cut(after, "<")
			s, _ := base64.StdEncoding.DecodeString(data)
			*script = string(s)
			reply(`<rsp:SendResponse/>`)
		case strings.Contains(body, "shell/Receive<"):
			reply(`<rsp:ReceiveResponse><rsp:Stream Name="stdout" CommandId="C1">` + base64.StdEncoding.EncodeToString([]byte("hello\r\n")) + `</rsp:Stream><rsp:CommandState CommandId="C1" State="http://schemas.microsoft.com/wbem/wsman/1/windows/shell/CommandState/Done"><rsp:ExitCode>` + exit + `</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse>`)
		default:
			reply(``)
		}
	}))
}

func TestAScriptRunsOverWinRMAndTheCertificateIsChecked(t *testing.T) {
	var script string
	srv := winRMServer(t, &script, "0")
	defer srv.Close()
	dir := t.TempDir()
	password, ca, file := filepath.Join(dir, "p"), filepath.Join(dir, "ca.pem"), filepath.Join(dir, "s.ps1")
	os.WriteFile(password, []byte("sesame\n"), 0o600)
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)
	os.WriteFile(file, []byte("param($Proxy)\n'hi'"), 0o600)
	target := Target{Name: "host1", WinRM: strings.TrimPrefix(srv.URL, "https://"), User: "admin", PasswordFile: password}

	// Without the issuer's certificate nothing is sent.
	w, err := newWinRM(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Run(context.Background(), "powershell", "-File", file); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatal(err)
	}

	target.CA = ca
	if w, err = newWinRM(target); err != nil {
		t.Fatal(err)
	}
	out, err := w.Run(context.Background(), "powershell", "-NoProfile", "-File", file, "-Proxy", "it's")
	if err != nil || out != "hello\r\n" || !strings.Contains(script, "param($Proxy)") || !strings.HasSuffix(script, "} -Proxy 'it''s'") {
		t.Error(out, err, script)
	}
	if _, err := w.Run(context.Background(), "cmd", "/c", "dir"); err == nil {
		t.Error("ran something that is not a script")
	}
	os.WriteFile(password, []byte("wrong"), 0o600)
	w, _ = newWinRM(target)
	if _, err := w.Run(context.Background(), "powershell", "-File", file); err == nil || !strings.Contains(err.Error(), "sign-in") {
		t.Error(err)
	}
}

func TestAWindowsMachineThatSaysNothingAboutItselfIsNotShownAsEmpty(t *testing.T) {
	var script string
	srv := winRMServer(t, &script, "0")
	defer srv.Close()
	dir := t.TempDir()
	password, ca := filepath.Join(dir, "p"), filepath.Join(dir, "ca.pem")
	os.WriteFile(password, []byte("sesame"), 0o600)
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)
	r := model.Report{Errors: map[string]string{}}
	scanWinRM(context.Background(), Target{Name: "host1", WinRM: strings.TrimPrefix(srv.URL, "https://"), User: "admin", PasswordFile: password, CA: ca}, &r)
	if r.Errors["inventory"] == "" || len(r.Providers) != 3 {
		t.Errorf("%+v", r)
	}
}

func TestAFailedScriptOverWinRMIsAFailure(t *testing.T) {
	var script string
	srv := winRMServer(t, &script, "1")
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "s.ps1")
	os.WriteFile(file, []byte("exit 1"), 0o600)
	w := &winRM{name: "host1", url: srv.URL + "/wsman", user: "admin", password: "sesame", client: srv.Client()}
	if _, err := w.Run(context.Background(), "powershell", "-File", file); err == nil {
		t.Error("status 1 read as success")
	}
}
