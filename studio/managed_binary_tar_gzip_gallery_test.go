//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/binary-tar-gzip"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedBinaryTARGZIP(t *testing.T) {
	const id = "binary-tar-gzip"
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
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "prepare_saved_tar_gzip_bundle") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Собрать tar.gz и проверить выбранный файл" || meta["formula"] != nil || meta["inputs"] != nil {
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
	if inspect["outputs"] != nil || len(steps) != 4 || ports["archive"] != "string" || ports["selected"] != "string" {
		t.Fatal("Inspect must show two typed outputs without executing")
	}
	operations := make(map[string]bool)
	for _, raw := range steps {
		operation, ok := raw.(al.Inputs)["operation"].(string)
		if !ok {
			t.Fatal("missing compiled operation name")
		}
		operations[operation] = true
	}
	if !operations["archive.tar_create_bytes@1.0.0"] || !operations["archive.gzip_encode_bytes@1.0.0"] ||
		!operations["archive.gzip_decode_bytes@1.0.0"] || !operations["archive.tar_read_bytes@1.0.0"] {
		t.Fatal("Inspect must show all four explicit tar.gz operations")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	got, err := al.Decode([]byte(run["outputs"].(string)))
	if err != nil || inspect["hash"] != run["hash"] {
		t.Fatalf("invalid binary tar.gz preview: %v", err)
	}
	out, ok := got.(al.Inputs)
	if !ok || len(out) != 2 || out["selected"] != "AP+YIA==" {
		t.Fatal("wrong closed output or selected raw bytes")
	}
	archive, ok := out["archive"].(string)
	if !ok {
		t.Fatal("missing Base64 tar.gz")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(archive)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != archive {
		t.Fatal("invalid canonical archive Base64")
	}
	// The expected payloads come from the independent Python tarfile fixture.
	want := []struct {
		name    string
		payload []byte
	}{
		{"item.bin", []byte{0, 255, 152, 32}},
		{"note.txt", []byte("Ёж\n")},
		{"empty.bin", nil},
	}
	if len(raw) < 18 || !bytes.Equal(raw[:8], []byte{31, 139, 8, 0, 0, 0, 0, 0}) || raw[9] != 255 {
		t.Fatal("unexpected deterministic gzip header")
	}
	underlying := bytes.NewReader(raw)
	gz, err := gzip.NewReader(underlying)
	if err != nil {
		t.Fatal(err)
	}
	gz.Multistream(false)
	expanded, err := io.ReadAll(io.LimitReader(gz, (1<<20)+1))
	closeErr := gz.Close()
	if err != nil || closeErr != nil || underlying.Len() != 0 || len(expanded) > 1<<20 {
		t.Fatal("expected one completely validated gzip member")
	}
	reader := tar.NewReader(bytes.NewReader(expanded))
	for _, entry := range want {
		header, err := reader.Next()
		if err != nil || header.Name != entry.name || header.Format != tar.FormatUSTAR ||
			header.Typeflag != tar.TypeReg || header.Mode != 0644 || header.ModTime.Unix() != 0 ||
			header.Uid != 0 || header.Gid != 0 {
			t.Fatalf("wrong ordered deterministic member: %v", err)
		}
		data, err := io.ReadAll(reader)
		if err != nil || !bytes.Equal(data, entry.payload) {
			t.Fatalf("wrong exact payload: %v", err)
		}
	}
	if _, err := reader.Next(); err != io.EOF {
		t.Fatalf("unexpected additional archive member: %v", err)
	}
}
