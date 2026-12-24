//go:build atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWave125To128MinimalManagedGalleryExcludesNewFixtures(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1)}
	call := func(args al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, err := al.Decode(w.Body.Bytes())
		if err != nil || w.Code != want {
			t.Fatalf("status %d want %d: %s", w.Code, want, w.Body.String())
		}
		return v.(al.Inputs)
	}
	for _, id := range []string{"identity-wave125", "apiwire-wave126", "observational-wave127", "measurement-wave128"} {
		list := call(al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
		if len(list["items"].([]any)) != 0 {
			t.Fatal("minimal fixture leaked", id)
		}
		for _, action := range []string{"gallery_item_v1", "builtin_example"} {
			bad := call(al.Inputs{"action": action, "id": id}, 404)
			if len(bad) != 1 || bad["error"].(al.Inputs)["code"] != string(al.Unavailable) {
				t.Fatal("minimal fixture hydrated", id, action)
			}
		}
	}
}
