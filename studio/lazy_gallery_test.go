//go:build !atomloom_experimental_no_legacy_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioLazyGalleryExactAndClosed(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1)} // No registry, compiler or executor is required to return a fixture.
	call := func(body al.Inputs, origin, fetchSite string, code int) *httptest.ResponseRecorder {
		t.Helper()
		payload, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%d want %d: %.180s", w.Code, code, w.Body.String())
		}
		return w
	}
	request := al.Inputs{"action": "builtin_example", "id": lazyGalleryID}
	var got struct{ ID, Formula, Inputs string }
	r := call(request, "http://127.0.0.1:7071", "same-origin", 200)
	want := galleryExamples()[lazyGalleryID]
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil || got.ID != lazyGalleryID || got.Formula != want.Formula || got.Inputs != want.Inputs ||
		len(got.Formula) > maxLazyGalleryFormula || len(got.Inputs) > maxLazyGalleryInputs {
		t.Fatal("lazy response not exact or bounded", err)
	}
	xlsx := al.Inputs{"action": "builtin_example", "id": lazyReconcileID}
	if e := json.Unmarshal(call(xlsx, "http://127.0.0.1:7071", "same-origin", 200).Body.Bytes(), &got); e != nil ||
		got.ID != lazyReconcileID || got.Formula != galleryExamples()[lazyReconcileID].Formula || got.Inputs != galleryExamples()[lazyReconcileID].Inputs {
		t.Fatal("XLSX reconciliation fixture not returned exactly", e)
	}
	call(xlsx, "", "cross-site", 403)
	overlap := al.Inputs{"action": "builtin_example", "id": lazyCalendarOverlapID}
	if e := json.Unmarshal(call(overlap, "http://127.0.0.1:7071", "same-origin", 200).Body.Bytes(), &got); e != nil ||
		got.ID != lazyCalendarOverlapID || got.Formula != galleryExamples()[lazyCalendarOverlapID].Formula || got.Inputs != galleryExamples()[lazyCalendarOverlapID].Inputs ||
		!strings.HasPrefix(got.Formula, "loom bundle 1;") || len(got.Formula) > maxLazyGalleryFormula || len(got.Inputs) > maxLazyGalleryInputs {
		t.Fatal("closed UTC overlap ID not exact and bounded", e)
	}
	call(overlap, "", "cross-site", 403)
	ini := al.Inputs{"action": "builtin_example", "id": lazyINISummaryID}
	if e := json.Unmarshal(call(ini, "http://127.0.0.1:7071", "same-origin", 200).Body.Bytes(), &got); e != nil ||
		got.ID != lazyINISummaryID || got.Formula != galleryExamples()[lazyINISummaryID].Formula || got.Inputs != galleryExamples()[lazyINISummaryID].Inputs ||
		!strings.HasPrefix(got.Formula, "loom 1;") || len(got.Formula) > maxLazyGalleryFormula || len(got.Inputs) > maxLazyGalleryInputs {
		t.Fatal("closed INI comparison fixture not exact", e)
	}
	call(ini, "", "cross-site", 403)
	release := al.Inputs{"action": "builtin_example", "id": lazyReleaseAwareID}
	if e := json.Unmarshal(call(release, "http://127.0.0.1:7071", "same-origin", 200).Body.Bytes(), &got); e != nil ||
		got.ID != lazyReleaseAwareID || got.Formula != galleryExamples()[lazyReleaseAwareID].Formula ||
		got.Inputs != galleryExamples()[lazyReleaseAwareID].Inputs || !strings.HasPrefix(got.Formula, "loom 1;") {
		t.Fatal("release-aware fixture not returned exactly", e)
	}
	call(release, "", "cross-site", 403)
	points := al.Inputs{"action": "builtin_example", "id": lazyGeoJSONPointsID}
	if err := json.Unmarshal(call(points, "", "", 200).Body.Bytes(), &got); err != nil ||
		got.ID != lazyGeoJSONPointsID || got.Formula != galleryExamples()[lazyGeoJSONPointsID].Formula ||
		got.Inputs != galleryExamples()[lazyGeoJSONPointsID].Inputs {
		t.Fatal("unexpected GeoJSON point fixture", err)
	}
	geo := al.Inputs{"action": "builtin_example", "id": lazyGeoJSONPolygonID}
	if e := json.Unmarshal(call(geo, "http://127.0.0.1:7071", "same-origin", 200).Body.Bytes(), &got); e != nil ||
		got.ID != lazyGeoJSONPolygonID || got.Formula != galleryExamples()[lazyGeoJSONPolygonID].Formula || got.Inputs != galleryExamples()[lazyGeoJSONPolygonID].Inputs ||
		!strings.HasPrefix(got.Formula, "loom 1;") {
		t.Fatal("closed polygon fixture not exact", e)
	}
	call(geo, "", "cross-site", 403)
	call(al.Inputs{"action": "builtin_example", "id": lazyCalendarOverlapID, "path": "external"}, "", "", 400)
	call(request, "http://127.0.0.1:7072", "", 403)
	call(request, "", "cross-site", 403)
	call(al.Inputs{"action": "builtin_example", "id": lazyGalleryID, "inputs": "caller"}, "", "", 400)
	call(al.Inputs{"action": "builtin_example", "id": "kirov-live"}, "", "", 404)
	call(al.Inputs{"action": "builtin_example", "id": "../kirov-two-card-replay"}, "", "", 404)
	call(al.Inputs{"action": "builtin_example", "id": "zip-text-bundle"}, "", "", 404)
	raw, err := galleryPayload()
	if err != nil || !strings.Contains(string(raw), `"kirov-two-card-replay":{"lazy":true}`) ||
		!strings.Contains(string(raw), `"xlsx-csv-reconcile":{"lazy":true}`) || strings.Contains(string(raw), "formula xlsx-csv-reconcile") ||
		!strings.Contains(string(raw), `"calendar-utc-overlaps":{"lazy":true}`) || strings.Contains(string(raw), "formula calendar_utc_overlaps") ||
		!strings.Contains(string(raw), `"ini-snapshot-summary":{"lazy":true}`) || strings.Contains(string(raw), "formula ini-snapshot-summary") ||
		!strings.Contains(string(raw), `"release-aware-monitoring":{"lazy":true}`) || strings.Contains(string(raw), "formula release-aware-monitoring") ||
		!strings.Contains(string(raw), `"geojson-point-collection-filter":{"lazy":true}`) || strings.Contains(string(raw), "formula geojson-point-collection-filter") ||
		!strings.Contains(string(raw), `"geojson-polygon-filter":{"lazy":true}`) || strings.Contains(string(raw), "formula geojson-polygon-filter") ||
		strings.Contains(string(raw), "formula kirov_two_card_replay") || !strings.Contains(string(raw), "formula zip-text-bundle") {
		t.Fatal("metadata projection or eager ZIP changed", err)
	}
}

