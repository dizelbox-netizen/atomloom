package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGeoClassifyAreasExact(t *testing.T) {
	r := new(al.Registry)
	if e := registerGeoAreas(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(areas, rows []any) (any, error) {
		return c.Invoke(context.Background(), "geo.classify_areas_e6@1.0.0", al.Inputs{"areas": areas, "rows": rows}, al.Limits{})
	}
	point := func(x, y int64) al.Inputs { return al.Inputs{"lon_e6": x, "lat_e6": y} }
	rect := func(x1, y1, x2, y2 int64) []any {
		return []any{point(x1, y1), point(x2, y1), point(x2, y2), point(x1, y2)}
	}
	area := func(id string, r []any, holes ...any) al.Inputs {
		return al.Inputs{"id": id, "outer": r, "holes": append([]any{}, holes...)}
	}
	a := area("A", rect(0, 0, 10, 10), rect(2, 2, 6, 6))
	b := area("B", []any{point(4, 0), point(4, 10), point(14, 10), point(14, 0)})
	rows := []any{point(0, 0), point(2, 2), point(4, 2), point(6, 6), point(7, 2), point(16, 2), point(0, 0)}
	expect := []any{}
	for i, r := range rows {
		matches := [][]any{{"A"}, {}, {"B"}, {"B"}, {"A", "B"}, {}, {"A"}}
		holes := [][]any{{}, {"A"}, {"A"}, {"A"}, {}, {}, {}}
		expect = append(expect, al.Inputs{"row": r, "matched_areas": matches[i], "excluded_by_holes": holes[i]})
	}
	got, e := call([]any{a, b}, rows)
	if e != nil || !reflect.DeepEqual(got, expect) {
		t.Fatalf("got %v / %v", got, e)
	}
	refuse := func(want al.Code, areas, rows []any) {
		t.Helper()
		v, e := call(areas, rows)
		if v != nil || !al.Is(e, want) {
			t.Fatalf("want %s got %v / %v", want, v, e)
		}
	}
	for _, bad := range []any{
		area("A", rect(20, 20, 22, 22)),
		area("outside", rect(0, 0, 10, 10), rect(8, 8, 12, 12)),
		area("touch", rect(0, 0, 10, 10), rect(0, 2, 3, 4)),
		area("nested", rect(0, 0, 10, 10), rect(2, 2, 8, 8), rect(3, 3, 4, 4)),
		area("common-edge", rect(0, 0, 10, 10), rect(2, 2, 4, 4), rect(4, 2, 6, 4)),
		area("ambiguous", rect(-90000000, 0, 90000000, 10)),
		area("crossed", []any{point(0, 0), point(10, 10), point(10, 0), point(0, 10)}),
		al.Inputs{"id": "extra", "outer": rect(20, 20, 22, 22), "holes": []any{}, "note": "no"},
	} {
		refuse(al.Invalid, []any{a, bad}, rows)
	}
	badRows := append(append([]any{}, rows...), al.Inputs{"lon_e6": int64(180000001), "lat_e6": int64(0)})
	refuse(al.Invalid, []any{a, b}, badRows)
	manyRows := make([]any, geoAreasMaxRows+1)
	for i := range manyRows {
		manyRows[i] = point(0, 0)
	}
	refuse(al.Limit, []any{a, b}, manyRows)
	tooManyHoles := make([]any, geoAreasMaxHoles+1)
	refuse(al.Limit, []any{area("many", rect(0, 0, 10, 10), tooManyHoles...)}, rows)

	var manyAreas []any
	for i := 0; i < 16; i++ {
		manyAreas = append(manyAreas, area(fmt.Sprintf("%02d", i)+strings.Repeat("x", 126), rect(0, 0, 2, 2)))
	}
	large := make([]any, 512)
	for i := range large {
		large[i] = point(1, 1)
	}
	refuse(al.Limit, manyAreas, large)
	vertices := []any{}
	for i := int64(0); i < 64; i++ {
		vertices = append(vertices, point(i, i*i))
	}
	rings := []any{}
	for i := 0; i < 5; i++ {
		rings = append(rings, area(fmt.Sprint(i), vertices))
	}
	refuse(al.Limit, rings, rows)
}
