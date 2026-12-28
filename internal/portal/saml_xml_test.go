// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// The portal's exclusive canonicalization is held to another program's:
// testdata/c14n-vectors.json is what libxml2 makes of each document's
// element (tools/c14n-vectors.py wrote it).
func TestCanonicalFormIsLibxml2s(t *testing.T) {
	b, err := os.ReadFile("testdata/c14n-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct{ Name, Document, Element, Inclusive, Canonical string }
	if err := json.Unmarshal(b, &vectors); err != nil || len(vectors) < 15 {
		t.Fatalf("the vectors: %d %v", len(vectors), err)
	}
	for _, v := range vectors {
		root, err := parseXML([]byte(v.Document))
		if err != nil {
			t.Errorf("%s: %v", v.Name, err)
			continue
		}
		var el *xmlNode
		root.walk(func(n *xmlNode) {
			if n.Local == v.Element {
				el = n
			}
		})
		if got := string(el.canonical(nil, strings.Fields(v.Inclusive))); got != v.Canonical {
			t.Errorf("%s:\n got %s\nwant %s", v.Name, got, v.Canonical)
		}
	}
}

// signXML puts a signature into a document where it says <!--sign ID-->,
// over the element with that ID, as an identity provider would: enveloped,
// exclusive canonicalization, RSA with SHA-256. change, when given, alters
// the signature's own text before it goes in.
func signXML(t testing.TB, doc, id string, key *rsa.PrivateKey, change func(string) string) string {
	t.Helper()
	signed, err := signXMLDoc(doc, id, key, change)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// signXMLDoc is signXML for where there is no test to fail.
func signXMLDoc(doc, id string, key *rsa.PrivateKey, change func(string) string) (string, error) {
	root, err := parseXML([]byte(doc))
	if err != nil {
		return "", fmt.Errorf("the document to sign: %w", err)
	}
	var el *xmlNode
	root.walk(func(n *xmlNode) {
		if n.attr("ID") == id {
			el = n
		}
	})
	if el == nil {
		return "", fmt.Errorf("nothing carries the ID %s", id)
	}
	digest := sha256.Sum256(el.canonical(nil, nil))
	info := `<ds:CanonicalizationMethod Algorithm="` + algExcC14N + `"></ds:CanonicalizationMethod><ds:SignatureMethod Algorithm="` + algRSASHA256 + `"></ds:SignatureMethod>` +
		`<ds:Reference URI="#` + id + `"><ds:Transforms><ds:Transform Algorithm="` + algEnveloped + `"></ds:Transform><ds:Transform Algorithm="` + algExcC14N + `"></ds:Transform></ds:Transforms>` +
		`<ds:DigestMethod Algorithm="` + algDigestSHA2 + `"></ds:DigestMethod><ds:DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</ds:DigestValue></ds:Reference>`
	signed := sha256.Sum256([]byte(`<ds:SignedInfo xmlns:ds="` + nsDSig + `">` + info + `</ds:SignedInfo>`))
	value, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, signed[:])
	if err != nil {
		return "", err
	}
	sig := `<ds:Signature xmlns:ds="` + nsDSig + `"><ds:SignedInfo>` + info + `</ds:SignedInfo><ds:SignatureValue>` + base64.StdEncoding.EncodeToString(value) +
		`</ds:SignatureValue><ds:KeyInfo><ds:KeyName>whatever this says is not believed</ds:KeyName></ds:KeyInfo></ds:Signature>`
	if change != nil {
		sig = change(sig)
	}
	if !strings.Contains(doc, "<!--sign "+id+"-->") {
		return "", fmt.Errorf("the document has no place for the signature of %s", id)
	}
	return strings.Replace(doc, "<!--sign "+id+"-->", sig, 1), nil
}

// fakeOtherKey is a key the provider does not have.
var fakeOtherKey = sync.OnceValue(func() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
})

const signedSample = `<r:Response xmlns:r="urn:r" xmlns:a="urn:a" ID="_resp"><!--sign _resp--><a:Assertion ID="_one"><!--sign _one--><a:Subject><a:NameID>person-1</a:NameID></a:Subject></a:Assertion></r:Response>`

func signedNode(t *testing.T, doc, id string) (*xmlNode, *xmlNode) {
	t.Helper()
	root, err := parseXML([]byte(doc))
	if err != nil {
		t.Fatalf("reading the signed document: %v", err)
	}
	var el *xmlNode
	root.walk(func(n *xmlNode) {
		if n.attr("ID") == id && el == nil {
			el = n
		}
	})
	return root, el
}

