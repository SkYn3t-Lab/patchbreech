// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// What is newest for a phone, a tablet or a Chromebook, as its maker says.
// Each list is read once, when the first device needs it, and only reported:
// nothing is installed on such a device.

// The makers' lists. Apple names the first in its deployment documentation,
// "About software updates for Apple devices", as the Apple Software Lookup
// Service. Google's are the Android Security Bulletins overview and the
// VersionHistory API of Chrome.
const (
	AppleVersionsURL    = "https://gdmf.apple.com/v2/pmv"
	AndroidBulletinsURL = "https://source.android.com/docs/security/bulletin/asb-overview"
	ChromeVersionsURL   = "https://versionhistory.googleapis.com"
	releaseListMost     = 8 << 20
)

// appleRoot is Apple's own root certificate, from
// https://www.apple.com/certificateauthority/ (SHA-256 fingerprint
// B0:B1:73:0E:...:01:F0:24). Apple's list of versions is served with a
// certificate that leads to it, and most systems do not carry it. It is
// trusted for that one list and for nothing else.
const appleRoot = `
-----BEGIN CERTIFICATE-----
MIIEuzCCA6OgAwIBAgIBAjANBgkqhkiG9w0BAQUFADBiMQswCQYDVQQGEwJVUzET
MBEGA1UEChMKQXBwbGUgSW5jLjEmMCQGA1UECxMdQXBwbGUgQ2VydGlmaWNhdGlv
biBBdXRob3JpdHkxFjAUBgNVBAMTDUFwcGxlIFJvb3QgQ0EwHhcNMDYwNDI1MjE0
MDM2WhcNMzUwMjA5MjE0MDM2WjBiMQswCQYDVQQGEwJVUzETMBEGA1UEChMKQXBw
bGUgSW5jLjEmMCQGA1UECxMdQXBwbGUgQ2VydGlmaWNhdGlvbiBBdXRob3JpdHkx
FjAUBgNVBAMTDUFwcGxlIFJvb3QgQ0EwggEiMA0GCSqGSIb3DQEBAQUAA4IBDwAw
ggEKAoIBAQDkkakJH5HbHkdQ6wXtXnmELes2oldMVeyLGYne+Uts9QerIjAC6Bg+
+FAJ039BqJj50cpmnCRrEdCju+QbKsMflZ56DKRHi1vUFjczy8QPTc4UadHJGXL1
XQ7Vf1+b8iUDulWPTV0N8WQ1IxVLFVkds5T39pyez1C6wVhQZ48ItCD3y6wsIG9w
tj8BMIy3Q88PnT3zK0koGsj+zrW5DtleHNbLPbU6rfQPDgCSC7EhFi501TwN22IW
q6NxkkdTVcGvL0Gz+PvjcM3mo0xFfh9Ma1CWQYnEdGILEINBhzOKgbEwWOxaBDKM
aLOPHd5lc/9nXmW8Sdh2nzMUZaF3lMktAgMBAAGjggF6MIIBdjAOBgNVHQ8BAf8E
BAMCAQYwDwYDVR0TAQH/BAUwAwEB/zAdBgNVHQ4EFgQUK9BpR5R2Cf70a40uQKb3
R01/CF4wHwYDVR0jBBgwFoAUK9BpR5R2Cf70a40uQKb3R01/CF4wggERBgNVHSAE
ggEIMIIBBDCCAQAGCSqGSIb3Y2QFATCB8jAqBggrBgEFBQcCARYeaHR0cHM6Ly93
d3cuYXBwbGUuY29tL2FwcGxlY2EvMIHDBggrBgEFBQcCAjCBthqBs1JlbGlhbmNl
IG9uIHRoaXMgY2VydGlmaWNhdGUgYnkgYW55IHBhcnR5IGFzc3VtZXMgYWNjZXB0
YW5jZSBvZiB0aGUgdGhlbiBhcHBsaWNhYmxlIHN0YW5kYXJkIHRlcm1zIGFuZCBj
b25kaXRpb25zIG9mIHVzZSwgY2VydGlmaWNhdGUgcG9saWN5IGFuZCBjZXJ0aWZp
Y2F0aW9uIHByYWN0aWNlIHN0YXRlbWVudHMuMA0GCSqGSIb3DQEBBQUAA4IBAQBc
NplMLXi37Yyb3PN3m/J20ncwT8EfhYOFG5k9RzfyqZtAjizUsZAS2L70c5vu0mQP
y3lPNNiiPvl4/2vIB+x9OYOLUyDTOMSxv5pPCmv/K/xZpwUJfBdAVhEedNO3iyM7
R6PVbyTi69G3cN8PReEnyvFteO3ntRcXqNx+IjXKJdXZD9Zr1KIkIxH3oayPc4Fg
xhtbCS+SsvhESPBgOJ4V9T0mZyCKM2r3DYLP3uujL/lTaltkwGMzd/c6ByxW69oP
IQ7aunMZT7XZNn/Bh1XZp5m5MkL72NVxnn6hUrcbvZNCJBIqxw8dtk2cXmPIS4AX
UKqK1drk/NAJBzewdXUh
-----END CERTIFICATE-----
`

