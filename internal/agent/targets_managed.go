// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package agent

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// Phones, tablets and Chromebooks, read from the service that manages them:
// Microsoft Intune or Google Workspace. One entry of the targets file stands
// for the service, and every device it lists becomes a device in the portal.
// Only reading calls are made, and nothing on a device or at the service is
// changed.

const (
	// managedMost is the most devices one agent takes from such services.
	managedMost = 50000
	// managedPages and managedPage bound a list that is read in pages.
	managedPages = 1000
	managedPage  = 32 << 20
	// managedKeep is how long a reading is used again: the agent reports
	// after every job, and thousands of devices must not be asked for each time.
	managedKeep = 10 * time.Minute
)

// managed says the entry is a management service and not a device.
func (t Target) managed() bool { return t.Intune != "" || t.Google != "" }

var tenantName = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)

// checkManaged says what is wrong with the description of a service.
func (t Target) checkManaged() error {
	switch {
	case t.Name == "":
		return errors.New("every target needs a name")
	case t.Intune != "" && t.Google != "":
		return fmt.Errorf("%s: give \"intune\" or \"google\", not both. Write one entry for each", t.Name)
	case t.SSH != "" || t.SNMP != "" || t.WinRM != "" || t.Type != "" || t.Sudo || t.Port != 0 || t.Key != "" || t.Depot != "" || t.Profile != "":
		return fmt.Errorf("%s: an entry with \"intune\" or \"google\" takes no settings for signing in to a device", t.Name)
	case t.AllowReboot:
		return fmt.Errorf("%s: patchbreech does not restart a device it only reports on, so \"allow_reboot\" cannot be set", t.Name)
	case t.ClientSecret != "":
		return fmt.Errorf("%s: the client secret is written into the targets file as \"client_secret\". Put it in a file of its own and name that file with \"client_secret_file\"", t.Name)
	case t.Intune != "" && !tenantName.MatchString(t.Intune):
		return fmt.Errorf("%s: \"intune\" is the tenant ID or the domain of your organization, such as example.com", t.Name)
	case t.Intune != "" && (t.ClientID == "" || t.ClientSecretFile == ""):
		return fmt.Errorf("%s: Intune needs \"client_id\" and \"client_secret_file\"", t.Name)
	case t.Intune != "" && (t.KeyFile != "" || t.Customer != "" || t.TokenURL != "" || t.GoogleURL != ""):
		return fmt.Errorf("%s: \"key_file\", \"customer\", \"token_url\" and \"google_url\" are for Google alone", t.Name)
	case t.Google != "" && !strings.Contains(t.Google, "@"):
		return fmt.Errorf("%s: \"google\" is the address of an administrator of your Workspace, such as admin@example.com", t.Name)
	case t.Google != "" && t.KeyFile == "":
		return fmt.Errorf("%s: Google needs \"key_file\", the key file of the service account", t.Name)
	case t.Google != "" && (t.ClientID != "" || t.ClientSecretFile != "" || t.LoginURL != "" || t.GraphURL != "" || t.Computers):
		return fmt.Errorf("%s: \"client_id\", \"client_secret_file\", \"login_url\", \"graph_url\" and \"computers\" are for Intune alone", t.Name)
	}
	for _, a := range []string{t.LoginURL, t.GraphURL, t.TokenURL, t.GoogleURL, t.AppleURL, t.AndroidURL, t.ChromeURL} {
		if a == "" {
			continue
		}
		u, err := url.Parse(a)
		if err != nil || u.Host == "" || u.User != nil {
			return fmt.Errorf("%s: %q is not an address", t.Name, a)
		}
		ip := net.ParseIP(u.Hostname())
		local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
		if u.Scheme != "https" && !(u.Scheme == "http" && local) {
			return fmt.Errorf("%s: %q must begin with https://, since a sign-in is sent there", t.Name, a)
		}
	}
	return nil
}

// listedDevice is one device as a service describes it.
type listedDevice struct {
	ID, Name, Maker, Model, Serial, Firmware string
	// Family is "ios", "ipados", "android", "chromeos" or "computer".
	Family, System, Version, Patch string
	// Until is the day a Chromebook's automatic updates end.
	Until, Seen string
}

