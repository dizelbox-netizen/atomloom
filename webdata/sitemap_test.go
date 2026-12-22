package webdata

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const testSitemapOrigin = "https://Archive.example.test:8443"
const sitemapAtom = "sitemap.decode@1.0.0"

func sitemapTestRoot(kind, inner string) string {
	return "<" + kind + ` xmlns="` + sitemapNS + `">` + inner + "</" + kind + ">"
}

func sitemapTestURL(loc, rest string) string { return "<url><loc>" + loc + "</loc>" + rest + "</url>" }

func TestSavedSitemapContractAndOrder(t *testing.T) {
	r := new(al.Registry)
	if err := registerSitemap(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(sitemapAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"origin": al.String, "text": al.String}) {
		t.Fatal("unexpected saved sitemap descriptor")
	}
	first := testSitemapOrigin + "/%D0%B4?name=one&x=%2f"
	second := testSitemapOrigin + "/other?a=one+two"
	urlset := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<!--offline fixture--><m:urlset xmlns:m="` + sitemapNS + `" xmlns:s="` + sitemapXSINS + `" s:schemaLocation="` + sitemapNS +
		" https" + sitemapNS[4:] + `/sitemap.xsd"><m:url><m:loc>` + strings.ReplaceAll(first, "&", "&amp;") +
		`</m:loc><m:lastmod>2024-02-29</m:lastmod><m:changefreq>monthly</m:changefreq><m:priority>0.5000</m:priority></m:url>` +
		`<m:url><m:loc><![CDATA[` + second + `]]></m:loc><m:priority>1</m:priority></m:url></m:urlset>`
	index := sitemapTestRoot("sitemapindex", `<sitemap><loc>`+testSitemapOrigin+`/a.xml.gz</loc><lastmod>2025-01-02T01:02:03.004-03:30</lastmod></sitemap>`+
		`<sitemap><loc>`+testSitemapOrigin+`/b.xml</loc><lastmod>2025-01-02T01:02+05:45</lastmod></sitemap>`)
	for _, tc := range []struct {
		kind, doc string
		entries   []any
	}{
		{"urlset", "\ufeff" + urlset, []any{al.Inputs{"loc": first, "lastmod": "2024-02-29"}, al.Inputs{"loc": second, "lastmod": ""}}},
		{"sitemapindex", index, []any{al.Inputs{"loc": testSitemapOrigin + "/a.xml.gz", "lastmod": "2025-01-02T01:02:03.004-03:30"}, al.Inputs{"loc": testSitemapOrigin + "/b.xml", "lastmod": "2025-01-02T01:02+05:45"}}},
	} {
		got, err := c.Invoke(t.Context(), sitemapAtom, al.Inputs{"text": tc.doc, "origin": testSitemapOrigin}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, al.Inputs{"kind": tc.kind, "entries": tc.entries}) {
			t.Fatalf("%s received %#v / %v", tc.kind, got, err)
		}
	}
	compiled, err := c.Invoke(t.Context(), sitemapAtom, al.Inputs{"text": sitemapTestRoot("urlset", sitemapTestURL("http://x.test", "")), "origin": "http://x.test"}, al.Limits{})
	if err != nil || compiled == nil {
		t.Fatalf("scheme http passive input: %v", err)
	}
}