// ManagedDevice is what is needed of a device to say what is newer for it.
type ManagedDevice struct {
	// Family is "ios", "ipados", "android" or "chromeos".
	Family string
	// Model is the maker's identifier, such as iPhone14,7, when the service
	// gives that; a marketing name is not matched against anything.
	Model   string
	Version string
	// Patch is an Android security patch level, such as 2026-09-05.
	Patch string
}

// ReleaseLists reads the makers' lists. An address left empty is the
// maker's own.
type ReleaseLists struct {
	Apple, Android, Chrome string
	Now                    time.Time

	apple   []appleRelease
	android int // months since the year 0 of the newest bulletin
	chrome  string
	read    map[string]error
}

type appleRelease struct {
	ProductVersion   string
	SupportedDevices []string
}

// Judge says what is newer for a device: an entry to report, a sentence for
// what cannot be said, both or neither.
func (l *ReleaseLists) Judge(ctx context.Context, d ManagedDevice) (*model.Update, string) {
	switch d.Family {
	case "ios", "ipados":
		return l.judgeApple(ctx, d)
	case "android":
		return nil, l.judgeAndroid(ctx, d)
	case "chromeos":
		return l.judgeChrome(ctx, d)
	}
	return nil, ""
}

// once reads a list the first time it is asked for, and remembers a failure
// so that thousands of devices do not ask thousands of times.
func (l *ReleaseLists) once(name string, read func() error) error {
	if l.read == nil {
		l.read = map[string]error{}
	}
	if err, done := l.read[name]; done {
		return err
	}
	err := read()
	l.read[name] = err
	return err
}

func (l *ReleaseLists) get(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the address answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, releaseListMost+1))
	if err == nil && len(b) > releaseListMost {
		err = errors.New("the answer is larger than is read")
	}
	return b, err
}

func appleClient() *http.Client {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	pool.AppendCertsFromPEM([]byte(appleRoot))
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return &http.Client{Transport: transport}
}

func orDefault(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// versionLess compares dotted versions number by number.
func versionLess(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m < n
		}
	}
	return false
}

var dottedVersion = regexp.MustCompile(`^\d{1,9}(\.\d{1,9}){0,4}$`)

// Why nothing is installed, with what Apple or Google says.
const managedReportOnly = " patchbreech only reports: install it with your management service or on the device."

func managedAppleModel(system, to string) string {
	return "Apple offers " + system + " " + to + " for this model." + managedReportOnly
}

func managedAppleEvery(system, to, major string) string {
	return "Apple offers " + system + " " + to + " or later of version " + major + " for every model it still offers that version to." + managedReportOnly
}

func managedChrome(to string) string {
	return to + " is in ChromeOS's stable channel. Google releases it in stages, and the long-term support channel stays older on purpose." + managedReportOnly
}

func (l *ReleaseLists) judgeApple(ctx context.Context, d ManagedDevice) (*model.Update, string) {
	system, kind := "iOS", "iPhone"
	if d.Family == "ipados" {
		system, kind = "iPadOS", "iPad"
	}
	if !dottedVersion.MatchString(d.Version) {
		return nil, "The management service gave no version number that can be compared, so nobody can say whether a newer one is out."
	}
	err := l.once("apple", func() error {
		client := http.DefaultClient
		if l.Apple == "" {
			client = appleClient()
		}
		b, err := l.get(ctx, client, orDefault(l.Apple, AppleVersionsURL))
		if err != nil {
			return err
		}
		var got struct {
			PublicAssetSets struct {
				IOS []appleRelease `json:"iOS"`
			}
		}
		if err := json.Unmarshal(b, &got); err != nil {
			return err
		}
		for _, r := range got.PublicAssetSets.IOS {
			if dottedVersion.MatchString(r.ProductVersion) {
				l.apple = append(l.apple, r)
			}
		}
		if len(l.apple) == 0 {
			return errors.New("the answer lists no version of iOS")
		}
		return nil
	})
	if err != nil {
		return nil, "Apple's list of versions could not be read, so nobody can say whether a newer one is out: " + text.Clip(err.Error(), 200)
	}
	// The newest of each model, over all versions and within the major
	// version the device is on.
	major, _, _ := strings.Cut(d.Version, ".")
	var exact, top, floor string
	inMajor := map[string]string{}
	for _, r := range l.apple {
		of, _, _ := strings.Cut(r.ProductVersion, ".")
		if d.Model != "" && slices.Contains(r.SupportedDevices, d.Model) && (exact == "" || versionLess(exact, r.ProductVersion)) {
			exact = r.ProductVersion
		}
		for _, id := range r.SupportedDevices {
			if !strings.HasPrefix(id, kind) {
				continue
			}
			if top == "" || versionLess(top, r.ProductVersion) {
				top = r.ProductVersion
			}
			if of == major && (inMajor[id] == "" || versionLess(inMajor[id], r.ProductVersion)) {
				inMajor[id] = r.ProductVersion
			}
		}
	}
	update := func(to, why string) *model.Update {
		return &model.Update{Provider: ApplianceKind, Name: system, Current: d.Version, Target: to, Blocked: why}
	}
	if exact != "" {
		if versionLess(d.Version, exact) {
			return update(exact, managedAppleModel(system, exact)), ""
		}
		return nil, ""
	}
	// Without the exact model, only what holds for every model is said: the
	// lowest of each model's newest release of this major version.
	for _, v := range inMajor {
		if floor == "" || versionLess(v, floor) {
			floor = v
		}
	}
	switch {
	case top == "":
		return nil, "Apple's list names no version for any " + kind + ", so nobody can say whether a newer one is out."
	case floor != "" && versionLess(d.Version, floor):
		return update(floor, managedAppleEvery(system, floor, major)), ""
	case versionLess(d.Version, top):
		return nil, "Apple's newest " + system + " is " + top + ". Whether Apple offers it, or a later release of version " + major + ", for this " + kind + " depends on its exact model, which the management service does not give in the form Apple's list uses."
	}
	return nil, ""
}

