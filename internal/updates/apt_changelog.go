// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"
)

// changelogHosts is where Debian and Ubuntu publish their changelogs. The
// address of one is given by a container, and an agent that opened whatever
// address a container names could be sent anywhere on the network it stands
// in: so it opens these, over TLS, and no other.
var changelogHosts = []string{"metadata.ftp-master.debian.org", "changelogs.ubuntu.com"}

// aptAddress is what "apt-get --print-uris changelog" prints for a package:
//
//	'https://changelogs.ubuntu.com/changelogs/pool/main/k/krb5/krb5_1.20.1-6ubuntu2.13/changelog' krb5.changelog
var aptAddress = regexp.MustCompile(`(?m)^'([^']+)' \S+\.changelog`)

const changelogMost = 16 << 20 // a kernel's is a few megabytes

// changelog is the changelog of the version of a package that an update
// brings. Most images have no certificates, so a container cannot fetch one
// over TLS itself: its apt says where the changelog is, and the agent
// fetches it.
func (p aptProvider) changelog(ctx context.Context, name string) (string, error) {
	if _, inside := p.x.(containerExec); !inside {
		return p.apt(ctx, "-q", "changelog", name)
	}
	out, err := p.apt(ctx, "-q", "--print-uris", "changelog", name)
	if err != nil {
		return "", err
	}
	at, err := changelogAt(out, name)
	if err != nil {
		return "", err
	}
	hc, err := releaseProvider{proxy: p.proxy}.client()
	if err != nil {
		return "", err
	}
	return fetchChangelog(ctx, hc, at)
}

// errNoChangelog is the answer for a package of somebody else's repository,
// whose changelog neither Debian nor Ubuntu publishes. Asking again gives the
// same.
var errNoChangelog = errors.New("neither Debian nor Ubuntu publishes a changelog of it")

// changelogAt is the address in what "apt-get --print-uris changelog" says.
func changelogAt(out, name string) (*url.URL, error) {
	m := aptAddress.FindStringSubmatch(out)
	if m == nil {
		return nil, errors.New("apt-get names no address for the changelog of " + name)
	}
	at, err := url.Parse(m[1])
	if err != nil {
		return nil, err
	}
	// An image that lists its changelogs without TLS gets them with it.
	if at.Scheme == "http" {
		at.Scheme = "https"
	}
	if published(at) != nil {
		return nil, errNoChangelog
	}
	return at, nil
}

// published says whether an address is one of a changelog's.
func published(at *url.URL) error {
	if at.Scheme != "https" || !slices.Contains(changelogHosts, at.Host) || at.User != nil {
		return fmt.Errorf("%s is not where Debian or Ubuntu publish changelogs", at.Redacted())
	}
	return nil
}

func fetchChangelog(ctx context.Context, hc *http.Client, at *url.URL) (string, error) {
	if err := published(at); err != nil {
		return "", err
	}
	hc.Timeout = time.Minute
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 {
			return errors.New("too many redirects")
		}
		return published(req.URL)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", at.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "patchbreech")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", at.Host, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, changelogMost))
	return string(body), err
}
