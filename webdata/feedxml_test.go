package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestXMLRejectsUnsafeDocuments(t *testing.T) {
	for _, s := range []string{
		`<!DOCTYPE a [<!ENTITY x SYSTEM "file:///not-a-real-file">]><a>&x;</a>`,
		`<r>&unknown;</r>`, `<p:r/>`, `<r a:x="t"/>`, `<r xmlns:x="urn:z" xmlns:y="urn:z" x:a="1" y:a="2"/>`,
		`<r xmlns:a:b="urn:z"/>`, `<![CDATA[ ]]><r/>`, `&#x20;<r/>`, `<r/> <![CDATA[ ]]>`, `<r xmlns:xml="wrong"/>`, `<r xmlns="http://www.w3.org/XML/1998/namespace"/>`, `<r xmlns:p=""/>`,
		`<r xmlns:p="urn:one" xmlns:q="urn:one"><p:a></q:a></r>`, `<a/><b/>`, `<a/> x`, `<a>`,
	} {
		if _, e := parseFeedXML(s); !al.Is(e, al.Invalid) {
			t.Errorf("%s: %v", s, e)
		}
	}
	if _, e := parseFeedXML(strings.Repeat("<a>", 33) + strings.Repeat("</a>", 33)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
func TestXMLFeedGolden(t *testing.T) {
	r := new(al.Registry)
	if e := registerXMLFeeds(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(key string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), key+"@1.0.0", in, al.Limits{})
	}
	expect := func(key string, in al.Inputs, want any) {
		t.Helper()
		got, e := invoke(key, in)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v %v != %v", key, got, e, want)
		}
	}
	atom := `<f:feed xmlns:f="http://www.w3.org/2005/Atom" xmlns:x="urn:x"><f:entry><f:id> a </f:id><x:title>spoof</x:title><f:title>Actual</f:title><f:summary type="html">&lt;script&gt;</f:summary><f:content>safe</f:content></f:entry></f:feed>`
	expect("atomfeed.decode", al.Inputs{"text": atom, "source": "team-atom"}, []any{al.Inputs{"source": "team-atom", "id": " a ", "title": "Actual", "url": "", "published": "", "text": "safe"}})
	expect("xml.root_name", al.Inputs{"text": atom}, al.Inputs{"local": "feed", "namespace": atomNS})
	expect("xml.select_text", al.Inputs{"text": atom, "path": []any{al.Inputs{"local": "feed", "namespace": atomNS}, al.Inputs{"local": "entry", "namespace": atomNS}, al.Inputs{"local": "title", "namespace": atomNS}}}, []any{"Actual"})
	expect("rss.decode", al.Inputs{"text": `<rss version="2.0"><channel><item><guid>a</guid><title>One &amp; two</title><pubDate>Tue, 17 Dec 2024 10:00:00 +0300</pubDate></item></channel></rss>`, "source": "team-rss"}, []any{al.Inputs{"source": "team-rss", "id": "a", "title": "One & two", "url": "", "published": "2024-12-17T07:00:00Z", "text": ""}})
	expect("opml.subscriptions", al.Inputs{"text": `<opml version="2.0"><body><outline text="Engineering"><outline text="Release" xmlUrl="https://example.org/feed"/></outline></body></opml>`}, []any{al.Inputs{"folder": []any{"Engineering"}, "title": "Release", "url": "https://example.org/feed"}})
	if _, e := invoke("rss.decode", al.Inputs{"text": `<rss version="2.0"><channel><item><guid>x</guid></item><item><guid>x</guid></item></channel></rss>`, "source": "x"}); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e := invoke("opml.subscriptions", al.Inputs{"text": `<opml version="2.0"><body><outline text="Secret" xmlUrl="file:///not-a-real-file"/></body></opml>`}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
}

func TestXMLAttributeAlignment(t *testing.T) {
	r := new(al.Registry)
	if e := registerXMLFeeds(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(text string, attr al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "xml.select_attribute@1.0.0", al.Inputs{
			"text": text, "attribute": attr,
			"path": []any{al.Inputs{"namespace": "urn:root", "local": "r"}, al.Inputs{"namespace": "urn:root", "local": "x"}},
		}, al.Limits{})
	}
	src := `<r xmlns="urn:root" xmlns:a="urn:a"><x a:id="one" id=" raw "/><x id="fallback"/><x xmlns:b="urn:a" b:id=""/><x xmlns:a="urn:wrong" a:id="other"/></r>`
	for _, tc := range []struct {
		ns   string
		want []any
	}{
		{"urn:a", []any{"one", nil, "", nil}},
		{"", []any{" raw ", "fallback", nil, nil}},
		{"urn:root", []any{nil, nil, nil, nil}},
	} {
		got, e := invoke(src, al.Inputs{"namespace": tc.ns, "local": "id"})
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("ns=%q: %v %v, want %v", tc.ns, got, e, tc.want)
		}
	}
	attr := al.Inputs{"namespace": "", "local": "id"}
	if got, e := invoke(`<r xmlns="urn:root"/>`, attr); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty: %v %v", got, e)
	}
	if _, e := invoke(src, al.Inputs{"namespace": "", "local": "a:id"}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e := invoke(`<!DOCTYPE r><r/>`, attr); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e := invoke(`<r xmlns="urn:root">`+strings.Repeat("<x/>", 1001)+"</r>", attr); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
