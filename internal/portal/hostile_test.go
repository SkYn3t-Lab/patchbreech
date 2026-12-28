// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"crypto/rsa"
	"encoding/json"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// FuzzSignInXML gives the reader of a sign-in answer whatever a browser may
// bring. What is read has to say the same when it is written out and read
// again: a document that two readers take differently is how a signature over
// one thing is made to cover another.
func FuzzSignInXML(f *testing.F) {
	for _, seed := range []string{
		"", "<a/>", `<a xmlns="u" xmlns:b="v" b:c="d" ID="1">t<b:e/>&amp;&#13;</a>`, `<a><!-- c --><b>x<!-- y -->z</b></a>`, `<a>` + "\r\n\t" + `</a>`,
		`<!DOCTYPE a [<!ENTITY b "c">]><a>&b;</a>`, `<?xml version="1.0" encoding="UTF-16"?><a/>`, `<a xmlns:a="" a:b="c"/>`, `<a b="1" b="2"/>`, `<a:b xmlns:a="u"></a:b>`,
		`<s:Response xmlns:s="urn:oasis:names:tc:SAML:2.0:protocol" ID="r"><ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:SignedInfo/></ds:Signature></s:Response>`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, doc []byte) {
		n, err := parseXML(doc)
		if err != nil {
			return
		}
		once := n.canonical(nil, nil)
		again, err := parseXML(once)
		if err != nil {
			t.Fatalf("%q is written out as %q, which is not read: %v", doc, once, err)
		}
		if twice := again.canonical(nil, nil); !bytes.Equal(once, twice) {
			t.Fatalf("%q reads as %q and then as %q", doc, once, twice)
		}
		n.walk(func(at *xmlNode) {
			at.text()
			if good, _ := at.signedBy(n, []*rsa.PublicKey{}); good {
				t.Fatalf("%q is signed by nobody and was taken for signed", doc)
			}
		})
	})
}

// FuzzReport gives the portal an agent's report with anything in it.
func FuzzReport(f *testing.F) {
	f.Add([]byte(`{"hostname":"a","updates":[{"provider":"apt","name":"b","target":"1"}],"asset":{"system":"x"}}`))
	f.Add([]byte("{\"hostname\":\"\\u0000\",\"updates\":null}"))
	f.Add([]byte(`{"updates":[{},{},null]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		clean := pgCleanJSON(raw)
		if json.Valid(raw) && !json.Valid(clean) {
			t.Fatalf("%q was made into %q, which is no JSON", raw, clean)
		}
		if bytes.IndexByte(clean, 0) >= 0 && json.Valid(clean) {
			t.Fatalf("%q still holds a zero", clean)
		}
		var r model.Report
		if json.Unmarshal(clean, &r) != nil {
			return
		}
		if back, err := json.Marshal(r); err != nil || !json.Valid(back) {
			t.Fatalf("%q cannot be kept: %v", raw, err)
		}
	})
}
