// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

//go:build !windows

package updates

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// The first is RFC 7693's own example, the others what b2sum prints.
func TestBlake2b(t *testing.T) {
	for in, want := range map[string]string{
		"abc":                        "ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923",
		strings.Repeat("\x00", 1000): "1ee4e51ecab5210a518f26150e882627ec839967f19d763e1508b12cfefed14858f6a1c9d1f969bc224dc9440f5a6955277e755b9c513f9ba4421c5e50c8d787",
		"":                           "786a02f742015903c6c6fd852552d272912f4740",
	} {
		for _, step := range []int{1, 127, 128, 129, 5000} {
			h := newBlake2b()
			for b := []byte(in); len(b) > 0; {
				n := min(step, len(b))
				h.Write(b[:n])
				b = b[n:]
			}
			if got := hex.EncodeToString(h.sum()); !strings.HasPrefix(got, want) {
				t.Errorf("%d bytes in steps of %d: %s", len(in), step, got)
			}
		}
	}
}

// minisigner makes keys and signatures as minisign does.
type minisigner struct {
	key  string
	sign func(kind string, body []byte) []byte
}

func newMinisigner(t *testing.T) minisigner {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	number := []byte("12345678")
	b64 := base64.StdEncoding.EncodeToString
	return minisigner{"untrusted comment: minisign public key\n" + b64(append(append([]byte("Ed"), number...), public...)), func(kind string, body []byte) []byte {
		if kind == "ED" {
			h := newBlake2b()
			h.Write(body)
			body = h.sum()
		}
		one := ed25519.Sign(private, body)
		all := ed25519.Sign(private, append(bytes.Clone(one), "file:tool"...))
		return []byte("untrusted comment: by a test\n" + b64(append(append([]byte(kind), number...), one...)) + "\ntrusted comment: file:tool\n" + b64(all) + "\n")
	}}
}

func TestAReleaseSignedByItsMaker(t *testing.T) {
	good := tarOf(t, "tool", saysVersion("1.2.4"))
	mini, other := newMinisigner(t), newMinisigner(t)
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&private.PublicKey)
	inPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	sum := sha256.Sum256(good)
	raw, _ := ecdsa.SignASN1(rand.Reader, private, sum[:])
	text := base64.StdEncoding.EncodeToString(raw)
	spoiled := bytes.Replace(mini.sign("ED", good), []byte("file:tool"), []byte("file:fool"), 1)
	for _, c := range []struct {
		name, key string
		sig       []byte
		want      string // of what is said, or nothing when it is installed
	}{
		{"minisign", mini.key, mini.sign("ED", good), ""},
		{"minisign, the older kind", mini.key, mini.sign("Ed", good), ""},
		{"minisign, the key alone", lastOf(mini.key), mini.sign("ED", good), ""},
		{"minisign, over something else", mini.key, mini.sign("ED", []byte("other")), "the signature is not good"},
		{"minisign, its comment changed", mini.key, spoiled, "the signature is not good"},
		{"minisign, somebody else's key", mini.key, other.sign("ED", good), "the signature is not good"},
		{"minisign, no signature", mini.key, []byte("<html>\n"), "not one of minisign"},
		{"PEM", inPEM, []byte(text), ""},
		{"PEM, as it is", inPEM, raw, ""},
		{"PEM, a bundle", inPEM, []byte(`{"messageSignature":{"signature":"` + text + `"}}`), ""},
		{"PEM, an older bundle", inPEM, []byte(`{"base64Signature":"` + text + `"}`), ""},
		{"PEM, something else", inPEM, []byte("bm90aGluZw=="), "the signature is not good"},
		{"PEM, an empty bundle", inPEM, []byte("{}"), "the signature is not good"},
		{"no kind of key", "secret", []byte(text), "of no kind that is known"},
	} {
		m := newMaker(t)
		m.prog.File, m.prog.Sum = "tool_{version}_linux.tar.gz", ""
		m.prog.Key, m.prog.Sig = c.key, "tool_{version}_linux.tar.gz.sig"
		m.publish("v1.2.4", toolFile, good)
		m.publish("v1.2.4", toolFile+".sig", c.sig)
		_, _, apply := m.update(t)
		switch {
		case c.want == "" && (apply != nil || m.now(t) != "1.2.4"):
			t.Errorf("%s: %v, and it is at %s", c.name, apply, m.now(t))
		case c.want != "" && (apply == nil || !strings.Contains(apply.Error(), c.want) || m.now(t) != "1.2.3"):
			t.Errorf("%s: %v, want %q, and it is at %s", c.name, apply, c.want, m.now(t))
		}
	}
}

