package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDSVTypedCellAudit(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerCSVSchema(reg); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	schema := al.Inputs{"id": "string", "note": "string", "units": "int64", "ready": "bool"}
	source := "id,note,units,ready\r\n0007,\"Ёж, North\r\nстрока\",01,TRUE\r\n\r\n0008,Мир,-9223372036854775808,false\r\n0009,Ёж,9223372036854775808,true\r\n"
	args := func(text, delimiter string, limit int64) al.Inputs {
		return al.Inputs{"text": text, "delimiter": delimiter, "schema": schema, "example_limit": limit}
	}
	call := func(in al.Inputs) (any, error) {
		return c.Invoke(ctx, "dsv.audit_typed_cells@1.0.0", in, al.Limits{})
	}
	witness := func(record, field, line, col int64, kind string) al.Inputs {
		return al.Inputs{"record": record, "field": field, "line": line, "byte_column": col, "expected": kind}
	}
	want := []any{witness(1, 3, 3, 15, "int64"), witness(1, 4, 3, 18, "bool"), witness(3, 3, 6, 11, "int64")}
	for _, limit := range []int64{0, 2, 3, 128} {
		got, err := call(args(source, "comma", limit))
		expect := al.Inputs{"row_count": int64(3), "invalid_rows": int64(2), "invalid_cells": int64(3),
			"truncated": limit < 3, "issues": want[:min(int(limit), len(want))]}
		if err != nil || !reflect.DeepEqual(got, expect) {
			t.Errorf("limit %d: got %v / %v, want %v", limit, got, err, expect)
		}
	}
	clean := "id;note;units;ready\n0007;Склад;9223372036854775807;true\n"
	got, err := call(args(clean, "semicolon", 2))
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"row_count": int64(1), "invalid_rows": int64(0),
		"invalid_cells": int64(0), "truncated": false, "issues": []any{}}) {
		t.Errorf("clean source: %v / %v", got, err)
	}
	// Native typed decoding must keep rejecting lexical errors rather than
	// returning partially converted values or treating our audit as admission.
	if out, err := c.Invoke(ctx, "dsv.decode_typed@1.0.0",
		al.Inputs{"text": source, "delimiter": "comma", "schema": schema}, al.Limits{}); out != nil || !al.Is(err, al.Invalid) {
		t.Errorf("legacy decoder behavior changed: %v / %v", out, err)
	}
	for _, tc := range []struct {
		text, sep string
		limit     int64
		code      al.Code
	}{
		{source + "incomplete\n", "comma", 0, al.Invalid},
		{source + "x,\"unterminated", "comma", 0, al.Invalid},
		{"id,note,units,units\n", "comma", 1, al.Invalid},
		{"id,note,units,replaced\n", "comma", 1, al.Invalid},
		{source, "pipe", 2, al.Invalid},
		{source, "comma", -1, al.Invalid},
		{source, "comma", 129, al.Invalid},
		{"id,note,units,ready\n0001," + strings.Repeat("z", 65537) + ",1,true\n", "comma", 0, al.Limit},
	} {
		if got, err := call(args(tc.text, tc.sep, tc.limit)); got != nil || !al.Is(err, tc.code) {
			t.Errorf("expected %s/no partial receipt, got %t / %v", tc.code, got != nil, err)
		}
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if out, err := auditDSVTypedCells(canceled, args(source, "comma", 2)); out != nil || !al.Is(err, al.Canceled) {
		t.Errorf("canceled receipt: %v / %v", out, err)
	}
}
