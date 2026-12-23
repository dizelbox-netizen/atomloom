package webdata

import (
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func savedPartsInput(body string) al.Inputs {
	return al.Inputs{"content_type_values": []any{"multipart/form-data; boundary=demo"}, "body_base64": base64.StdEncoding.EncodeToString([]byte(body))}
}

func TestSavedMultipartInventory(t *testing.T) {
	head := "--demo\r\nContent-Disposition: form-data; name=\"repeat\"\r\n\r\n"
	file := "--demo\r\nContent-Disposition: form-data; name=repeat; filename=\"private-path\"\r\nContent-Type: application/octet-stream\r\n\r\n"
	for _, payload := range []string{"", "\x00\xff\r\n", "payload\r\n--demoX\r\n--demo--x", "\r\n--dem\r\nvalue-private"} {
		raw := head + payload + "\r\n" + file + "\x01\x02\r\n--demo--\r\n"
		got, err := inventorySavedMultipart(t.Context(), savedPartsInput(raw))
		want := []any{al.Inputs{"name": "repeat", "kind": "field", "body_bytes": int64(len(payload))}, al.Inputs{"name": "repeat", "kind": "file", "body_bytes": int64(2)}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("expected exact inventory", err)
		}
	}
	got, e := inventorySavedMultipart(t.Context(), savedPartsInput("--demo--\r\n"))
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal("explicit empty", e)
	}
}

func TestSavedMultipartRefusalsAndCaps(t *testing.T) {
	head := "--demo\r\nContent-Disposition: form-data; name=field\r\n\r\n"
	end := "--demo--\r\n"
	good := head + "payload\r\n" + end
	for _, raw := range []string{
		"preamble\r\n" + good, good + "epilogue", strings.ReplaceAll(good, "\r\n", "\n"), strings.TrimSuffix(good, "\r\n"),
		head + "payload", head + "one\r\n--demo\r\nContent-Disposition: form-data; name=canary; name=x\r\n\r\nbad\r\n" + end,
		strings.Replace(good, "Content-Disposition", "Content-Dİsposition", 1),
		strings.Replace(good, "name=field", "name=\"field\tname\"", 1),
		strings.Replace(good, "name=field", "name=field; filename*=bad", 1),
		strings.Replace(good, "\r\n\r\n", "\r\nContent-Transfer-Encoding: base64\r\n\r\n", 1),
		strings.Replace(good, "\r\n\r\n", "\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n", 1),
		strings.Replace(good, "\r\n\r\n", "\r\ncontent-disposition: form-data; name=x\r\n\r\n", 1),
	} {
		if v, e := inventorySavedMultipart(t.Context(), savedPartsInput(raw)); v != nil || !al.Is(e, al.Invalid) || strings.Contains(e.Error(), "canary") {
			t.Fatal("expected opaque refusal", e)
		}
	}
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{strings.Repeat(head+"\r\n", 64) + end, true},
		{strings.Repeat(head+"\r\n", 65) + end, false},
		{head + strings.Repeat("x", formBodyCap-len(head)-len(end)-2) + "\r\n" + end, true},
		{head + strings.Repeat("x", formBodyCap-len(head)-len(end)-1) + "\r\n" + end, false},
	} {
		v, e := inventorySavedMultipart(t.Context(), savedPartsInput(tc.raw))
		if tc.ok && (e != nil || v == nil) || !tc.ok && (v != nil || !al.Is(e, al.Limit)) {
			t.Fatal("wrong budget edge", e)
		}
	}
	in := savedPartsInput(good)
	in["body_base64"] = "AB=="
	if v, e := inventorySavedMultipart(t.Context(), in); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal("noncanonical base64", e)
	}
}
