//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// Uses exact public synthetic fixtures. List/item run against an inert local
// without a registry; only the subsequent explicit preview can dispatch.
func TestStudioWave99To102ManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"storage-wave99", "1dc30ecd350364800ed88a53afe6de5dbd2786aad6a4c8309be94122ce8fb325", "a228e57f9d28f7a01c4f52bd0e805fed92a843c028d839f5abbd053d128a35ce", "1ab1a54ba65194dacb94b513fa4279afc375e0252896011fc7021e9c0940ad8e", "1c11dbbfbddc6cbbd76c2ad1eb75fcc442cd590269ec2a69d5c84b7671762e20"},
		{"spatial-cad-wave100", "8030f0e18ca1e5ebd33f7f3a6aca23b1a8b44d06a21237e37b66710e433ec47b", "a484cbdfbe8f66d1fe4c131ccbcf2549a23071aaaa8b88f101f1745903953758", "86d8bea0331ff38b74214722c45ada7c444557e18412e08201bc48b96e46871d", "af2b5bca005b3b12421c310a5fd6e9721cfbb15bdaa989ed7c9193f422a7d343"},
		{"privacy-wave101", "c7d506486c54d3d6e6f479035afb1ff6e3706e6ae4707b29f606b1700861a6b6", "f6f0e9beacf75fc304717c74002bd7df7479f237e3dc50e2d9b572a8abeb5f57", "e77d1a7d923b8d670038c2109476a02cab4f6b70d86a931968cce6e4967de323", "9e7c71a1fd4113b0e04bbd1f3ab0a9f29ceaafe0512b10469801373bf7425eb5"},
		{"formal-wave102", "a159d5d2dfd0ec87546f595bb2408c8f8103b6a41ca9356f678e5a09b8735190", "f5e8815766d3fc90b534d4815089c70f2e4e7d3c0521fa04bdae68cc35e9b8df", "f8410dd23b086b752cdbedcfa481b7f6d8a54dd217d97d8196b6b20058fcadb1", "7d4e277c25255018f83dfb940ef2add45a7008f08b0c21f56e4fea563cb6ac05"},
	}
	read := func(t *testing.T, id, name, pin string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join("..", "examples", id, name))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != pin {
			t.Fatal("fixture pin", id, name, err)
		}
		return string(raw)
	}
	decode := func(t *testing.T, raw string) al.Inputs {
		t.Helper()
		v, err := al.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		obj, ok := v.(al.Inputs)
		if !ok {
			t.Fatal("expected object")
		}
		return obj
	}
	post := func(t *testing.T, wb *local, path string, args al.Inputs) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		return decode(t, w.Body.String())
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			source := read(t, tc.id, "formula.loom", tc.textPin)
			sourceJSON := read(t, tc.id, "formula.json", tc.jsonPin)
			inputs := read(t, tc.id, "input.json", tc.inputPin)
			if len(source) > 12288 || len(inputs) > 12288 {
				t.Fatal("fixture exceeds bounded loader")
			}
			expected := decode(t, read(t, tc.id, "expected.json", tc.expectedPin))
			inert := &local{slots: make(chan struct{}, 1)}
			list := post(t, inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": tc.id})
			rows, ok := list["items"].([]any)
			if !ok || len(rows) != 1 || list["next_cursor"] != nil || len(list) != 2 {
				t.Fatal("not uniquely searchable")
			}
			row := rows[0].(al.Inputs)
			if len(row) != 5 || row["id"] != tc.id || row["format"] != "loom" {
				t.Fatal("not closed metadata")
			}
			item := post(t, inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": tc.id})
			if len(item) != 4 || item["id"] != tc.id || item["formula"] != source || item["inputs"] != inputs {
				t.Fatal("not exact editable input/source")
			}
			meta := item["meta"].(al.Inputs)
			for _, key := range []string{"label", "kind", "description", "format"} {
				if row[key] != meta[key] {
					t.Fatal("advertisement differs", key)
				}
			}
			help, ok := meta["help"].(string)
			if !ok || !strings.Contains(help, "Вымышлен") || !strings.Contains(help, "Загрузка не запускает формулу") {
				t.Fatal("missing synthetic/no-run disclosure")
			}
			runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
			args := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
			inspect := post(t, runner, "/api/preview", args)
			if inspect["outputs"] != nil || inspect["hash"] == nil {
				t.Fatal("Inspect executed or lacked plan pin")
			}
			graph := inspect["graph"].(al.Inputs)
			authored := decode(t, sourceJSON)
			if !reflect.DeepEqual(graph["inputs"], authored["inputs"]) {
				t.Fatal("typed input contract differs")
			}
			steps := graph["steps"].([]any)
			wanted := map[string]al.Inputs{}
			for _, raw := range authored["steps"].([]any) {
				x := raw.(al.Inputs)
				wanted[x["id"].(string)] = x
			}
			if len(steps) != len(wanted) {
				t.Fatal("missing visible steps")
			}
			kinds := map[string]any{}
			for _, raw := range steps {
				x := raw.(al.Inputs)
				id := x["id"].(string)
				want, ok := wanted[id]
				if !ok || x["operation"] != want["use"] || x["effect"] != "pure" {
					t.Fatal("visible pure atom differs", id)
				}
				deps := map[string]bool{}
				for _, v := range want["with"].(al.Inputs) {
					ref, _ := v.(al.Inputs)["ref"].(string)
					if strings.HasPrefix(ref, "steps.") {
						deps[strings.TrimPrefix(ref, "steps.")] = true
					}
				}
				if got, ok := x["dependencies"].([]any); ok {
					for _, v := range got {
						k := v.(string)
						if !deps[k] {
							t.Fatal("unexpected dependency", id, k)
						}
						delete(deps, k)
					}
				}
				if len(deps) != 0 {
					t.Fatal("missing dependency", id)
				}
				kinds[id] = x["output"]
				delete(wanted, id)
			}
			expectedPorts := al.Inputs{}
			for k, expr := range authored["outputs"].(al.Inputs) {
				ref, ok := expr.(al.Inputs)["ref"].(string)
				if !ok || !strings.HasPrefix(ref, "steps.") {
					t.Fatal("fixture output reference", k)
				}
				kind, ok := kinds[strings.TrimPrefix(ref, "steps.")]
				if !ok {
					t.Fatal("missing producer", k)
				}
				expectedPorts[k] = kind
			}
			if !reflect.DeepEqual(graph["outputs"], expectedPorts) {
				t.Fatal("typed output contract differs")
			}
			args["formula"] = sourceJSON
			other := post(t, runner, "/api/preview", args)
			if other["outputs"] != nil || other["hash"] != inspect["hash"] || other["canonical"] != inspect["canonical"] {
				t.Fatal("dual Inspect differs")
			}
			// Explicit Preview after metadata load and compile-only inspection.
			args["formula"] = source
			args["execute"] = true
			actual := post(t, runner, "/api/preview", args)
			wire, ok := actual["outputs"].(string)
			if !ok || actual["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(t, wire), expected) {
				t.Fatal("explicit synthetic Preview differs")
			}
		})
	}
}