// Many makers sign the list of sums and not each file.
func TestTheSignedListOfSums(t *testing.T) {
	good := tarOf(t, "tool", saysVersion("1.2.4"))
	mini := newMinisigner(t)
	for _, c := range []struct{ name, signed, want string }{
		{"as published", "", ""},
		{"changed since", "another list", "the signature is not good"},
	} {
		m := newMaker(t)
		m.prog.File, m.prog.Key, m.prog.Sig = "tool_{version}_linux.tar.gz", mini.key, "checksums.txt.minisig"
		m.publish("v1.2.4", toolFile, good)
		m.sums("v1.2.4", toolFile, good)
		list := m.files["/team/tool/releases/download/v1.2.4/checksums.txt"]
		if c.signed != "" {
			list = []byte(c.signed)
		}
		m.publish("v1.2.4", "checksums.txt.minisig", mini.sign("ED", list))
		if _, _, apply := m.update(t); (apply == nil) != (c.want == "") || apply != nil && !strings.Contains(apply.Error(), c.want) {
			t.Errorf("%s: %v", c.name, apply)
		}
		m.now(t)
	}
}

// The real GnuPG, where the machine has one, with a key made for this.
func TestAReleaseSignedWithGnuPG(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil || gnupgTool() == "" {
		t.Skip("this machine has no GnuPG")
	}
	// The path of its socket has to be short, which the test's folder is not.
	home, err := os.MkdirTemp("", "pbk")
	if err != nil {
		t.Fatal(err)
	}
	gpg := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("gpg", append([]string{"--homedir", home, "--batch", "--yes", "--quiet", "--pinentry-mode", "loopback", "--passphrase", ""}, args...)...).Output()
		if err != nil {
			t.Fatalf("gpg %v: %v", args, err)
		}
		return string(out)
	}
	t.Cleanup(func() {
		exec.Command("gpgconf", "--homedir", home, "--kill", "all").Run()
		os.RemoveAll(home)
	})
	good := tarOf(t, "tool", saysVersion("1.2.4"))
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, good, 0o600)
	gpg("--quick-generate-key", "maker@example.com", "ed25519", "sign", "never")
	gpg("--quick-generate-key", "other@example.com", "ed25519", "sign", "never")
	key, another := gpg("--armor", "--export", "maker@example.com"), gpg("--armor", "--export", "other@example.com")
	inText := gpg("--armor", "--local-user", "maker@example.com", "--output", "-", "--detach-sign", file)
	plain := gpg("--local-user", "maker@example.com", "--output", "-", "--detach-sign", file)
	for _, c := range []struct {
		name, key, sig, want string
		body                 []byte
	}{
		{"in text", key, inText, "", good},
		{"as it is", key, plain, "", good},
		{"another file", key, inText, "the signature is not good", []byte("other")},
		{"another key", another, inText, "signed with another key", good},
		{"half a key", key[:len(key)/2], inText, "not whole", good},
	} {
		os.WriteFile(file, c.body, 0o600)
		err := signedByKey(context.Background(), hostos.Local{}, c.key, []byte(c.sig), file)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if err := gnupgSays("[GNUPG:] EXPKEYSIG 1 a\n[GNUPG:] VALIDSIG 2\n", nil); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("an expired key: %v", err)
	}
	if err := gnupgSays("[GNUPG:] REVKEYSIG 1 a\n[GNUPG:] VALIDSIG 2\n", nil); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Errorf("a revoked key: %v", err)
	}
	if err := gnupgSays("gpgv: Good signature\n", nil); err == nil {
		t.Error("a line for people was taken for one for programs")
	}
}

func TestWhichFileASignatureIsOver(t *testing.T) {
	for _, c := range []struct {
		sig, sums string
		want      bool
	}{
		{"checksums.txt.sig", "checksums.txt", true}, {"SHA256SUMS.asc", "SHA256SUMS", true},
		{"tool.tar.gz.sig", "checksums.txt", false}, {"tool.tar.gz.sig", "", false}, {".sig", "", false},
	} {
		if got := signsSums(c.sig, c.sums); got != c.want {
			t.Errorf("%s beside %s: %v", c.sig, c.sums, got)
		}
	}
}

// What minisign's own author published, checked with the key on minisign's
// page. PATCHBREECH_LIVE_MINISIGN names the folder it was fetched into.
func TestLiveMinisign(t *testing.T) {
	dir := os.Getenv("PATCHBREECH_LIVE_MINISIGN")
	if dir == "" {
		t.Skip("PATCHBREECH_LIVE_MINISIGN names no folder with a signed release")
	}
	signed, _ := filepath.Glob(filepath.Join(dir, "*.minisig"))
	if len(signed) == 0 {
		t.Fatal("the folder has none")
	}
	for _, at := range signed {
		sig, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		if err := signedByKey(context.Background(), hostos.Local{}, "RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3", sig, strings.TrimSuffix(at, ".minisig")); err != nil {
			t.Errorf("%s: %v", at, err)
		}
	}
}
