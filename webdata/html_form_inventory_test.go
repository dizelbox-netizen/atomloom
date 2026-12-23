package webdata

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLFormInventoryValueFree(t *testing.T) {
	source := `<form id="review" action="/sensitive-action" method="post">
		<label>never-visible-label</label>
		<input type=EMAIL name=user value="never-visible-value" required="false">
		<fieldset disabled><input name="nested"><input type="checKbox" name="local" disabled></fieldset>
		<select name="group" multiple><option value="private-opt">private-choice</option></select>
		<textarea>private-area</textarea>
		<button name="" type=RESET disabled>private-btn</button>
		<input name=external form=other><input name=explicit form=review><input name=empty form="">
		<template><input name=templated></template><script> "<input name=scripted>" </script>
		<noscript><input name=noscripted></noscript><svg><foreignObject><input name=foreign></foreignObject></svg>
		</form><input name=outside form=review>`
	row := func(i int64, tag string, name, kind any, req, dis, mult bool) al.Inputs {
		return al.Inputs{"ordinal": i, "tag": tag, "name": name, "declared_type": kind,
			"required_attribute": req, "disabled_attribute": dis, "multiple_attribute": mult}
	}
	want := []any{row(1, "input", "user", "email", true, false, false),
		row(2, "input", "nested", nil, false, false, false),
		row(3, "input", "local", "other", false, true, false),
		row(4, "select", "group", nil, false, false, true),
		row(5, "textarea", nil, nil, false, false, false),
		row(6, "button", "", "reset", false, true, false)}
	got, err := inspectHTMLFormControls(t.Context(), al.Inputs{"html": source, "form_id": "review"})
	if err != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("unexpected primitive inventory: %#v; %v", got, err)
	}
	b, err := json.Marshal(got)
	if err != nil || strings.Contains(string(b), "private") || strings.Contains(string(b), "never-visible") || strings.Contains(string(b), "sensitive-action") {
		t.Fatal("private non-schema content escaped")
	}
}

func TestHTMLFormInventoryParsedScopeAndRefusals(t *testing.T) {
	call := func(html, id string) (any, error) {
		return inspectHTMLFormControls(t.Context(), al.Inputs{"html": html, "form_id": id})
	}
	for _, tt := range []struct {
		html, id string
		code     al.Code
	}{
		{`<div id=x></div>`, "x", al.Invalid},
		{`<form id=x></form><form id=x></form>`, "x", al.Conflict},
		{`<form id=x></form><div id=x></div>`, "x", al.Conflict},
		{`<form id=x><form id=y><input name=a></form></form>`, "y", al.Invalid},
		{`<template><form id=x></form></template>`, "x", al.Invalid},
		{`<form id="x y"></form>`, "x y", al.Invalid},
		{"<form id=x>\xff</form>", "x", al.Invalid},
		{`<form id=x><input name="a&#9;b"></form>`, "x", al.Invalid},
	} {
		if got, err := call(tt.html, tt.id); got != nil || !al.Is(err, tt.code) {
			t.Fatal("expected typed refusal, no partial inventory", tt.code, err)
		}
	}
	got, err := call(`<form id=x><form id=ignored><input name=a></form><input name=outside></form>`, "x")
	if err != nil || len(got.([]any)) != 1 || got.([]any)[0].(al.Inputs)["name"] != "a" {
		t.Fatal("unexpected tolerant HTML tree boundary", err)
	}
	got, err = call(`<form id=x><div></div></form>`, "x")
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal("empty selected form must return empty rows", err)
	}
}

func TestHTMLFormInventoryBoundsAndCancel(t *testing.T) {
	source := func(n int, name string) string {
		return `<form id=x>` + strings.Repeat(`<input name="`+name+`">`, n) + `</form>`
	}
	call := func(html, id string) (any, error) {
		return inspectHTMLFormControls(t.Context(), al.Inputs{"html": html, "form_id": id})
	}
	if got, err := call(source(128, strings.Repeat("é", 128)), "x"); err != nil || len(got.([]any)) != 128 {
		t.Fatal("exact caps", err)
	}
	s := source(0, "")
	if got, err := call(s+strings.Repeat(" ", formInventoryBytes-len(s)), "x"); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal("exact source size", err)
	}
	id := strings.Repeat("x", 128)
	if got, err := call(`<form id="`+id+`"></form>`, id); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal("exact ID size", err)
	}
	for _, raw := range []string{source(129, "x"), source(1, strings.Repeat("é", 129)), s + strings.Repeat(" ", formInventoryBytes-len(s)+1)} {
		if got, err := call(raw, "x"); got != nil || !al.Is(err, al.Limit) {
			t.Fatal("over-limit accepted", err)
		}
	}
	if got, err := call(s, id+"x"); got != nil || !al.Is(err, al.Limit) {
		t.Fatal("over-limit ID accepted", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := inspectHTMLFormControls(ctx, al.Inputs{"html": s, "form_id": "x"}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("cancellation accepted", err)
	}
}

func TestHTMLFormInventoryFirstAttributeAndNestedParsedForm(t *testing.T) {
	call := func(source, id string) ([]any, error) {
		out, err := inspectHTMLFormControls(t.Context(), al.Inputs{"html": source, "form_id": id})
		if err != nil {
			return nil, err
		}
		return out.([]any), nil
	}
	// End of the first form clears the parser's form pointer while the div
	// remains open. The second form is a descendant in the recovered DOM
	// but its controls are not part of the first form's inventory.
	const nested = `<form id=x><div></form><form id=y><input name=inner></form><input name=outer></div>`
	for _, tt := range []struct{ id, name string }{{"x", "outer"}, {"y", "inner"}} {
		got, err := call(nested, tt.id)
		if err != nil || len(got) != 1 || got[0].(al.Inputs)["name"] != tt.name {
			t.Fatal("unexpected parsed nested form projection", tt.id, err)
		}
	}
	const attributes = `<form id=x id=ignored inert><input type=hidden name=first name=ignored hidden required></form>`
	got, err := call(attributes, "x")
	want := []any{al.Inputs{"ordinal": int64(1), "tag": "input", "name": "first", "declared_type": "hidden",
		"required_attribute": true, "disabled_attribute": false, "multiple_attribute": false}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("unexpected first-attribute or authored hidden/inert projection", err)
	}
	if got, err := call(attributes, "ignored"); got != nil || !al.Is(err, al.Invalid) {
		t.Fatal("duplicate raw ID attribute must not become a target", err)
	}
	for _, id := range []string{"x\u00a0y", "x\t", "x\ufffd"} {
		if got, err := call(`<form id=x></form>`, id); got != nil || !al.Is(err, al.Invalid) {
			t.Fatal("invalid literal form ID accepted", err)
		}
	}
}
