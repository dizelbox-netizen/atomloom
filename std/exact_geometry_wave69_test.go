package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func w69P(x, y int64) al.Inputs    { return al.Inputs{"x": x, "y": y} }
func w69Z(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "z": z} }
func w69T(t, x, y int64) al.Inputs { return al.Inputs{"t": t, "x": x, "y": y} }
func w69A(a ...any) []any {
	if a == nil {
		return []any{}
	}
	return a
}
func TestExactGeometryWave69(t *testing.T) {
	a, p, z, q := w69A, w69P, w69Z, w69T
	square := a(p(0, 0), p(4, 0), p(4, 4), p(0, 4))
	face := a(w69IDs(0, 1, 2), w69IDs(0, 2, 3))
	tet := a(w69IDs(0, 2, 1), w69IDs(0, 1, 3), w69IDs(0, 3, 2), w69IDs(1, 2, 3))
	v := a(z(0, 0, 0), z(1, 0, 0), z(0, 1, 0), z(0, 0, 1))
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w69Triangulate, al.Inputs{"points": square}, "triangles", a(w69IDs(3, 0, 1), w69IDs(1, 2, 3))},
		{w69Circle, al.Inputs{"points": square}, "radius_squared", "8"},
		{w69Minkowski, al.Inputs{"left": a(p(math.MaxInt64, 0)), "right": a(p(math.MaxInt64, 0))}, "hull", a(al.Inputs{"x": "18446744073709551614", "y": "0"})},
		{w69Voronoi, al.Inputs{"polygon": square, "sites": a(p(1, 2), p(3, 2)), "site": int64(0)}, "area", "8"},
		{w69Approach, al.Inputs{"left": a(q(0, 0, 0), q(3, 3, 0)), "right": a(q(0, 1, 1), q(3, 1, 1))}, "time", "1"},
		{w69Edges, al.Inputs{"vertex_count": int64(4), "faces": face}, "boundary_cycles", a(w69IDs(0, 1, 2, 3, 0))},
		{w69Orient, al.Inputs{"vertex_count": int64(4), "faces": a(w69IDs(0, 1, 2), w69IDs(0, 3, 2))}, "flipped_faces", w69IDs(1)},
		{w69Links, al.Inputs{"vertex_count": int64(4), "faces": tet}, "classes", a("interior", "interior", "interior", "interior")},
		{w69Volume, al.Inputs{"vertices": v, "faces": tet}, "centroid", al.Inputs{"x": "1/4", "y": "1/4", "z": "1/4"}},
		{w69Sample, al.Inputs{"vertices": square, "faces": face, "values": a(int64(0), int64(4), int64(8), int64(4)), "queries": a(p(2, 2))}, "samples", a(al.Inputs{"found": true, "face": int64(0), "weights": a("1/2", "0", "1/2"), "value": "4"})},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// Exhaustive 15 nonempty subsets of square corners: exact radius squared.
	for m := 1; m < 16; m++ {
		ps := []any{}
		for j, x := range square {
			if m&(1<<j) != 0 {
				ps = append(ps, x)
			}
		}
		want := "8"
		if m == 1 || m == 2 || m == 4 || m == 8 {
			want = "0"
		} else if m == 3 || m == 6 || m == 12 || m == 9 {
			want = "4"
		}
		got, e := w69Circle(t.Context(), al.Inputs{"points": ps})
		if e != nil || got.(al.Inputs)["radius_squared"] != want {
			t.Fatal(m, got, e, want)
		}
	}
	// Exhaustive orientation flips on a tetrahedron; closure repaired in original component orientation.
	for m := 0; m < 16; m++ {
		fs := []any{}
		for i, x := range tet {
			f := append([]any{}, x.([]any)...)
			if m&(1<<i) != 0 {
				f[1], f[2] = f[2], f[1]
			}
			fs = append(fs, f)
		}
		got, e := w69Orient(t.Context(), al.Inputs{"vertex_count": int64(4), "faces": fs})
		if e != nil || got.(al.Inputs)["orientable"] != true {
			t.Fatal(m, got, e)
		}
		vout, e := w69Volume(t.Context(), al.Inputs{"vertices": v, "faces": got.(al.Inputs)["faces"]})
		want := "1/6"
		if m&1 != 0 {
			want = "-1/6"
		}
		if e != nil || vout.(al.Inputs)["signed_volume"] != want {
			t.Fatal(m, vout, e, want)
		}
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w69Triangulate, al.Inputs{"points": a(p(0, 0), p(4, 4), p(0, 4), p(4, 0))}},
		{w69Circle, al.Inputs{"points": a(p(0, 0), p(0, 0))}},
		{w69Voronoi, al.Inputs{"polygon": square, "sites": a(p(0, 0)), "site": int64(0)}},
		{w69Volume, al.Inputs{"vertices": v, "faces": a(w69IDs(0, 1, 2))}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}
