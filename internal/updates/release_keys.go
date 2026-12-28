// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// What a maker signs with a key of its own.
//
// A published sum says that a file arrived whole. It does not say who wrote
// the sum: whoever can change a release page can change both. A signature
// does, when the maker's key was not taken from the same page. Three kinds
// are read, told apart by how the key is written: that of minisign, a key in
// PEM as cosign and openssl write one, and one of GnuPG. A fourth names who
// signs and no key (release_sigstore.go).

// keyKind names the kind of a key, or nothing.
func keyKind(key string) string {
	switch {
	case strings.Contains(key, "-----BEGIN PGP PUBLIC KEY BLOCK-----"):
		return "gnupg"
	case strings.Contains(key, "-----BEGIN PUBLIC KEY-----"):
		return "pem"
	}
	if _, _, err := minisignKey(key); err == nil {
		return "minisign"
	}
	if _, ok := sigstoreKey(key); ok {
		return "sigstore"
	}
	return ""
}

// lastOf is the last line that holds anything: a key and a signature of
// minisign may have a comment above them.
func lastOf(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// minisignKey reads "Ed", eight bytes that number the key, and the key.
func minisignKey(key string) (number []byte, public ed25519.PublicKey, err error) {
	b, err := base64.StdEncoding.DecodeString(lastOf(key))
	if err != nil || len(b) != 2+8+ed25519.PublicKeySize || string(b[:2]) != "Ed" {
		return nil, nil, errors.New("this is no key of minisign")
	}
	return b[2:10], b[10:], nil
}

var errNotSigned = errors.New("the signature is not good: the file is not what the maker signed with that key, so nothing was installed")

// signedMost is the largest file read whole, which the older kinds of
// signature need.
const signedMost = 256 << 20

func wholeFile(file string) ([]byte, error) {
	if at, err := os.Stat(file); err != nil {
		return nil, err
	} else if at.Size() > signedMost {
		return nil, errors.New("the file is too large for this older kind of signature, so nothing was installed")
	}
	return os.ReadFile(file)
}

// minisigned holds a file to a signature of minisign, as its maker describes
// the format: a line of comment, the signature, a comment that is signed as
// well, and the signature over both.
func minisigned(key, sig, file string) error {
	number, public, err := minisignKey(key)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(sig), "\r", ""), "\n")
	bad := errors.New("the signature is not one of minisign, so nothing was installed")
	if len(lines) != 4 {
		return bad
	}
	one, err1 := base64.StdEncoding.DecodeString(lines[1])
	all, err2 := base64.StdEncoding.DecodeString(lines[3])
	comment, is := strings.CutPrefix(lines[2], "trusted comment: ")
	if err1 != nil || err2 != nil || !is || len(one) != 2+8+ed25519.SignatureSize || len(all) != ed25519.SignatureSize {
		return bad
	}
	if !bytes.Equal(one[2:10], number) {
		return errors.New("the file is signed with another key, so nothing was installed")
	}
	var message []byte
	switch string(one[:2]) {
	case "ED":
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		h := newBlake2b()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		message = h.sum()
	case "Ed":
		if message, err = wholeFile(file); err != nil {
			return err
		}
	default:
		return bad
	}
	if !ed25519.Verify(public, message, one[10:]) || !ed25519.Verify(public, append(bytes.Clone(one[10:]), comment...), all) {
		return errNotSigned
	}
	return nil
}

// pemSigned holds a file to a signature made with the key in PEM. The
// signature is in base64 or as it is, or in the bundle cosign writes.
func pemSigned(key string, sig []byte, file string) error {
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return errors.New("the key cannot be read, so nothing was installed")
	}
	public, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return errors.New("the key cannot be read, so nothing was installed: " + err.Error())
	}
	if trimmed := bytes.TrimSpace(sig); bytes.HasPrefix(trimmed, []byte("{")) {
		var bundle struct {
			Old string `json:"base64Signature"`
			New struct {
				Signature string `json:"signature"`
			} `json:"messageSignature"`
		}
		if err := json.Unmarshal(trimmed, &bundle); err != nil {
			return errors.New("the signature cannot be read, so nothing was installed")
		}
		sig = []byte(bundle.New.Signature + bundle.Old)
	}
	if plain, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(sig)), "")); err == nil {
		sig = plain
	}
	if k, is := public.(ed25519.PublicKey); is {
		body, err := wholeFile(file)
		if err != nil {
			return err
		}
		if !ed25519.Verify(k, body, sig) {
			return errNotSigned
		}
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	good := false
	switch k := public.(type) {
	case *ecdsa.PublicKey:
		good = ecdsa.VerifyASN1(k, h.Sum(nil), sig)
	case *rsa.PublicKey:
		good = rsa.VerifyPKCS1v15(k, crypto.SHA256, h.Sum(nil), sig) == nil
	default:
		return errors.New("a key of this kind is not known here, so nothing was installed")
	}
	if !good {
		return errNotSigned
	}
	return nil
}

