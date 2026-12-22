package std

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGZIPBytes(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerGZIP(reg); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "archive.gzip_"+op+"@1.0.0", in, al.Limits{})
	}
	wrap := base64.StdEncoding.EncodeToString
	for _, raw := range [][]byte{{}, {0, 255, 152, 0, 1}, []byte("Ёж\n")} {
		data := wrap(raw)
		a, err := call("encode_bytes", al.Inputs{"data": data})
		if err != nil {
			t.Fatal(err)
		}
		b, err := call("encode_bytes", al.Inputs{"data": data})
		if err != nil || a != b {
			t.Fatalf("not deterministic: %v", err)
		}
		got, err := call("decode_bytes", al.Inputs{"data": a})
		if err != nil || got != data {
			t.Fatalf("payload mismatch: %v / %v", got, err)
		}
	}
	raw, err := call("encode_bytes", al.Inputs{"data": wrap([]byte("Ёж\n"))})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := call("encode_text", al.Inputs{"text": "Ёж\n"})
	if err != nil || legacy != raw {
		t.Fatalf("legacy encoder bytes changed: %v", err)
	}
	if got, err := call("decode_text", al.Inputs{"data": legacy}); err != nil || got != "Ёж\n" {
		t.Fatalf("legacy text decode changed: %v / %v", got, err)
	}

	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write([]byte{0, 255}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	original := buf.Bytes()
	badCRC := append([]byte(nil), original...)
	badCRC[len(badCRC)-8] ^= 1
	badLength := append([]byte(nil), original...)
	badLength[len(badLength)-4] ^= 1
	for _, bad := range []string{wrap(badCRC), wrap(badLength), wrap(original[:len(original)-1]),
		wrap(append(append([]byte(nil), original...), 0)), wrap(append(append([]byte(nil), original...), original...)),
		wrap(original) + "\n", "Zh=="} {
		if got, err := call("decode_bytes", al.Inputs{"data": bad}); got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("bad framing leaked output: %t / %v", got != nil, err)
		}
	}
	if got, err := call("decode_text", al.Inputs{"data": wrap(original)}); got != nil || !al.Is(err, al.Invalid) {
		t.Errorf("legacy text accepted non-UTF8: %v / %v", got, err)
	}
	limit := wrap(make([]byte, gzipBinaryMaxBytes))
	encoded, e := gzipEncodeBytes(ctx, al.Inputs{"data": limit})
	if e != nil {
		t.Fatal(e)
	}
	if got, e := gzipDecodeBytes(ctx, al.Inputs{"data": encoded}); e != nil || got != limit {
		t.Errorf("exact binary cap refused: %v", e)
	}
	if got, e := gzipEncodeBytes(ctx, al.Inputs{"data": wrap(make([]byte, gzipBinaryMaxBytes+1))}); got != nil || !al.Is(e, al.Limit) {
		t.Errorf("over binary cap accepted: %v", e)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, e := gzipDecodeBytes(canceled, al.Inputs{"data": encoded}); got != nil || !al.Is(e, al.Canceled) {
		t.Errorf("canceled result: %v / %v", got, e)
	}
}
