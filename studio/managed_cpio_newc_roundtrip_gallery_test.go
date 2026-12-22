//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/cpio-newc-roundtrip"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedCPIONewcRoundtrip(t *testing.T) {
	const id = "cpio-newc-roundtrip"
	source, sample := fixture.Fixture()
	post := func(wb *local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		reply := httptest.NewRecorder()
		wb.ServeHTTP(reply, req)
		obj, err := al.Decode(reply.Body.Bytes())
		if reply.Code != 200 || err != nil {
			t.Fatalf("managed route failed: %d %v", reply.Code, err)
		}
		return obj.(al.Inputs)
	}
	inert := &local{slots: make(chan struct{}, 1)}
	page := httptest.NewRecorder()
	inert.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	_, boot, marker := strings.Cut(page.Body.String(), `<script id="embedded-example-data" type="application/json">`)
	boot, _, closed := strings.Cut(boot, "</script>")
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "create_reviewable_newc_fixture") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Собрать архив CPIO и проверить содержимое" || meta["formula"] != nil || meta["inputs"] != nil {
		t.Fatal("managed discovery must be metadata only")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong exact lazy-loaded fixture")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ports := graph["outputs"].(al.Inputs)
	if inspect["outputs"] != nil || len(steps) != 4 || ports["archive"] != "string" || ports["inventory"] != "records" || ports["binary"] != "string" || ports["text"] != "string" {
		t.Fatal("Inspect must show four typed outputs without executing")
	}
	operations := make(map[string]bool)
	for _, step := range steps {
		operation, ok := step.(al.Inputs)["operation"].(string)
		if !ok {
			t.Fatal("missing compiled operation")
		}
		operations[operation] = true
	}
	if !operations["archive.cpio_newc_create_bytes@1.0.0"] || !operations["archive.cpio_newc_list@1.0.0"] || !operations["archive.cpio_newc_read_bytes@1.0.0"] || !operations["archive.cpio_newc_read_text@1.0.0"] {
		t.Fatal("Inspect must show four explicit operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"archive":"MDcwNzAxMDAwMDAwMDEwMDAwNDFjMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMjAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA3MDAwMDAwMDBidW5kbGUAAAAAMDcwNzAxMDAwMDAwMDIwMDAwODE4MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMTAwMDAwMDAwMDAwMDAwMDUwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDExMDAwMDAwMDBidW5kbGUvYnl0ZXMuYmluAAAA/4BBWgAAADA3MDcwMTAwMDAwMDAzMDAwMDgxODAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwZDAwMDAwMDAwYnVuZGxlL2VtcHR5AAAwNzA3MDEwMDAwMDAwNDAwMDA4MTgwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAxMDAwMDAwMDAwMDAwMDAwZDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMTAwMDAwMDAwMGJ1bmRsZS9ub3RlLnR4dAAAANCf0YDQuNCy0LXRggoAAAAwNzA3MDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAxMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMGIwMDAwMDAwMFRSQUlMRVIhISEAAAAA","inventory":[{"path":"bundle","kind":"directory","bytes":0},{"path":"bundle/bytes.bin","kind":"file","bytes":5},{"path":"bundle/empty","kind":"file","bytes":0},{"path":"bundle/note.txt","kind":"file","bytes":13}],"binary":"AP+AQVo=","text":"Привет\n"}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong exact archive bytes, ordered inventory, binary data or legacy text: %v / %v", err, err2)
	}
}
