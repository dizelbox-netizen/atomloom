package webdata

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLSelectInvoke(t *testing.T) {
	var r al.Registry
	if e := registerHTMLSelect(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	source := `<main id="main">
<article class="tile activeish" data-state="">one&nbsp; <b>Alpha</b><script>hidden</script><style>hidden</style>
<svg><foreignObject><span>hidden</span></foreignObject></svg><template><p>hidden</p></template></article>
<section><article class="tile active" data-state="A > β]">Second <b>row</b></article></section>
<article class="tile active" id="Last">Third</article></main>`
	item := func(tag string, attrs al.Inputs, text string) al.Inputs {
		return al.Inputs{"tag": tag, "attributes": attrs, "text": text}
	}
	one := item("article", al.Inputs{"class": "tile activeish", "data-state": ""}, "one Alpha")
	two := item("article", al.Inputs{"class": "tile active", "data-state": "A > β]"}, "Second row")
	three := item("article", al.Inputs{"class": "tile active", "id": "Last"}, "Third")
	for _, tc := range []struct {
		selector string
		want     []any
	}{
		{"MAIN article.tile", []any{one, two, three}},
		{"#main > article.tile", []any{one, three}},
		{"article.active", []any{two, three}},
		{"article[DATA-STATE]", []any{one, two}},
		{`article[data-state=""]`, []any{one}},
		{`main > section article.tile[data-state="A > β]"]`, []any{two}},
		{"#Last", []any{three}},
		{"#last", []any{}},
		{"script", []any{}},
		{"style", []any{}},
		{"template p", []any{}},
		{"svg span", []any{}},
		{"main span", []any{}},
		{"[missing]", []any{}},
	} {
		t.Run(tc.selector, func(t *testing.T) {
			v, e := c.Invoke(context.Background(), "html.select_elements@1.0.0", al.Inputs{"html": source, "selector": tc.selector}, al.Limits{})
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v %v; want %#v", v, e, tc.want)
			}
		})
	}
	// Multiple ancestors can satisfy the same compound, but the result is
	// returned only once and can use an older ancestor after a nearer mismatch.
	v, e := c.Invoke(context.Background(), "html.select_elements@1.0.0", al.Inputs{"html": `<div class=x><div class=x><span>Y</span></div></div>`, "selector": "div.x div span"}, al.Limits{})
	if e != nil || !reflect.DeepEqual(v, []any{item("span", al.Inputs{}, "Y")}) {
		t.Fatalf("dedup: %#v %v", v, e)
	}
}

func TestHTMLSelectLimitsAndSyntax(t *testing.T) {
	var r al.Registry
	if e := registerHTMLSelect(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, sel := range []string{"", " ", "p, a", "a:hover", "div + p", "div ~ p", "html *", "div >", "div >> span", "p[a^='x']", "p[a=x]", `p[a="bad\escape"]`, "//body", ".", "x\x00", `x[enabled="unterminated]`} {
		if _, e := c.Invoke(context.Background(), "html.select_elements@1.0.0", al.Inputs{"html": "<p>a</p>", "selector": sel}, al.Limits{}); !al.Is(e, al.Invalid) {
			t.Fatalf("%q: %v", sel, e)
		}
	}
	var attr strings.Builder
	attr.WriteString("<p")
	for i := 0; i < 129; i++ {
		fmt.Fprintf(&attr, " a%d=x", i)
	}
	attr.WriteByte('>')
	for _, tc := range []struct{ name, source, selector string }{
		{"document", strings.Repeat("a", htmlSelectMaxSource+1), "p"},
		{"selector", "<p>", strings.Repeat("a", htmlSelectMaxSelector+1)},
		{"compounds", "<p>", strings.TrimSpace(strings.Repeat("a ", htmlSelectMaxParts+1))},
		{"depth", strings.Repeat("<div>", htmlSelectMaxDepth+1), "p"},
		{"matches", strings.Repeat("<p>x</p>", htmlSelectMaxMatches+1), "p"},
		{"total text rescans", strings.Repeat("<div>", 6) + strings.Repeat("x", 400000) + strings.Repeat("</div>", 6), "div"},
		{"escaped output", "<p data-long='" + strings.Repeat("&", 100000) + "'>ok</p>", "p"},
		{"token count", strings.Repeat("<br>", htmlSelectMaxTokens+1), "p"},
		{"attributes", attr.String(), "p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := c.Invoke(context.Background(), "html.select_elements@1.0.0", al.Inputs{"html": tc.source, "selector": tc.selector}, al.Limits{})
			if !al.Is(e, al.Limit) || v != nil {
				t.Fatalf("expected limit, got %T %v", v, e)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := htmlSelectElements(ctx, "<p>hello</p>", "p"); !al.Is(e, al.Canceled) {
		t.Fatalf("canceled: %v", e)
	}
}
