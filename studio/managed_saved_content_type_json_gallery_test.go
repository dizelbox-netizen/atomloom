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
	fixture "github.com/dizelbox-netizen/atomloom/examples/saved-content-type-json"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioSavedContentTypeJSONManagedFixture(t *testing.T) {
	const id = "saved-content-type-json"
	source, sample := fixture.Fixture()
	pin := func(data, sha string) {
		t.Helper()
		if fmt.Sprintf("%x", sha256.Sum256([]byte(data))) != sha {
			t.Fatal("fixture differs from exact CLI example")
		}
	}
	pin(source, "79d230b347077bbd66067ac6de0750167f6193db6363da09dbcd1e9039475eb7")
	pin(sample, "b7a196ba8b5dcd14aa74cfc67450cd6c10a793829308a164b117237a561d10a3")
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
	post := func(wb *local, path string, data al.Inputs, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewBufferString(marshal(data)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d expected %d: %s", w.Code, status, w.Body.String())
		}
		return decode(w.Body.String())
	}
	// Discovery and hydration need no registry/evaluator.
	inert := &local{slots: make(chan struct{}, 1)}
	meta := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
	wantMeta := al.Inputs{"id": id, "label": "Проверить тип сохранённого JSON-ответа", "kind": "Контроль данных · текст .loom", "description": "Разбирает Content-Type и читает сохранённый JSON только при совпадении с заданными условиями.", "format": "loom"}
	if !reflect.DeepEqual(meta, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("non-inert or incorrect metadata")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong lazy fixture")
	}
	help := loaded["meta"].(al.Inputs)["help"].(string)
	if !strings.Contains(help, "не общее требование JSON") || !strings.Contains(help, "не обращается к сайту") {
		t.Fatal("missing narrow caller-policy and offline-data context")
	}
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	runner := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	wantOps := map[string]string{
		"declared": "http.decode_content_type@1.0.0", "media": "object.get_string@1.0.0", "expected_media": "logic.equal_string@1.0.0",
		"parameters": "object.get_object@1.0.0", "charset": "object.get_string@1.0.0", "lower_charset": "text.lower@1.0.0",
		"expected_charset": "logic.equal_string@1.0.0", "decoded": "json.decode@1.0.0",
	}
	if inspect["outputs"] != nil || inspect["hash"] == nil || len(steps) != len(wantOps) ||
		!reflect.DeepEqual(graph["inputs"], al.Inputs{"values": "array", "body": "string"}) ||
		!reflect.DeepEqual(graph["outputs"], al.Inputs{"declared": "object", "document": "object"}) {
		t.Fatal("Inspect must expose the exact pure graph and types without execution outputs")
	}
	for _, raw := range steps {
		step := raw.(al.Inputs)
		id := step["id"].(string)
		op, ok := wantOps[id]
		if !ok || step["effect"] != "pure" || step["operation"] != op {
			t.Fatal("wrong inspected operation", id)
		}
		if id == "parameters" || id == "decoded" {
			if step["control"] != "assert" {
				t.Fatal("missing inspectable assertion", id)
			}
		}
		delete(wantOps, id)
	}
	raw, err := os.ReadFile(filepath.Join("..", "examples", id, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	pin(string(raw), "b8e85c1b77f9920dd4a3d5efcb12e5ede3b4a0b744477a941a436793824e4580")
	want := decode(string(raw))
	run := func(expected al.Inputs) {
		t.Helper()
		req["execute"] = true
		got := post(runner, "/api/preview", req, 200)
		wire, ok := got["outputs"].(string)
		if !ok || got["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(wire), expected) {
			t.Fatal("wrong preview result")
		}
	}
	run(want)
	portable, err := os.ReadFile(filepath.Join("..", "examples", id, "flow.loom.json"))
	if err != nil {
		t.Fatal(err)
	}
	pin(string(portable), "cf8d368b7000d093e4c121b2a2e41d1d015e0fb441a9f75ee81710dfa0b29da2")
	req["formula"], req["execute"] = string(portable), false
	other := post(runner, "/api/preview", req, 200)
	if other["outputs"] != nil || other["hash"] != inspect["hash"] || other["canonical"] != inspect["canonical"] {
		t.Fatal("text and JSON Inspect differ")
	}
	run(want)
	req["formula"] = source
	// Edit only ID in the saved body. Preserve exact MaxInt64, other fields and the declaration.
	edited := decode(sample)
	body := edited["body"].(string)
	if !strings.Contains(body, `"id":"0007"`) {
		t.Fatal("wrong editable sample")
	}
	edited["body"] = strings.Replace(body, `"id":"0007"`, `"id":"0008"`, 1)
	want["document"].(al.Inputs)["id"] = "0008"
	req["inputs"] = marshal(edited)
	run(want)
	// A typed array of header strings can be inspected but the policy or parser rejects execution.
	for _, values := range [][]any{
		{"text/plain; charset=UTF-8"},
		{"application/json"},
		{"application/json; charset=latin1"},
		{"application/json; charset=UTF-8; Charset=UTF-8"},
		{"application/json; charset=\"unterminated"},
		{"application/json; charset=UTF-8", "application/json; charset=UTF-8"},
	} {
		bad := decode(sample)
		bad["values"] = values
		req["inputs"] = marshal(bad)
		req["execute"] = false
		checked := post(runner, "/api/preview", req, 200)
		if checked["outputs"] != nil || checked["hash"] != inspect["hash"] {
			t.Fatal("Inspect executed malformed field")
		}
		req["execute"] = true
		if rejected := post(runner, "/api/preview", req, 422); rejected["outputs"] != nil {
			t.Fatal("failed saved-response policy returned outputs")
		}
	}
	badBody := decode(sample)
	badBody["body"] = "{not JSON}"
	req["inputs"], req["execute"] = marshal(badBody), false
	if checked := post(runner, "/api/preview", req, 200); checked["outputs"] != nil || checked["hash"] != inspect["hash"] {
		t.Fatal("Inspect parsed a malformed body")
	}
	req["execute"] = true
	if rejected := post(runner, "/api/preview", req, 422); rejected["outputs"] != nil {
		t.Fatal("invalid saved body produced outputs")
	}
	if original, inputs := fixture.Fixture(); original != source || inputs != sample {
		t.Fatal("fixture modified")
	}
}
