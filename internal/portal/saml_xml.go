// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// What SAML needs of XML, and no more: a document read into a tree that
// keeps every prefix as it was written, Exclusive XML Canonicalization of
// a part of it (RFC 3741, by the method of its section 3.1, over Canonical
// XML, RFC 3076), and the check of an enveloped XML signature as SAML
// constrains one (SAML Core 2.0, section 5.4).
//
// It is strict where XML is generous, because every freedom here has been
// a way to have one document signed and another one read: a document with
// a DOCTYPE, a processing instruction or an encoding other than UTF-8 is
// refused, an ID that two elements carry is refused, and what is read out
// of a signed element is read from the very element whose digest was
// checked, never looked for a second time.

const (
	nsDSig         = "http://www.w3.org/2000/09/xmldsig#"
	algExcC14N     = "http://www.w3.org/2001/10/xml-exc-c14n#"
	algEnveloped   = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algRSASHA256   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	algDigestSHA2  = "http://www.w3.org/2001/04/xmlenc#sha256"
	xmlMostBytes   = 512 << 10
	xmlMostDepth   = 64
	xmlMostElement = 20000
)

// xmlAttr is an attribute that is not a namespace declaration.
type xmlAttr struct{ Prefix, Local, Value string }

// xmlNode is one element. Kids holds its content in order: a *xmlNode for
// an element and a string for text.
type xmlNode struct {
	Prefix, Local string
	Attrs         []xmlAttr
	// Declared are the namespaces the element itself declares, by prefix;
	// the default namespace is under the empty prefix.
	Declared map[string]string
	Kids     []any
	Parent   *xmlNode
}

// parseXML reads a document into a tree.
func parseXML(doc []byte) (*xmlNode, error) { return parseXMLIn(doc, nil) }

