package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestUTF16Encode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ctx := context.Background()
	call := func(text, endian, bom string) (any, error) {
		return c.Invoke(ctx, "encoding.utf16_encode@1.0.0", al.Inputs{"text": text, "endian": endian, "bom": bom}, al.Limits{})
	}
	for _, tc := range []struct {
		text, endian, bom string
		raw               []byte
	}{
		{"", "little", "omit", []byte{}},
		{"", "big", "emit", []byte{0xfe, 0xff}},
		{"\ufeff\x00\U0010ffff\r\n\ufffd", "little", "emit", []byte{0xff, 0xfe, 0xff, 0xfe, 0, 0, 0xff, 0xdb, 0xff, 0xdf, 13, 0, 10, 0, 0xfd, 0xff}},
		{"A\u0301🚦\uFFFE", "big", "omit", []byte{0, 0x41, 3, 1, 0xd8, 0x3d, 0xde, 0xa6, 0xff, 0xfe}},
	} {
		v, e := call(tc.text, tc.endian, tc.bom)
		if e != nil {
			t.Fatal(e)
		}
		got, e := base64.StdEncoding.Strict().DecodeString(v.(string))
		if e != nil || !reflect.DeepEqual(got, tc.raw) {
			t.Fatal(e, got, tc.raw)
		}
		mode := "forbid"
		if tc.bom == "emit" {
			mode = "require"
		}
		back, e := c.Invoke(ctx, "encoding.utf16_decode@1.0.0", al.Inputs{"data": v, "endian": tc.endian, "bom": mode}, al.Limits{})
		if e != nil || back != tc.text {
			t.Fatal(back, e)
		}
	}
	for _, tc := range []struct{ text, endian, bom string }{
		{"\ufefffirst", "little", "omit"}, {"\ufffefirst", "big", "omit"}, {"a", "auto", "emit"}, {"a", "little", "require"},
	} {
		if v, e := call(tc.text, tc.endian, tc.bom); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	edge := strings.Repeat("A", utf16DecodeBytes/2)
	if v, e := call(edge, "little", "omit"); e != nil || len(v.(string)) != base64.StdEncoding.EncodedLen(utf16DecodeBytes) {
		t.Fatal(e)
	}
	if v, e := call(edge, "little", "emit"); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := call(strings.Repeat("🚦", utf16DecodeBytes/4+1), "big", "omit"); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
