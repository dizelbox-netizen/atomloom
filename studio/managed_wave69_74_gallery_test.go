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
func TestStudioWave69To74ManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"geometry-wave69", "352a5261e22094434e90bda15419c3ed5f40f6d8d45ae477aba40ac45473579f", "5139db65347cbe40ee6f00590f6e2ac64e9b9f7cf81215cc239c6a99fc65ea93", "f20ea83cf967cc79200d6efd36886c77c7617a11ada94771742e9e17f5cbd32f", "060e0314ea6dfdeef5e642027177be777e8581c6f3c521015048b63187a7e170"},
		{"ml-wave70", "61c5734c71a36777e668e5238ec9a2b422aa7cb5fc290f8e4544078c6afedad1", "f3cfb25313dd5d5125a5e9b8ed1b3d139c381103aac00070aa6ef7d90d539ed7", "fa462d282de0136b60ae2fdc2df8feeeee7c561f2967cb848fc3774f59cbbab3", "ed4ff0e4e760d8acc612be7a6020e166d1d16fca5928b060dc10d81b7389cc15"},
		{"text-wave71", "ac961e72d29c3529eeea8b2fccd67e6d6356b28bbf5bc6d5751878955041b39f", "b7e5097645f74e8fb23afe8daa8dbb60dd80391f10d3f5215b166c4fb1e5794c", "ac45d72b959d6c5841f43a3689f12f63cb18bd26e3979e9cd90d4fcc6bda4326", "a878f05c9fc8e6d3a1c8f437fdd8dc9c62810e6efb6e8b529c9364f6c9b417cd"},
		{"finance-wave72", "97d2ddd5742e2034e5fb56ed7cb144d618844f374a21fcb6f3fd4d4ea192cf69", "a9098597df2339fda1fbda9b3196227352e7108440894ca04ca1869c961ad00c", "f19743590ae70eb1da4c3d6d00fbf557beb37f8e088803d14c5d76b70afba681", "6ba4fb10677cc0bd31bfab144af8ffa7ec1771646c56e625ebd70b0c4fea795d"},
		{"consistency-wave73", "965dae0b9a650b6b3c29ab9f2ae2a663d98c213c27404dc1ebaec45bec496598", "2666958db32dbf1d92945e3ab434a0bc980bf492c4da64204fc1c1a12d56d882", "ff9d76737d8206582c4bf23a460e83665d5ca8dddb7a4272742767aadf956a66", "bdf2359dcf5dd6bb0803b43a5c550ee2d8bdc4a75b36b1803503718d9e531be2"},
		{"decision-wave74", "57957acccc5e7b48bb29db31f063225cf028f707ead6aadb9028b670fe53fe4b", "ec287d75de228f1f96e5a45cb4800753c5134d7112b23c7873a2ff83a21cc093", "93d454398e843be3bc0065a5084be09f3136d53a7a64f45b3bd9a6f2f6ed1a50", "7e8b32599b3697c4daa3fc8b222a4b6956c245df51c20dafd54ec0e8b9e653ad"},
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