func TestSavedSitemapInvalidIsAtomic(t *testing.T) {
	start := sitemapTestURL(testSitemapOrigin+"/protected-not-for-errors", "")
	base := func(rest string) string { return sitemapTestRoot("urlset", start+rest) }
	for name, doc := range map[string]string{
		"scope":    base(sitemapTestURL("https://foreign.example.test/a", "")),
		"port":     base(sitemapTestURL("https://Archive.example.test/a", "")),
		"scheme":   base(sitemapTestURL("http://Archive.example.test:8443/a", "")),
		"case":     base(sitemapTestURL("https://archive.example.test:8443/a", "")),
		"userinfo": base(sitemapTestURL("https://speaker@Archive.example.test:8443/a", "")),
		"relative": base(sitemapTestURL("/a", "")), "fragment": base(sitemapTestURL(testSitemapOrigin+"/b#", "")),
		"whitespace":           base(sitemapTestURL(" "+testSitemapOrigin+"/b", "")),
		"unicode-raw":          base(sitemapTestURL(testSitemapOrigin+"/雪", "")),
		"encoded-control":      base(sitemapTestURL(testSitemapOrigin+"/b%0A", "")),
		"encoded-backslash":    base(sitemapTestURL(testSitemapOrigin+"/b?q=%5C", "")),
		"invalid-escaped-utf8": base(sitemapTestURL(testSitemapOrigin+"/b%ff", "")),
		"bad-percent":          base(sitemapTestURL(testSitemapOrigin+"/%q0", "")),
		"raw-bracket":          base(sitemapTestURL(testSitemapOrigin+"/b?q=[x]", "")),
		"duplicate":            base(start), "empty": sitemapTestRoot("urlset", ""),
		"wrong-root":      sitemapTestRoot("sitemap", start),
		"root-extra":      strings.Replace(base(""), `<urlset `, `<urlset id="x" `, 1),
		"wrong-ns":        strings.ReplaceAll(base(""), sitemapNS, "urn:wrong"),
		"foreign-kid":     base(`<f:url xmlns:f="urn:foreign"><f:loc>x</f:loc></f:url>`),
		"schema-mismatch": strings.Replace(base(""), `<urlset `, `<urlset xmlns:x="`+sitemapXSINS+`" x:schemaLocation="`+sitemapNS+" "+sitemapNS+`/siteindex.xsd" `, 1),
		"duplicate-ns":    strings.Replace(base(""), `<urlset `, `<urlset xmlns="`+sitemapNS+`" `, 1),
		"wrong-attr":      base(`<url xml:base="https://foreign.test/"><loc>` + testSitemapOrigin + `/b</loc></url>`),
		"hint-in-index":   sitemapTestRoot("sitemapindex", `<sitemap><loc>`+testSitemapOrigin+`/a.xml</loc><priority>1</priority></sitemap>`),
		"date-before-loc": base(`<url><lastmod>2024-01-01</lastmod><loc>` + testSitemapOrigin + `/b</loc></url>`),
		"duplicate-loc":   base(sitemapTestURL(testSitemapOrigin+"/b", "<loc>"+testSitemapOrigin+"/c</loc>")),
		"empty-date":      base(sitemapTestURL(testSitemapOrigin+"/b", "<lastmod/>")),
		"order":           base(sitemapTestURL(testSitemapOrigin+"/b", "<priority>0.5</priority><changefreq>daily</changefreq>")),
		"bad-priority":    base(sitemapTestURL(testSitemapOrigin+"/b", "<priority>1.01</priority>")),
		"bad-changefreq":  base(sitemapTestURL(testSitemapOrigin+"/b", "<changefreq>Daily</changefreq>")),
		"unknown-field":   base(sitemapTestURL(testSitemapOrigin+"/b", "<actual>yes</actual>")),
		"nested-field":    base(`<url><loc><b/>` + testSitemapOrigin + `/b</loc></url>`),
		"doctype":         `<!DOCTYPE urlset [<!ENTITY loc SYSTEM "https://foreign.example.test/">]>` + base(""),
		"unknown-entity":  base(sitemapTestURL(testSitemapOrigin+"/b?x=&other;", "")),
		"stylesheet":      `<?xml-stylesheet type="text/xsl" href="https://foreign.example.test/x"?>` + base(""),
		"prolog":          `<?xml version="1.1"?>` + base(""),
		"after":           base("") + "?",
	} {
		t.Run(name, func(t *testing.T) {
			result, err := decodeSitemap(t.Context(), doc, testSitemapOrigin)
			if result != nil || !al.Is(err, al.Invalid) || strings.Contains(err.Error(), "protected-not-for-errors") {
				t.Fatalf("unexpected nil=%v / %v", result == nil, err)
			}
		})
	}
	for _, o := range []string{testSitemapOrigin + "/", testSitemapOrigin + "?", testSitemapOrigin + "#", "mailto:x@y.test", "https://x.test:0", "https://x@y.test", "HTTPS://Archive.example.test:8443"} {
		if v, e := decodeSitemap(t.Context(), base(""), o); v != nil || !al.Is(e, al.Invalid) {
			t.Errorf("bad origin accepted: %q", o)
		}
	}
}

