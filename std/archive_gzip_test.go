package std

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGZIPTextAtoms(t *testing.T) {
	r := new(al.Registry)
	if e := registerGZIP(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, key, value string) (any, error) {
		return c.Invoke(context.Background(), "archive.gzip_"+op+"_text@1.0.0", al.Inputs{key: value}, al.Limits{})
	}
	native := func(raw []byte) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		if _, e := z.Write(raw); e != nil {
			t.Fatal(e)
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	for _, plain := range []string{"", "Текст\n雪 🧪", strings.Repeat("z", gzipTextMaxBytes)} {
		v, e := call("encode", "text", plain)
		if e != nil {
			t.Fatal(e)
		}
		again, e := call("encode", "text", plain)
		if e != nil || again != v {
			t.Fatal("non deterministic gzip")
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(v.(string))
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(raw[:10], []byte{31, 139, 8, 0, 0, 0, 0, 0, 0, 255}) {
			t.Fatalf("unexpected header %v", raw[:10])
		}
		got, e := call("decode", "data", v.(string))
		if e != nil || got != plain {
			t.Fatalf("roundtrip error: %v", e)
		}
	}
	one := native([]byte("example"))
	crc := bytes.Clone(one)
	crc[len(crc)-8] ^= 1
	trailer := bytes.Clone(one)
	trailer[len(trailer)-1] ^= 1
	b64 := base64.StdEncoding.EncodeToString
	for _, tc := range []struct {
		name, value string
		code        al.Code
	}{
		{"malformed", "**==", al.Invalid},
		{"noncanonical pad bits", "AB==", al.Invalid},
		{"missing padding", "AA", al.Invalid},
		{"newlines", b64(one) + "\n", al.Invalid},
		{"non gzip", b64([]byte("text")), al.Invalid},
		{"invalid unicode", b64(native([]byte{0xff})), al.Invalid},
		{"truncated", b64(one[:len(one)-1]), al.Invalid},
		{"checksum", b64(crc), al.Invalid},
		{"size trailer", b64(trailer), al.Invalid},
		{"concatenated", b64(append(bytes.Clone(one), one...)), al.Invalid},
		{"trailing", b64(append(bytes.Clone(one), 0)), al.Invalid},
		{"decompressed limit", b64(native(bytes.Repeat([]byte{'z'}, gzipTextMaxBytes+1))), al.Limit},
		{"compressed length at encoded boundary", b64(make([]byte, gzipCompressedMaxBytes+1)), al.Limit},
		{"encoded limit", strings.Repeat("A", base64.StdEncoding.EncodedLen(gzipCompressedMaxBytes)+4), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := call("decode", "data", tc.value)
			if v != nil || !al.Is(e, tc.code) {
				t.Fatalf("%v %v want %s", v, e, tc.code)
			}
		})
	}
	if v, e := call("encode", "text", strings.Repeat("z", gzipTextMaxBytes+1)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := gzipEncodeText(al.Inputs{"text": string([]byte{0xff})}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
