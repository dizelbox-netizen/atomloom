package std_test

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestMailMultipartInventory(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	run := func(s string) (any, error) {
		return c.Invoke(t.Context(), "mail.multipart_inventory@1.0.0", al.Inputs{"message": s}, al.Limits{})
	}
	const top = "Subject: never-echo\r\nContent-Type: multipart/mixed; boundary=\"inventory\"\r\nMIME-Version: 1.0\r\n\r\n"
	const opening = "--inventory\r\n"
	const closing = "--inventory--\r\n"
	const first = "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n=61=62\r\n\r\n"
	const second = "Content-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=never-echo.txt\r\nContent-Transfer-Encoding: base64\r\n\r\nYQ==\r\n"
	const original = top + opening + first + opening + second + closing
	want := []any{al.Inputs{"media_type": "text/plain", "disposition": nil, "raw_body_bytes": int64(8)},
		al.Inputs{"media_type": "application/octet-stream", "disposition": "attachment", "raw_body_bytes": int64(4)}}
	for _, literal := range []string{original, strings.ReplaceAll(original, "\r\n", "\n")} {
		expected := want
		if !strings.ContainsRune(literal, '\r') {
			expected = []any{al.Inputs{"media_type": "text/plain", "disposition": nil, "raw_body_bytes": int64(7)}, want[1]}
		}
		got, err := run(literal)
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatal("raw wire inventory mismatch", got, err)
		}
	}
	empty := top + opening + "Content-Type: text/plain\r\n\r\n" + closing
	if got, err := run(empty); err != nil || !reflect.DeepEqual(got, []any{al.Inputs{"media_type": "text/plain", "disposition": nil, "raw_body_bytes": int64(0)}}) {
		t.Fatal("empty raw part mismatched", got, err)
	}
	for _, tc := range []struct {
		s    string
		code al.Code
	}{
		{strings.TrimSuffix(original, closing), al.Invalid},
		{original + "never-echo", al.Invalid},
		{top + "preamble\r\n" + opening + first + closing, al.Invalid},
		{top + opening + strings.Replace(first, "quoted-printable", "unknown", 1) + closing, al.Invalid},
		{top + opening + strings.Replace(first, "text/plain; charset=utf-8", "multipart/mixed; boundary=child", 1) + closing, al.Invalid},
		{top + opening + strings.Replace(first, "text/plain; charset=utf-8", "message/rfc822", 1) + closing, al.Invalid},
		{top + opening + "Content-Type: text/plain\r\n" + first + closing, al.Conflict},
		{top + opening + strings.ReplaceAll(first, "\r\n", "\n") + closing, al.Invalid},
		{top + opening + first + "--inventory --\r\n" + closing, al.Invalid},
		{top + opening + strings.Repeat("Content-Type: text/plain\r\n", 1) + "\r\n" + strings.Repeat("x", (256<<10)+1) + "\r\n" + closing, al.Limit},
		{top + strings.Repeat(opening+first, 33) + closing, al.Limit},
		{strings.Repeat("x", (1<<20)+1), al.Limit},
	} {
		out, err := run(tc.s)
		if out != nil || !al.Is(err, tc.code) || strings.Contains(err.Error(), "never-echo") {
			t.Fatal("malformed inventory did not fail closed", tc.code, err)
		}
	}
}

func TestMailMultipartInventoryBoundaryNearMatch(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	const raw = "Content-Type: multipart/mixed; boundary=inventory\n\n--inventory\nContent-Type: text/plain\n\nplus-x--inventory is literal body\n--inventory--\n"
	v, e := c.Invoke(t.Context(), "mail.multipart_inventory@1.0.0", al.Inputs{"message": raw}, al.Limits{})
	if e != nil || v.([]any)[0].(al.Inputs)["raw_body_bytes"] != int64(len("plus-x--inventory is literal body")) {
		t.Fatal("in-line text was interpreted as a boundary", e)
	}
}