func TestStudioDeferredLegacyGalleryExactAndBounded(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1)}
	cards, err := galleryPayload()
	var items map[string]json.RawMessage
	if err != nil || json.Unmarshal(cards, &items) != nil || len(cards) > maxGalleryBytes {
		t.Fatalf("expected bounded gallery: %d bytes, %v", len(cards), err)
	}
	var saved int
	for id, prefix := range map[string]string{
		"address-key-review": "loom bundle 1;", "address-pair-review": "loom bundle 1;",
		"kirov-observation-reconcile": "loom bundle 1;", "capacity-grid": "loom bundle 1;",
		"scheduled-capacity": "loom 1;",
	} {
		if string(items[id]) != `{"lazy":true}` {
			t.Fatalf("%s was not projected to a closed marker", id)
		}
		request, _ := json.Marshal(al.Inputs{"action": "builtin_example", "id": id})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(request))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		res := httptest.NewRecorder()
		wb.ServeHTTP(res, req)
		want := galleryExamples()[id]
		inline, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		saved += len(inline) - len(items[id])
		var got struct{ ID, Formula, Inputs string }
		if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" ||
			json.Unmarshal(res.Body.Bytes(), &got) != nil || got.ID != id ||
			got.Formula != want.Formula || got.Inputs != want.Inputs || !strings.HasPrefix(got.Formula, prefix) ||
			len(got.Formula) > maxLazyGalleryFormula || len(got.Inputs) > maxLazyGalleryInputs {
			t.Fatalf("%s legacy fixture mismatch (HTTP %d)", id, res.Code)
		}
	}
	if saved < 20_000 {
		t.Fatalf("expected five deferred fixtures to save at least 20,000 bytes, got %d", saved)
	}
	t.Logf("deferred legacy gallery: %d/%d bytes; five cards saved %d bytes", len(cards), maxGalleryBytes, saved)
}
