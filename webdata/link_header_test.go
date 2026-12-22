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

const savedLinkAtom = "http.decode_link_header@1.0.0"

func linkTestRow(href, title, media string, rels ...string) al.Inputs {
	out := make([]any, len(rels))
	for i, s := range rels {
		out[i] = s
	}
	return al.Inputs{"href": href, "relations": out, "title": title, "media_type": media}
}

func TestSavedLinkHeaderContractAndFraming(t *testing.T) {
	r := new(al.Registry)
	if e := registerLinkHeader(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(savedLinkAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Records ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"value": al.String}) {
		t.Fatal("unexpected saved HTTP Link descriptor")
	}
	field := " \t" + `</items/a,b;x?p=%2f%20#part>; TITLE="next, \"quoted\"; back\\slash and \q"; TYPE="Application/JSON"; REL="NEXT  alternate",` +
		`<../page>; rel=prev, <?page=1>; rel=FIRST, <#top>;rel="self Up", <HTTPS://archive.example.test:8443/a>;rel=canonical,` +
		`<http://[2001:db8::1]:8080/a>;rel=collection, </items/a,b;x?p=%2f%20#part>; rel=last` + "\t "
	expect := []any{
		linkTestRow("/items/a,b;x?p=%2f%20#part", `next, "quoted"; back\slash and q`, "Application/JSON", "next", "alternate"),
		linkTestRow("../page", "", "", "prev"), linkTestRow("?page=1", "", "", "first"), linkTestRow("#top", "", "", "self", "up"),
		linkTestRow("HTTPS://archive.example.test:8443/a", "", "", "canonical"), linkTestRow("http://[2001:db8::1]:8080/a", "", "", "collection"),
		linkTestRow("/items/a,b;x?p=%2f%20#part", "", "", "last"),
	}
	for _, tc := range []struct {
		raw  string
		want []any
	}{{field, expect}, {"\t ", []any{}}, {"", []any{}},
		{`<a>; rel="prev previous"; title=plain`, []any{linkTestRow("a", "plain", "", "prev", "previous")}},
		{"<a>;rel=next;\ttitle=\"a\t\\\tb\"", []any{linkTestRow("a", "a\t\tb", "", "next")}},
	} {
		got, e := c.Invoke(t.Context(), savedLinkAtom, al.Inputs{"value": tc.raw}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v / %v, want %#v", got, e, tc.want)
		}
	}
}

func TestSavedLinkHeaderRefusesNoPartial(t *testing.T) {
	prefix := `</protected-not-for-output>; rel=prev, `
	cases := []string{
		`Link: </x>; rel=next`, `</x> rel=next`, `</x>;`, `</x>; title=next`, `</x>;rel=`, `</x>;rel=""`,
		`</x>;rel=next;REL=prev`, `</x>;rel="NEXT next"`, `</x>;rel=" next"`, `</x>;rel="next "`,
		"</x>;rel=\"next\tprev\"", `</x>;rel=next prev`, `</x>;rel=via`, `</x>;rel="https://example.test/rel"`,
		`</x>;rel=next;anchor="/other"`, `</x>;rel=next;rev=prev`, `</x>;rel=next;title*=foo`, `</x>;rel=next;hreflang=en`,
		`</x>;rel=next;media=screen`, `</x>;rel=next;unknown=x`, `</x>;rel=next;title=a;TiTlE=b`, `</x>;rel=next;title=""`,
		`</x>;rel=next;title="unterminated`, `</x>;rel=next;title="unfinished escape\`,
		`</x>;rel=next;type=application/json`, `</x>;rel=next;type="bad/"`, `</x>;rel=next;type="text/html; charset=utf-8"`,
		`</x>;rel=next;type="text/html";TYPE="text/plain"`, `</x>;rel=next,`, `</x>;rel=next,\t`, `,</x>;rel=next`, `</x>;rel=next,,</y>;rel=prev`,
		`</x>;rel=next;title="fine"unparsed`, `<>;rel=next`, `<//foreign.example.test/a>;rel=next`,
		`<https://user@foreign.example.test/a>;rel=next`, `<https:///x>;rel=next`, `<https://x.test:0/a>;rel=next`,
		`<http:x>;rel=next`, `<file:///one>;rel=next`, `<ftp://x.test>;rel=next`, `<javascript:thing>;rel=next`, `</x y>;rel=next`,
		`</x?q=[x]>;rel=next`, `</x#one#two>;rel=next`, `</x%0A>;rel=next`, `</x?q=%5C>;rel=next`, `</x#%E2%80%AE>;rel=next`,
		`</x%ZZ>;rel=next`, `</x?q=%FF>;rel=next`, `</x#%FF>;rel=next`, `</x<y>;rel=next`,
		"</雪>;rel=next", "</x>;rel=next;title=\"café\"", "</x>;rel=next; title=\"a\x00b\"", "</x>;rel=next\r\n </y>;rel=prev",
	}
	for i, raw := range cases {
		got, e := decodeLinkHeader(t.Context(), prefix+raw)
		if got != nil || !al.Is(e, al.Invalid) || strings.Contains(e.Error(), "protected-not-for-output") {
			t.Errorf("case %d: unexpected nil=%v error=%v", i, got == nil, e)
		}
	}
}

