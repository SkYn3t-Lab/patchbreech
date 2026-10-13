"""Writes cmd/patchbreech/testdata/c14n-vectors.json: documents, the
element of each to canonicalize, and its exclusive canonical form as
libxml2 gives it. A test holds the portal's own canonicalization to them."""
import json
import sys

import lxml.etree as E

cases = [
    # RFC 3741, section 2.2: the element lifted out of its context.
    ("rfc3741-2.2", '<n0:local xmlns:n0="foo:bar" xmlns:n3="ftp://example.org"><n1:elem2 xmlns:n1="http://example.net" xml:lang="en"><n3:stuff xmlns:n3="ftp://example.org"/></n1:elem2></n0:local>', "elem2", ""),
    ("default-namespace-inherited", '<a xmlns="urn:one"><b ID="x"><c attr="1"/></b></a>', "b", ""),
    ("default-namespace-undeclared-inside", '<a xmlns="urn:one"><b><c xmlns=""><d/></c></b></a>', "b", ""),
    ("prefix-declared-above-used-below", '<p:a xmlns:p="urn:p" xmlns:q="urn:q" xmlns:r="urn:r"><p:b><q:c r:x="1" y="2"/></p:b></p:a>', "b", ""),
    ("prefix-redeclared-same", '<p:a xmlns:p="urn:p"><p:b xmlns:p="urn:p"><p:c xmlns:p="urn:p"/></p:b></p:a>', "b", ""),
    ("prefix-redeclared-other", '<p:a xmlns:p="urn:p"><p:b><p:c xmlns:p="urn:other"><p:d/></p:c><p:e/></p:b></p:a>', "b", ""),
    ("attribute-order", '<a xmlns:z="urn:a" xmlns:y="urn:b"><b y:b="1" z:b="2" b="3" a="4" y:a="5" xml:lang="en" z:a="6"/></a>', "b", ""),
    ("escaping", '<a><b t="a&amp;b&lt;c&gt;d&quot;e&#9;f&#10;g&#13;h">x&amp;y&lt;z&gt;w&#13;v "q" \'s\'</b></a>', "b", ""),
    ("cdata-and-comment", "<a><b>one<![CDATA[<two> & ]]>three<!-- gone -->four</b></a>", "b", ""),
    ("empty-and-whitespace", '<a>\n  <b  x = "1"   >\n    <c/>\n    <d></d>\n  </b>\n</a>', "b", ""),
    ("inclusive-list", '<p:a xmlns:p="urn:p" xmlns:q="urn:q" xmlns:xs="urn:xs" xmlns="urn:d"><p:b><q:c t="xs:string"/></p:b></p:a>', "b", "xs"),
    ("inclusive-not-in-scope", '<p:a xmlns:p="urn:p"><p:b><p:c/></p:b></p:a>', "b", "xs xsi"),
    ("unprefixed-attribute-under-default", '<a xmlns="urn:d"><b ID="_1" Version="2.0"><c Format="urn:f">v</c></b></a>', "b", ""),
    ("saml-like", '<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ID="_r"><saml:Assertion ID="_a" Version="2.0" IssueInstant="2026-01-01T00:00:00Z"><saml:Issuer>https://idp.example/</saml:Issuer><saml:Subject><saml:NameID Format="urn:oasis:names:tc:SAML:2.0:nameid-format:persistent">abc</saml:NameID></saml:Subject><saml:AttributeStatement><saml:Attribute Name="n"><saml:AttributeValue xsi:type="xs:string">v</saml:AttributeValue></saml:Attribute></saml:AttributeStatement></saml:Assertion></samlp:Response>', "Assertion", "xs"),
    ("unicode", '<a><b t="é中">ü € &#x1F600;</b></a>', "b", ""),
]
out = []
for name, doc, local, inclusive in cases:
    root = E.fromstring(doc.encode())
    found = [e for e in root.iter() if isinstance(e.tag, str) and E.QName(e).localname == local]
    assert len(found) == 1, name
    form = E.tostring(found[0], method="c14n", exclusive=True, with_comments=False, inclusive_ns_prefixes=inclusive.split() or None)
    out.append({"name": name, "document": doc, "element": local, "inclusive": inclusive, "canonical": form.decode()})
json.dump(out, open(sys.argv[1], "w"), indent=1, ensure_ascii=False)
print(len(out), "vectors,", E.LIBXML_VERSION)
