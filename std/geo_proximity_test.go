package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGeoGreatCircleWrapAndPoles(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	p := func(x, y int64) al.Inputs { return al.Inputs{"lon_e6": x, "lat_e6": y} }
	for _, tc := range []struct {
		a, b   al.Inputs
		meters int64
	}{
		{p(0, 0), p(1000000, 0), 111195}, {p(179999900, 0), p(-179999900, 0), 22},
		{p(38000000, 90000000), p(-103000000, 90000000), 0},
		{p(0, 0), p(180000000, 0), 20015087},
	} {
		for _, in := range []al.Inputs{{"first": tc.a, "second": tc.b}, {"first": tc.b, "second": tc.a}} {
			got, err := c.Invoke(context.Background(), "geo.great_circle_m_e6@1.0.0", in, al.Limits{})
			if err != nil || got != tc.meters {
				t.Fatalf("distance %#v: %#v %v", in, got, err)
			}
		}
	}
}

func TestGeoCrossSourcePairsRequireUniqueGroupAndStrictCoordinateBounds(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	r := func(id, source, group string, lon, lat int64) al.Inputs {
		return al.Inputs{"id": id, "source": source, "group": group, "lon_e6": lon, "lat_e6": lat}
	}
	a, b := r("z", "one", "wrap", 179999960, 1), r("a", "two", "wrap", -179999960, 2)
	data := []any{a, b,
		r("dup1", "one", "ambiguous", 100, 100), r("dup2", "one", "ambiguous", 100, 100), r("dup3", "two", "ambiguous", 100, 100),
		r("d1", "one", "far", 0, 1), r("d2", "two", "far", 81, 2),
		r("s1", "one", "same", 1, 1), r("s2", "one", "same", 1, 1),
	}
	in := al.Inputs{"rows": data, "lon_tolerance_e6": int64(80), "lat_tolerance_e6": int64(1)}
	call := func() (any, error) {
		return c.Invoke(context.Background(), "geo.cross_source_pairs_e6@1.0.0", in, al.Limits{})
	}
	want := []any{al.Inputs{"first": "a", "second": "z"}}
	if got, err := call(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("pairs: %#v %v", got, err)
	}
	in["rows"] = []any{a, a}
	if got, err := call(); got != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("duplicate id: %#v %v", got, err)
	}
	in["rows"] = []any{r("invalid", "one", "far", 0, 90000001)}
	if got, err := call(); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("invalid latitude: %#v %v", got, err)
	}
}
