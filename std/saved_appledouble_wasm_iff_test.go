package std

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave44(t *testing.T) {
	b64 := func(s string) string {
		b, e := hex.DecodeString(s)
		if e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(b)
	}
	apple := b64("0005160700020000000000000000000000000000000000000001000000020000002600000003616263")
	aRows := []any{al.Inputs{"id": int64(2), "data_base64": "YWJj"}}
	wasm := b64("0061736d0100000000020161010100")
	wRows := []any{al.Inputs{"id": int64(0), "data_base64": "AWE="}, al.Inputs{"id": int64(1), "data_base64": "AA=="}}
	iff := b64("464f524d00000010494c424d414e4e4f0000000361626300")
	doc := al.Inputs{"form_type": "ILBM", "chunks": []any{al.Inputs{"id": "ANNO", "data_base64": "YWJj"}}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave44AppleRead, al.Inputs{"data": apple}, aRows, al.Inputs{"data": "AA=="}},
		{savedWave44AppleWrite, al.Inputs{"entries": aRows}, apple, al.Inputs{"entries": []any{al.Inputs{"id": int64(1), "data_base64": ""}}}},
		{savedWave44WasmRead, al.Inputs{"data": wasm}, wRows, al.Inputs{"data": b64("0061736d01000000008000")}},
		{savedWave44WasmWrite, al.Inputs{"sections": wRows}, wasm, al.Inputs{"sections": []any{al.Inputs{"id": int64(13), "data_base64": ""}}}},
		{savedWave44IFFRead, al.Inputs{"data": iff}, doc, al.Inputs{"data": b64("464f524d00000010494c424d414e4e4f0000000361626301")}},
		{savedWave44IFFWrite, al.Inputs{"document": doc}, iff, al.Inputs{"document": al.Inputs{"form_type": "BAD", "chunks": []any{}}}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, bad := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(ctx, tc.in); e == nil || v != nil {
			t.Fatal("accepted canceled input")
		}
	}
}
