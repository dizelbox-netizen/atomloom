package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"testing"
)

func TestSavedBusinessWriters(t *testing.T) {
	records := func(rows ...any) al.Inputs { return al.Inputs{"records": rows} }
	document := func(d al.Inputs) al.Inputs { return al.Inputs{"document": d} }
	edi := al.Inputs{"component": ":", "element": "+", "decimal": ".", "release": "?", "terminator": "'", "segments": []any{al.Inputs{"tag": "UNH", "elements": []any{[]any{"A+B", "C:D"}, []any{"?'."}}}}}
	xfields := []any{"00", "          ", "00", "          ", "ZZ", "SENDER         ", "ZZ", "RECEIVER       ", "260101", "1200", "^", "00501", "000000001", "0", "P", ":"}
	xvals := []string{}
	for _, f := range xfields {
		xvals = append(xvals, f.(string))
	}
	x12 := al.Inputs{"element": "*", "repetition": "^", "component": ":", "terminator": "~", "segments": []any{al.Inputs{"tag": "ISA", "elements": xfields}, al.Inputs{"tag": "IEA", "elements": []any{"0", "000000001"}}}}
	qif := records(al.Inputs{"ordinal": int64(0), "date": "2024-02-29", "amount_minor": int64(-9223372036854775808), "memo": "fixture"})
	ldif := records(al.Inputs{"dn": "cn=fixture", "attributes": []any{al.Inputs{"name": "cn", "value": "fixture"}, al.Inputs{"name": "blob", "value": al.Inputs{"bytes_base64": "AP8="}}}})
	fasta := records(al.Inputs{"id": "fixture", "description": "literal", "sequence": "ACgt-N"})
	fastq := records(al.Inputs{"id": "fixture", "description": "literal", "sequence": "ACgt", "quality": "!#~I"})
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want string
		bad  []al.Inputs
	}{
		{"edi", savedEDIFACTWrite, document(edi), "UNA:+.? 'UNH+A?+B:C?:D+???'?.'", []al.Inputs{document(al.Inputs{"component": ":", "element": ":", "decimal": ".", "release": "?", "terminator": "'", "segments": []any{al.Inputs{"tag": "UNH", "elements": []any{}}}})}},
		{"x12", savedX12Write, document(x12), "ISA*" + strings.Join(xvals, "*") + "~IEA*0*000000001~", []al.Inputs{document(al.Inputs{"element": "*", "repetition": "^", "component": ":", "terminator": "~", "segments": []any{al.Inputs{"tag": "ISA", "elements": []any{"00"}}, al.Inputs{"tag": "IEA", "elements": []any{"0"}}}})}},
		{"qif", savedQIFWrite, qif, "!Type:Bank\nD2024-02-29\nT-92233720368547758.08\nMfixture\n^\n", []al.Inputs{records(al.Inputs{"ordinal": int64(1), "date": "2024-02-29", "amount_minor": int64(0)}), records(al.Inputs{"ordinal": int64(0), "date": "2023-02-29", "amount_minor": int64(0)})}},
		{"ldif", savedLDIFWrite, ldif, "version: 1\n\ndn: cn=fixture\ncn: fixture\nblob:: AP8=\n\n", []al.Inputs{records(al.Inputs{"dn": "cn=fixture", "attributes": []any{al.Inputs{"name": "changetype", "value": "add"}}}), records(al.Inputs{"dn": "cn=fixture", "attributes": []any{al.Inputs{"name": "blob", "value": al.Inputs{"bytes_base64": "AA="}}}})}},
		{"fasta", savedFASTAWrite, fasta, ">fixture literal\nACgt-N\n", []al.Inputs{records(al.Inputs{"id": "a b", "description": "", "sequence": "ACGT"}), records(al.Inputs{"id": "x", "description": "", "sequence": "A C"})}},
		{"fastq", savedFASTQWrite, fastq, "@fixture literal\nACgt\n+\n!#~I\n", []al.Inputs{records(al.Inputs{"id": "x", "description": "", "sequence": "AC", "quality": "!"}), records(al.Inputs{"id": "x", "description": "", "sequence": "AC", "quality": "! "})}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || v != tc.want {
				t.Fatalf("got %q err %v wanted %q", v, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatal("invalid accepted")
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
}
