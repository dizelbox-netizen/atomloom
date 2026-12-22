package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLSelectAttributeProjection(t *testing.T) {
	r := new(al.Registry)
	if err := registerHTMLSelect(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	call := func(source, selector string, names []any) (any, error) {
		return c.Invoke(ctx, "html.select_attributes@1.0.0",
			al.Inputs{"html": source, "selector": selector, "attributes": names}, al.Limits{})
	}
	source := `<main><a href="/list?x=1&amp;y=2" href="/ignored" data-id="" secret="UNRELATED">private phrase</a>
		<template><a href="/ignored">pruned</a></template><svg><a href="/ignored"></a></svg>
		<a title="Пример">&#x41;</a></main>`
	want := []any{
		al.Inputs{"tag": "a", "attributes": al.Inputs{"href": "/list?x=1&y=2", "data-id": "", "title": nil}},
		al.Inputs{"tag": "a", "attributes": al.Inputs{"href": nil, "data-id": nil, "title": "Пример"}},
	}
	got, err := call(source, "main a", []any{"href", "data-id", "title"})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v / %v; want %v", got, err, want)
	}
	if got, err := call(source, "main p", []any{"title"}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("expected empty typed result, got %v / %v", got, err)
	}
	nested := strings.Repeat("<div id=x>", 6) + strings.Repeat("a", 100000) + strings.Repeat("</div>", 6)
	old, err := htmlSelectElements(ctx, nested, "div")
	if old != nil || !al.Is(err, al.Limit) {
		t.Fatalf("control should exceed old text projection budget: %v / %v", old != nil, err)
	}
	if got, err := call(nested, "div", []any{"id"}); err != nil || len(got.([]any)) != 6 {
		t.Fatalf("attribute-only projection must not rescan descendant text: %v", err)
	}
	for _, check := range []struct {
		html     string
		selector string
		names    []any
		code     al.Code
	}{
		{source, "a", []any{}, al.Invalid},
		{source, "a", []any{"href", "href"}, al.Invalid},
		{source, "a", []any{"HREF"}, al.Invalid},
		{source, "a", []any{true}, al.Invalid},
		{source, "a", []any{"x:local"}, al.Invalid},
		{source, "a", []any{strings.Repeat("a", 65)}, al.Limit},
		{source, "a:hover", []any{"id"}, al.Invalid},
		{strings.Repeat("<a>x</a>", 257), "a", []any{"id"}, al.Limit},
		{`<a href="ok"></a><a href="` + strings.Repeat("&", 4097) + `"></a>`, "a", []any{"href"}, al.Limit},
	} {
		got, err := call(check.html, check.selector, check.names)
		if got != nil || !al.Is(err, check.code) {
			t.Errorf("expected %s/no partial, present %t / %v", check.code, got != nil, err)
		}
	}
	big := `<a id="ok" data-unused="` + strings.Repeat("&", 5000) + `"></a>`
	if got, err := call(big, "a", []any{"id"}); err != nil || got == nil {
		t.Fatalf("unselected attribute incorrectly applied value cap: %v", err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if out, err := selectHTMLAttributeProjection(canceled, al.Inputs{"html": source, "selector": "a", "attributes": []any{"href"}}); out != nil || !al.Is(err, al.Canceled) {
		t.Errorf("canceled result: %v / %v", out, err)
	}
}