// gnupgTool is the program of GnuPG that checks a signature. Git for Windows
// brings one along.
var gnupgTool = func() string {
	for _, name := range []string{"gpgv", "gpg", "gpg2"} {
		if at, err := exec.LookPath(name); err == nil {
			return at
		}
	}
	if runtime.GOOS == "windows" {
		at := filepath.Join(os.Getenv("ProgramFiles"), "Git", "usr", "bin", "gpgv.exe")
		if _, err := os.Stat(at); err == nil {
			return at
		}
	}
	return ""
}

// dearmor is the bytes of a key block. The sum at its end is not looked at:
// a key that was cut short does not check anything.
func dearmor(block string) ([]byte, error) {
	_, rest, _ := strings.Cut(strings.ReplaceAll(block, "\r", ""), "-----BEGIN PGP PUBLIC KEY BLOCK-----\n")
	rest, _, ended := strings.Cut(rest, "-----END PGP PUBLIC KEY BLOCK-----")
	if _, body, headed := strings.Cut(rest, "\n\n"); headed {
		rest = body
	}
	var b strings.Builder
	for _, line := range strings.Split(rest, "\n") {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "=") {
			b.WriteString(line)
		}
	}
	key, err := base64.StdEncoding.DecodeString(b.String())
	if err != nil || !ended || len(key) == 0 {
		return nil, errors.New("the key of GnuPG is not whole, so nothing was installed")
	}
	return key, nil
}

// gnupgSigned has GnuPG check the signature, against that one key and none
// the machine has.
func gnupgSigned(ctx context.Context, x hostos.Executor, key string, sig []byte, file string) error {
	tool := gnupgTool()
	if tool == "" {
		return errors.New("GnuPG is not installed on this machine, and the file is signed with it, so nothing was installed")
	}
	public, err := dearmor(key)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "patchbreech-key-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	ring, mark := filepath.Join(work, "key.gpg"), filepath.Join(work, "file.sig")
	if err := errors.Join(os.WriteFile(ring, public, 0o600), os.WriteFile(mark, sig, 0o600)); err != nil {
		return err
	}
	args := []string{"--homedir", gnupgPath(tool, work), "--status-fd", "1", "--keyring", filepath.Base(ring)}
	if !strings.HasPrefix(filepath.Base(tool), "gpgv") {
		args = append(args, "--batch", "--no-default-keyring", "--trust-model", "always", "--verify")
	}
	out, err := x.Run(ctx, tool, append(args, gnupgPath(tool, mark), gnupgPath(tool, file))...)
	return gnupgSays(out, err)
}

// gnupgPath writes a path as this GnuPG reads it. The one of Git for Windows
// is a program of Unix there: C:/a is to it a folder named C: where it was
// started, and the drive is /c/a.
func gnupgPath(tool, name string) string {
	name = filepath.ToSlash(name)
	if len(name) > 2 && name[1] == ':' && strings.Contains(strings.ToLower(strings.ReplaceAll(tool, `\`, "/")), "/usr/bin/") {
		return "/" + strings.ToLower(name[:1]) + name[2:]
	}
	return name
}

// gnupgSays reads the lines GnuPG writes for programs. Only a good signature
// by a key that is neither expired nor revoked counts.
func gnupgSays(out string, err error) error {
	said := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if words := strings.Fields(line); len(words) > 1 && words[0] == "[GNUPG:]" {
			said[words[1]] = true
		}
	}
	switch {
	case said["BADSIG"]:
		return errNotSigned
	case said["REVKEYSIG"], said["KEYREVOKED"]:
		return errors.New("the maker's key was revoked, so nothing was installed")
	case said["EXPKEYSIG"], said["EXPSIG"]:
		return errors.New("the maker's key or the signature has expired, so nothing was installed")
	case said["NO_PUBKEY"]:
		return errors.New("the file is signed with another key, so nothing was installed")
	case err == nil && said["GOODSIG"] && said["VALIDSIG"]:
		return nil
	case err != nil:
		return errors.New("GnuPG could not check the signature, so nothing was installed: " + err.Error())
	}
	return errors.New("GnuPG does not call the signature good, so nothing was installed")
}

// signedByKey reports, as nothing, that a file is what the owner of a key
// signed.
func signedByKey(ctx context.Context, x hostos.Executor, key string, sig []byte, file string) error {
	switch keyKind(key) {
	case "minisign":
		return minisigned(key, string(sig), file)
	case "pem":
		return pemSigned(key, sig, file)
	case "gnupg":
		return gnupgSigned(ctx, x, key, sig, file)
	case "sigstore":
		who, _ := sigstoreKey(key)
		return sigstoreSigned(who, sigstoreText(sig), file)
	}
	return errors.New("the key is of no kind that is known here, so nothing was installed")
}

// signsSums reports whether a signature is over the published sums and not
// over the file itself, which is how many makers do it: checksums.txt and
// checksums.txt.sig.
func signsSums(sig, sums string) bool {
	for _, end := range []string{".asc", ".sig", ".gpg", ".sign", ".minisig", ".sigstore.json", ".bundle", ".pem.sig"} {
		if sums != "" && (sig == sums+end || sig == strings.TrimSuffix(sums, ".txt")+end) {
			return true
		}
	}
	return false
}
