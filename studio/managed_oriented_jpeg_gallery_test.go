//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/saved-jpeg-oriented-png"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSavedJPEGOrientedPNGManagedFixture(t *testing.T) {
	const id = "saved-jpeg-oriented-png"
	source, inputs := fixture.Fixture()
	post := func(wb local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != 200 || e != nil {
			t.Fatal(w.Code, e)
		}
		return v.(al.Inputs)
	}
	inert := local{slots: make(chan struct{}, 1)}

	const plan = "dbf1adaac201649af26eb6cab1546d6f880d65f9881d022482dfaa157cf7b4ec"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Повернуть JPEG по ориентации EXIF",
		"kind": "Изображения · текст .loom", "description": "Преобразует JPEG в PNG с ориентацией для просмотра, без изменения размера.",
		"format": "loom"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("discovery should return just one metadata item")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" {
		t.Fatal("wrong closed hydration receipt")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	if check := post(running, "/api/preview", req); check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}

	req["execute"] = true
	run := post(running, "/api/preview", req)
	wire, ok := run["outputs"].(string)
	if !ok || run["hash"] != plan {
		t.Fatal("unexpected reviewed result")
	}
	v, e := al.Decode([]byte(wire))
	output, ok := v.(al.Inputs)
	if e != nil || !ok || len(output) != 1 {
		t.Fatal("unexpected output shape")
	}
	b64, ok := output["png"].(string)
	if !ok {
		t.Fatal("missing PNG output")
	}
	data, e := base64.StdEncoding.Strict().DecodeString(b64)
	if e != nil {
		t.Fatal(e)
	}
	reader := bytes.NewReader(data)
	im, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || im.Bounds().Dx() != 10 || im.Bounds().Dy() != 18 {
		t.Fatal("expected a single full 10×18 PNG", e)
	}
}
