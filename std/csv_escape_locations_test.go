package std

import (
	"context"
	"encoding/csv"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCSVExportEscapeLocations(t *testing.T) {
	var r al.Registry
	if err := registerCSVEscapeLocations(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(rows, columns []any) (any, error) {
		return c.Invoke(context.Background(), "csv.export_escape_locations@1.0.0",
			al.Inputs{"rows": rows, "columns": columns}, al.Limits{Bytes: 4 << 20})
	}
	cols := []any{"title", "=3+4"}
	rs := []any{
		al.Inputs{"title": "plain", "=3+4": "=1+2", "ignored": al.Inputs{"x": "=6+7"}},
		al.Inputs{"title": "plain", "=3+4": ""},
		al.Inputs{"title": "-7", "=3+4": "plain"},
	}
	at := func(r, c int64) al.Inputs { return al.Inputs{"row": r, "column": c} }
	want := []any{at(0, 1), at(1, 1), at(3, 0)}
	got, err := call(rs, cols)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wanted only metadata %v; got %v (%v)", want, got, err)
	}

	// Check that the exact coordinates match changes made by the current exporter.
	exported, err := exportCSV(al.Inputs{"rows": rs, "columns": cols})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := csv.NewReader(strings.NewReader(exported.(string))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	original := [][]string{{"title", "=3+4"}, {"plain", "=1+2"}, {"plain", ""}, {"-7", "plain"}}
	actual := []any{}
	for i, row := range parsed {
		for j, s := range row {
			if s != original[i][j] {
				actual = append(actual, at(int64(i), int64(j)))
			}
		}
	}
	if !reflect.DeepEqual(got, actual) {
		t.Fatalf("preview differs from exporter changes: %v vs %v", got, actual)
	}
	got, err = call([]any{}, []any{"title"})
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("wanted non-null empty result; got %v (%v)", got, err)
	}
	for _, tc := range []struct {
		name     string
		rs, cols []any
	}{
		{"no columns", nil, []any{}},
		{"duplicate selected", rs, []any{"title", "title"}},
		{"nonstring name", rs, []any{int64(1)}},
		{"empty name", rs, []any{""}},
		{"oversized name", rs, []any{strings.Repeat("x", 129)}},
		{"missing selected", rs, []any{"absent"}},
		{"nonscalar selected", rs, []any{"ignored"}},
		{"oversized cell", []any{al.Inputs{"title": strings.Repeat("x", 65537)}}, []any{"title"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := call(tc.rs, tc.cols)
			if got != nil || !al.Is(err, al.Invalid) {
				t.Fatalf("wanted no result and invalid_input; got %v (%v)", got, err)
			}
		})
	}
	for _, tc := range []struct {
		name       string
		rows, cols int
		value      string
	}{
		{"row limit", csvEscapeMaxRows + 1, 1, ""},
		{"column limit", 0, csvEscapeMaxCols + 1, ""},
		{"cell limit", 1024, 129, ""},
		{"byte limit", 16, 1, strings.Repeat("x", 65536)},
		{"report limit", 2049, 2, "=1+2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			columns := make([]any, tc.cols)
			row := make(al.Inputs, tc.cols)
			for i := range columns {
				key := string(rune('a' + i))
				columns[i] = key
				row[key] = tc.value
			}
			data := make([]any, tc.rows)
			for i := range data {
				data[i] = row
			}
			got, err := call(data, columns)
			if got != nil || !al.Is(err, al.Limit) {
				t.Fatalf("wanted no result and limit; got %T (%v)", got, err)
			}
		})
	}
}