func TestSavedLinkHeaderInclusiveBounds(t *testing.T) {
	link := `</n>; rel=next`
	input := func(n int) string { return strings.Repeat(" ", n-len(link)) + link }
	count := func(n int) string { return strings.Repeat(link+",", n-1) + link }
	href := func(n int) string { return "<" + "/" + strings.Repeat("a", n-1) + ">;rel=next" }
	title := func(n int) string { return link + `;title="` + strings.Repeat("x", n) + `"` }
	media := func(n int) string {
		return link + `;type="` + strings.Repeat("x", 127) + "/" + strings.Repeat("x", n-128) + `"`
	}
	out := func(over int) string {
		n := 24
		initial := make([]any, n)
		for i := range initial {
			initial[i] = linkTestRow(fmt.Sprintf("/%d", i), "z", "", "next")
		}
		base, e := json.Marshal(initial)
		if e != nil {
			t.Fatal(e)
		}
		left := linkHeaderMaxOutput + over - len(base)
		var pieces []string
		for i := range initial {
			pieces = append(pieces, fmt.Sprintf("</%d>;rel=next;title=\"z%s\"", i, strings.Repeat("&", min(500, left/6))))
			left -= min(500, left/6) * 6
		}
		pieces[n-1] = strings.TrimSuffix(pieces[n-1], "\"") + strings.Repeat("x", left) + "\""
		raw := strings.Join(pieces, ",")
		if len(raw) >= linkHeaderMaxInput {
			t.Fatal("output witness would hit input cap")
		}
		return raw
	}
	for _, tc := range []struct{ name, yes, no string }{
		{"input", input(linkHeaderMaxInput), input(linkHeaderMaxInput + 1)},
		{"count", count(linkHeaderMaxLinks), count(linkHeaderMaxLinks + 1)},
		{"href", href(linkHeaderMaxHref), href(linkHeaderMaxHref + 1)},
		{"title", title(linkHeaderMaxTitle), title(linkHeaderMaxTitle + 1)},
		{"media", media(linkHeaderMaxMedia), media(linkHeaderMaxMedia + 1)},
		{"relations", `</a>;rel="next prev previous first last up self alternate"`, `</a>;rel="next prev previous first last up self alternate canonical"`},
		{"output", out(0), out(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := decodeLinkHeader(t.Context(), tc.yes)
			if got == nil || e != nil {
				t.Fatalf("inclusive cap refused: %v", e)
			}
			if tc.name == "output" {
				encoded, e := json.Marshal(got)
				if e != nil || len(encoded) != linkHeaderMaxOutput {
					t.Fatalf("wrong output proof: %d / %v", len(encoded), e)
				}
			}
			if bad, e := decodeLinkHeader(t.Context(), tc.no); bad != nil || !al.Is(e, al.Limit) {
				t.Fatalf("one over nil=%v / %v", bad == nil, e)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, e := decodeLinkHeader(ctx, link); v != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("canceled nil=%v / %v", v == nil, e)
	}
}