// managedCaller makes the calls to one service. Redirects are not followed,
// so that a token goes nowhere but where it was meant to.
var managedClient = &http.Client{Timeout: 2 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// managedSleep waits, or gives up with the context.
var managedSleep = func(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// refusal is a service saying no.
type refusal struct {
	status int
	said   string
}

func (r *refusal) Error() string {
	return fmt.Sprintf("the service answered %d: %s", r.status, r.said)
}

// call sends one request and waits as long as the service asks when it says
// there were too many.
func call(ctx context.Context, method, address, bearer string, form url.Values) ([]byte, error) {
	for try := 0; ; try++ {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, address, body)
		if err != nil {
			return nil, err
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := managedClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("the service could not be reached: %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, managedPage+1))
		resp.Body.Close()
		switch {
		case err != nil:
			return nil, fmt.Errorf("the answer of the service was cut off: %w", err)
		case len(b) > managedPage:
			return nil, errors.New("one page of the service's answer is larger than is read")
		case resp.StatusCode == http.StatusOK:
			return b, nil
		}
		// Microsoft answers 429 with Retry-After (Microsoft Graph throttling
		// guidance); Google answers 403 or 429 and asks for waits that grow
		// (Directory API limits and quotas).
		busy := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable ||
			resp.StatusCode == http.StatusForbidden && (bytes.Contains(b, []byte("ateLimitExceeded")) || bytes.Contains(b, []byte("quotaExceeded")))
		if !busy {
			return nil, &refusal{resp.StatusCode, text.Clip(strings.Join(strings.Fields(strings.ToValidUTF8(string(b), "")), " "), 300)}
		}
		wait := time.Second << min(try, 6)
		if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
			wait = time.Duration(min(n, 3600)) * time.Second
		}
		if end, ok := ctx.Deadline(); try >= 6 || wait > 5*time.Minute || ok && time.Until(end) < wait {
			return nil, errors.New("the service says it has had too many requests. The devices are asked for again at the next check")
		}
		if err := managedSleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

func accessToken(ctx context.Context, address string, form url.Values) (string, error) {
	b, err := call(ctx, "POST", address, "", form)
	if err != nil {
		return "", fmt.Errorf("the sign-in did not work: %w", err)
	}
	var got struct {
		Token string `json:"access_token"`
	}
	if json.Unmarshal(b, &got) != nil || got.Token == "" {
		return "", errors.New("the sign-in was answered with something that holds no access token")
	}
	return got.Token, nil
}

// explain adds what to do to a refusal of a list.
func explain(err error, permission string) error {
	var no *refusal
	if errors.As(err, &no) && (no.status == http.StatusUnauthorized || no.status == http.StatusForbidden) {
		return fmt.Errorf("the service does not let this sign-in read the devices. It needs the permission %s, granted by an administrator (%w)", permission, err)
	}
	return err
}

// intuneDevices reads GET /deviceManagement/managedDevices of Microsoft
// Graph, with a token from the client credentials flow.
func intuneDevices(ctx context.Context, t Target, add func(listedDevice) bool) error {
	secret, _, err := hostos.SecretFrom("the client secret of "+t.Name, "client_secret_file", "", t.ClientSecretFile, nil)
	if err != nil {
		return err
	}
	login, graph := strings.TrimRight(t.LoginURL, "/"), strings.TrimRight(t.GraphURL, "/")
	if login == "" {
		login = "https://login.microsoftonline.com"
	}
	if graph == "" {
		graph = "https://graph.microsoft.com"
	}
	token, err := accessToken(ctx, login+"/"+t.Intune+"/oauth2/v2.0/token", url.Values{
		"grant_type": {"client_credentials"}, "client_id": {t.ClientID}, "client_secret": {secret}, "scope": {graph + "/.default"}})
	if err != nil {
		return err
	}
	next := graph + "/v1.0/deviceManagement/managedDevices"
	for page := 0; next != ""; page++ {
		if page >= managedPages {
			return errors.New("the list of devices has more pages than are read")
		}
		b, err := call(ctx, "GET", next, token, nil)
		if err != nil {
			return explain(err, "DeviceManagementManagedDevices.Read.All")
		}
		var got struct {
			Value []struct {
				ID, DeviceName, OperatingSystem, OSVersion, Model, Manufacturer, SerialNumber string
				AndroidSecurityPatchLevel, LastSyncDateTime                                   string
			}
			Next string `json:"@odata.nextLink"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			return errors.New("the list of devices is not in the form Microsoft documents")
		}
		for _, d := range got.Value {
			l := listedDevice{ID: d.ID, Name: d.DeviceName, Maker: d.Manufacturer, Model: d.Model, Serial: d.SerialNumber,
				System: d.OperatingSystem, Version: d.OSVersion, Patch: d.AndroidSecurityPatchLevel, Seen: d.LastSyncDateTime}
			switch system := strings.ToLower(d.OperatingSystem); {
			case system == "ipados" || system == "ios" && strings.HasPrefix(d.Model, "iPad"):
				l.Family, l.System = "ipados", "iPadOS"
			case system == "ios":
				l.Family = "ios"
			case strings.HasPrefix(system, "android"):
				l.Family = "android"
			case strings.HasPrefix(system, "chrome"):
				l.Family = "chromeos"
			case t.Computers:
				l.Family = "computer"
			default:
				continue
			}
			if d.ID == "" {
				continue
			}
			l.ID = "intune:" + d.ID
			if !add(l) {
				return nil
			}
		}
		// The token is sent to the service it was made for and nowhere else.
		if next = got.Next; next != "" && !strings.HasPrefix(next, graph+"/") {
			return errors.New("the service named a next page at another address, which is not followed")
		}
	}
	return nil
}

// serviceKey is what of a Google service account's key file is used.
type serviceKey struct {
	Email string `json:"client_email"`
	Key   string `json:"private_key"`
	KeyID string `json:"private_key_id"`
}

// assertion is the signed JWT of Google's "Using OAuth 2.0 for Server to
// Server Applications", for a service account with domain-wide delegation.
func assertion(k serviceKey, admin, audience string, now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(k.Key))
	if block == nil || k.Email == "" {
		return "", errors.New("the key file does not hold a service account's address and private key. Download a new JSON key from Google's console")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return "", errors.New("the private key in the key file cannot be read")
	}
	part := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signed := part(map[string]string{"alg": "RS256", "typ": "JWT", "kid": k.KeyID}) + "." + part(map[string]any{
		"iss": k.Email, "sub": admin, "aud": audience, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"scope": "https://www.googleapis.com/auth/admin.directory.device.chromeos.readonly https://www.googleapis.com/auth/admin.directory.device.mobile.readonly"})
	sum := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// googleDevices reads chromeosdevices.list and mobiledevices.list of the
// Admin SDK's Directory API.
func googleDevices(ctx context.Context, t Target, add func(listedDevice) bool) error {
	file, _, err := hostos.SecretFrom("the service account key of "+t.Name, "key_file", "", t.KeyFile, nil)
	if err != nil {
		return err
	}
	var key serviceKey
	if json.Unmarshal([]byte(file), &key) != nil {
		return errors.New("the key file is not the JSON key file of a service account")
	}
	tokens, api, customer := t.TokenURL, strings.TrimRight(t.GoogleURL, "/"), t.Customer
	if tokens == "" {
		tokens = "https://oauth2.googleapis.com/token"
	}
	if api == "" {
		api = "https://admin.googleapis.com"
	}
	if customer == "" {
		customer = "my_customer"
	}
	signed, err := assertion(key, t.Google, tokens, time.Now())
	if err != nil {
		return err
	}
	token, err := accessToken(ctx, tokens, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {signed}})
	if err != nil {
		return err
	}
	base := api + "/admin/directory/v1/customer/" + url.PathEscape(customer) + "/devices/"
	for _, list := range []struct{ path, most, permission string }{
		{"chromeos", "300", "admin.directory.device.chromeos.readonly"},
		{"mobile", "100", "admin.directory.device.mobile.readonly"},
	} {
		query := url.Values{"maxResults": {list.most}, "projection": {"FULL"}}
		for page := 0; ; page++ {
			if page >= managedPages {
				return errors.New("the list of devices has more pages than are read")
			}
			b, err := call(ctx, "GET", base+list.path+"?"+query.Encode(), token, nil)
			if err != nil {
				return explain(err, list.permission)
			}
			var got struct {
				Chrome []struct {
					DeviceID, SerialNumber, Model, Status, OSVersion, FirmwareVersion, AutoUpdateThrough, LastSync, AnnotatedAssetID string
				} `json:"chromeosdevices"`
				Mobile []struct {
					ResourceID, Model, OS, Type, SerialNumber, Manufacturer, SecurityPatchLevel, LastSync string
					Name                                                                                  []string
				} `json:"mobiledevices"`
				Next string `json:"nextPageToken"`
			}
			if err := json.Unmarshal(b, &got); err != nil {
				return errors.New("the list of devices is not in the form Google documents")
			}
			for _, d := range got.Chrome {
				if d.DeviceID == "" || d.Status == "DEPROVISIONED" {
					continue
				}
				name := d.AnnotatedAssetID
				if name == "" {
					name = strings.TrimSpace("Chromebook " + d.SerialNumber)
				}
				if !add(listedDevice{ID: "google-chromeos:" + d.DeviceID, Name: name, Model: d.Model, Serial: d.SerialNumber, Firmware: d.FirmwareVersion,
					Family: "chromeos", System: "ChromeOS", Version: d.OSVersion, Until: d.AutoUpdateThrough, Seen: d.LastSync}) {
					return nil
				}
			}
			for _, d := range got.Mobile {
				l := listedDevice{ID: "google-mobile:" + d.ResourceID, Model: d.Model, Maker: d.Manufacturer, Serial: d.SerialNumber,
					Patch: d.SecurityPatchLevel, Seen: d.LastSync}
				// "os" reads like "IOS 4.3" or "Android 2.3.5".
				system, v, _ := strings.Cut(d.OS, " ")
				l.Version = v
				switch {
				case strings.EqualFold(system, "ios") && strings.HasPrefix(d.Model, "iPad"), strings.EqualFold(system, "ipados"):
					l.Family, l.System = "ipados", "iPadOS"
				case strings.EqualFold(system, "ios"):
					l.Family, l.System = "ios", "iOS"
				case strings.EqualFold(system, "android"):
					l.Family, l.System = "android", "Android"
				default:
					continue
				}
				if d.ResourceID == "" {
					continue
				}
				if len(d.Name) > 0 && d.Name[0] != "" {
					l.Name = strings.TrimSpace(d.Name[0] + " " + d.Model)
				}
				if !add(l) {
					return nil
				}
			}
			if got.Next == "" {
				break
			}
			query.Set("pageToken", got.Next)
		}
	}
	return nil
}

// plain makes a service's text safe to show: one line, no control characters.
func plain(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return text.Clip(strings.Join(strings.Fields(s), " "), most)
}

// day is the date of a time a service gave, or nothing.
func day(s string) string {
	if len(s) < 10 {
		return ""
	}
	t, err := time.Parse("2006-01-02", s[:10])
	if err != nil || t.Year() < 2000 {
		return ""
	}
	return s[:10]
}

// managedReading is what one service said, kept for managedKeep.
type managedReading struct {
	at      time.Time
	devices []model.TargetReport
}

// ManagedScanner reads the services of the targets file. The zero value is
// ready; the agent keeps one.
type ManagedScanner struct {
	last map[string]managedReading
	// names are the listed devices of the last reading, for a job sent to one.
	names map[string]map[string]bool
}

// Has says that a device of this name was listed by a service.
func (s *ManagedScanner) Has(name string) bool {
	for _, set := range s.names {
		if set[name] {
			return true
		}
	}
	return false
}

// Scan reports on a service: first the entry itself, which says how the
// reading went, and then every device it lists. room is how many more
// devices this agent takes. A device whose name a target of the file has is
// given another name, so that a job can never reach the one for the other.
func (s *ManagedScanner) Scan(ctx context.Context, t Target, room int, taken map[string]bool) []model.TargetReport {
	if s.last == nil {
		s.last, s.names = map[string]managedReading{}, map[string]map[string]bool{}
	}
	if r, ok := s.last[t.Name]; ok && time.Since(r.at) < managedKeep {
		return r.devices
	}
	entry := model.Report{Hostname: t.Name, Agent: version.Version, Updates: []model.Update{}, Errors: map[string]string{}, OS: "management-service"}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	var listed []listedDevice
	seen := map[string]bool{}
	more := false
	add := func(d listedDevice) bool {
		if seen[d.ID] {
			return true
		}
		if len(listed) >= room {
			more = true
			return false
		}
		seen[d.ID] = true
		listed = append(listed, d)
		return true
	}
	read := intuneDevices
	if t.Google != "" {
		read = googleDevices
	}
	err := read(ctx, t, add)
	if err != nil {
		entry.Errors["connection"] = err.Error()
	} else if more {
		entry.Errors["devices"] = fmt.Sprintf("The service lists more than %d devices, which is the most one agent takes. The others are not shown.", managedMost)
	}
	out := []model.TargetReport{{Name: t.Name, Report: entry}}
	names := map[string]bool{}
	// What was read before a failure is still reported.
	lists := &updates.ReleaseLists{Apple: t.AppleURL, Android: t.AndroidURL, Chrome: t.ChromeURL, Now: time.Now()}
	for _, d := range listed {
		report := managedReport(ctx, lists, d)
		if name := report.Name; taken[name] {
			report.Name = plain(name+" ("+d.ID+")", 255)
			report.Report.Hostname = report.Name
		}
		names[report.Name] = true
		out = append(out, report)
	}
	s.names[t.Name] = names
	if err == nil {
		s.last[t.Name] = managedReading{time.Now(), out}
	}
	return out
}

// managedReport is one listed device as a report to the portal.
func managedReport(ctx context.Context, lists *updates.ReleaseLists, d listedDevice) model.TargetReport {
	system, release := plain(d.System, 40), plain(d.Version, 64)
	name := plain(d.Name, 200)
	if name == "" {
		name = plain(strings.TrimSpace(d.Model+" "+d.Serial), 200)
	}
	if name == "" {
		name = plain(d.ID, 200)
	}
	os := map[string]string{"ios": "apple-ios", "ipados": "apple-ios", "android": "android", "chromeos": "chromeos"}[d.Family]
	if os == "" {
		switch low := strings.ToLower(system); {
		case strings.HasPrefix(low, "windows"):
			os = "windows"
		case strings.HasPrefix(low, "mac"):
			os = "macos"
		default:
			os = low
		}
	}
	asset := &model.Asset{Maker: plain(d.Maker, 120), Model: plain(d.Model, 120), Serial: plain(d.Serial, 120), Firmware: plain(d.Firmware, 120),
		System: strings.TrimSpace(system + " " + release), SystemID: os, Version: release}
	// The day a Chromebook's updates end is part of the system's name, which
	// is where support.Judge reads it.
	if until := day(d.Until); d.Family == "chromeos" && until != "" {
		asset.System = "ChromeOS " + release + ", updates from Google until " + until
	}
	r := model.Report{Hostname: name, OS: os, Agent: version.Version, Updates: []model.Update{}, Errors: map[string]string{},
		Providers: []string{updates.ApplianceKind}, Asset: asset,
		Software: []model.Package{{Kind: updates.ApplianceKind, Name: system, Version: release}}}
	patch := day(d.Patch)
	if d.Family == "android" && patch != "" {
		r.Software = append(r.Software, model.Package{Kind: updates.ApplianceKind, Name: "security patch level", Version: patch})
	}
	if seen := day(d.Seen); seen != "" {
		r.Software = append(r.Software, model.Package{Kind: updates.ApplianceKind, Name: "last contact with the management service", Version: seen})
	}
	update, note := lists.Judge(ctx, updates.ManagedDevice{Family: d.Family, Model: asset.Model, Version: release, Patch: patch})
	switch {
	case d.Family == "computer":
		note = "patchbreech does not work out whether a newer version is out for a computer that a management service lists. Install the patchbreech agent on it to see that."
	case d.Family == "android" && d.Patch != "" && patch == "":
		note = "The service gives the security patch level in a form that is not a date, and its documentation does not say what the number means, so how old the security fixes are is not known."
	}
	if update != nil {
		r.Updates = append(r.Updates, *update)
	}
	if note != "" {
		r.Errors[updates.ApplianceKind] = note
	}
	return model.TargetReport{ID: d.ID, Name: name, Report: r}
}
