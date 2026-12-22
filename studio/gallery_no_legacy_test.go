//go:build atomloom_experimental_no_legacy_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestExperimentalNoLegacyGallery(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(path, origin string, m al.Inputs, status int) al.Inputs {
		t.Helper()
		buf, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(buf))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		decoded, e := al.Decode(w.Body.Bytes())
		if w.Code != status || e != nil {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, status, w.Body.String())
		}
		return decoded.(al.Inputs)
	}
	const origin = "http://127.0.0.1:7071"
	const author = "/api/authoring"
	page := httptest.NewRecorder()
	wb.ServeHTTP(page, httptest.NewRequest(http.MethodGet, origin+"/", nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), `id="embedded-example-data" type="application/json">{}</script>`) {
		t.Fatal("legacy bootstrap is not an empty inert object")
	}
	for _, id := range []string{lazyGalleryID, lazyKirovSavedBatchID, lazyCalendarOverlapID, "address-key-review", "house-polygon-registry"} {
		for _, action := range []string{"builtin_example", "gallery_item_v1"} {
			out := call(author, origin, al.Inputs{"action": action, "id": id}, 404)
			if len(out) != 1 || out["error"].(al.Inputs)["code"] != string(al.Unavailable) {
				t.Fatal("legacy fixture was not refused without data", id, action)
			}
		}
	}
	call(author, "http://127.0.0.1:7072", al.Inputs{"action": "builtin_example", "id": lazyGalleryID}, 403)
	call(author, origin, al.Inputs{"action": "builtin_example", "id": lazyGalleryID, "path": "ignored"}, 400)
	list := call(author, origin, al.Inputs{"action": "gallery_list_v1", "q": ""}, 200)
	items := list["items"].([]any)
	if len(items) == 0 {
		t.Fatal("selected managed roster was removed")
	}
	id := items[0].(al.Inputs)["id"].(string)
	if minimalManagedGallery && (len(items) != 1 || id != "synthetic-record-count") {
		t.Fatal("removed default managed roster resurfaced")
	}
	item := call(author, origin, al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	compat := call(author, origin, al.Inputs{"action": "builtin_example", "id": id}, 200)
	if item["formula"] != compat["formula"] || item["inputs"] != compat["inputs"] {
		t.Fatal("managed fallback did not use selected roster")
	}
}
