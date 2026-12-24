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
func TestStudioWave63To68ManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"finite-game-wave63", "6b0407bf14ba496549cc47ced3ef2b54f7162edbbe41e3ac12d2ae2f24636f8d", "1c905b7f18605f9d17a954c316a7ca74c2b99972ead9084ddbe081e9519b40b4", "8fb0f12251bb647f64f476f27d1e4e81d0645286cf309129ecdc8d6fa4c62aa6", "6bf386807ded357457bba812418f8acf176eab6669a90c094edee954bec7a053"},
		{"spatial-wave64", "8e96d70c0e4883f28f503f5a79a61ae26de0f65a8eaebd486c7e7714928013ec", "8542e5cae2b34d51295b20c7878118310cc0d7694ea10471ee21f81118f1401e", "d2657bbdd27565f207243f68d155021bcd59f4362185b826043eaac51a293d44", "4b1c00722924abafed8561e0b1cc8f5accda87fa434be84ba5a4e85964be05c7"},
		{"finite-model-wave65", "b8c5901fc5622777f30abf00432754ffc6ba2cda2434845f25e35051f35b1370", "080dd5b8c8f455bf6c23a27ff1e10082c9a18cb560cc81cffdb6b22421848f9f", "7c92703b7bbd308cc7bbb50b9ef1f04277fe925265ee96aa9f0923aa3267a3dc", "e4d85eb46103452e4ee61455f6a62329bae05b3deb6d7f1c72ec2f5854173c72"},
		{"reliability-wave66", "9f32bd6b20456509325e7591f55b892fd07d7947d2f42f0f2958b2a593d907d7", "c4cf600b70778bc514565ac8e5d35cd9ae56c7649f9ec8337da06047cf4ac248", "f0ce6c176d9030515bb3111bac73ec298dd1ecc763939de1daee5adb6c2b4fed", "f6acfca4704162643e0f454f69a77b1c755f3293862af0896093c87861988683"},
		{"constraint-wave67", "83b957c29c3f833b97947a5a54825996988bcea9975d790544d4b6f1fd9a9a93", "99ae33b46efc5782af79feb2e37294bec3a1c2d586d65a6aa3ff652bd582892a", "ea2e97fedc196b820ea1c924a7fad90c689897117a5edd711cc8cce2aec8bd99", "96c0aa298bd53621cf9744cc0f9e4a74905cc9394e8d0c037079e0da049065af"},
		{"timeseries-wave68", "6f36d4a669071903adec9ca65eec31e44e06893983381bc605bc5b53266b21ca", "af3c24f4fa8eafd1ff13baa750b51b5278c14b43fce84f40bb21fbfc14c8fed2", "3701d8efde5ea62a25db48948c5654d49d10ee81d6ee9d98ff5c735c41f99e01", "af14edd0957b4182f499bcabf581b375b9e21062c06bf8b1844d432acd170c6d"},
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
