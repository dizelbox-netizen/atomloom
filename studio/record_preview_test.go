package studio

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordPreviewBounds(t *testing.T) {
	wide := al.Inputs{}
	for i := 0; i <= previewTableMaxCols; i++ {
		wide[fmt.Sprint(i)] = int64(i)
	}
	many := make([]any, previewTableMaxRows+1)
	for i := range many {
		many[i] = al.Inputs{"n": int64(i)}
	}
	kinds := al.Ports{"wide": al.Records, "many": al.Records, "long": al.Array}
	output := al.Inputs{"wide": []any{wide}, "many": many, "long": []any{al.Inputs{"n": strings.Repeat("x", previewTableMaxFieldBytes+1)}}}
	if view := recordPreviewTables(kinds, output); len(view) != 0 {
		t.Fatal(view)
	}
	for i := range 6 {
		key := fmt.Sprint(i)
		kinds[key] = al.Records
		output[key] = []any{al.Inputs{"n": int64(i)}}
	}
	if view := recordPreviewTables(kinds, output); len(view) != 4 || view[0].Output != "0" || view[3].Output != "3" {
		t.Fatal(view)
	}
	reply := al.Inputs{"outputs": strings.Repeat("x", maxResponse-20)}
	attachRecordPreview(reply, kinds, output)
	if _, ok := reply["record_tables"]; ok {
		t.Fatal("table would crowd out raw preview")
	}
}

func TestRecordPreviewTimelineRequiresExactInt64Fields(t *testing.T) {
	row := func(start, end any) al.Inputs {
		return al.Inputs{"start": start, "end": end}
	}
	for _, tc := range []struct {
		name     string
		rows     []any
		eligible bool
	}{
		{"full range", []any{row(int64(math.MinInt64), int64(math.MaxInt64))}, true},
		{"keeps unsorted or overlapping rows", []any{row(int64(7), int64(9)), row(int64(2), int64(8))}, true},
		{"numeric strings", []any{row("2", "4")}, false},
		{"mixed type in later row", []any{row(int64(2), int64(4)), row("4", int64(6))}, false},
		{"empty interval", []any{row(int64(2), int64(2))}, false},
		{"reversed interval", []any{row(int64(4), int64(2))}, false},
		{"null endpoint", []any{row(nil, int64(2))}, false},
		{"unrecognized columns", []any{al.Inputs{"start_ms": int64(0), "end_ms": int64(1)}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table, ok := recordPreviewRows("segments", tc.rows)
			if !ok || table.Timeline != tc.eligible {
				t.Fatalf("%v %v", table, ok)
			}
		})
	}
	table, _ := recordPreviewRows("exact", []any{row(int64(math.MinInt64), int64(math.MaxInt64))})
	if !reflect.DeepEqual(table.Rows, [][]string{{"9223372036854775807", "-9223372036854775808"}}) {
		t.Fatal(table.Rows)
	}
}
