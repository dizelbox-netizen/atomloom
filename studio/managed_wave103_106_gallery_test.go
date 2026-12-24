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
func TestStudioWave103To106ManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"experiment-wave103", "87622642b8f78fddb6085f3c5f2679623d6f4e688ac9c67ce70fa880ab04f9d3", "42e7ea1f706fdf299e7a3a0a6292d555b33a553cf7da274b7275fedad7042625", "e03939374afd7217bec7150cc43f30a8e32bdc239a39d489a293a76cb564da03", "e3f2145e49ed6b36dfd82db60cfc634f9e822122829cfd1736408f217e6000fd"},
		{"ingestion-wave104", "bce57e37767ab8d77d57ca2c833363307d20fabe15876b524d23a1bb1209d589", "6a8ac124b72523e4162799fb2162416c997624278aee1c3e85badb090dfc2be1", "8568d15f9fe72ac3805b373007f9802178a3cf87495fb5b5ac7e6163f310f317", "ea800708e5bb21295b862ac536630e04a98d6a5f5bcf663eed875ec05562c9b1"},
		{"planning-wave105", "9ce382a01951d37a2bdbcade4c1d54bfc5049dcddb3f3cf0b8e6875e9f32b0cc", "99cd8bb39540b3a7e640517ac5a65267dc1d6745c0ce61a9d03a9b87d030b2fe", "3ab1677c0841be3ffc0907ebcd51a5b3aaeaec0910dd8d13871a3e6a9c5e6c5c", "8edbc4795601a26c061e5511cb1f69f6844abb8c506e4eddec548bf596d3dc0a"},
		{"dom-wave106", "5512a08657779d5b78963b278ec8e175a4553c2142c364a6d45e6b725683ef4f", "8dd17757b044b17c711e0a847c0727f7f62df95bb911a6a236f28b3244479ee6", "2d1b96ee2119f54f0f20ebd3a6e88cee5f915b4af71664d2fd2a04d6ec133bb1", "24e7415231955c2bf06fc7994bb7e3566a1202ae4a127e7ec630272c1201a9cf"},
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
			inputName := "input.json"
			if tc.id == "dom-wave106" {
				inputName = "gallery-input.json"
			}
			inputs := read(t, tc.id, inputName, tc.inputPin)
			if tc.id == "dom-wave106" {
				original := read(t, tc.id, "input.json", "3bf57a6dc97d180d665dd9c581d0b55029591d7ad3dfb72277bd1a600405eef0")
				if !reflect.DeepEqual(decode(t, original), decode(t, inputs)) {
					t.Fatal("compact DOM gallery sample differs from original")
				}
			}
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
