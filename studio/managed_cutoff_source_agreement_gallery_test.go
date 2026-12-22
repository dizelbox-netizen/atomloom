//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/cutoff-source-agreement"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioCutoffSourceAgreementManagedFixture(t *testing.T) {
	const id = "cutoff-source-agreement"
	source, inputs := fixture.Fixture()
	if fmt.Sprintf("%x", sha256.Sum256([]byte(source))) != "c384ad2f77433fbaa75c770f9d3489860c2d712dcb859d04105d98f01515976c" ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(inputs))) != "5b4cfa5043c1a7385f96d268633e938282c0dfeb1d7821521704c1a610edbd58" {
		t.Fatal("fixture bytes differ from the verified Workspace")
	}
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

	const plan = "a316696b80ba72b9996ee78191ea379e063d9c70cb7d5544c4534d22dc64e8e2"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Сверить источники на момент решения",
		"kind": "Контроль данных · пакет .loom", "description": "Сравнивает показания двух источников с учётом времени их публикации.",
		"format": "loom_bundle"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("discovery should return just one metadata item")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom_bundle" {
		t.Fatal("wrong closed hydration receipt")
	}
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	running := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", req)
	if check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}
	req["execute"] = true
	result := post(running, "/api/preview", req)
	wire, ok := result["outputs"].(string)
	if !ok || result["hash"] != plan {
		t.Fatal("wrong Preview binding")
	}
	actual, err := al.Decode([]byte(wire))
	if err != nil {
		t.Fatal(err)
	}
	const golden = `{"review":[{"agreement":{"key":"before","known_sources":["A"],"missing_field_sources":[],"not_supplied_sources":["B"],"null_sources":[],"status":"insufficient"},"decision":{"at":19,"id":"before","key":"meter"}},{"agreement":{"key":"publication","known_sources":["A","B"],"missing_field_sources":[],"not_supplied_sources":[],"null_sources":[],"status":"disagrees"},"decision":{"at":20,"id":"publication","key":"meter"}},{"agreement":{"key":"correction","known_sources":["A","B"],"missing_field_sources":[],"not_supplied_sources":[],"null_sources":[],"status":"agrees"},"decision":{"at":21,"id":"correction","key":"meter"}},{"agreement":{"key":"modes","known_sources":[],"missing_field_sources":["B"],"not_supplied_sources":[],"null_sources":["A"],"status":"insufficient"},"decision":{"at":21,"id":"modes","key":"spare"}},{"agreement":null,"decision":{"at":41,"id":"aged","key":"meter"}}]}`
	want, err := al.Decode([]byte(golden))
	if err != nil || !reflect.DeepEqual(actual, want) {
		t.Fatal("unexpected point-in-time agreement receipt", err)
	}
}
