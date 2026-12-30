// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
)

func secretIn(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// releaseLists answers for the three makers.
func releaseLists(mux *http.ServeMux) {
	mux.HandleFunc("/apple", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"PublicAssetSets":{"iOS":[{"ProductVersion":"27.3.1","SupportedDevices":["iPhone14,7"]},
			{"ProductVersion":"18.7.13","SupportedDevices":["iPhone11,2","iPhone14,7"]}]}}`)
	})
	mux.HandleFunc("/android", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `<td>2026-09-01</td><td>2026-09-05</td>`)
	})
	mux.HandleFunc("/v1/chrome/platforms/chromeos/channels/stable/versions", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"versions":[{"version":"158.0.8127.138"},{"version":"157.0.1.2"}]}`)
	})
}

func lists(t Target, at string) Target {
	t.AppleURL, t.AndroidURL, t.ChromeURL = at+"/apple", at+"/android", at
	return t
}

func TestIntune(t *testing.T) {
	var server *httptest.Server
	tried, name := 0, "Ann's iPhone"
	mux := http.NewServeMux()
	releaseLists(mux)
	mux.HandleFunc("POST /example.com/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_secret") != "s3cret" || r.FormValue("grant_type") != "client_credentials" || r.FormValue("scope") != server.URL+"/.default" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"access_token":"tok"}`)
	})
	mux.HandleFunc("GET /v1.0/deviceManagement/managedDevices", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("page") == "" {
			fmt.Fprintf(w, `{"value":[{"id":"1","deviceName":%q,"operatingSystem":"iOS","osVersion":"18.6","model":"iPhone 14","lastSyncDateTime":"2026-12-01T10:00:00Z"},
				{"id":"2","deviceName":"PC","operatingSystem":"Windows","osVersion":"10.0.26100.1"}],"@odata.nextLink":"%s/v1.0/deviceManagement/managedDevices?page=2"}`, name, server.URL)
			return
		}
		if tried++; tried == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			return
		}
		io.WriteString(w, `{"value":[{"id":"3","deviceName":"host1","operatingSystem":"Android","osVersion":"15","androidSecurityPatchLevel":"2026-06-05"}]}`)
	})
	server = httptest.NewServer(mux)
	defer server.Close()
	var waited []time.Duration
	old := managedSleep
	managedSleep = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	defer func() { managedSleep = old }()

	entry := lists(Target{Name: "phones", Intune: "example.com", ClientID: "app", ClientSecretFile: secretIn(t, "s3cret\n"), LoginURL: server.URL, GraphURL: server.URL}, server.URL)
	if err := entry.check(); err != nil {
		t.Fatal(err)
	}
	s := &ManagedScanner{}
	got := s.Scan(context.Background(), entry, 100, map[string]bool{"host1": true})
	if len(got) != 3 || len(got[0].Report.Errors) != 0 || got[0].ID != "" {
		t.Fatalf("got %+v", got)
	}
	if len(waited) != 1 || waited[0] != 7*time.Second {
		t.Errorf("waited %v, the service asked for 7 seconds", waited)
	}
	phone, android := got[1], got[2]
	if phone.ID != "intune:1" || len(phone.Report.Updates) != 1 || phone.Report.Updates[0].Target != "18.7.13" {
		t.Errorf("the iPhone: %+v", phone)
	}
	if android.Name != "host1 (intune:3)" || len(android.Report.Updates) != 0 || !strings.HasPrefix(android.Report.Errors[updates.ApplianceKind], "The security patch level is 3 months old") {
		t.Errorf("the Android phone: %+v", android)
	}
	if !s.Has("Ann's iPhone") || s.Has("PC") {
		t.Error("the names that a job may be sent to are wrong")
	}
	// A second look soon after asks nothing again.
	name = "renamed"
	if again := s.Scan(context.Background(), entry, 100, nil); again[1].Name != "Ann's iPhone" {
		t.Error("the service was asked again at once")
	}

	entry.Computers = true
	if got = (&ManagedScanner{}).Scan(context.Background(), entry, 100, nil); len(got) != 4 {
		t.Errorf("with computers: %d reports", len(got))
	}
	if got = (&ManagedScanner{}).Scan(context.Background(), entry, 1, nil); len(got) != 2 || got[0].Report.Errors["devices"] == "" {
		t.Errorf("with room for one: %+v", got)
	}
	entry.ClientSecretFile = secretIn(t, "wrong")
	got = (&ManagedScanner{}).Scan(context.Background(), entry, 100, nil)
	if len(got) != 1 || !strings.Contains(got[0].Report.Errors["connection"], "sign-in did not work") || strings.Contains(got[0].Report.Errors["connection"], "wrong") {
		t.Errorf("a refused secret: %+v", got[0].Report.Errors)
	}
}

func TestGoogle(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(private)
	key, _ := json.Marshal(map[string]string{"client_email": "reader@example.com", "private_key_id": "k1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	mux := http.NewServeMux()
	releaseLists(mux)
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		part := strings.Split(r.FormValue("assertion"), ".")
		if len(part) != 3 {
			w.WriteHeader(400)
			return
		}
		signature, _ := base64.RawURLEncoding.DecodeString(part[2])
		sum := sha256.Sum256([]byte(part[0] + "." + part[1]))
		claims, _ := base64.RawURLEncoding.DecodeString(part[1])
		if rsa.VerifyPKCS1v15(&private.PublicKey, crypto.SHA256, sum[:], signature) != nil || !strings.Contains(string(claims), `"sub":"admin@example.com"`) || !strings.Contains(string(claims), "mobile.readonly") {
			w.WriteHeader(400)
			return
		}
		io.WriteString(w, `{"access_token":"tok"}`)
	})
	devices := "/admin/directory/v1/customer/my_customer/devices/"
	mux.HandleFunc(devices+"chromeos", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageToken") == "" {
			io.WriteString(w, `{"chromeosdevices":[{"deviceId":"c1","serialNumber":"SN1","osVersion":"150.0.1.1","autoUpdateThrough":"2030-06-01T00:00:00Z"}],"nextPageToken":"two"}`)
			return
		}
		io.WriteString(w, `{"chromeosdevices":[{"deviceId":"c2","status":"DEPROVISIONED"}]}`)
	})
	mux.HandleFunc(devices+"mobile", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"mobiledevices":[{"resourceId":"m1","model":"iPhone14,7","os":"iOS 18.7.13","name":["Ann"]},
			{"resourceId":"m2","model":"Pixel 9","os":"Android 15","securityPatchLevel":"1759622400000"}]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	entry := lists(Target{Name: "workspace", Google: "admin@example.com", KeyFile: secretIn(t, string(key)), TokenURL: server.URL + "/token", GoogleURL: server.URL}, server.URL)
	if err := entry.check(); err != nil {
		t.Fatal(err)
	}
	got := (&ManagedScanner{}).Scan(context.Background(), entry, 100, nil)
	if len(got) != 4 || len(got[0].Report.Errors) != 0 {
		t.Fatalf("got %+v", got)
	}
	book, phone, android := got[1], got[2], got[3]
	if book.Name != "Chromebook SN1" || len(book.Report.Updates) != 1 || book.Report.Updates[0].Target != "158.0.8127.138" ||
		!strings.Contains(book.Report.Asset.System, "until 2030-06-01") {
		t.Errorf("the Chromebook: %+v %+v", book.Report, book.Report.Asset)
	}
	// The model is Apple's own identifier here, so the answer is for it.
	if phone.Name != "Ann iPhone14,7" || len(phone.Report.Updates) != 1 || phone.Report.Updates[0].Target != "27.3.1" {
		t.Errorf("the iPhone: %+v", phone.Report)
	}
	if !strings.Contains(android.Report.Errors[updates.ApplianceKind], "not a date") {
		t.Errorf("the Android phone: %+v", android.Report.Errors)
	}
}

func TestManagedCheck(t *testing.T) {
	good := Target{Name: "phones", Intune: "example.com", ClientID: "a", ClientSecretFile: "f"}
	for what, change := range map[string]func(*Target){
		"two services":          func(x *Target) { x.Google = "a@example.com" },
		"a device's login":      func(x *Target) { x.SSH = "a@192.0.2.1" },
		"a restart":             func(x *Target) { x.AllowReboot = true },
		"a typed secret":        func(x *Target) { x.ClientSecret = "typed-value" },
		"a tenant with a slash": func(x *Target) { x.Intune = "a/b" },
		"no secret":             func(x *Target) { x.ClientSecretFile = "" },
		"an address in clear":   func(x *Target) { x.GraphURL = "http://192.0.2.1" },
		"google's setting":      func(x *Target) { x.KeyFile = "f" },
	} {
		x := good
		change(&x)
		err := x.check()
		if err == nil || strings.Contains(err.Error(), "typed-value") {
			t.Errorf("%s: %v", what, err)
		}
	}
	good.GraphURL = "http://127.0.0.1:1"
	if err := good.check(); err != nil {
		t.Error(err)
	}
}

// A report about one device says that it is a part, or the portal would take the
// empty list for the agent's own machine: up to date.
func TestAReportAboutOneDeviceIsAPart(t *testing.T) {
	r := partOf(model.TargetReport{Name: "fw", Report: model.Report{Updates: []model.Update{{Name: "firmware"}}}})
	if !r.Part || r.Hostname != "" || len(r.Updates) != 0 || len(r.Targets) != 1 || r.Targets[0].Name != "fw" {
		t.Errorf("got %+v", r)
	}
}

func TestSendParts(t *testing.T) {
	r := &model.Report{Hostname: "host1", Targets: make([]model.TargetReport, 650)}
	var sizes []int
	err := sendParts(r, func(part *model.Report) error {
		if !part.Part || part.Hostname != "" {
			t.Errorf("not a part: %+v", part.Hostname)
		}
		sizes = append(sizes, len(part.Targets))
		if len(sizes) == 1 {
			return fmt.Errorf("lost on the way")
		}
		return nil
	})
	if err != nil || fmt.Sprint(sizes) != "[200 200 50]" || len(r.Targets) != 200 {
		t.Errorf("parts %v, %d left, %v", sizes, len(r.Targets), err)
	}
	r.Targets = make([]model.TargetReport, 650)
	calls := 0
	err = sendParts(r, func(*model.Report) error {
		calls++
		return &updates.PortalNo{Status: 503, Wait: time.Minute}
	})
	if err == nil || calls != 1 {
		t.Errorf("asked to wait, and went on: %d calls, %v", calls, err)
	}
}

// A report larger than the portal takes is refused whole, so devices with long
// lists are divided by size and not by number alone.
func TestInLotsBySize(t *testing.T) {
	long := model.TargetReport{Name: "server", Report: model.Report{Hostname: strings.Repeat("x", 2<<20)}}
	for own, want := range map[int]string{0: "[2 2 1]", 3 << 20: "[1 2 2]", 7 << 20: "[0 2 2 1]"} {
		var counts []int
		for _, lot := range inLots(own, []model.TargetReport{long, long, long, long, long}) {
			counts = append(counts, len(lot))
		}
		if fmt.Sprint(counts) != want {
			t.Errorf("beside %d bytes of the agent's own: %v, want %s", own, counts, want)
		}
	}
	huge := model.TargetReport{Report: model.Report{Hostname: strings.Repeat("x", 7<<20)}}
	if lots := inLots(0, []model.TargetReport{huge, long}); len(lots) != 3 || len(lots[1]) != 1 {
		t.Errorf("one device too large by itself is to go alone: %d lots", len(lots))
	}
}
