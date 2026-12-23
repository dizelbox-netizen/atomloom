//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/zip-content-reconciliation"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioZIPContentReconciliationManagedFixture(t *testing.T) {
	const id = "zip-content-reconciliation"
	source, sample := fixture.Fixture()
	pin := func(data, sha string) {
		t.Helper()
		if fmt.Sprintf("%x", sha256.Sum256([]byte(data))) != sha {
			t.Fatal("fixture bytes differ from the verified CLI example")
		}
	}
	pin(source, "eb45d77c5f913c57ddd5ce5782a48f977f9f7b201232096c9717e65b09561eb6")
	pin(sample, "1c54b60bd4fdc34f8611c33ca950a8db5095469929d5c543682d2fda383c0d67")
	read := func(name, sha string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "examples", id, name))
		if err != nil {
			t.Fatal(err)
		}
		pin(string(b), sha)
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
			t.Fatalf("status %d, expected %d: %s", w.Code, status, w.Body.String())
		}
		return decode(w.Body.String())
	}
	inert := &local{slots: make(chan struct{}, 1)}
	meta := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
	wantMeta := al.Inputs{"id": id, "label": "Сравнить содержимое двух ZIP", "kind": "Контроль данных · текст .loom", "description": "Сверяет SHA-256 содержимого логических файлов ZIP, даже если размеры и CRC32 совпадают.", "format": "loom"}
	if !reflect.DeepEqual(meta, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("metadata lookup not closed or inert")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("incorrect lazy hydration")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ports := graph["outputs"].(al.Inputs)
	wantOps := map[string]string{"before_manifest": "archive.zip_content_manifest@1.0.0", "after_manifest": "archive.zip_content_manifest@1.0.0", "changed": "records.snapshot_diff@1.0.0", "declared_metadata": "archive.zip_metadata_changes@1.0.0"}
	if inspect["outputs"] != nil || inspect["hash"] == nil || len(steps) != len(wantOps) || !reflect.DeepEqual(ports, al.Inputs{"before": "records", "after": "records", "changes": "records", "declared_metadata_changes": "records"}) {
		t.Fatal("invalid Inspect graph")
	}
	for _, raw := range steps {
		step := raw.(al.Inputs)
		op, ok := wantOps[step["id"].(string)]
		if !ok || step["operation"] != op || step["effect"] != "pure" {
			t.Fatal("not the exact transparent pure graph")
		}
		delete(wantOps, step["id"].(string))
	}
	req["execute"] = true
	run := func(want al.Inputs) {
		t.Helper()
		v := post(runner, "/api/preview", req, 200)
		wire, ok := v["outputs"].(string)
		if !ok || v["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(wire), want) {
			t.Fatal("wrong exact result")
		}
	}
	run(decode(read("expected.json", "bf100df1b741a34aba0aad340a5fc3b94e8f38e78197a3eed6e8c45ab89d3792")))
	// Edit only the after value: another compression/order with identical member bytes.
	edited := decode(sample)
	repack := decode(read("repacked-input.json", "32d79bd007d3048bb69b0c2b5482206f382fd1bec522590f664d54cb8afad16a"))
	if edited["before"] != repack["before"] {
		t.Fatal("repack must leave before untouched")
	}
	edited["after"] = repack["after"]
	req["inputs"] = marshal(edited)
	run(decode(read("repacked-expected.json", "16187f44d85bb117b4f49c9d7d02de9d190c90f69b5f7cf4a0740a3f8796273b")))
	// Flip one actual stored payload byte, keeping valid central metadata and ZIP headers.
	raw, err := base64.StdEncoding.DecodeString(edited["before"].(string))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	corrupted := false
	for _, f := range z.File {
		if f.Name != "changed.bin" {
			continue
		}
		at, e := f.DataOffset()
		if e != nil || f.Method != zip.Store || at < 0 || at >= int64(len(raw)) {
			t.Fatal("wrong corruption fixture")
		}
		raw[at] ^= 1
		corrupted = true
	}
	if !corrupted {
		t.Fatal("missing payload")
	}
	edited["after"] = base64.StdEncoding.EncodeToString(raw)
	req["inputs"] = marshal(edited)
	req["execute"] = false
	check := post(runner, "/api/preview", req, 200)
	if check["outputs"] != nil || check["hash"] != inspect["hash"] {
		t.Fatal("Inspect executed or altered formula")
	}
	req["execute"] = true
	refusal := post(runner, "/api/preview", req, 422)
	if refusal["outputs"] != nil {
		t.Fatal("corrupted bytes produced result")
	}
	if so, in := fixture.Fixture(); so != source || in != sample {
		t.Fatal("editing altered embedded fixture")
	}
}
