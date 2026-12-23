package webdata

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedContentType(t *testing.T) {
	const name = "http.decode_content_type@1.0.0"
	r := new(al.Registry)
	if err := registerSavedContentType(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"values": al.Array}) {
		t.Fatal("unexpected content type descriptor")
	}
	check := func(raw, media string, params al.Inputs) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"values": []any{raw}}, al.Limits{})
		want := al.Inputs{"media_type": media, "parameters": params}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v %v, want %#v", got, err, want)
		}
	}
	check(" \tApplication/JSON\t ", "application/json", al.Inputs{})
	check("Text/CSV ;\tCHARSET=UTF-8 ; Header=Present", "text/csv", al.Inputs{"charset": "UTF-8", "header": "Present"})
	check(`application/vnd.Fixture+JSON; profile="A;b,c"; empty=""; escaped="one\"two\\three"; token=ABC%20def`,
		"application/vnd.fixture+json", al.Inputs{"profile": "A;b,c", "empty": "", "escaped": "one\"two\\three", "token": "ABC%20def"})
	check(`application/x-test; name*=UTF-8''A%20B; name=Plain; literal="a\q"; spaces="  A B "`,
		"application/x-test", al.Inputs{"name*": "UTF-8''A%20B", "name": "Plain", "literal": "aq", "spaces": "  A B "})
	// Exact byte cap includes outer OWS and exact parameter count includes unknown fields.
	prefix := "application/octet-stream; p="
	check(prefix+strings.Repeat("X", savedContentTypeMaxBytes-len(prefix)), "application/octet-stream",
		al.Inputs{"p": strings.Repeat("X", savedContentTypeMaxBytes-len(prefix))})
	params := al.Inputs{}
	full := "a/b"
	for i := 0; i < savedContentTypeMaxParams; i++ {
		k := fmt.Sprintf("p%d", i)
		full += ";" + k + "=X"
		params[k] = "X"
	}
	check(full, "a/b", params)
	refuse := func(values []any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"values": values}, al.Limits{})
		var rejection *al.Error
		if got != nil || !errors.As(err, &rejection) || rejection.Code != code ||
			strings.Contains(err.Error(), "private-header-marker") {
			t.Fatalf("want atomic %s; got %#v %v", code, got, err)
		}
	}
	for _, raw := range []string{
		"", " \t ", "application", "application/", "/json", "application /json", "application/ json",
		"application/json/extra", "application/json,text/plain", "text/*", "*/json", "*/*", "application/*+json",
		"application/json;", "application/json;;a=b", "application/json;=x", "application/json; x",
		"application/json; x =a", "application/json; x= a", "application/json; x=", "application/json; x=\t",
		"application/json; x=A; X=A", "application/json; x=A; x=B", "text/plain; x=\"unterminated",
		"text/plain; x=\"trailing\\", "text/plain; x=\"abc\"junk", "text/plain; x=abc def",
		"text/plain; x=\"tab\tquote\"", "text/plain; x=\"escape\\\tquote\"", "text/plain\r\nX: private-header-marker",
		"text/plain; x=\"\x00\"", "text/plain; x=\"\x7f\"", "text/plain; x=\"é\"", "text/plain; x=å",
		"text/plain; x=\"obs\uFFFD\"", "text/plain; x=,,,", "text/plain; x=(comment)",
	} {
		refuse([]any{raw}, al.Invalid)
	}
	for _, v := range [][]any{{}, {true}, {nil}, {"text/plain", "text/plain"}, {"text/plain", "application/json"}} {
		refuse(v, al.Invalid)
	}
	refuse([]any{prefix + strings.Repeat("X", savedContentTypeMaxBytes-len(prefix)+1)}, al.Limit)
	refuse([]any{full + ";extra=x"}, al.Limit)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := decodeSavedContentType(ctx, []any{"a/b"}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled decode must not produce partial result")
	}
}
