package std_test

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestGeoJSONPolygonClosedReview(t *testing.T) {
	const decode = "geo.decode_polygon_geojson_e6@1.0.0"
	const encode = "geo.encode_polygon_geojson_e6@1.0.0"
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	var roster []string
	for _, spec := range c.Atoms.Catalog() {
		if strings.HasSuffix(spec.Name, "_polygon_geojson_e6") {
			roster = append(roster, spec.Name+"@"+spec.Version)
		}
	}
	if !reflect.DeepEqual(roster, []string{decode, encode}) {
		t.Fatal("GeoJSON codec behavior roster changed", roster)
	}
	const input = `{"coordinates":[[[-80.123456,12.25],[-79.123456,12.25],[-79.123456,12.250001],[-80.123456,12.25]]],"type":"Polygon"}`
	point := func(x, y int64) al.Inputs { return al.Inputs{"lon_e6": x, "lat_e6": y} }
	want := []any{point(-80123456, 12250000), point(-79123456, 12250000), point(-79123456, 12250001)}
	got, err := c.Invoke(t.Context(), decode, al.Inputs{"text": input}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("exact decode failed: %v, %v", got, err)
	}
	const expected = `{"type":"Polygon","coordinates":[[[-80.123456,12.250000],[-79.123456,12.250000],[-79.123456,12.250001],[-80.123456,12.250000]]]}`
	text, err := c.Invoke(t.Context(), encode, al.Inputs{"polygon": got}, al.Limits{})
	if err != nil || text != expected {
		t.Fatalf("canonical encoding failed: %v %v", text, err)
	}
	again, err := c.Invoke(t.Context(), decode, al.Inputs{"text": text}, al.Limits{})
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Fatal("exact inverse failed", err)
	}
	for name, s := range map[string]string{
		"duplicate":         strings.Replace(input, `"type":"Polygon"`, `"type":"Polygon","ty\u0070e":"Polygon"`, 1),
		"trailing":          input + `{}`,
		"exponent":          strings.Replace(input, "12.25", "1225e-2", 1),
		"precision":         strings.Replace(input, "12.25", "12.2500000", 1),
		"3D":                strings.Replace(input, "12.25]", "12.25,5]", 1),
		"unknown":           strings.Replace(input, `"type":"Polygon"`, `"type":"Polygon","label":"never-echo"`, 1),
		"string coordinate": strings.Replace(input, "12.25", `"12.25"`, 1),
		"hole":              `{"type":"Polygon","coordinates":[[[0,0],[2,0],[0,2],[0,0]],[[0,0],[1,0],[0,1],[0,0]]]}`,
		"open":              `{"type":"Polygon","coordinates":[[[0,0],[2,0],[0,2],[0,1]]]}`,
		"clockwise":         `{"type":"Polygon","coordinates":[[[0,0],[0,2],[2,0],[0,0]]]}`,
		"crossed":           `{"type":"Polygon","coordinates":[[[0,0],[2,2],[0,2],[2,0],[0,0]]]}`,
		"repeated vertex":   `{"type":"Polygon","coordinates":[[[0,0],[2,0],[0,2],[2,0],[0,0]]]}`,
		"pole":              `{"type":"Polygon","coordinates":[[[0,89],[2,89],[0,90],[0,89]]]}`,
		"out of range":      `{"type":"Polygon","coordinates":[[[178,0],[180.000001,0],[179,1],[178,0]]]}`,
		"antimeridian":      `{"type":"Polygon","coordinates":[[[179,0],[-179,1],[178,1],[179,0]]]}`,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := c.Invoke(t.Context(), decode, al.Inputs{"text": s}, al.Limits{})
			if out != nil || !al.Is(err, al.Invalid) || strings.Contains(err.Error(), "never-echo") {
				t.Fatal("invalid GeoJSON not safely rejected", err)
			}
		})
	}
	for _, points := range [][]any{{want[0], want[2], want[1]}, {want[0], want[1], want[2], want[0]}, {want[0], want[1], point(0, 90_000_000)}} {
		got, err := c.Invoke(t.Context(), encode, al.Inputs{"polygon": points}, al.Limits{})
		if got != nil || !al.Is(err, al.Invalid) {
			t.Fatal("export accepted unsupported input", err)
		}
	}
	for _, s := range []string{strings.Repeat(" ", (32<<10)+1), `{"type":"Polygon","coordinates":[[` + strings.Repeat("[0,0],", 65) + "[0,0]]]}"} {
		got, err := c.Invoke(t.Context(), decode, al.Inputs{"text": s}, al.Limits{})
		if got != nil || !al.Is(err, al.Limit) {
			t.Fatal("limit was not enforced", err)
		}
	}
}
