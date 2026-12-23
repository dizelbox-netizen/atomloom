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
	leaf "github.com/dizelbox-netizen/atomloom/examples/json-leaf-inventory"
	sign "github.com/dizelbox-netizen/atomloom/examples/paired-sign-test"
	temporal "github.com/dizelbox-netizen/atomloom/examples/temporal-split-audit"
	table "github.com/dizelbox-netizen/atomloom/examples/typed-table-header-alignment"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioResearchManagedFixtures(t *testing.T) {
	cases := []struct {
		id, sourceSHA, inputSHA, goldenSHA string
		fixture                            func() (string, string)
		steps                              int
		lastOperation                      string
		edit                               func(al.Inputs, al.Inputs)
		invalid                            func(al.Inputs)
	}{
		{
			id:            "typed-table-header-alignment",
			sourceSHA:     "26facdcf876a4be623c141dce0b66fe5a54a211743b4bb6e82fb0c95fe30639f",
			inputSHA:      "47691774965bf2a73eae232effb698600c5e46c9cfcdf25ec35051fad0c47c9b",
			goldenSHA:     "a14cfdf93bb0bcda8aaa00034a9e5724b4841fce7e19ef79a4bbbfc0d6eb8cc8",
			fixture:       table.Fixture,
			steps:         20,
			lastOperation: "csv.export_typed@1.0.0",
			edit: func(in, want al.Inputs) {
				in["left_csv"] = strings.Replace(in["left_csv"].(string), "0007", "0008", 1)
				want["rows"].([]any)[0].(al.Inputs)["id"] = "0008"
				want["csv"] = strings.Replace(want["csv"].(string), "0007", "0008", 1)
			},
			invalid: func(in al.Inputs) {
				in["left_csv"] = strings.Replace(in["left_csv"].(string), "sku,qty,active", "sku,qty_changed,active", 1)
			},
		},
		{
			id:            "json-leaf-inventory",
			sourceSHA:     "72b694dca6146ab58c705be3f7ff3445c22210f84748c5caea7886696d602e2a",
			inputSHA:      "4829e8a5f0a38165bc5c3d809074a4a2c89dafb8e5c691abfec15114af82fbfa",
			goldenSHA:     "ba25e8f685c4b50d58f7e2acf9fc99eecb2cc49b2d83e4370abccc84c31a0dcb",
			fixture:       leaf.Fixture,
			steps:         3,
			lastOperation: "records.where_equal@1.0.0",
			edit: func(in, want al.Inputs) {
				in["report_text"] = strings.Replace(in["report_text"].(string), "2890001", "2890002", 1)
				for _, raw := range want["leaves"].([]any) {
					row := raw.(al.Inputs)
					if row["pointer"] == "/sources/0/items/0/price" {
						row["value"] = int64(2890002)
					}
				}
			},
			invalid: func(in al.Inputs) {
				in["report_text"] = `{"duplicate":1,"duplicate":2}`
			},
		},
		{
			id:        "temporal-split-audit",
			sourceSHA: "f396d035c89df15d175f6c8fdf6c1d0c8085f0f5048b630ab873180beb7b35d9",
			inputSHA:  "deda3158932facc8e3235407b4f1b0287a98e9cbfbee1a0081e0bb1d11d49078",
			goldenSHA: "ca1306b713173a85bb850f256b8150228edfdb2e200a35f79c5a6f7ac2975257",
			fixture:   temporal.Fixture,
			steps:     61,
			edit: func(in, want al.Inputs) {
				in["rows"].([]any)[2].(al.Inputs)["available"] = int64(14)
				asOf := want["as_of"].(al.Inputs)
				asOf["failed_rows"], asOf["failed_checks"], asOf["issues"] = int64(0), int64(0), []any{}
			},
			invalid: func(in al.Inputs) {
				in["rows"].([]any)[0].(al.Inputs)["partition"] = "unknown-role"
			},
		},
		{
			id:            "paired-sign-test",
			sourceSHA:     "ac03c8c8b2afd88f65a43c4e45bcd9a2e8c0bd4405019c45bd4fac88d4afc5da",
			inputSHA:      "3f798e744d40c0d48325d8567d764f06e9c4f2ac68feac00b8c4198ce768a9bf",
			goldenSHA:     "08e543b496aebad6c06be6ce103fbdff44b97376991700caf9be5026dd71c3ef",
			fixture:       sign.Fixture,
			steps:         3,
			lastOperation: "metrics.paired_sign_test_int@1.0.0",
			edit: func(in, want al.Inputs) {
				row := in["cases"].([]any)[0].(al.Inputs)
				row["right"] = row["left"]
				report := want["report"].(al.Inputs)
				report["right_greater"], report["ties"], report["non_tied"] = int64(7), int64(3), int64(9)
				report["two_sided_probability"] = al.Inputs{"numerator": "23", "denominator": "128"}
			},
			invalid: func(in al.Inputs) {
				rows := in["cases"].([]any)
				rows[1].(al.Inputs)["case_id"] = rows[0].(al.Inputs)["case_id"]
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			decode := func(s string) al.Inputs {
				t.Helper()
				v, err := al.Decode([]byte(s))
				if err != nil {
					t.Fatal(err)
				}
				return v.(al.Inputs)
			}
			marshal := func(v any) string {
				t.Helper()
				raw, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			read := func(name string) string {
				t.Helper()
				raw, err := os.ReadFile(filepath.Join("..", "examples", tc.id, name))
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			digest := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
			source, inputs := tc.fixture()
			golden := read("expected.json")
			if digest(source) != tc.sourceSHA || digest(inputs) != tc.inputSHA || digest(golden) != tc.goldenSHA ||
				source != read("flow.loom") || inputs != read("input.json") {
				t.Fatal("fixture bytes differ from the verified CLI example")
			}
			post := func(wb local, path string, body al.Inputs, status int) al.Inputs {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewBufferString(marshal(body)))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://127.0.0.1:7071")
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, req)
				if w.Code != status {
					t.Fatalf("HTTP %d wanted %d: %s", w.Code, status, w.Body.String())
				}
				return decode(w.Body.String())
			}
			// Listing and hydration require no compiler/evaluator. Metadata must
			// not contain source, inputs or outputs and the loaded source is editable.
			inert := local{slots: make(chan struct{}, 1)}
			list := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": tc.id}, 200)
			items := list["items"].([]any)
			if len(list) != 2 || len(items) != 1 || len(items[0].(al.Inputs)) != 5 ||
				items[0].(al.Inputs)["id"] != tc.id || list["next_cursor"] != nil {
				t.Fatal("list response is not closed metadata")
			}
			loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": tc.id}, 200)
			meta := loaded["meta"].(al.Inputs)
			if len(loaded) != 4 || loaded["id"] != tc.id || loaded["formula"] != source || loaded["inputs"] != inputs ||
				meta["format"] != "loom" || !strings.Contains(meta["help"].(string), "вымышленных") && !strings.Contains(meta["help"].(string), "Вымышленные") {
				t.Fatal("wrong fixture hydration or missing fictional-data boundary")
			}
			wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
			request := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
			inspect := post(wb, "/api/preview", request, 200)
			if inspect["outputs"] != nil {
				t.Fatal("inspection executed formula")
			}
			graph := inspect["graph"].(al.Inputs)["steps"].([]any)
			if len(graph) != tc.steps {
				t.Fatal("missing visible steps", len(graph))
			}
			for _, raw := range graph {
				step := raw.(al.Inputs)
				if step["effect"] != "pure" || step["operation"] == nil {
					t.Fatal("expected inspectable pure native operation", step)
				}
			}
			if tc.lastOperation != "" && graph[len(graph)-1].(al.Inputs)["operation"] != tc.lastOperation {
				t.Fatal("wrong final operation")
			}
			// Existing JSON form has precisely the same canonical execution graph.
			request["formula"] = read("flow.loom.json")
			jsonInspect := post(wb, "/api/preview", request, 200)
			if jsonInspect["outputs"] != nil || jsonInspect["hash"] != inspect["hash"] || jsonInspect["canonical"] != inspect["canonical"] {
				t.Fatal("text and JSON Inspect diverge")
			}
			request["execute"] = true
			run := func() al.Inputs {
				t.Helper()
				reply := post(wb, "/api/preview", request, 200)
				if reply["hash"] != inspect["hash"] {
					t.Fatal("unexpected plan hash")
				}
				return decode(reply["outputs"].(string))
			}
			want := decode(golden)
			if !reflect.DeepEqual(run(), want) {
				t.Fatal("JSON preview differs from the exact golden result")
			}
			request["formula"] = source
			if !reflect.DeepEqual(run(), want) {
				t.Fatal("text preview differs from the exact golden result")
			}
			changed := decode(inputs)
			tc.edit(changed, want)
			request["inputs"] = marshal(changed)
			if !reflect.DeepEqual(run(), want) {
				t.Fatal("edited input did not produce the expected new result")
			}
			bad := decode(inputs)
			tc.invalid(bad)
			request["inputs"] = marshal(bad)
			rejected := post(wb, "/api/preview", request, 422)
			if rejected["outputs"] != nil {
				t.Fatal("rejected input leaked output")
			}
			if unchangedSource, unchangedInputs := tc.fixture(); unchangedSource != source || unchangedInputs != inputs {
				t.Fatal("editing the input mutated the stock example")
			}
			t.Logf("plan %s; %d visible pure native steps; exact text/JSON preview, edited input and refusal passed", inspect["hash"], tc.steps)
		})
	}
}
