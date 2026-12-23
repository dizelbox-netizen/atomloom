package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"testing"
)

func TestSavedBibliographicWriters(t *testing.T) {
	records := func(rows ...any) al.Inputs { return al.Inputs{"records": rows} }
	svm := func(rows ...any) al.Inputs { return al.Inputs{"rows": rows} }
	schema := []any{al.Inputs{"name": "x", "kind": "numeric", "values": []any{}}, al.Inputs{"name": "y", "kind": "nominal", "values": []any{"A", "B"}}}
	arff := func(rows ...any) al.Inputs {
		return al.Inputs{"dataset": al.Inputs{"relation": "r", "attributes": schema, "rows": rows}}
	}
	leader := "00000nam a2200000   4500"
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"ris", savedRISWrite, records(al.Inputs{"type": "JOUR", "fields": []any{al.Inputs{"tag": "AU", "value": "A"}, al.Inputs{"tag": "AU", "value": "B"}}}), "TY  - JOUR\nAU  - A\nAU  - B\nER  - \n", []al.Inputs{records(al.Inputs{"type": "JOUR", "fields": []any{al.Inputs{"tag": "ER", "value": ""}}}), records(al.Inputs{"type": "JOUR", "fields": []any{al.Inputs{"tag": "TI", "value": "a\nb"}}})}},
		{"svm", savedSVMWrite, svm(al.Inputs{"label": "-1", "features": []any{al.Inputs{"index": int64(9223372036854775807), "value": "1e-9"}}}), "-1 9223372036854775807:1e-9\n", []al.Inputs{svm(al.Inputs{"label": "1", "features": []any{al.Inputs{"index": int64(0), "value": "1"}}}), svm(al.Inputs{"label": "NaN", "features": []any{}})}},
		{"arff", savedARFFWrite, arff(al.Inputs{"x": "+1e3", "y": "A"}, al.Inputs{"x": nil, "y": "B"}), "@relation r\n@attribute x numeric\n@attribute y {A,B}\n@data\n+1e3,A\n?,B\n", []al.Inputs{arff(al.Inputs{"x": int64(1), "y": "A"}), arff(al.Inputs{"x": "1", "y": "C"}), arff(al.Inputs{"x": nil, "z": "A"})}},
		{"po", savedPOWrite, records(al.Inputs{"context": "panel", "id": "Open", "translation": "Открыть\n"}), "msgctxt \"panel\"\nmsgid \"Open\"\nmsgstr \"Открыть\\n\"\n\n", []al.Inputs{records(al.Inputs{"context": "", "id": "", "translation": "x"}), records(al.Inputs{"context": "", "id": "x", "translation": "\uFFFD"}), records(al.Inputs{"context": "", "id": "x", "translation": "a"}, al.Inputs{"context": "", "id": "x", "translation": "b"})}},
		{"marc", savedMARCWrite, records(al.Inputs{"leader": leader, "fields": []any{al.Inputs{"tag": "001", "data_base64": "YWJjZA=="}}}), base64.StdEncoding.EncodeToString([]byte("00043nam a2200037   4500" + "001000500000\x1eabcd\x1e\x1d")), []al.Inputs{records(al.Inputs{"leader": leader, "fields": []any{al.Inputs{"tag": "001", "data_base64": "Hg=="}}}), records(al.Inputs{"leader": leader, "fields": []any{al.Inputs{"tag": "001", "data_base64": "QQ==", "length": int64(2), "offset": int64(1)}}})}},
		{"pls", savedPLSWrite, records(al.Inputs{"index": int64(1), "file": "literal:one", "title": "T", "length": int64(-1)}, al.Inputs{"index": int64(2), "file": "literal:two"}), "[playlist]\nFile1=literal:one\nTitle1=T\nLength1=-1\nFile2=literal:two\nNumberOfEntries=2\nVersion=2\n", []al.Inputs{records(al.Inputs{"index": int64(2), "file": "x"}), records(al.Inputs{"index": int64(1), "file": "x\nVersion=1"}), records(al.Inputs{"index": int64(1), "file": "x", "length": int64(-2)})}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || got != tc.want {
				t.Fatalf("got %q err %v want %q", got, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatalf("invalid accepted %v", v)
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
	if v, e := savedRISWrite(t.Context(), records(al.Inputs{"type": "BOOK", "fields": []any{al.Inputs{"tag": "TI", "value": strings.Repeat("a", savedBibWriterCap)}}})); e == nil || v != nil {
		t.Fatal("oversize accepted")
	}
}
