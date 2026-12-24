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
func TestStudioWave75To80EvidenceManagedFixtures(t *testing.T) {
	cases := []struct{ id, textPin, jsonPin, inputPin, expectedPin string }{
		{"raster-science-wave75", "69be1edbe832c52eb314779669e400706893636cd7387654222c275ea7c5dfef", "118280e00d4fa0880050260cd3f195ed42a5159bfdf949e184f7c0d6f9d843e9", "874966bf50ef18f3d8499145ab7db46ab3b0a22bcf1a1c6ada56ecf4184cd414", "6f529c8d3478e29ef9264003f86742d643aeda2a7b40d6f42bdac11be9c7d230"},
		{"science-wave76", "86b67c0039c8fe599247e81f47c82c6a8021f59812f9c3b0af501905bfbabb58", "dfbe3dbc00b4f6beb5c7d7fe8ddf1aa93069a7df1663ba1aaed2eb8c83680c01", "7a3351ac4c481d473bae2c07854c149919532e34ca20f633978d1b680ad44036", "eff9d3b7f2b583bbeee46a7bc23b56492b00c56238e2830cb9522dbdba3a2724"},
		{"worksheet-wave77", "f78a243ce861c3f0fe0591271208351aae48499644f7bf1de7e6bc227b253bc7", "7f85965d972b6230a3d789f20ae111cf0a2891f9f36e4901b91b51338a8c4b9c", "7829f65f61422591d7aef3075ece549fe868a2e20e869f9f9432ff940f73cd54", "e1285472a4670e16d73ef7768b9f84a2cccb4703271a6d983d28a606ab14c20c"},
		{"mining-wave78", "74e961800f50309e2e935ac516cd51e20b4a051efb4932599aa74b0face5b30e", "94701464391bc8204b18ebac3469ea4618ae749aaa9175d50a3d6b36f346f629", "7b4c76a3edc25d5027dda30dc8238db1f2c40b12976ef5918fc4ef8645b8c4b8", "edd3e7202163b00b104d09120679073db497bee0aa900ba0109f3b22b88c0487"},
		{"logistics-wave79", "48ee21b5cbecb07c17329e30d2d1781ef999a8df6d7b541cc8018687c2e250ff", "1f471e3525f861b1f4b9618943160d1c29ccb3d32ea18fb2cedce405f60fa5fd", "0959dc9c661f5a8759c6bcdbf3d12972d6d79aec7b06376298b42bb1ec3f542c", "709521f9bf985b17ce6f95e7cb39e965137da7edee602b5d0a182db11088752e"},
		{"robust-wave80", "df142b7540cc10f0e6ea4861516dba4037313d8d7612ec2c3778f80de587b817", "f4d632c35be2394c25c359cc0ffb97c785c084996723117c809351c3f5fc78d5", "a902e02b257a207dcd87cde6dd81a694b837eba4841fef677e054cc30397b816", "7c58d760aa9d8d3fd43d5c70d93577a5db8678eb12cdf46afe6d59ef35e1521a"},
		{"synthetic-evidence-audit-lab", "4af35ac53f11f7bf9e40d8b3c4454443e381099b2bf997aff7e11855a04a6ab9", "1a541f9adc00b137056e8086b63d78dc5f3d9e1d7d526873d822bfe11bbe77bb", "64d2c02564b12bc8a9c78b526c2281d4fea00c9784acda71d57b628bc11b29f9", "a8a515116d6bb725492e795c5b345ac1eb2bb8233be6c818b7cea6af627c6b59"},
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
