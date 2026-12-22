package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestUTF16Decode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(data, endian, bom string) (any, error) {
		return c.Invoke(context.Background(), "encoding.utf16_decode@1.0.0", al.Inputs{"data": data, "endian": endian, "bom": bom}, al.Limits{})
	}
	enc := base64.StdEncoding.EncodeToString
	wire := func(order binary.ByteOrder, values ...uint16) string {
		b := make([]byte, 2*len(values))
		for i, v := range values {
			order.PutUint16(b[i*2:], v)
		}
		return enc(b)
	}
	for _, tc := range []struct{ data, endian, bom, want string }{
		{wire(binary.LittleEndian, 0xfeff, 0, 0x0410, 0xd83d, 0xdea6, 13, 10, 0xfeff, 0xfffd), "little", "require", "\x00А🚦\r\n\ufeff\ufffd"},
		{wire(binary.BigEndian, 0xfeff, 'A', 0xfeff), "big", "require", "A\ufeff"},
		{wire(binary.BigEndian, 0, 0xfdd0, 0xfffe, 0xffff, 0xdbff, 0xdfff), "big", "forbid", "\x00\ufdd0\ufffe\uffff\U0010ffff"},
		{wire(binary.LittleEndian, 0xfeff), "little", "require", ""},
		{"", "little", "forbid", ""},
		{wire(binary.BigEndian, 0xfffd, 'e', 0x301), "big", "forbid", "\ufffde\u0301"},
	} {
		if got, e := call(tc.data, tc.endian, tc.bom); e != nil || got != tc.want {
			t.Fatal(got, e, tc.want)
		}
	}
	for _, tc := range []struct{ data, endian, bom string }{
		{wire(binary.LittleEndian, 0xfeff), "big", "require"},
		{wire(binary.BigEndian, 0xfeff), "little", "forbid"},
		{wire(binary.LittleEndian, 0xfeff), "little", "forbid"},
		{"", "little", "require"}, {enc([]byte{42}), "little", "forbid"},
		{wire(binary.BigEndian, 0xd800), "big", "forbid"},
		{wire(binary.BigEndian, 0xdead), "big", "forbid"},
		{wire(binary.BigEndian, 0xd800, 'a'), "big", "forbid"},
		{wire(binary.BigEndian, 0xdc00, 0xd800), "big", "forbid"},
		{"AAE=\n", "big", "forbid"}, {"AAF=", "big", "forbid"}, {"AAE", "big", "forbid"},
		{"AAE=", "auto", "forbid"}, {"AAE=", "big", "optional"},
	} {
		if got, e := call(tc.data, tc.endian, tc.bom); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(tc, got, e)
		}
	}
	if got, e := call(enc([]byte(strings.Repeat("a", utf16DecodeBytes+2))), "little", "forbid"); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
}
