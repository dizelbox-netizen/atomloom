package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"mime"
	"strings"
	"testing"
)

func TestMailReportEML(t *testing.T) {
	r := new(al.Registry)
	if e := registerMailReportEML(r); e != nil {
		t.Fatal(e)
	}
	if e := registerMailPlainBody(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(subject, body string) (any, error) {
		return c.Invoke(context.Background(), "mail.encode_plain_report_eml@1.0.0", al.Inputs{"subject": subject, "body": body}, al.Limits{})
	}
	subject := strings.Repeat("Й ", 11) + "=?UTF-8?B?QUJD?= " + strings.Repeat(" отчёт", 7)
	for _, body := range []string{"", "\n", "a\n\n\tб\nlast", "prefix\n\n", "right spaces \t"} {
		v, e := call(subject, body)
		if e != nil {
			t.Fatal(e)
		}
		wire := v.(string)
		if again, e := call(subject, body); e != nil || v != again {
			t.Fatalf("different emitted bytes: %v", e)
		}
		prefix, _, ok := strings.Cut(wire, "\r\nMIME-Version:")
		decoded, e := new(mime.WordDecoder).DecodeHeader(strings.ReplaceAll(strings.TrimPrefix(prefix, "Subject: "), "\r\n ", " "))
		if !ok || e != nil || decoded != subject {
			t.Fatalf("exact folded subject: %q / %v", decoded, e)
		}
		for _, line := range strings.Split(wire, "\r\n") {
			if len(line) > 76 || strings.ContainsAny(line, "\r\n") {
				t.Fatal("noncanonical wire line")
			}
		}
		got, e := c.Invoke(context.Background(), "mail.decode_plain_text_body@1.0.0", al.Inputs{"message": wire}, al.Limits{})
		if e != nil || got != strings.ReplaceAll(body, "\n", "\r\n") {
			t.Fatalf("native body = %q/%v", got, e)
		}
	}
	refuse := func(want al.Code, subject, body string) {
		t.Helper()
		if v, e := call(subject, body); v != nil || !al.Is(e, want) {
			t.Fatalf("want %s, got present=%t %v", want, v != nil, e)
		}
	}
	for _, bad := range []string{"", " \u00a0 ", "Line\nOther", "Subject\r\nBcc: no", "x\x00", "tab\there", "test\x7f"} {
		refuse(al.Invalid, bad, "body")
	}
	for _, bad := range []string{"a\r", "a\r\n", "a\x00", "a\x7f"} {
		refuse(al.Invalid, "Subject", bad)
	}
	exact := strings.Repeat("\n", 32768)
	if v, e := call(strings.Repeat("x", 160), exact); v == nil || e != nil {
		t.Fatalf("boundary %v", e)
	}
	refuse(al.Limit, "Subject", exact+"x")
	refuse(al.Limit, strings.Repeat("x", 161), "")
}
