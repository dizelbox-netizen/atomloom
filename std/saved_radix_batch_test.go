package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"testing"
)

func TestSavedRadixBatch(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	cp := b64([]byte{0x80, 0x8c, 0x9f, 0xff, 0})
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"b32enc", savedB32Encode, al.Inputs{"data": "Zm9v"}, "MZXW6===", []al.Inputs{{"data": "Zm9v\n"}, {"data": "!"}}},
		{"b32dec", savedB32Decode, al.Inputs{"text": "MZXW6==="}, "Zm9v", []al.Inputs{{"text": "mzxw6==="}, {"text": "MZXW7==="}, {"text": "MZXW6"}, {"text": "MZXW6===\n"}}},
		{"b58enc", savedB58Encode, al.Inputs{"data": b64([]byte{0, 0, 1})}, "112", []al.Inputs{{"data": "AA="}}},
		{"b58dec", savedB58Decode, al.Inputs{"text": "JxF12TrwUP45BMd"}, b64([]byte("Hello World")), []al.Inputs{{"text": "0"}, {"text": "O"}, {"text": "I"}, {"text": "l"}, {"text": " 1"}}},
		{"cpenc", savedCP1252Encode, al.Inputs{"text": "€ŒŸÿ\x00"}, cp, []al.Inputs{{"text": "Ж"}, {"text": "\u0081"}, {"text": "😀"}}},
		{"cpdec", savedCP1252Decode, al.Inputs{"data": cp}, "€ŒŸÿ\x00", []al.Inputs{{"data": b64([]byte{0x81})}, {"data": b64([]byte{0x8d})}, {"data": b64([]byte{0x8f})}, {"data": b64([]byte{0x90})}, {"data": b64([]byte{0x9d})}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || got != tc.want {
				t.Fatalf("got %#v err %v want %#v", got, e, tc.want)
			}
			for _, bad := range tc.bad {
				if got, e := tc.fn(t.Context(), bad); e == nil || got != nil {
					t.Fatalf("bad accepted %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.fn(ctx, tc.in); e == nil || got != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
	ctx := t.Context()
	for _, f := range []func(context.Context, al.Inputs) (any, error){savedB32Encode, savedB58Encode, savedCP1252Decode} {
		if v, e := f(ctx, al.Inputs{"data": ""}); e != nil || v != "" {
			t.Fatal(v, e)
		}
	}
	for _, f := range []func(context.Context, al.Inputs) (any, error){savedB32Decode, savedB58Decode, savedCP1252Encode} {
		if v, e := f(ctx, al.Inputs{"text": ""}); e != nil || v != "" {
			t.Fatal(v, e)
		}
	}
	zeros := strings.Repeat("1", savedBase58Cap)
	if v, e := savedB58Decode(ctx, al.Inputs{"text": zeros}); e != nil || v != b64(make([]byte, savedBase58Cap)) {
		t.Fatal("exact cap refused")
	}
	if v, e := savedB58Decode(ctx, al.Inputs{"text": zeros + "1"}); e == nil || v != nil {
		t.Fatal("cap accepted")
	}
	if v, e := savedB32Encode(ctx, al.Inputs{"data": b64(make([]byte, savedRadixCap+1))}); e == nil || v != nil {
		t.Fatal("cap accepted")
	}
}
