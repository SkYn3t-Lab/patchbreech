// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

func TestHowASignerIsNamed(t *testing.T) {
	const flow = "https://github.com/team/tool/.github/workflows/release.yml"
	for key, want := range map[string]bool{
		"sigstore " + flow + "@refs/tags/v1":                                    true,
		"sigstore " + flow + "@refs/tags/*":                                     true,
		"sigstore someone@example.com https://accounts.example.com":             true,
		"sigstore someone@example.com":                                          false, // nobody vouches
		"sigstore https://github.com/*":                                         false, // anybody
		"sigstore https://github.com/team/*":                                    false,
		"sigstore https://github.com/team/tool/*":                               false,
		"sigstore *@example.com https://accounts.example.com":                   false,
		"sigstore " + flow + "@*/v1":                                            false,
		"sigstore":                                                              false,
		flow:                                                                    false,
		"sigstore " + flow + "@refs/tags/* " + githubWorkflows + " and more":    false,
		"sigstore https://gitlab.com/team/tool//.gitlab-ci.yml@refs/heads/main": false,
	} {
		if _, ok := sigstoreKey(key); ok != want || (keyKind(key) == "sigstore") != want {
			t.Errorf("%q: %v", key, ok)
		}
	}
}

// The bundles and the lists of sums are what two makers publish.
func TestSignaturesOfSigstore(t *testing.T) {
	const flux = "https://github.com/fluxcd/flux2/.github/workflows/release.yaml@refs/tags/v2.10.2"
	at := func(name string) string { return filepath.Join("testdata", "sigstore", name) }
	read := func(name string) []byte {
		b, err := os.ReadFile(at(name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	fluxSig, syftSig := read("flux.sigstore.json"), read("syft.sigstore.json")
	other := filepath.Join(t.TempDir(), "sums")
	if err := os.WriteFile(other, append(read("flux.sums"), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	// change writes a bundle again with one thing in it another.
	change := func(bundle []byte, how func(entry, all map[string]any)) []byte {
		var all map[string]any
		d := json.NewDecoder(bytes.NewReader(bundle))
		d.UseNumber()
		if err := d.Decode(&all); err != nil {
			t.Fatal(err)
		}
		how(all["verificationMaterial"].(map[string]any)["tlogEntries"].([]any)[0].(map[string]any), all)
		b, _ := json.Marshal(all)
		return b
	}
	part := func(bundle []byte, name string) (out any) {
		change(bundle, func(_, all map[string]any) { out = all["verificationMaterial"].(map[string]any)[name] })
		return out
	}
	for _, c := range []struct {
		what, key, file string
		sig             []byte
		want            string
	}{
		{"Flux", "sigstore " + flux, at("flux.sums"), fluxSig, ""},
		{"any tag of Flux", "sigstore https://github.com/fluxcd/flux2/.github/workflows/release.yaml@refs/tags/*", at("flux.sums"), fluxSig, ""},
		{"Syft, from its main branch", "sigstore https://github.com/anchore/syft/.github/workflows/release.yaml@refs/heads/main", at("syft.sums"), syftSig, ""},
		{"the same written again", "sigstore " + flux, at("flux.sums"), change(fluxSig, func(_, _ map[string]any) {}), ""},
		{"another file", "sigstore " + flux, other, fluxSig, errNotSigned.Error()},
		{"somebody else's", "sigstore " + flux, at("syft.sums"), syftSig, "was made by https://github.com/anchore/syft/"},
		{"another workflow of the same maker", "sigstore https://github.com/fluxcd/flux2/.github/workflows/test.yaml@*", at("flux.sums"), fluxSig, "not by who the definition names"},
		{"another who vouches", "sigstore " + flux + " https://accounts.example.com", at("flux.sums"), fluxSig, "not by who the definition names"},
		{"another time in the log", "sigstore " + flux, at("flux.sums"), change(fluxSig, func(e, _ map[string]any) { e["integratedTime"] = "1796909693" }), "public log of signatures"},
		{"no entry in the log", "sigstore " + flux, at("flux.sums"), change(fluxSig, func(_, all map[string]any) {
			all["verificationMaterial"].(map[string]any)["tlogEntries"] = []any{}
		}), "public log of signatures"},
		{"an entry for something else", "sigstore " + flux, at("flux.sums"), change(fluxSig, func(_, all map[string]any) {
			all["verificationMaterial"].(map[string]any)["tlogEntries"] = part(syftSig, "tlogEntries")
		}), "public log of signatures"},
		{"another's certificate", "sigstore " + flux, at("flux.sums"), change(fluxSig, func(_, all map[string]any) {
			all["verificationMaterial"].(map[string]any)["certificate"] = part(syftSig, "certificate")
		}), errNotSigned.Error()},
		{"no bundle", "sigstore " + flux, at("flux.sums"), []byte("hello"), "not a bundle"},
	} {
		err := signedByKey(t.Context(), hostos.Local{}, c.key, c.sig, c.file)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.what, err, c.want)
		}
	}
	// An authority, or a log of certificates, that is not on the list.
	was := sigstoreRoot
	defer func() { sigstoreRoot = was }()
	for list, want := range map[string]string{"certificateAuthorities": "did not issue", "ctlogs": "log of certificates", "tlogs": "log of signatures"} {
		var trust map[string]any
		json.Unmarshal(was, &trust)
		trust[list] = []any{}
		sigstoreRoot, _ = json.Marshal(trust)
		if err := signedByKey(t.Context(), hostos.Local{}, "sigstore "+flux, fluxSig, at("flux.sums")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: %v", list, err)
		}
	}
}
