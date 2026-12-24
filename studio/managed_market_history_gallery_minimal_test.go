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

func TestMarketHistoryMinimalManagedGalleryExcludesFixtures(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1)}
	call := func(args al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(args)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, e := al.Decode(w.Body.Bytes())
		if e != nil || w.Code != want {
			t.Fatalf("status %d want %d", w.Code, want)
		}
		return v.(al.Inputs)
	}
	page := call(al.Inputs{"action": "gallery_list_v1", "q": "market-history-"}, 200)
	if len(page["items"].([]any)) != 0 {
		t.Fatal("research fixtures leaked")
	}
	for _, action := range []string{"gallery_item_v1", "builtin_example"} {
		call(al.Inputs{"action": action, "id": "market-history-body-trend"}, 404)
	}
}
