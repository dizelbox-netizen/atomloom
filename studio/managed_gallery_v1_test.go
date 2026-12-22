package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestManagedGalleryV1LargeBoundedDiscovery(t *testing.T) {
	fixtureCalls := 0
	fixture := func() (string, string) {
		fixtureCalls++
		return "loom 1;\nformula sample; output n = 1;\n", `{"value":9223372036854775807}`
	}
	roster := make(map[string]managedGalleryItem)
	for i := 539; i >= 0; i-- {
		id := fmt.Sprintf("review-%04d", i)
		kind, label := "Regular", "Ordinary"
		if i%3 == 0 {
			kind, label = "Склад", "Проверка"
		}
		roster[id] = managedGalleryItem{managedGalleryMeta{Label: label + " " + id, Kind: kind, Description: "Synthetic metadata contract " + id, Help: "SYNTHETIC_HELP", Format: "loom"}, fixture}
	}
	once := func(q, kind string, cursor *galleryListV1Cursor) (galleryListV1Page, error) {
		m := al.Inputs{"action": "gallery_list_v1", "q": q}
		if kind != "" {
			m["kind"] = kind
		}
		if cursor != nil {
			m["cursor"] = al.Inputs{"q": cursor.Q, "kind": cursor.Kind, "id": cursor.ID}
		}
		return listManagedGalleryV1(m, roster)
	}
	all := func(q, kind string) []string {
		t.Helper()
		var ids []string
		var cursor *galleryListV1Cursor
		for range 540 {
			page, e := once(q, kind, cursor)
			if e != nil || len(page.Items) > galleryListV1Limit {
				t.Fatalf("bad page: %v", e)
			}
			wire, e := json.Marshal(page)
			if e != nil || len(wire) > galleryListV1Bytes || strings.Contains(string(wire), "SYNTHETIC_HELP") || strings.Contains(string(wire), "9223372036854775807") {
				t.Fatal("page contains fixture/help or exceeds cap")
			}
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			if page.NextCursor == nil {
				return ids
			}
			if len(page.Items) == 0 || page.NextCursor.ID != ids[len(ids)-1] || page.NextCursor.Kind != kind || page.NextCursor.Q != q {
				t.Fatal("cursor not last ID bound to query")
			}
			cursor = page.NextCursor
		}
		t.Fatal("cursor not advancing")
		return nil
	}
	var full, subset []string
	for i := range 540 {
		id := fmt.Sprintf("review-%04d", i)
		full = append(full, id)
		if i%3 == 0 {
			subset = append(subset, id)
		}
	}
	if got := all("", ""); !reflect.DeepEqual(got, full) {
		t.Fatal("540 entries not emitted exactly once in order")
	}
	if got := all("ПРОВЕРКА", "Склад"); !reflect.DeepEqual(got, subset) {
		t.Fatal("search or exact kind did not isolate subset")
	}
	first, e := once("Review", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []*galleryListV1Cursor{
		{Q: "other", ID: first.NextCursor.ID}, {Q: "Review", Kind: "wrong", ID: first.NextCursor.ID},
		{Q: "Review", ID: "review-9999"}, {Q: "Review", ID: "../review-0001"},
	} {
		if _, e := once("Review", "", bad); !al.Is(e, al.Invalid) {
			t.Fatal("accepted wrong tuple")
		}
	}
	for _, m := range []al.Inputs{
		{"action": "gallery_list_v1", "q": " padded "},
		{"action": "gallery_list_v1", "q": strings.Repeat("a", 129)},
		{"action": "gallery_list_v1", "q": "", "cursor": nil},
		{"action": "gallery_list_v1", "q": "", "kind": true},
		{"action": "gallery_list_v1", "q": "", "unknown": "field"},
	} {
		if _, e := listManagedGalleryV1(m, roster); !al.Is(e, al.Invalid) {
			t.Fatal("accepted invalid query")
		}
	}
	if fixtureCalls != 0 {
		t.Fatal("metadata scan loaded fixture")
	}
	// Maximum-escape fields force a page to shrink below the item-count limit
	// without losing the rejected candidate on the next exclusive cursor.
	for id, item := range roster {
		item.meta.Label = strings.Repeat("<", 128)
		item.meta.Description = strings.Repeat("&", 320)
		roster[id] = item
	}
	capped, e := once("", "", nil)
	if e != nil || len(capped.Items) >= galleryListV1Limit || capped.NextCursor == nil {
		t.Fatal("byte cap did not produce shorter page", e)
	}
	if got := all("", ""); !reflect.DeepEqual(got, full) {
		t.Fatal("escaped roster lost item at page split")
	}
	for i := 540; i <= 1024; i++ {
		roster[fmt.Sprintf("review-%04d", i)] = roster["review-0000"]
	}
	if _, e := listManagedGalleryV1(al.Inputs{"action": "gallery_list_v1", "q": ""}, roster); !al.Is(e, al.Limit) {
		t.Fatal("aggregate cap not enforced")
	}
}

func TestManagedGalleryV1ExactHydrationAndLegacy(t *testing.T) {
	calls := 0
	const fixtureSource = "loom 1; formula review; input n:int64; output value=$inputs.n;"
	const inputs = `{"n":9223372036854775807}`
	meta := managedGalleryMeta{Label: "Настоящие метаданные", Kind: "Запасы", Description: "Only metadata", Help: "Help on selection", Format: "loom"}
	roster := map[string]managedGalleryItem{"review-final": {meta, func() (string, string) { calls++; return fixtureSource, inputs }}}
	post := func(m al.Inputs, path, statusOrigin string, code int, custom bool) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(m)
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if statusOrigin != "" {
			req.Header.Set("Origin", statusOrigin)
		}
		w := httptest.NewRecorder()
		if custom {
			serveManagedGalleryV1(w, req, m, roster)
		} else {
			wb := local{slots: make(chan struct{}, 1)}
			wb.ServeHTTP(w, req)
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("unexpected cache policy")
			}
		}
		if w.Code != code {
			t.Fatalf("status %d want %d: %s", w.Code, code, w.Body.String())
		}
		result, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return result.(al.Inputs)
	}
	hydr := func(id string) al.Inputs { return al.Inputs{"action": "gallery_item_v1", "id": id} }
	base := "/api/authoring"
	post(hydr("review-final"), base+"?", "", 400, true)
	post(hydr("review-final"), base, "http://127.0.0.1:7072", 403, true)
	post(hydr("../review-final"), base, "", 400, true)
	post(hydr("missing"), base, "", 404, true)
	post(hydr("kirov-live"), base, "", 404, true)
	forged := hydr("review-final")
	forged["path"] = "ignored"
	post(forged, base, "", 400, true)
	if calls != 0 {
		t.Fatal("invalid request loaded a fixture")
	}
	done := post(hydr("review-final"), base, "http://127.0.0.1:7071", 200, true)
	if calls != 1 || len(done) != 4 || done["id"] != "review-final" || done["formula"] != fixtureSource || done["inputs"] != inputs || done["meta"].(al.Inputs)["help"] != meta.Help {
		t.Fatal("hydration changed or loaded more than one fixture")
	}
	for _, x := range []struct {
		source, sample string
		status         int
	}{
		{"loom bundle 1;", "{}", 422},
		{fixtureSource, "", 422},
		{strings.Repeat("x", maxLazyGalleryFormula+1), inputs, 422},
		{fixtureSource, strings.Repeat("x", maxLazyGalleryInputs+1), 422},
	} {
		roster["review-final"] = managedGalleryItem{meta, func() (string, string) { return x.source, x.sample }}
		got := post(hydr("review-final"), base, "", x.status, true)
		if len(got) != 1 || got["error"] == nil {
			t.Fatal("partial hydration")
		}
	}
	if !noLegacyGallery {
		legacy := post(al.Inputs{"action": "builtin_example", "id": lazyGalleryID}, base, "", 200, false)
		if len(legacy) != 3 || legacy["formula"] == nil {
			t.Fatal("legacy lazy fixture changed")
		}
	}
	if minimalManagedGallery {
		return
	}
	// Legacy exact fixture route remains intact while managed metadata leaves bootstrap.
	id := "warehouse-csv-xlsx"
	got := post(hydr(id), base, "", 200, false)
	old := post(al.Inputs{"action": "builtin_example", "id": id}, base, "", 200, false)
	if len(old) != 3 || got["formula"] != old["formula"] || got["inputs"] != old["inputs"] {
		t.Fatal("legacy hydration changed")
	}
	page := post(al.Inputs{"action": "gallery_list_v1", "q": "warehouse-csv-xlsx"}, base, "", 200, false)
	if entries := page["items"].([]any); len(entries) != 1 || entries[0].(al.Inputs)["id"] != id {
		t.Fatal("real list mismatch")
	}
	if data, e := galleryPayload(); e != nil || len(data) > maxGalleryBytes || bytes.Contains(data, []byte(`"warehouse-csv-xlsx"`)) || (!noLegacyGallery && !bytes.Contains(data, []byte(`"kirov-two-card-replay":{"lazy":true}`))) {
		t.Fatal("boot gallery changed", e)
	}

}
