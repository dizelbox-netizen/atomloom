package std

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func batchBytes(b []byte) al.Inputs { return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)} }
func batchAR(name, body string) string {
	h := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n", name+"/", 0, 0, 0, "100644", len(body))
	if len(body)%2 == 1 {
		return h + body + "\n"
	}
	return h + body
}
func batchDBF() []byte {
	b := make([]byte, 65+4+1)
	b[0] = 3
	binary.LittleEndian.PutUint32(b[4:8], 1)
	binary.LittleEndian.PutUint16(b[8:10], 65)
	binary.LittleEndian.PutUint16(b[10:12], 4)
	copy(b[32:], []byte("ABC"))
	b[43] = 'C'
	b[48] = 3
	b[64] = 13
	copy(b[65:], []byte(" xyz"))
	b[69] = 26
	return b
}
func TestSavedDocumentBatch(t *testing.T) {
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	r1 := al.Inputs{"path": "a", "kind": "file", "bytes": int64(1), "sha256": sum}
	r2 := al.Inputs{"path": "b", "kind": "file", "bytes": int64(1), "sha256": sum}
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"ar", savedARManifest, batchBytes([]byte("!<arch>\n" + batchAR("b", "x") + batchAR("a", "x"))), []any{r2, r1}, []al.Inputs{batchBytes([]byte("!<thin>\n")), batchBytes([]byte("!<arch>\n" + batchAR("a", "x") + batchAR("a", "y"))), batchBytes([]byte("!<arch>\n" + strings.TrimSuffix(batchAR("a", "x"), "\n"))), batchBytes([]byte("!<arch>\n" + batchAR("../bad", "x")))}},
		{"identical", savedIdenticalContent, al.Inputs{"manifest": []any{r2, r1}}, []any{al.Inputs{"sha256": sum, "bytes": int64(1), "paths": []any{"a", "b"}, "count": int64(2)}}, []al.Inputs{{"manifest": []any{r1, r1}}, {"manifest": []any{r1, al.Inputs{"path": "b", "kind": "file", "bytes": int64(2), "sha256": sum}}}, {"manifest": []any{al.Inputs{"path": "a", "kind": "directory", "bytes": int64(0), "extra": nil}}}}},
		{"utf32", savedUTF32, batchBytes([]byte{0, 0, 254, 255, 0, 1, 246, 128, 0, 0, 0, 65}), "🚀A", []al.Inputs{batchBytes([]byte{255, 254, 0, 0, 0, 216, 0, 0}), batchBytes([]byte{0, 0, 254, 255, 0, 17, 0, 0}), batchBytes([]byte{0, 0, 254, 255, 0}), {"data": "Zg==\n"}}},
		{"textbytes", savedTextBytes, batchBytes([]byte("\xef\xbb\xbfA\x00\r\nB\rC\n")), al.Inputs{"bytes": int64(11), "bom": "utf8", "valid_utf8": true, "nul_bytes": int64(1), "crlf": int64(1), "cr": int64(1), "lf": int64(1)}, []al.Inputs{{"data": "!"}, {"data": "Zg="}}},
		{"dbf", savedDBFSchema, batchBytes(batchDBF()), al.Inputs{"record_count": int64(1), "header_bytes": int64(65), "record_bytes": int64(4), "fields": []any{al.Inputs{"name": "ABC", "type": "C", "width": int64(3), "decimals": int64(0), "offset": int64(1)}}}, []al.Inputs{batchBytes(batchDBF()[:66]), batchBytes(append(batchDBF(), 0)), batchBytes([]byte{3})}},
		{"sylk", savedSYLK, al.Inputs{"text": "ID;P\r\nC;X1;Y2;K-9223372036854775808\r\nC;X2;Y2;K\"a;\"\"b\"\r\nC;X3;Y2;KFALSE\r\nE\r\n"}, []any{al.Inputs{"row": int64(2), "column": int64(1), "value": int64(-1 << 63)}, al.Inputs{"row": int64(2), "column": int64(2), "value": "a;\"b"}, al.Inputs{"row": int64(2), "column": int64(3), "value": false}}, []al.Inputs{{"text": "ID;P\nC;X1;Y2;K7;E1+2\nE"}, {"text": "ID;P\nC;X1;Y2;K7\nC;X1;Y2;K8\nE"}, {"text": "ID;P\nC;X1;Y2;K1.0\nE"}, {"text": "ID;P\nC;X0;Y2;K7\nE"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.f(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, err %v want %#v", got, e, tc.want)
			}
			for _, in := range tc.bad {
				if got, e := tc.f(t.Context(), in); e == nil || got != nil {
					t.Fatalf("bad accepted: %#v", got)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tc.f(ctx, tc.in); e == nil || got != nil {
				t.Fatalf("cancel accepted")
			}
		})
	}
}
