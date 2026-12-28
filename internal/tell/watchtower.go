// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package tell

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// fromWatchtower makes addresses of Watchtower's older settings (its
// documentation, "notifications", the ones named legacy), so that a
// container moved over keeps telling. WATCHTOWER_NOTIFICATIONS names which
// of email, slack, msteams and gotify are on. A secret among them may be
// the path of a file that holds it, as Watchtower allows.
func fromWatchtower(env func(string) string) ([]string, error) {
	var out []string
	secret := func(name string) (string, error) {
		v := env("WATCHTOWER_NOTIFICATION_" + name)
		if strings.HasPrefix(v, "/") {
			s, _, err := hostos.SecretFrom("WATCHTOWER_NOTIFICATION_"+name, "", "", v, os.Stdin)
			return s, err
		}
		if v != "" {
			hostos.WarnSecretGiven("WATCHTOWER_NOTIFICATION_"+name, "the path of a file that holds it")
		}
		return v, nil
	}
	for _, kind := range strings.FieldsFunc(env("WATCHTOWER_NOTIFICATIONS"), func(r rune) bool { return r == ' ' || r == ',' }) {
		switch kind {
		case "email":
			a, err := oldEmail(env, secret)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		case "slack":
			hook, err := secret("SLACK_HOOK_URL")
			if err != nil {
				return nil, err
			}
			u, err := url.Parse(hook)
			parts := []string{}
			if err == nil {
				parts = strings.Split(strings.Trim(u.Path, "/"), "/")
			}
			if err != nil || u.Host != "hooks.slack.com" || len(parts) != 4 || parts[0] != "services" {
				return nil, errors.New("WATCHTOWER_NOTIFICATION_SLACK_HOOK_URL is not a https://hooks.slack.com/services/... address")
			}
			q := url.Values{}
			name := env("WATCHTOWER_NOTIFICATION_SLACK_IDENTIFIER")
			if name == "" {
				name = "watchtower"
			}
			q.Set("botname", name)
			if v := env("WATCHTOWER_NOTIFICATION_SLACK_ICON_EMOJI"); v != "" {
				q.Set("icon", v)
			}
			// A channel override is not part of this program's address.
			out = append(out, "slack://hook:"+strings.Join(parts[1:], "-")+"@webhook?"+q.Encode())
		case "msteams":
			hook, err := secret("MSTEAMS_HOOK_URL")
			if err != nil {
				return nil, err
			}
			out = append(out, "teams://?host="+url.QueryEscape(hook))
		case "gotify":
			at, err := secret("GOTIFY_URL")
			if err != nil {
				return nil, err
			}
			token, err := secret("GOTIFY_TOKEN")
			if err != nil {
				return nil, err
			}
			u, err := url.Parse(at)
			if err != nil || u.Host == "" || token == "" || u.Scheme != "http" && u.Scheme != "https" {
				return nil, errors.New("WATCHTOWER_NOTIFICATION_GOTIFY_URL and WATCHTOWER_NOTIFICATION_GOTIFY_TOKEN are both needed, the first an http or https address")
			}
			a := "gotify://" + u.Host + strings.TrimSuffix(u.Path, "/") + "/" + url.PathEscape(token)
			q := url.Values{}
			if u.Scheme == "http" {
				q.Set("disabletls", "yes")
			}
			if env("WATCHTOWER_NOTIFICATION_GOTIFY_TLS_SKIP_VERIFY") == "true" {
				q.Set("skiptlsverify", "yes")
			}
			if len(q) > 0 {
				a += "?" + q.Encode()
			}
			out = append(out, a)
		default:
			return nil, fmt.Errorf("WATCHTOWER_NOTIFICATIONS names %q; this program reads email, slack, msteams and gotify, and takes anything else as an address in the file of --notify-file", kind)
		}
	}
	return out, nil
}

func oldEmail(env func(string) string, secret func(string) (string, error)) (string, error) {
	get := func(name string) string { return env("WATCHTOWER_NOTIFICATION_EMAIL_" + name) }
	from, to, server := get("FROM"), get("TO"), get("SERVER")
	if from == "" || to == "" || server == "" {
		return "", errors.New("mail needs WATCHTOWER_NOTIFICATION_EMAIL_FROM, _TO and _SERVER")
	}
	port := get("SERVER_PORT")
	if port == "" {
		port = "25"
	}
	password, err := secret("EMAIL_SERVER_PASSWORD")
	if err != nil {
		return "", err
	}
	u := url.URL{Scheme: "smtp", Host: server + ":" + port, Path: "/"}
	if user := get("SERVER_USER"); user != "" {
		u.User = url.UserPassword(user, password)
	}
	q := url.Values{"fromaddress": {from}, "toaddresses": {to}}
	if get("SERVER_TLS_SKIP_VERIFY") == "true" {
		q.Set("skiptlsverify", "yes")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
