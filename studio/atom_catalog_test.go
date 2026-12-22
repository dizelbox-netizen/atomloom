package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioAtomCatalogIsReadOnlyAndPaged(t *testing.T) {
	r := std.Registry()
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "geo.private", Version: "1.0.0", Inputs: al.Ports{"polygon": al.Array}, Output: al.Records, Effect: al.Read, Capabilities: []string{"source.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("catalog exposed execution"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	send := func(query al.Inputs, code int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(al.Inputs{"action": "atom_search", "query": query})
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		wb.ServeHTTP(resp, req)
		if resp.Code != code {
			t.Fatalf("status %d want %d: %s", resp.Code, code, resp.Body.String())
		}
		result, e := al.Decode(resp.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return result.(al.Inputs)
	}
	q := al.Inputs{"text": "geo.", "output": "records", "limit": int64(1)}
	want := []string{"geo.classify_areas_e6", "geo.cross_source_pairs_e6", "geo.decode_points_geojson_e6", "geo.filter_polygon_e6"}
	for i, name := range want {
		page := send(q, 200)["page"].(al.Inputs)
		atoms := page["atoms"].([]any)
		var next any
		if i < len(want)-1 {
			next = name + "@1.0.0"
		}
		if page["total"] != int64(len(want)) || len(atoms) != 1 || atoms[0].(al.Inputs)["name"] != name || page["next"] != next {
			t.Fatal(page)
		}
		q["after"] = next
	}
	q = al.Inputs{"text": "geo.", "inputs": al.Inputs{"polygon": "array"}}
	only := send(q, 200)["page"].(al.Inputs)
	atoms := only["atoms"].([]any)
	if only["total"] != int64(2) || len(atoms) != 2 ||
		atoms[0].(al.Inputs)["name"] != "geo.encode_polygon_geojson_e6" ||
		atoms[1].(al.Inputs)["name"] != "geo.filter_polygon_e6" ||
		strings.Contains(string(mustMarshalCatalog(t, only)), "geo.private") {
		t.Fatal(only)
	}
	send(al.Inputs{"allow": "read"}, 400)
	send(al.Inputs{"inputs": al.Inputs{"polygon": "unknown"}}, 422)
}

func mustMarshalCatalog(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
