//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	fixture "github.com/dizelbox-netizen/atomloom/examples/saved-binary-response-check"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSavedBinaryResponseManagedFixture(t *testing.T) {
	const id = "saved-binary-response-check"
	source, sample := fixture.Fixture()
	pin := func(data, hash string) {
		t.Helper()
		if fmt.Sprintf("%x", sha256.Sum256([]byte(data))) != hash {
			t.Fatal("fixture differs from verified CLI example")
		}
	}
	pin(source, "206d9e8cdce72d958b5d1d39392a74ce20d3da07cf5f6e7ac2318d19684e4678")
	pin(sample, "e44d64b0a2ceae1520efc55701d563f26cb5cc310454a0ee8e3c67f307a2850f")
	read := func(name, hash string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "examples", id, name))
		if err != nil {
			t.Fatal(err)
		}
		pin(string(b), hash)
		return string(b)
	}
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
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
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
	inert := &local{slots: make(chan struct{}, 1)}
	meta := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
	wantMeta := al.Inputs{"id": id, "label": "Проверить хеш и длину бинарного ответа", "kind": "Контроль данных · текст .loom", "description": "Считает SHA-256 сохранённых сырых байтов и отдельно сверяет хеш и длину.", "format": "loom"}
	if !reflect.DeepEqual(meta, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("invalid inert metadata")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong lazy fixture")
	}
	help := loaded["meta"].(al.Inputs)["help"].(string)
	if !strings.Contains(help, "не подлинности или подписи") || !strings.Contains(help, "не обращается к сайту") {
		t.Fatal("missing offline integrity boundary")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	wantOps := map[string]string{"negative": "logic.less@1.0.0", "nonnegative": "logic.not@1.0.0", "actual": "digest.sha256_base64@1.0.0", "size": "object.get_int64@1.0.0", "raw_digest": "object.get_string@1.0.0", "prefix": "text.concat@1.0.0", "field": "text.concat@1.0.0", "length_matches": "logic.equal_int64@1.0.0", "digest_matches": "logic.equal_string@1.0.0", "matches": "logic.and@1.0.0"}
	if inspect["outputs"] != nil || inspect["hash"] == nil || len(steps) != len(wantOps) ||
		!reflect.DeepEqual(graph["inputs"], al.Inputs{"data": "string", "expected_bytes": "int64", "expected_content_digest": "string"}) ||
		!reflect.DeepEqual(graph["outputs"], al.Inputs{"actual": "object", "canonical_content_digest": "string", "length_matches": "bool", "digest_matches": "bool", "matches": "bool"}) {
		t.Fatal("Inspect did not show exact typed graph without outputs")
	}
	for _, raw := range steps {
		step := raw.(al.Inputs)
		sid := step["id"].(string)
		op, ok := wantOps[sid]
		if !ok || step["operation"] != op || step["effect"] != "pure" {
			t.Fatal("wrong visible operation", sid)
		}
		if sid == "actual" && step["control"] != "assert" {
			t.Fatal("missing nonnegative length guard")
		}
		delete(wantOps, sid)
	}
	golden := read("expected.json", "9b5135c30ea92e5fef8236132ea217564979b1ebd38964e288077494d88c2571")
	want := decode(golden)
	run := func(expected al.Inputs) {
		t.Helper()
		req["execute"] = true
		v := post(runner, "/api/preview", req, 200)
		wire, ok := v["outputs"].(string)
		if !ok || v["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(wire), expected) {
			t.Fatal("wrong exact Preview result")
		}
	}
	run(want)
	portable := read("flow.loom.json", "29908eb336f163fa5ba4bd3f07f1c8cdece4755fb1057abb7e9a32c2135f7955")
	req["formula"], req["execute"] = portable, false
	other := post(runner, "/api/preview", req, 200)
	if other["outputs"] != nil || other["hash"] != inspect["hash"] || other["canonical"] != inspect["canonical"] {
		t.Fatal("text/JSON Inspect diverge")
	}
	run(want)
	req["formula"] = source
	// Edit only raw data: one byte changes in a 6-byte body. Verify the actual
	// digest independently, length unchanged, digest flag false.
	edited := decode(sample)
	if edited["data"] != "AP+AAf4K" {
		t.Fatal("wrong stock raw body")
	}
	edited["data"] = "AP+AAf8K"
	changed := decode(golden)
	sum := sha256.Sum256([]byte{0, 255, 128, 1, 255, 10})
	b64 := base64.StdEncoding.EncodeToString(sum[:])
	changed["actual"] = al.Inputs{"bytes": int64(6), "sha256": hex.EncodeToString(sum[:]), "sha256_base64": b64}
	changed["canonical_content_digest"] = "sha-256=:" + b64 + ":"
	changed["digest_matches"], changed["matches"] = false, false
	req["inputs"] = marshal(edited)
	run(changed)
	// Instead edit only the length expectation; bytes and digest remain exact.
	edited = decode(sample)
	edited["expected_bytes"] = int64(7)
	changed = decode(golden)
	changed["length_matches"], changed["matches"] = false, false
	req["inputs"] = marshal(edited)
	run(changed)
	// Malformed expected field is a mismatch under this exact caller policy,
	// not a general header parser or an assertion of authenticity.
	edited = decode(sample)
	edited["expected_content_digest"] = "invalid field"
	changed = decode(golden)
	changed["digest_matches"], changed["matches"] = false, false
	req["inputs"] = marshal(edited)
	run(changed)
	for _, bad := range []al.Inputs{
		{"data": "/x==", "expected_bytes": int64(1), "expected_content_digest": "invalid"},
		{"data": "AP+AAf4K", "expected_bytes": int64(-1), "expected_content_digest": "invalid"},
	} {
		req["inputs"], req["execute"] = marshal(bad), false
		checked := post(runner, "/api/preview", req, 200)
		if checked["outputs"] != nil || checked["hash"] != inspect["hash"] {
			t.Fatal("Inspect executed failed data")
		}
		req["execute"] = true
		if rejected := post(runner, "/api/preview", req, 422); rejected["outputs"] != nil {
			t.Fatal("malformed body or negative count returned outputs")
		}
	}
	if original, inputs := fixture.Fixture(); original != source || inputs != sample {
		t.Fatal("fixture changed by edit")
	}
}