func TestAnXMLSignatureIsChecked(t *testing.T) {
	key, other := fakeKey(), fakeOtherKey()
	keys := []*rsa.PublicKey{&key.PublicKey}

	good := signXML(t, signedSample, "_one", key, nil)
	root, el := signedNode(t, good, "_one")
	if ok, err := el.signedBy(root, keys); !ok || err != nil {
		t.Fatalf("a good signature: %v %v", ok, err)
	}
	// The provider may keep two keys while it moves from one to the other.
	if ok, err := el.signedBy(root, []*rsa.PublicKey{&other.PublicKey, &key.PublicKey}); !ok || err != nil {
		t.Errorf("a good signature, with the provider's other key listed first: %v %v", ok, err)
	}
	// An element with no signature of its own is said to be unsigned, and
	// that is not an error: what holds it may be signed.
	if ok, err := root.signedBy(root, keys); ok || err != nil {
		t.Errorf("an element with no signature: %v %v", ok, err)
	}
	// The response signed, and the assertion in it not: the response's
	// signature covers the assertion.
	whole := signXML(t, signedSample, "_resp", key, nil)
	root, el = signedNode(t, whole, "_resp")
	if ok, err := el.signedBy(root, keys); !ok || err != nil {
		t.Errorf("a signed response: %v %v", ok, err)
	}

	for name, c := range map[string]struct {
		doc  string
		says string
	}{
		"signed with a key the provider does not publish": {signXML(t, signedSample, "_one", other, nil), "not made with a key the provider publishes"},
		"what is signed was changed afterward":            {strings.Replace(good, "person-1", "person-2", 1), "something other than the element"},
		"an attribute was added afterward":                {strings.Replace(good, `<a:Assertion ID="_one">`, `<a:Assertion ID="_one" Version="9">`, 1), "something other than the element"},
		"a second element carries the signed ID": {strings.Replace(good, `</r:Response>`, `<a:Assertion ID="_one"><a:Subject><a:NameID>intruder</a:NameID></a:Subject></a:Assertion></r:Response>`, 1),
			"an ID that more than one element carries"},
		"the signature is of another element": {signXML(t, signedSample, "_one", key, func(s string) string { return strings.Replace(s, `URI="#_one"`, `URI="#_resp"`, 1) }),
			"does not sign the element that carries it"},
		"signed with SHA-1": {signXML(t, signedSample, "_one", key, func(s string) string {
			return strings.Replace(s, algRSASHA256, "http://www.w3.org/2000/09/xmldsig#rsa-sha1", 1)
		}), "takes RSA with SHA-256 alone"},
		"digested with SHA-1": {signXML(t, signedSample, "_one", key, func(s string) string {
			return strings.Replace(s, algDigestSHA2, "http://www.w3.org/2000/09/xmldsig#sha1", 1)
		}), "digests with something other than SHA-256"},
		"a transform that could leave part unsigned": {signXML(t, signedSample, "_one", key, func(s string) string {
			return strings.Replace(s, `<ds:Transforms>`, `<ds:Transforms><ds:Transform Algorithm="http://www.w3.org/TR/1999/REC-xpath-19991116"></ds:Transform>`, 1)
		}), "transforms what it signs"},
		"two references": {signXML(t, signedSample, "_one", key, func(s string) string {
			return strings.Replace(s, `</ds:Reference>`, `</ds:Reference><ds:Reference URI="#_resp"></ds:Reference>`, 1)
		}), "does not sign the element that carries it"},
		"canonicalized with comments": {signXML(t, signedSample, "_one", key, func(s string) string {
			return strings.Replace(s, `<ds:CanonicalizationMethod Algorithm="`+algExcC14N+`">`, `<ds:CanonicalizationMethod Algorithm="`+algExcC14N+`WithComments">`, 1)
		}), "canonicalized in a way the portal does not take"},
		"no signature value": {signXML(t, signedSample, "_one", key, func(s string) string {
			return s[:strings.Index(s, "<ds:SignatureValue>")] + s[strings.Index(s, "<ds:KeyInfo>"):]
		}), "is not whole"},
	} {
		root, el := signedNode(t, c.doc, "_one")
		ok, err := el.signedBy(root, keys)
		if ok || err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v %v, and it should say %q", name, ok, err, c.says)
		}
	}
	// Two signatures on one element: nobody can say which one counts.
	twice := strings.Replace(good, "<ds:Signature ", "<ds:Signature></ds:Signature><ds:Signature ", 1)
	twice = strings.Replace(twice, "<ds:Signature></ds:Signature>", `<ds:Signature xmlns:ds="`+nsDSig+`"></ds:Signature>`, 1)
	root, el = signedNode(t, twice, "_one")
	if ok, err := el.signedBy(root, keys); ok || err == nil {
		t.Errorf("two signatures on one element: %v %v", ok, err)
	}
}

func TestXMLThatNoSignInAnswerNeedsIsRefused(t *testing.T) {
	for name, doc := range map[string]string{
		"a DOCTYPE":                 `<!DOCTYPE a [<!ENTITY e "x">]><a>&e;</a>`,
		"a processing instruction":  `<a><?target data?></a>`,
		"another encoding":          `<?xml version="1.0" encoding="ISO-8859-1"?><a/>`,
		"two roots":                 `<a/><b/>`,
		"tags that do not match":    `<a><b></a></b>`,
		"an undeclared prefix":      `<p:a/>`,
		"an undeclared attribute":   `<a p:x="1"/>`,
		"the same attribute twice":  `<a x="1" x="2"/>`,
		"an element left open":      `<a><b>`,
		"text outside the root":     `<a/>text`,
		"an unknown entity":         `<a>&nothing;</a>`,
		"a prefix declared as none": `<a xmlns:p=""><p:b/></a>`,
	} {
		if _, err := parseXML([]byte(doc)); err == nil {
			t.Errorf("%s was read", name)
		}
	}
	if _, err := parseXML([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<a xmlns="urn:a"><!-- a comment --><b>x</b></a>` + "\n")); err != nil {
		t.Errorf("a plain document: %v", err)
	}
	// Text that a comment or a CDATA section divides is read as one text:
	// nobody reads the half before the comment.
	root, err := parseXML([]byte(`<a><b>person<!-- -->@<![CDATA[example]]>.com</b></a>`))
	if err != nil || root.children("", "b")[0].text() != "person@example.com" {
		t.Errorf("text divided by a comment: %v", err)
	}
	if _, err := root.only("", "b"); err != nil {
		t.Error(err)
	}
	two, _ := parseXML([]byte(`<a><b/><b/></a>`))
	if _, err := two.only("", "b"); err == nil {
		t.Error("two of an element where one is meant were taken")
	}
	deep := strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100)
	if _, err := parseXML([]byte(deep)); err == nil {
		t.Error("a document a hundred deep was read")
	}
}