var bulletinLevel = regexp.MustCompile(`\b(20\d\d)-(0[1-9]|1[0-2])-0[15]\b`)

func monthOf(s string) (int, bool) {
	t, err := time.Parse("2006-01-02", s)
	return t.Year()*12 + int(t.Month()) - 1, err == nil
}

func (l *ReleaseLists) judgeAndroid(ctx context.Context, d ManagedDevice) string {
	patch, ok := monthOf(d.Patch)
	if !ok {
		return "The management service gave no security patch level that can be read as a date, so how old this device's security fixes are is not known."
	}
	err := l.once("android", func() error {
		b, err := l.get(ctx, http.DefaultClient, orDefault(l.Android, AndroidBulletinsURL))
		if err != nil {
			return err
		}
		this := l.Now.Year()*12 + int(l.Now.Month()) - 1
		for _, m := range bulletinLevel.FindAllStringSubmatch(string(b), -1) {
			year, _ := strconv.Atoi(m[1])
			month, _ := strconv.Atoi(m[2])
			if at := year*12 + month - 1; at <= this && at > l.android {
				l.android = at
			}
		}
		if l.android == 0 {
			return errors.New("the page names no security patch level")
		}
		return nil
	})
	if err != nil {
		return "Google's Android security bulletins could not be read, so how old the security patch level " + d.Patch + " is cannot be said: " + text.Clip(err.Error(), 200)
	}
	age := max(l.android-patch, 0)
	months := strconv.Itoa(age) + " months"
	if age == 1 {
		months = "1 month"
	}
	return fmt.Sprintf("The security patch level is %s old: it is %s, and Google's newest Android security bulletin is for %04d-%02d. Only the maker of the device knows whether an update is out for it.",
		months, d.Patch, l.android/12, l.android%12+1)
}

func (l *ReleaseLists) judgeChrome(ctx context.Context, d ManagedDevice) (*model.Update, string) {
	if !dottedVersion.MatchString(d.Version) {
		return nil, "The management service gave no version number that can be compared, so nobody can say whether a newer one is out."
	}
	err := l.once("chrome", func() error {
		b, err := l.get(ctx, http.DefaultClient, strings.TrimRight(orDefault(l.Chrome, ChromeVersionsURL), "/")+"/v1/chrome/platforms/chromeos/channels/stable/versions?pageSize=100")
		if err != nil {
			return err
		}
		var got struct{ Versions []struct{ Version string } }
		if err := json.Unmarshal(b, &got); err != nil {
			return err
		}
		for _, v := range got.Versions {
			if dottedVersion.MatchString(v.Version) && (l.chrome == "" || versionLess(l.chrome, v.Version)) {
				l.chrome = v.Version
			}
		}
		if l.chrome == "" {
			return errors.New("the answer lists no version")
		}
		return nil
	})
	if err != nil {
		return nil, "Google's version history of ChromeOS could not be read, so nobody can say whether a newer one is out: " + text.Clip(err.Error(), 200)
	}
	if !versionLess(d.Version, l.chrome) {
		return nil, ""
	}
	return &model.Update{Provider: ApplianceKind, Name: "ChromeOS", Current: d.Version, Target: l.chrome,
		Blocked: managedChrome(l.chrome)}, ""
}
