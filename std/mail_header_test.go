package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMailHeaderAtoms(t *testing.T) {
	var r al.Registry
	if e := registerMailHeaders(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, message string, names ...any) (any, error) {
		in := al.Inputs{"message": message}
		if op == "header_values" {
			in["names"] = append([]any{}, names...)
		}
		return c.Invoke(context.Background(), "mail."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	head := func(n, v string) al.Inputs { return al.Inputs{"name": n, "value": v} }
	media := func(v any) al.Inputs { return al.Inputs{"media_type": v} }
	const raw = "Subject: Sensor\r\n\t α snapshot\r\nX-Ignored: omit-marker\r\nContent-Type: Text/Plain; charset=UTF-8\r\n\r\nSubject: fake-body\x00\rBody"
	got, e := call("header_values", raw, "content-type", "SUBJECT", "MIME-Version")
	if e != nil || !reflect.DeepEqual(got, []any{head("content-type", "Text/Plain; charset=UTF-8"), head("subject", "Sensor α snapshot")}) {
		t.Fatal(got, e)
	}
	got, e = call("declared_media_type", raw)
	if e != nil || !reflect.DeepEqual(got, media("text/plain")) {
		t.Fatal(got, e)
	}
	const repeat = "Subject: =?UTF-8?B?literal?=\n Subject\n \t\n folded  line\nDate: Synthetic\nSubject: second\n\nContent-Type: fake/body"
	got, e = call("header_values", repeat, "DATE", "Subject")
	if e != nil || !reflect.DeepEqual(got, []any{head("date", "Synthetic"), head("subject", "=?UTF-8?B?literal?= Subject folded  line"), head("subject", "second")}) {
		t.Fatal(got, e)
	}
	got, e = call("declared_media_type", repeat)
	if e != nil || !reflect.DeepEqual(got, media(nil)) {
		t.Fatal(got, e)
	}
	got, e = call("declared_media_type", "Content-Type: Multipart/Mixed; boundary=\"not-retained\"\n\npart data")
	if e != nil || !reflect.DeepEqual(got, media("multipart/mixed")) {
		t.Fatal(got, e)
	}
	got, e = call("header_values", "\r\nSubject: ignored", "subject")
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	got, e = call("header_values", "Subject:\n\n", "subject")
	if e != nil || !reflect.DeepEqual(got, []any{head("subject", "")}) {
		t.Fatal(got, e)
	}
	const valid = "Subject: x\n\n"
	for _, tc := range []struct {
		op, text string
		names    []any
		code     al.Code
	}{
		{"header_values", valid, []any{"From"}, al.Invalid},
		{"header_values", valid, []any{"To"}, al.Invalid},
		{"header_values", valid, []any{"Bcc"}, al.Invalid},
		{"header_values", valid, []any{"Authorization"}, al.Invalid},
		{"header_values", valid, []any{"X-Ignored"}, al.Invalid},
		{"header_values", valid, []any{"subject", "SUBJECT"}, al.Invalid},
		{"header_values", valid, []any{int64(1)}, al.Invalid},
		{"header_values", valid, []any{"subject", "date", "content-type", "mime-version", "message-id", "more"}, al.Limit},
		{"header_values", "Subject: ok\r\nDate: mix\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject: ok\r\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject: bare\rCR\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject: nul\x00\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Unknown: ctl\x7f\n\n", []any{"subject"}, al.Invalid},
		{"header_values", " orphan\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject : invalid\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject missing colon\n\n", []any{"subject"}, al.Invalid},
		{"header_values", "Subject: no separator\n", []any{"subject"}, al.Invalid},
		{"header_values", "Content-Type: text/plain\nCONTENT-TYPE: text/plain\n\n", []any{"subject"}, al.Conflict},
		{"declared_media_type", "Content-Type: text/plain\ncontent-type: image/png\n\n", nil, al.Conflict},
		{"declared_media_type", "Content-Type: inline\n\n", nil, al.Invalid},
		{"declared_media_type", "Content-Type: text/plain; broken\n\n", nil, al.Invalid},
		{"header_values", strings.Repeat("x", mailHeaderMaxMessage+1), []any{"subject"}, al.Limit},
		{"header_values", "Subject: " + strings.Repeat("x", mailHeaderMaxLineBytes) + "\n\n", []any{"subject"}, al.Limit},
		{"header_values", strings.Repeat("X-Ignore: small\n", mailHeaderMaxFields+1) + "\n", []any{"subject"}, al.Limit},
		{"header_values", "X-Ignore:\n" + strings.Repeat(" \n", mailHeaderMaxLines) + "\n", []any{"subject"}, al.Limit},
		{"header_values", "X-Ignore:\n" + strings.Repeat(" "+strings.Repeat("x", 990)+"\n", 5) + "\n", []any{"subject"}, al.Limit},
		{"header_values", strings.Repeat("X-Ignore: "+strings.Repeat("x", 900)+"\n", 40) + "\n", []any{"subject"}, al.Limit},
	} {
		got, e := call(tc.op, tc.text, tc.names...)
		if got != nil || !al.Is(e, tc.code) {
			t.Fatalf("%s wanted %s; got %T (%v)", tc.op, tc.code, got, e)
		}
	}
}
