package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedASCIIASN1(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	data := b64([]byte{0x86, 0x4f, 0xd2, 0x6f, 0xb5, 0x59, 0xf7, 0x5b})
	img := al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(3), "max_sample": int64(65535), "samples": []any{int64(0), int64(1), int64(65535)}}
	pnm := b64([]byte("P3\n1 1\n65535\n0 1 65535\n"))
	rows := []any{al.Inputs{"class": int64(2), "constructed": true, "tag": int64(31), "data_base64": "QQ=="}, al.Inputs{"class": int64(0), "constructed": false, "tag": int64(4), "data_base64": ""}}
	tlv := b64([]byte{0xbf, 0x1f, 1, 'A', 4, 0})
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedZ85Encode, al.Inputs{"data": data}, "HelloWorld", al.Inputs{"data": "QQ=="}},
		{savedZ85Decode, al.Inputs{"text": "HelloWorld"}, data, al.Inputs{"text": "#####"}},
		{savedASCIIImageRead, al.Inputs{"data": b64([]byte("P3 # note\r\n1 1\n65535\n0 1 65535\n"))}, img, al.Inputs{"data": b64([]byte("P2\n1 1\n2\n3\n"))}},
		{savedASCIIImageWrite, al.Inputs{"image": img}, pnm, al.Inputs{"image": al.Inputs{"width": int64(1)}}},
		{savedASN1Read, al.Inputs{"data": tlv}, rows, al.Inputs{"data": b64([]byte{4, 128, 0, 0})}},
		{savedASN1Write, al.Inputs{"records": rows}, tlv, al.Inputs{"records": []any{al.Inputs{"class": int64(0), "constructed": false, "tag": int64(0), "data_base64": ""}}}},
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
			t.Fatal("cancel accepted")
		}
	}
	for _, data := range [][]byte{{4, 0x81, 0x01, 'a'}, {0x9f, 0x80, 0x1f, 0}, {0x9f, 0x1e, 0}, {4, 2, 1}, {0, 0}} {
		if v, e := savedASN1Read(t.Context(), al.Inputs{"data": b64(data)}); e == nil || v != nil {
			t.Fatalf("accepted malformed %x", data)
		}
	}
	if v, e := savedZ85Decode(t.Context(), al.Inputs{"text": strings.Repeat("0", savedLegacyWriterCap/4*5+5)}); e == nil || v != nil {
		t.Fatal("cap accepted")
	}
}
