package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedBusinessBatch(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	isaFields := []string{"00", strings.Repeat(" ", 10), "00", strings.Repeat(" ", 10), "ZZ", "SENDER         ", "ZZ", "RECEIVER       ", "260101", "1200", "^", "00501", "000000001", "0", "P", ":"}
	isa := "ISA*" + strings.Join(isaFields, "*") + "~"
	if len(isa) != 106 {
		t.Fatal(len(isa))
	}
	isaWant := make([]any, len(isaFields))
	for i, v := range isaFields {
		isaWant[i] = v
	}
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"edifact", savedEDIFACT, text("UNA:+.? 'UNH+1+A?:B:C+?+'UNT+2+1'"), al.Inputs{"component": ":", "element": "+", "decimal": ".", "release": "?", "terminator": "'", "segments": []any{al.Inputs{"tag": "UNH", "elements": []any{[]any{"1"}, []any{"A:B", "C"}, []any{"+"}}}, al.Inputs{"tag": "UNT", "elements": []any{[]any{"2"}, []any{"1"}}}}}, []al.Inputs{text("UNH+?X'"), text("UNH+1"), text("UNA::.? 'UNH+1'")}},
		{"x12", savedX12, text(isa + "IEA*0*000000001~"), al.Inputs{"element": "*", "repetition": "^", "component": ":", "terminator": "~", "segments": []any{al.Inputs{"tag": "ISA", "elements": isaWant}, al.Inputs{"tag": "IEA", "elements": []any{"0", "000000001"}}}}, []al.Inputs{text(isa + "GS*1~"), text(isa + "IEA*0*000000001~extra")}},
		{"qif", savedQIF, text("!Type:Bank\nD2/29/2024\nT-12.5\nPExample\n^\n"), []any{al.Inputs{"ordinal": int64(0), "date": "2024-02-29", "amount_minor": int64(-1250), "payee": "Example"}}, []al.Inputs{text("!Type:Bank\nD2026-01-01\nT0.001\n^\n"), text("!Type:Bank\nD2026-01-01\n^\n"), text("!Type:Bank\nD2026-01-01\nT1\n")}},
		{"ldif", savedLDIF, text("version: 1\n\ndn: cn=sample\ncn: ex\n ample\nphoto:: AP8=\ntitle: x\ntitle: y\n"), []any{al.Inputs{"dn": "cn=sample", "attributes": []any{al.Inputs{"name": "cn", "value": "example"}, al.Inputs{"name": "photo", "value": al.Inputs{"bytes_base64": "AP8="}}, al.Inputs{"name": "title", "value": "x"}, al.Inputs{"name": "title", "value": "y"}}}}, []al.Inputs{text("dn: cn=a\nphoto:< file:///never\n"), text("dn: cn=a\nchangetype: add\n"), text("dn: cn=a\nphoto:: AA=\n"), text("dn: cn=a\n# comment\n folded\n")}},
		{"fasta", savedFASTA, text(">a description\nACgt\nN-*\n>b\nTT\n"), []any{al.Inputs{"id": "a", "description": "description", "sequence": "ACgtN-*"}, al.Inputs{"id": "b", "description": "", "sequence": "TT"}}, []al.Inputs{text(">a\n"), text("ACGT\n"), text(">a\nAC  GT\n")}},
		{"fastq", savedFASTQ, text("@a desc\nACgt\n+a desc\n!#~I\n"), []any{al.Inputs{"id": "a", "description": "desc", "sequence": "ACgt", "quality": "!#~I"}}, []al.Inputs{text("@a\nAC\n+\n!\n"), text("@a\nAC\n+b\n!!\n"), text("@a\nAC\n+\n !\n")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(got, tc.want) {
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
}
