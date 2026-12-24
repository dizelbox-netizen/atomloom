package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSpatialCADWave100Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/spatial-cad-wave100/input.json")
	want := read("../examples/spatial-cad-wave100/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"plane", g100SegmentPlane, []string{"a", "b", "normal", "offset"}},
		{"triangle", g100SegmentTriangle, []string{"a", "b", "triangle"}},
		{"nearest", g100NearestTriangle, []string{"point", "triangle"}},
		{"segments", g100Segments, []string{"a", "b", "c", "d"}},
		{"boxes", g100Boxes, []string{"boxes"}},
		{"moments", g100Moments, []string{"vertices"}},
		{"section", g100Section, []string{"vertices", "normal", "offset"}},
		{"hull", g100Hull, []string{"points"}},
		{"sphere", g100Sphere, []string{"points"}},
		{"delaunay", g100Delaunay, []string{"points"}},
		{"voxel", g100Voxel, []string{"dimensions", "occupied"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
			av, e := al.Decode(a)
			if e != nil {
				t.Fatal(e)
			}
			bv, e := al.Decode(b)
			if e != nil {
				t.Fatal(e)
			}
			a, _ = json.Marshal(av)
			b, _ = json.Marshal(bv)
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestSpatialCADWave100Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{g100SegmentPlane, `{"a":[0,0,0],"b":[1,0,0],"normal":[0,0,0],"offset":0}`, al.Invalid},
		{g100SegmentTriangle, `{"a":[0,0,0],"b":[1,0,0],"triangle":[[0,0,0],[1,0,0],[2,0,0]]}`, al.Invalid},
		{g100NearestTriangle, `{"point":[0,0,0],"triangle":[[0,0,0],[0,0,0],[1,0,0]]}`, al.Invalid},
		{g100Segments, `{"a":[0,0,0],"b":[1000001,0,0],"c":[0,0,0],"d":[1,0,0]}`, al.Limit},
		{g100Boxes, `{"boxes":[{"min":[0,0,0],"max":[0,1,1]}]}`, al.Invalid},
		{g100Moments, `{"vertices":[[0,0,0],[1,0,0],[0,1,0],[1,1,0]]}`, al.Invalid},
		{g100Section, `{"vertices":[[0,0,0],[2,0,0],[0,2,0],[0,0,2]],"normal":[0,0,0],"offset":0}`, al.Invalid},
		{g100Hull, `{"points":[[0,0,0],[1,0,0],[0,1,0],[1,1,0]]}`, al.Invalid},
		{g100Sphere, `{"points":[[0,0,0],[0,0,0]]}`, al.Invalid},
		{g100Delaunay, `{"points":[[0,0,0],[2,0,0],[0,2,0],[0,0,2],[2,2,2]]}`, al.Invalid},
		{g100Voxel, `{"dimensions":[2,2,2],"occupied":[[0,0,0],[0,0,0]]}`, al.Invalid},
		{g100Voxel, `{"dimensions":[17,1,1],"occupied":[]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatal(c.raw, got, e)
		}
	}
	// Full allowed coordinate extrema: volume 8e18 exact decimal.
	v, e := al.Decode([]byte(`{"boxes":[{"min":[-1000000,-1000000,-1000000],"max":[1000000,1000000,1000000]}]}`))
	if e != nil {
		t.Fatal(e)
	}
	got, e := g100Boxes(t.Context(), v.(al.Inputs))
	if e != nil || got.(al.Inputs)["volume"] != "8000000000000000000" {
		t.Fatal(got, e)
	}
}
