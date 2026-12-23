package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"testing"
)

func TestSavedBibliographicBatch(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	marc := func(s string) al.Inputs {
		return al.Inputs{"bytes_base64": base64.StdEncoding.EncodeToString([]byte(s))}
	}
	record := "00043nam a2200037   4500" + "001000500000\x1eabcd\x1e\x1d"
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"ris", savedRIS, text("TY  - JOUR\nTI  - Test\nAU  - A\nAU  - B\nER  - \n"), `[{"type":"JOUR","fields":[{"tag":"TI","value":"Test"},{"tag":"AU","value":"A"},{"tag":"AU","value":"B"}]}]`, []al.Inputs{text("TY  - JOUR\nTI  - Test"), text("TI  - Missing\nER  - \n")}},
		{"svm", savedLIBSVM, text("-1 2:0.0 9223372036854775807:-1e+4\n"), `[{"label":"-1","features":[{"index":2,"value":"0.0"},{"index":9223372036854775807,"value":"-1e+4"}]}]`, []al.Inputs{text("1 2:1 2:3"), text("1 0:2"), text("1 1:NaN"), text("1 9223372036854775808:1")}},
		{"arff", savedARFF, text("@relation r\n@attribute a real\n@attribute b {red,blue}\n@data\n1e-2,red\n?,blue\n"), `{"relation":"r","attributes":[{"name":"a","kind":"numeric","values":[]},{"name":"b","kind":"nominal","values":["red","blue"]}],"rows":[{"a":"1e-2","b":"red"},{"a":null,"b":"blue"}]}`, []al.Inputs{text("@relation r\n@attribute x {a,b}\n@data\nc"), text("@relation r\n@attribute x string\n@data\na"), text("@relation r\n@attribute x real\n@attribute x numeric\n@data\n1,2")}},
		{"po", savedPO, text("msgctxt \"menu\"\nmsgid \"Open\"\nmsgstr \"Открыть\"\n\nmsgid \"Empty\"\nmsgstr \"\"\n"), `[{"context":"menu","id":"Open","translation":"Открыть"},{"context":"","id":"Empty","translation":""}]`, []al.Inputs{text("msgid \"x\"\nmsgid_plural \"xs\"\n"), text("msgid \"x\"\nmsgstr \"\\ud800\"\n"), text("msgid \"x\"\nmsgstr \"a\"\nmsgid \"x\"\nmsgstr \"b\"\n")}},
		{"marc", savedMARC, marc(record), `[{"leader":"00043nam a2200037   4500","fields":[{"tag":"001","offset":0,"length":5,"data_base64":"YWJjZA=="}]}]`, []al.Inputs{marc(record[:len(record)-1]), marc(strings.Replace(record, "000500000", "000500001", 1)), al.Inputs{"bytes_base64": "AA="}}},
		{"pls", savedPLS, text("[playlist]\nTitle2=Second\nFile2=local:demo\nLength2=-1\nFile1=fixture\nNumberOfEntries=2\nVersion=2\n"), `[{"index":1,"file":"fixture"},{"index":2,"file":"local:demo","title":"Second","length":-1}]`, []al.Inputs{text("[playlist]\nFile2=x\nNumberOfEntries=1\nVersion=2\n"), text("[playlist]\nFile1=x\nFile1=y\nNumberOfEntries=1\nVersion=2\n"), text("[playlist]\nFİle1=x\nNumberOfEntries=1\nVersion=2\n")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn(t.Context(), tc.in)
			gb, e := json.Marshal(got)
			var expected any
			if json.Unmarshal([]byte(tc.want), &expected) != nil {
				t.Fatal("bad test expected")
			}
			_ = expected
			// Decode numbers losslessly; compare canonical compact JSON.
			var a, b any
			da := json.NewDecoder(strings.NewReader(string(gb)))
			da.UseNumber()
			db := json.NewDecoder(strings.NewReader(tc.want))
			db.UseNumber()
			if err != nil || e != nil || da.Decode(&a) != nil || db.Decode(&b) != nil {
				t.Fatalf("got %s err %v", gb, err)
			}
			aa, _ := json.Marshal(a)
			bb, _ := json.Marshal(b)
			if string(aa) != string(bb) {
				t.Fatalf("got %s want %s", aa, bb)
			}
			for _, bad := range append(tc.bad, al.Inputs{}, text(strings.Repeat("x", savedBibCap+1))) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatalf("invalid accepted %#v", v)
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("canceled accepted")
			}
		})
	}
}
