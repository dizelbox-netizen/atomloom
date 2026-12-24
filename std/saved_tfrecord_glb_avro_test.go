package std

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedTFRecordGLBAvro(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	tf, _ := hex.DecodeString("0300000000000000b099490e6162636e57f121")
	records := []any{al.Inputs{"data_base64": "YWJj"}}
	glb := []byte("glTF\x02\x00\x00\x00\x24\x00\x00\x00\x04\x00\x00\x00JSON{}  \x04\x00\x00\x00BIN\x00ABCD")
	doc := al.Inputs{"json_chunk": "{}  ", "bin_base64": "QUJDRA=="}
	sync := make([]byte, 16)
	ocf := []byte("Obj\x01\x02\x16avro.schema\x0c\"null\"\x00")
	ocf = append(ocf, sync...)
	ocf = append(ocf, 2, 0)
	ocf = append(ocf, sync...)
	avro := al.Inputs{"schema_json": "\"null\"", "codec_declared": false, "sync_base64": b64(sync), "blocks": []any{al.Inputs{"count": int64(1), "data_base64": ""}}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedTFRecordRead, al.Inputs{"data": b64(tf)}, records, al.Inputs{"data": b64(tf[:len(tf)-1])}},
		{savedTFRecordWrite, al.Inputs{"records": records}, b64(tf), al.Inputs{"records": []any{al.Inputs{"data_base64": "YQ"}}}},
		{savedGLBRead, al.Inputs{"data": b64(glb)}, doc, al.Inputs{"data": b64(glb[:len(glb)-1])}},
		{savedGLBWrite, al.Inputs{"document": doc}, b64(glb), al.Inputs{"document": al.Inputs{"json_chunk": "{}", "bin_base64": nil}}},
		{savedAvroOCFRead, al.Inputs{"data": b64(ocf)}, avro, al.Inputs{"data": b64(ocf[:len(ocf)-1])}},
		{savedAvroOCFWrite, al.Inputs{"document": avro}, b64(ocf), al.Inputs{"document": al.Inputs{"schema_json": "\"null\"", "codec_declared": false, "sync_base64": "AA==", "blocks": []any{}}}},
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
}
