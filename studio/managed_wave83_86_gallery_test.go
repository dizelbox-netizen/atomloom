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
func TestStudioWave83To86ManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"test-engineering-wave83", "35499b52d293b13a93d64d5e6ef6cf6c96e3a6aedf5c6a4ab7ed6445effca740", "28b96e3829e3ae0baa90b64ecc47b0be19a9fa606fabcd41a3991493d76e910a", "81c0335246fef67f06b74063af49165993a38e53bf17fd05725c8f4d5dbde87f", "ee088aeaea6758d6e5766c165f4fc4653eca4365722a822b114f27e2ba5fe16b"},
		{"spectral-wave84", "713fc03f831753028428a69ede6190038a0ff6a785a1f4a9e77b204db04762d9", "36cc92bf2b910f8b9642d73fff07c7b3b82119bb0cf8398fbc1e47021fe8c003", "85afabddbb779943b5384caa70b4e05b4bcf7cd732450aa3b6230c91638577a5", "eb7f3c4533a7270dd7114b1aaf09a95330d3c32f447418b49e7a609e8262f689"},
		{"tensor-wave85", "b72a2f1fa3e5637db13a42bbb2ff409a1ef8534d19709df6df114256e1bbfaad", "fa65eeb8f69dfac77a3ac1725b7f5c45bffd2dddee66936edac4e7a0286d7d62", "5de8d65821524e4875b3637f740d37f0abdb77885690e3d106503ea70b9f1a78", "edff97f7a4abe96425d7c1eb0c5cd95fbb3c241b293d1718e5d593020ecbdb87"},
		{"factor-wave86", "192db3410f490588977d687f69a56e04c389a0c9b693fc373e8ac144d27e6201", "8a2af43a09ff98ab51755a2facca14a62088b8e9f342b08c04b8d1aac47fc0d8", "01c829a2d3979ce85d18a91f9820aa6a764af5a641190cfe218793902d6d91c0", "90b44c985be119ec6ae583998d539460b17675b84fc61386232306295fa4b4bb"},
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
