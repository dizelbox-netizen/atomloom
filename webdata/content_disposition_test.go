package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedContentDisposition(t *testing.T) {
	r := new(al.Registry)
	if err := registerSavedContentDisposition(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(values ...any) (any, error) {
		return c.Invoke(context.Background(), "http.decode_content_disposition@1.0.0",
			al.Inputs{"values": values}, al.Limits{})
	}
	for _, tc := range []struct {
		wire, kind   string
		name, origin any
	}{
		{" \tINLINE \t", "inline", nil, nil},
		{`Attachment; FiLeNaMe = "saved; q=\"x\".csv"`, "attachment", `saved; q="x".csv`, "filename"},
		{"attachment; filename=report%20literal.csv", "attachment", "report%20literal.csv", "filename"},
		{"attachment; filename=plain.csv; filename*=UTF-8''%D0%81+%20%F0%9F%A7%AA.csv", "attachment", "Ё+ 🧪.csv", "filename*"},
		{"inline; filename*=utf-8''%C3%A9.csv; filename=plain.csv", "inline", "é.csv", "filename*"},
		{"attachment; filename=" + strings.Repeat("x", 255), "attachment", strings.Repeat("x", 255), "filename"},
	} {
		got, err := call(tc.wire)
		want := al.Inputs{"disposition": tc.kind, "filename": tc.name, "filename_source": tc.origin}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v / %v; want %v", tc.wire, got, err, want)
		}
	}
	for _, tc := range []struct {
		values []any
		code   al.Code
	}{
		{[]any{}, al.Invalid},
		{[]any{"inline", "attachment"}, al.Invalid},
		{[]any{true}, al.Invalid},
		{[]any{"attachment; filename=" + strings.Repeat("x", 256)}, al.Limit},
		{[]any{strings.Repeat(" ", 2049)}, al.Limit},
	} {
		if got, err := call(tc.values...); got != nil || !al.Is(err, tc.code) {
			t.Errorf("expected %s/no partial result, got %v / %v", tc.code, got, err)
		}
	}
	for _, raw := range []string{
		"form-data; filename=demo.csv", "inline, attachment", "attachment;", "attachment; filename", "attachment; x=abc",
		"attachment; filename=x; FILENAME=y", "attachment; filename*=UTF-8''x; filename*=UTF-8''y",
		"attachment; filename=demo; filename*=UTF-8''%ZZx", "attachment; filename=..; filename*=UTF-8''ok",
		"attachment; filename*=ISO-8859-1''x", "attachment; filename*=UTF-8'en'x", `attachment; filename*="UTF-8''x"`,
		"attachment; filename*=UTF-8''x%2fy", "attachment; filename*=UTF-8''%FF", "attachment; filename*=UTF-8''%E2%80%AE",
		"attachment; filename*=UTF-8''%00", `attachment; filename="a/b"`, `attachment; filename="a\p"`,
		`attachment; filename="a\\p"`, `attachment; filename=" c "`, `attachment; filename=""`, "attachment\r\nfilename=x",
	} {
		if got, err := call(raw); got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("%q: got %v / %v; expected no result", raw, got, err)
		}
	}
}
