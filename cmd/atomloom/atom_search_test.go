package main

import (
	"context"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCLIAtomSearchPortFiltersAndCursor(t *testing.T) {
	call := func(args ...string) al.AtomPage {
		t.Helper()
		out, e := command(context.Background(), append([]string{"atom-search"}, args...))
		if e != nil {
			t.Fatal(e)
		}
		return out.(al.AtomPage)
	}
	want := []string{"geo.classify_areas_e6@1.0.0", "geo.cross_source_pairs_e6@1.0.0", "geo.decode_points_geojson_e6@1.0.0", "geo.filter_polygon_e6@1.0.0"}
	args := []string{"--text", "geo.", "--output", "records", "--limit", "1"}
	for i, key := range want {
		page := call(args...)
		next := key
		if i == len(want)-1 {
			next = ""
		}
		if page.Total != len(want) || len(page.Atoms) != 1 || page.Atoms[0].Key() != key || page.Next != next {
			t.Fatal(page)
		}
		args = []string{"--text", "geo.", "--output", "records", "--limit", "1", "--after", page.Next}
	}
	typed := call("--text", "geo.", "--input", "polygon:array", "--output", "records")
	if typed.Total != 1 || typed.Atoms[0].Key() != "geo.filter_polygon_e6@1.0.0" {
		t.Fatal(typed)
	}
	for _, args := range [][]string{{"--input", "a:int64", "--input", "a:int64"}, {"--output", "int64", "--output", "int64"}, {"--limit", "129"}, {"--after", "not-versioned"}} {
		if _, e := command(context.Background(), append([]string{"atom-search"}, args...)); !al.Is(e, al.Invalid) {
			t.Fatalf("invalid flags %v: %v", args, e)
		}
	}
}