func TestSavedSitemapDateProfile(t *testing.T) {
	for _, valid := range []string{"2024-02-29", "9999-12-31", "2025-01-02T03:04Z", "2025-01-02T03:04:05.012345678+23:59", "2025-01-02T03:04:05+00:00", "2025-01-02T03:04:05-00:01"} {
		if !sitemapCheckLastmod(valid) {
			t.Errorf("valid date refused: %q", valid)
		}
	}
	for _, bad := range []string{"2025", "2025-01", "0000-01-01", "2025-02-29", "2024-00-01", "2024-13-01", "2025-01-02t03:04Z", "2025-01-02T03:04", "2025-01-02T3:04Z", "2025-01-02T24:04Z", "2025-01-02T03:60Z", "2025-01-02T03:04:60Z", "2025-01-02T03:04:05.0123456789Z", "2025-01-02T03:04:05,1Z", "2025-01-02T03:04:05-00:00", "2025-01-02T03:04:05+24:00", "2025-01-02T03:04:05+00:60", "2025-01-02\n"} {
		if sitemapCheckLastmod(bad) {
			t.Errorf("invalid date accepted: %q", bad)
		}
	}
}

func TestSavedSitemapExactBounds(t *testing.T) {
	base := sitemapTestRoot("urlset", sitemapTestURL(testSitemapOrigin+"/a", ""))
	blocks := func(n int) string {
		var w strings.Builder
		for i := range n {
			w.WriteString(sitemapTestURL(fmt.Sprintf("%s/%d", testSitemapOrigin, i), ""))
		}
		return sitemapTestRoot("urlset", w.String())
	}
	locBound := func(n int) string {
		return sitemapTestRoot("urlset", sitemapTestURL(testSitemapOrigin+"/"+strings.Repeat("a", n-len(testSitemapOrigin)-1), ""))
	}
	commentBound := func(n int) string { return "<!--" + strings.Repeat("x", n-len(base)-7) + "-->" + base }

	// Each actual query '&' takes 5 bytes of XML but 6 escaped JSON
	// bytes. Reach the compact output cap independently of the XML cap.
	jsonBound := func(over int) string {
		rows := make([]any, 48)
		for i := range rows {
			rows[i] = al.Inputs{"loc": fmt.Sprintf("%s/%d?", testSitemapOrigin, i), "lastmod": ""}
		}
		start, err := json.Marshal(al.Inputs{"kind": "urlset", "entries": rows})
		if err != nil {
			t.Fatal(err)
		}
		missing := sitemapMaxJSON + over - len(start)
		var w strings.Builder
		for i, v := range rows {
			n := min(1000, missing/6)
			expanded := v.(al.Inputs)["loc"].(string) + strings.Repeat("&amp;", n)
			missing -= 6 * n
			if i == len(rows)-1 {
				expanded += strings.Repeat("x", missing)
				missing = 0
			}
			w.WriteString(sitemapTestURL(expanded, ""))
		}
		doc := sitemapTestRoot("urlset", w.String())
		if len(doc) >= sitemapMaxXML {
			t.Fatal("JSON witness would hit input cap")
		}
		return doc
	}
	for _, tc := range []struct{ name, good, bad string }{
		{"rows", blocks(sitemapMaxRows), blocks(sitemapMaxRows + 1)},
		{"loc", locBound(sitemapMaxLoc), locBound(sitemapMaxLoc + 1)},
		{"xml", commentBound(sitemapMaxXML), commentBound(sitemapMaxXML + 1)},
		{"exact compact JSON", jsonBound(0), jsonBound(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := decodeSitemap(t.Context(), tc.good, testSitemapOrigin)
			if got == nil || e != nil {
				t.Fatalf("cap refused: %v", e)
			}
			if tc.name == "exact compact JSON" {
				b, e := json.Marshal(got)
				if e != nil || len(b) != sitemapMaxJSON {
					t.Fatalf("wrong serialized boundary: %d /%v", len(b), e)
				}
			}
			if bad, e := decodeSitemap(t.Context(), tc.bad, testSitemapOrigin); bad != nil || !al.Is(e, al.Limit) {
				t.Fatalf("one over nil=%v / %v", bad == nil, e)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, e := decodeSitemap(ctx, base, testSitemapOrigin); v != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("cancellation nil=%v / %v", v == nil, e)
	}
}
