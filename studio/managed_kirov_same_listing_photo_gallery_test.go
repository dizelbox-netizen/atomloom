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
	fixture "github.com/dizelbox-netizen/atomloom/examples/kirov-same-listing-photo-review"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioKirovSameListingPhotoReviewManagedFixture(t *testing.T) {
	const id = "kirov-same-listing-photo-review"
	source, inputs := fixture.Fixture()
	if fmt.Sprintf("%x", sha256.Sum256([]byte(source))) != "7db1c41a9d3338736f534d26534b7941292def810fcb2f4248f8a684d4d14dc4" ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(inputs))) != "8384f38dc06f0e9deb968aec17c87b52651b5fa1862663d107506175de8d361b" {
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

	const plan = "b82e744752af78a21cd3b40d1913a9c1cfa25440eb0ac30b6f09daaf72df0879"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Сравнить цену и фото в двух снимках",
		"kind": "Реестр объявлений · пакет .loom", "description": "Сравнивает цену и фото одной карточки в двух сохранённых снимках.",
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
	const golden = `{"listing_and_prices":[{"listing_id":"mirkvartir:00000000000000000061","source":"mirkvartir","before_price_rub":2890001,"after_price_rub":2810002}],"price_changed":true,"same_prepared_png_bytes":true,"same_supplied_jpeg_bytes":false}`
	want, err := al.Decode([]byte(golden))
	if err != nil || !reflect.DeepEqual(actual, want) {
		t.Fatal("unexpected saved single-listing photo and price comparison", err)
	}
}
