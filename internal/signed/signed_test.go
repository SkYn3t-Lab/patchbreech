// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package signed

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func signer(t testing.TB, fill byte) *Signer {
	t.Helper()
	s, err := NewSigner(bytes.Repeat([]byte{fill}, SecretSize))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const (
	sumA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sumB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	sums = sumA + "  patchbreech-linux-amd64\n" + sumB + "  patchbreech-windows-amd64.exe\n"
)

func TestAListSignedByItsMakerIsRead(t *testing.T) {
	s := signer(t, 1)
	text, err := s.Sign("26.12.11", sums)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := ParseKeys("# ours\n\n" + s.String() + "\n" + signer(t, 2).String() + "\n")
	if err != nil || len(keys) != 2 {
		t.Fatalf("%d keys, %v", len(keys), err)
	}
	l, err := Check(text, keys)
	if err != nil || l.Version != "26.12.11" || l.Key != s.ID || len(l.Sums) != 2 || l.Sums["patchbreech-windows-amd64.exe"] != sumB {
		t.Fatalf("%+v, %v", l, err)
	}
}

// Every byte of a list counts, and each of the two signatures by itself.
func TestAListThatWasChangedIsRefused(t *testing.T) {
	s, other := signer(t, 1), signer(t, 2)
	keys := []Key{s.Key}
	good, _ := s.Sign("26.12.11", sums)
	theirs, _ := other.Sign("26.12.11", sums)
	later, _ := s.Sign("26.12.12", sums)
	part := func(text []byte, n int) string {
		return strings.Fields(string(text[bytes.LastIndex(text, []byte("signed ")):]))[n]
	}
	swap := func(n int, with string) string { return strings.Replace(string(good), part(good, n), with, 1) }
	for name, c := range map[string]struct{ text, why string }{
		"no signature":           {"patchbreech 26.12.11\n" + sums, "is not signed"},
		"nothing":                {"", "is not signed"},
		"another file":           {strings.Replace(string(good), sumA, sumB, 1), "Ed25519 signature"},
		"another version":        {strings.Replace(string(good), "26.12.11", "26.12.12", 1), "Ed25519 signature"},
		"a line more":            {strings.Replace(string(good), "\nsigned ", "\n"+sumA+"  more\nsigned ", 1), "Ed25519 signature"},
		"somebody else's":        {string(theirs), "does not know"},
		"their hand, our name":   {strings.Replace(string(theirs), other.ID, s.ID, 1), "Ed25519 signature"},
		"one signature of ours":  {strings.Replace(strings.Replace(string(theirs), other.ID, s.ID, 1), part(theirs, 2), part(good, 2), 1), "ML-DSA signature"},
		"the other one of ours":  {strings.Replace(strings.Replace(string(theirs), other.ID, s.ID, 1), part(theirs, 3), part(good, 3), 1), "Ed25519 signature"},
		"of a later version":     {swap(3, part(later, 3)), "ML-DSA signature"},
		"a signature cut short":  {swap(3, base64.StdEncoding.EncodeToString([]byte("short"))), "ML-DSA signature"},
		"a signature left out":   {swap(3, ""), "cannot be read"},
		"no base64":              {swap(2, "%%%"), "cannot be read"},
		"something after it all": {string(good) + sumB + "  patchbreech-linux-amd64\n", "cannot be read"},
		"signed twice":           {string(good) + string(good[bytes.LastIndex(good, []byte("signed ")):]), "cannot be read"},
	} {
		if l, err := Check([]byte(c.text), keys); err == nil || l != nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %+v, %v", name, l, err)
		}
	}
	for i := range good[:bytes.LastIndex(good, []byte("signed "))] {
		text := bytes.Clone(good)
		text[i] ^= 1
		if l, err := Check(text, keys); err == nil {
			t.Fatalf("with byte %d changed it is taken: %+v", i, l)
		}
	}
}

func TestWhatIsNotSigned(t *testing.T) {
	s := signer(t, 1)
	for _, c := range [][2]string{{"26.12.11", ""}, {"", sums}, {"26.12.11\nx", sums}, {"26.12.11", sums + sums}, {"26.12.11", sumA + "  ../patchbreech"}, {"26.12.11", sumA + " *patchbreech"}, {"26.12.11", "abc  patchbreech"}} {
		if text, err := s.Sign(c[0], c[1]); err == nil {
			t.Errorf("signed %q", text)
		}
	}
	if _, err := NewSigner([]byte("short")); err == nil {
		t.Error("a short secret made a key")
	}
}

func TestTheMakersKeysAreRead(t *testing.T) {
	if keys := Makers(); len(keys) != 2 || keys[0].ID == keys[1].ID {
		t.Errorf("%d keys in the program, want the one in use and the one in reserve", len(keys))
	}
	key := signer(t, 1).String()
	for _, bad := range []string{"key", "key a b c", strings.Replace(key, "key ", "key 0", 1), key + "AAAA", "secret " + key} {
		if _, err := ParseKeys(bad); err == nil {
			t.Errorf("read %.40q as a key", bad)
		}
	}
}

func FuzzCheck(f *testing.F) {
	s := signer(f, 1)
	good, _ := s.Sign("26.12.11", sums)
	f.Add(good)
	f.Add([]byte("patchbreech 1.0\n" + sums + "signed " + s.ID + " AAAA AAAA\n"))
	keys := []Key{s.Key}
	f.Fuzz(func(t *testing.T, text []byte) {
		if l, err := Check(text, keys); err == nil && l.Version != "26.12.11" {
			t.Errorf("taken without having been signed: %q", text)
		}
	})
}
