package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLCardFields(t *testing.T) {
	var r al.Registry
	if err := registerHTMLCards(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	field := func(name, selector string, required bool, attr ...string) al.Inputs {
		f := al.Inputs{"name": name, "selector": selector, "required": required}
		if len(attr) > 0 {
			f["attribute"] = attr[0]
		}
		return f
	}
	fields := []any{field("external_id", "[data-id]", true, "data-id"), field("title", ".details > h2", true), field("listing_ref", "a.ref", false, "href")}
	const sample = `<main data-hidden="untouched"><article class="card" data-id="B">
<div class="details"><h2>Sea <em>View</em><script>not visible</script></h2>
<a class="ref" href="/homes/b?x=1&amp;y=2" data-hidden="untouched">Inspect</a></div></article>
<article class="card" data-id="A"><div class="details"><h2>Garden</h2></div></article></main>`
	call := func(source, selector string, fs []any, w any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(context.Background(), "html.card_fields@1.0.0", al.Inputs{"html": source, "card_selector": selector, "fields": fs}, al.Limits{Bytes: 4 << 20})
		if code != "" {
			if got != nil || !al.Is(err, code) {
				t.Fatalf("wanted %s no result; got %T (%v)", code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("wanted %v; got %v (%v)", w, got, err)
		}
	}
	call(sample, "article.card", fields, []any{
		al.Inputs{"external_id": "B", "title": "Sea View", "listing_ref": "/homes/b?x=1&y=2"},
		al.Inputs{"external_id": "A", "title": "Garden"},
	}, "")
	call(sample, "article.card", []any{field("cross", "main h2", false)}, []any{al.Inputs{}, al.Inputs{}}, "")
	call(sample, "article.card", []any{field("root", "article.card > .details", true, "data-unit")}, nil, al.Invalid)
	call(sample, "article.absent", fields, []any{}, "")
	call(sample, "main,article", fields, nil, al.Invalid)
	call(sample, "article.card", []any{field("title", "p", true)}, nil, al.Invalid)
	call(sample, "article.card", []any{field("a", "a.ref", true, "data-missing")}, nil, al.Invalid)
	call(sample, "article.card", []any{field("a", "a.ref", false, "data-missing")}, []any{al.Inputs{}, al.Inputs{}}, "")
	call(sample, "article.card", []any{field("a", "a.ref", false, "onclick")}, nil, al.Invalid)
	call(sample, "article.card", []any{field("same", "h2", false), field("same", "a", false)}, nil, al.Invalid)
	call("<article class=card><article class=card><p>x</p></article></article>", "article.card", fields, nil, al.Conflict)
	call("<article class=card><a></a><a></a></article>", "article.card", []any{field("link", "a", false, "href")}, nil, al.Conflict)
	call("<article class=card><a href=''></a><p> </p></article>", "article.card",
		[]any{field("link", "a", false, "href"), field("comment", "p", false)}, []any{al.Inputs{"link": "", "comment": ""}}, "")
	call("<article class=card><p> </p></article>", "article.card", []any{field("p", "p", true)}, nil, al.Invalid)
	call("<article class=card><p>"+strings.Repeat("x", htmlCardMaxValue+1)+"</p></article>",
		"article.card", []any{field("p", "p", true)}, nil, al.Limit)
	call(strings.Repeat("<article class=card></article>", htmlCardMaxCards+1), "article.card", fields, nil, al.Limit)
	call(strings.Repeat("a", htmlSelectMaxSource+1), "article.card", fields, nil, al.Limit)
	tooMany := make([]any, htmlCardMaxFields+1)
	for i := range tooMany {
		tooMany[i] = fields[0]
	}
	call(sample, "article.card", tooMany, nil, al.Limit)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := htmlCardFields(ctx, al.Inputs{"html": sample, "card_selector": "article.card", "fields": fields}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("expected Canceled, got %T (%v)", got, err)
	}
}
