package std

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWindows1251Decode(t *testing.T) {
	r := new(al.Registry)
	if err := registerWindows1251Decode(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(data string) (any, error) {
		return c.Invoke(context.Background(), "encoding.windows1251_decode@1.0.0", al.Inputs{"data": data}, al.Limits{})
	}
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for _, tc := range []struct{ raw, want string }{
		{"", ""}, {"\x00\t\r\n A ", "\x00\t\r\n A "}, {"\xa8\xb8\xb9 \xcf\xf0\xe8\xe2\xe5\xf2", "Ёё№ Привет"},
		{"\xef\xbb\xbf", "п»ї"}, // Bytes are decoded literally, never a UTF-8 BOM.
		{"\x80\x97\x99\xbf\xc0\xff", "Ђ—™їАя"},
	} {
		if got, err := call(encode(tc.raw)); err != nil || got != tc.want {
			t.Fatalf("decode: %q, %v; want %q", got, err, tc.want)
		}
	}
	for _, invalid := range []string{"Zg", "Zh==", "Zg==\n", "Zg== ", "/w__", encode("ok\x98"), encode("ok\x98\xff")} {
		if got, err := call(invalid); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("noncanonical/undefined returned a result: present=%t %v", got != nil, err)
		}
	}
	// Exercise the operation's own cap directly: Engine limits can be lower.
	ctx := context.Background()
	wire := encode(strings.Repeat("\xf0", windows1251MaxBytes))
	if got, err := decodeWindows1251Text(ctx, al.Inputs{"data": wire}); err != nil || got != strings.Repeat("р", windows1251MaxBytes) {
		t.Fatalf("exact upper bound failed: %v", err)
	}
	for _, n := range []int{windows1251MaxBytes + 1, windows1251MaxBytes + 2, windows1251MaxBytes + 3} {
		if got, err := decodeWindows1251Text(ctx, al.Inputs{"data": encode(strings.Repeat("A", n))}); got != nil || !al.Is(err, al.Limit) {
			t.Fatalf("over cap at %d: present=%t %v", n, got != nil, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := decodeWindows1251Text(cancelled, al.Inputs{"data": wire}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancellation returned a result: present=%t %v", got != nil, err)
	}
}