// parseXMLIn reads a document that stands inside an element of another, as
// what was decrypted does: the prefixes declared around it hold in it.
func parseXMLIn(doc []byte, parent *xmlNode) (*xmlNode, error) {
	if len(doc) > xmlMostBytes {
		return nil, errors.New("the document is larger than any sign-in answer")
	}
	d := xml.NewDecoder(bytes.NewReader(doc))
	d.Strict = true
	var root, at *xmlNode
	depth, elements := 0, 0
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("the document is not well-formed XML")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if root != nil && at == nil {
				return nil, errors.New("the document has more than one root element")
			}
			depth++
			elements++
			if depth > xmlMostDepth || elements > xmlMostElement {
				return nil, errors.New("the document is deeper or longer than any sign-in answer")
			}
			n := &xmlNode{Prefix: t.Name.Space, Local: t.Name.Local, Declared: map[string]string{}, Parent: at}
			seen := map[string]bool{}
			for _, a := range t.Attr {
				switch {
				case a.Name.Space == "" && a.Name.Local == "xmlns":
					n.Declared[""] = a.Value
				case a.Name.Space == "xmlns":
					if a.Value == "" || a.Name.Local == "xmlns" {
						return nil, errors.New("the document declares a namespace that cannot be")
					}
					n.Declared[a.Name.Local] = a.Value
				default:
					if seen[a.Name.Space+":"+a.Name.Local] {
						return nil, errors.New("the document gives an element the same attribute twice")
					}
					seen[a.Name.Space+":"+a.Name.Local] = true
					n.Attrs = append(n.Attrs, xmlAttr{a.Name.Space, a.Name.Local, a.Value})
				}
			}
			if at == nil {
				root = n
			} else {
				at.Kids = append(at.Kids, n)
			}
			at = n
		case xml.EndElement:
			if at == nil || at.Prefix != t.Name.Space || at.Local != t.Name.Local {
				return nil, errors.New("the document is not well-formed XML")
			}
			at = at.Parent
			depth--
		case xml.CharData:
			if at != nil {
				// Text a comment divides is one text all the same.
				if last := len(at.Kids) - 1; last >= 0 {
					if s, ok := at.Kids[last].(string); ok {
						at.Kids[last] = s + string(t)
						continue
					}
				}
				at.Kids = append(at.Kids, string(t))
			} else if strings.TrimSpace(string(t)) != "" {
				return nil, errors.New("the document is not well-formed XML")
			}
		case xml.Comment:
			// Left out, as canonical form without comments leaves it out.
		case xml.ProcInst:
			if t.Target != "xml" || root != nil {
				return nil, errors.New("the document holds a processing instruction, which no sign-in answer needs")
			}
			if enc := procInstEncoding(string(t.Inst)); enc != "" && !strings.EqualFold(enc, "utf-8") {
				return nil, errors.New("the document is not in UTF-8")
			}
		default:
			return nil, errors.New("the document holds a DOCTYPE or another declaration, which no sign-in answer needs")
		}
	}
	if root == nil || at != nil {
		return nil, errors.New("the document is not well-formed XML")
	}
	// Every prefix that is used is declared.
	var check func(n *xmlNode) error
	check = func(n *xmlNode) error {
		if n.Prefix != "" && n.uri(n.Prefix) == "" {
			return errors.New("the document uses a namespace prefix it does not declare")
		}
		for _, a := range n.Attrs {
			if a.Prefix != "" && a.Prefix != "xml" && n.uri(a.Prefix) == "" {
				return errors.New("the document uses a namespace prefix it does not declare")
			}
		}
		for _, k := range n.Kids {
			if c, ok := k.(*xmlNode); ok {
				if err := check(c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	root.Parent = parent
	return root, check(root)
}

// procInstEncoding is the encoding an XML declaration names, if any.
func procInstEncoding(inst string) string {
	_, after, ok := strings.Cut(inst, "encoding=")
	if !ok || len(after) < 2 {
		return ""
	}
	end := strings.IndexByte(after[1:], after[0])
	if end < 0 {
		return ""
	}
	return after[1 : 1+end]
}

// uri is the namespace a prefix stands for at an element; the empty
// prefix is the default namespace. Nothing is no namespace.
func (n *xmlNode) uri(prefix string) string {
	for at := n; at != nil; at = at.Parent {
		if v, ok := at.Declared[prefix]; ok {
			return v
		}
	}
	return ""
}

// is says whether an element has a name in a namespace.
func (n *xmlNode) is(space, local string) bool {
	return n != nil && n.Local == local && n.uri(n.Prefix) == space
}

// attr is an attribute that is in no namespace, as SAML's all are.
func (n *xmlNode) attr(local string) string {
	for _, a := range n.Attrs {
		if a.Prefix == "" && a.Local == local {
			return a.Value
		}
	}
	return ""
}

// children are an element's own child elements with a name.
func (n *xmlNode) children(space, local string) []*xmlNode {
	var out []*xmlNode
	for _, k := range n.Kids {
		if c, ok := k.(*xmlNode); ok && c.is(space, local) {
			out = append(out, c)
		}
	}
	return out
}

// only is an element's one child with a name: nothing when there is none,
// and an error when there are several, so that nobody reads the first of
// two and somebody else the second.
func (n *xmlNode) only(space, local string) (*xmlNode, error) {
	switch found := n.children(space, local); len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	return nil, fmt.Errorf("the document has more than one %s where one is meant", local)
}

// text is everything an element says, all of its text together, with the
// space around it removed. An element that holds another element has no
// text of its own to be trusted.
func (n *xmlNode) text() string {
	var b strings.Builder
	for _, k := range n.Kids {
		s, ok := k.(string)
		if !ok {
			return ""
		}
		b.WriteString(s)
	}
	return strings.TrimSpace(b.String())
}

// walk visits an element and everything under it.
func (n *xmlNode) walk(visit func(*xmlNode)) {
	visit(n)
	for _, k := range n.Kids {
		if c, ok := k.(*xmlNode); ok {
			c.walk(visit)
		}
	}
}

var (
	xmlTextEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")
	xmlAttrEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", "\"", "&quot;", "\t", "&#x9;", "\n", "&#xA;", "\r", "&#xD;")
)

// canonical is an element in exclusive canonical form, without comments.
// leave is an element under it to leave out, which is how a signature
// inside what it signs is set aside; inclusive are the prefixes an
// InclusiveNamespaces list names, "#default" for the default namespace.
func (n *xmlNode) canonical(leave *xmlNode, inclusive []string) []byte {
	var b bytes.Buffer
	n.writeCanonical(&b, map[string]string{}, leave, inclusive)
	return b.Bytes()
}

func (n *xmlNode) writeCanonical(b *bytes.Buffer, rendered map[string]string, leave *xmlNode, inclusive []string) {
	name := n.Local
	if n.Prefix != "" {
		name = n.Prefix + ":" + n.Local
	}
	// The namespaces this element visibly uses: its own, and those of its
	// attributes. An attribute with no prefix is in no namespace.
	used := map[string]bool{n.Prefix: true}
	for _, a := range n.Attrs {
		if a.Prefix != "" && a.Prefix != "xml" {
			used[a.Prefix] = true
		}
	}
	for _, p := range inclusive {
		if p == "#default" {
			p = ""
		}
		// One that is named and not in scope here has nothing to render.
		if p == "" || n.uri(p) != "" {
			used[p] = true
		}
	}
	prefixes := make([]string, 0, len(used))
	for p := range used {
		prefixes = append(prefixes, p)
	}
	sort.Strings(prefixes)
	mine := map[string]string{}
	for k, v := range rendered {
		mine[k] = v
	}
	b.WriteString("<" + name)
	for _, p := range prefixes {
		value := n.uri(p)
		if was, ok := mine[p]; ok && was == value || !ok && value == "" {
			continue
		}
		mine[p] = value
		if p == "" {
			b.WriteString(` xmlns="` + xmlAttrEscape.Replace(value) + `"`)
		} else {
			b.WriteString(" xmlns:" + p + `="` + xmlAttrEscape.Replace(value) + `"`)
		}
	}
	attrs := append([]xmlAttr(nil), n.Attrs...)
	space := func(a xmlAttr) string {
		switch a.Prefix {
		case "":
			return ""
		case "xml":
			return "http://www.w3.org/XML/1998/namespace"
		}
		return n.uri(a.Prefix)
	}
	sort.SliceStable(attrs, func(i, j int) bool {
		if si, sj := space(attrs[i]), space(attrs[j]); si != sj {
			return si < sj
		}
		return attrs[i].Local < attrs[j].Local
	})
	for _, a := range attrs {
		an := a.Local
		if a.Prefix != "" {
			an = a.Prefix + ":" + a.Local
		}
		b.WriteString(" " + an + `="` + xmlAttrEscape.Replace(a.Value) + `"`)
	}
	b.WriteString(">")
	for _, k := range n.Kids {
		switch c := k.(type) {
		case string:
			b.WriteString(xmlTextEscape.Replace(c))
		case *xmlNode:
			if c != leave {
				c.writeCanonical(b, mine, leave, inclusive)
			}
		}
	}
	b.WriteString("</" + name + ">")
}

// inclusivePrefixes are the prefixes an exclusive canonicalization is told
// to treat as the older canonical form does, from the InclusiveNamespaces
// element under the element that names the algorithm.
func inclusivePrefixes(method *xmlNode) []string {
	for _, c := range method.children(algExcC14N, "InclusiveNamespaces") {
		return strings.Fields(c.attr("PrefixList"))
	}
	return nil
}

// signedBy checks the signature an element carries over itself, as SAML
// constrains one, against the keys the provider publishes, and says
// whether the element is signed at all. An element with no signature of
// its own is not an error: something that holds it may be signed instead.
//
// root is the whole document, in which the element's ID has to be the only
// one of its value. Nothing in the signature's own KeyInfo is believed.
func (n *xmlNode) signedBy(root *xmlNode, keys []*rsa.PublicKey) (bool, error) {
	sig, err := n.only(nsDSig, "Signature")
	if sig == nil || err != nil {
		return false, err
	}
	bad := func(why string) (bool, error) { return false, errors.New("the signature " + why) }
	one := func(of *xmlNode, local string) *xmlNode {
		if of == nil {
			return nil
		}
		found, err := of.only(nsDSig, local)
		if err != nil {
			return nil
		}
		return found
	}
	info := one(sig, "SignedInfo")
	how, method, value := one(info, "CanonicalizationMethod"), one(info, "SignatureMethod"), one(sig, "SignatureValue")
	if info == nil || how == nil || method == nil || value == nil {
		return bad("is not whole")
	}
	if how.attr("Algorithm") != algExcC14N {
		return bad("is canonicalized in a way the portal does not take: it takes exclusive canonicalization without comments")
	}
	if method.attr("Algorithm") != algRSASHA256 {
		return bad("is made with " + text.Clip(method.attr("Algorithm"), 80) + ", and the portal takes RSA with SHA-256 alone: set the provider to sign with RSA-SHA256")
	}
	refs := info.children(nsDSig, "Reference")
	id := n.attr("ID")
	if len(refs) != 1 || id == "" || refs[0].attr("URI") != "#"+id {
		return bad("does not sign the element that carries it")
	}
	same := 0
	root.walk(func(e *xmlNode) {
		if e.attr("ID") == id {
			same++
		}
	})
	if same != 1 {
		return bad("signs an ID that more than one element carries")
	}
	ref := refs[0]
	var inclusive []string
	if transforms := one(ref, "Transforms"); transforms != nil {
		for _, k := range transforms.Kids {
			t, ok := k.(*xmlNode)
			if !ok {
				continue
			}
			switch {
			case !t.is(nsDSig, "Transform"):
				return bad("is not whole")
			case t.attr("Algorithm") == algEnveloped:
			case t.attr("Algorithm") == algExcC14N:
				inclusive = inclusivePrefixes(t)
			default:
				// Any other could leave part of the element unsigned.
				return bad("transforms what it signs in a way the portal does not take")
			}
		}
	}
	digest := one(ref, "DigestMethod")
	if digest == nil || digest.attr("Algorithm") != algDigestSHA2 {
		return bad("digests with something other than SHA-256, which is all the portal takes: set the provider's digest to SHA256")
	}
	want, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(textOf(one(ref, "DigestValue"))), ""))
	if err != nil || len(want) != sha256.Size {
		return bad("is not whole")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value.text()), ""))
	if err != nil {
		return bad("is not whole")
	}
	signed := sha256.Sum256(info.canonical(nil, inclusivePrefixes(how)))
	good := false
	for _, k := range keys {
		good = good || rsa.VerifyPKCS1v15(k, crypto.SHA256, signed[:], signature) == nil
	}
	if !good {
		return bad("was not made with a key the provider publishes")
	}
	got := sha256.Sum256(n.canonical(sig, inclusive))
	if subtle.ConstantTimeCompare(got[:], want) != 1 {
		return bad("is of something other than the element that carries it")
	}
	return true, nil
}

// textOf is an element's text, or nothing for an element that is not there.
func textOf(n *xmlNode) string {
	if n == nil {
		return ""
	}
	return n.text()
}
