package std

import (
	"context"
	"os"
	"reflect"

	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHousePolygonGeometryAndSourceQualifiedRegistry(t *testing.T) {
	point := func(x, y int64) al.Inputs { return al.Inputs{"lon_e6": x, "lat_e6": y} }
	poly := []any{point(0, 0), point(6, 0), point(6, 2), point(2, 2), point(2, 6), point(0, 6)}
	p, _, err := housePolygon(poly)
	if err != nil || !houseInside(p, housePoint{1, 4}) || !houseInside(p, housePoint{2, 4}) ||
		houseInside(p, housePoint{4, 4}) {
		t.Fatalf("concavity/border: %v %v", p, err)
	}
	if _, _, err := housePolygon([]any{point(0, 0), point(6, 6), point(6, 0), point(0, 6)}); !al.Is(err, al.Invalid) {
		t.Fatalf("self-intersection: %v", err)
	}
	row := func(id string, x, y any, minor int64) al.Inputs {
		return al.Inputs{"external_id": id, "title": "geometry-test", "currency": "RUB", "price_minor": minor, "status": "active", "kind": "house", "deal": "sale", "lat_e6": y, "lon_e6": x}
	}
	branch := func(source string, rows []any, previous al.Inputs, stamp int64) (al.Inputs, al.Inputs) {
		t.Helper()
		x, e := propertyPrepareHouses(al.Inputs{"source": source, "capture": al.Inputs{"rows": rows, "captured_at": stamp}, "polygon": poly, "previous": previous})
		if e != nil {
			t.Fatal(e)
		}
		ctx := x.(al.Inputs)
		y, e := reconcilePropertyScan(al.Inputs{"previous": ctx["previous"], "scan": ctx["scan"]})
		if e != nil {
			t.Fatal(e)
		}
		return y.(al.Inputs), ctx
	}
	a, aCtx := branch("avito", []any{row("same", int64(1), int64(4), 123), row("notch", int64(4), int64(4), 20), row("none", nil, nil, 33)}, al.Inputs{}, 1)
	c, cCtx := branch("cian", []any{row("same", int64(2), int64(4), 456)}, al.Inputs{}, 1)
	first, err := propertyCombineHouses(al.Inputs{"avito": a, "cian": c, "avito_context": aCtx, "cian_context": cCtx})
	if err != nil {
		t.Fatal(err)
	}
	merged := first.(al.Inputs)
	if len(merged["listings"].([]any)) != 2 || len(merged["events"].([]any)) != 2 ||
		!reflect.DeepEqual(aCtx["outside"], []any{"notch"}) || !reflect.DeepEqual(aCtx["unknown_location"], []any{"none"}) {
		t.Fatalf("unexpected keys: %#v", merged)
	}
	prior := merged["next_state"].(al.Inputs)
	a, aCtx = branch("avito", []any{row("same", int64(1), int64(4), 124)}, prior, 2)
	c, cCtx = branch("cian", []any{}, prior, 2)
	second, err := propertyCombineHouses(al.Inputs{"avito": a, "cian": c, "avito_context": aCtx, "cian_context": cCtx})
	if err != nil || len(second.(al.Inputs)["listings"].([]any)) != 2 || len(second.(al.Inputs)["events"].([]any)) != 1 {
		t.Fatalf("later snapshot: %#v %v", second, err)
	}
	_, err = propertyPrepareHouses(al.Inputs{"source": "avito", "capture": al.Inputs{"rows": []any{}, "captured_at": int64(3)},
		"polygon": []any{point(0, 0), point(6, 0), point(3, 6)}, "previous": prior})
	if !al.Is(err, al.Conflict) {
		t.Fatalf("new polygon reused old history: %v", err)
	}
}

func TestPreparedKirovWithoutSourceAccessDoesNotCreateObservations(t *testing.T) {
	b, err := os.ReadFile("../examples/house-polygon-registry/kirov-prepared.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := al.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	in := raw.(al.Inputs)
	poly, _, err := housePolygon(in["polygon"].([]any))
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []housePoint{{49461080, 58735460}, {49560120, 58731660}, {49568260, 58721200}, {49569990, 58727060}} {
		if !houseInside(poly, point) {
			t.Fatalf("anchor outside draft: %+v", point)
		}
	}
	branch := al.Inputs{}
	for _, source := range []string{"avito", "cian"} {
		p, err := propertyPrepareHouses(al.Inputs{"polygon": in["polygon"], "capture": in[source], "source": source, "previous": in["previous"]})
		if err != nil {
			t.Fatal(err)
		}
		ctx := p.(al.Inputs)
		report, err := propertyReconcileHouses(al.Inputs{"prepared": ctx})
		if err != nil {
			t.Fatal(err)
		}
		if ctx["scan"] != nil || report.(al.Inputs)["state"].(al.Inputs)["captured_at"] != nil {
			t.Fatal("faked source capture")
		}
		branch[source], branch[source+"_context"] = report, ctx
	}
	got, err := propertyCombineHouses(branch)
	if err != nil {
		t.Fatal(err)
	}
	view := got.(al.Inputs)
	candidates := view["diagnostics"].(al.Inputs)["cian"].(al.Inputs)["unverified_candidates"].([]any)
	if view["observed_sources"] != int64(0) || len(view["listings"].([]any)) != 0 ||
		len(view["events"].([]any)) != 0 || len(candidates) != 2 {
		t.Fatalf("prepared data should only report evidence gaps: %#v", view)
	}
}

func TestReusablePolygonFilterViaNativeCatalog(t *testing.T) {
	point := func(x, y int64) al.Inputs { return al.Inputs{"lon_e6": x, "lat_e6": y} }
	polygon := []any{point(0, 0), point(6, 0), point(6, 2), point(2, 2), point(2, 6), point(0, 6)}
	a, b, c := point(1, 4), point(4, 4), point(2, 4)
	a["label"] = "first"
	c["label"] = "boundary"
	invoke := func(rows []any) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(context.Background(), "geo.filter_polygon_e6@1.0.0", al.Inputs{"rows": rows, "polygon": polygon}, al.Limits{})
	}
	got, err := invoke([]any{a, b, c})
	if err != nil || !reflect.DeepEqual(got, []any{a, c}) {
		t.Fatal(got, err)
	}
	if _, err = invoke([]any{al.Inputs{"lon_e6": "1", "lat_e6": int64(3)}}); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
}
