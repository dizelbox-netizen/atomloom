//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLabCookbookStaticRoute(t *testing.T) {
	// No snapshot, compiler, runner, socket or file system supplied by a
	// caller. Routing a cookbook read cannot use the formula execution path.
	wb := &local{}
	front := httptest.NewRecorder()
	wb.ServeHTTP(front, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil))
	if front.Code != http.StatusOK || !strings.Contains(front.Body.String(), `<p id="lab-cookbook-launch" class="hint" lang="ru"><a href="/lab-cookbook" target="_blank" rel="noopener">`) {
		t.Fatal("missing explicit catalog navigation", front.Code)
	}
	for _, item := range []struct {
		path, file, media string
	}{
		{"/lab-cookbook", "assets/lab-cookbook.html", "text/html"},
		{"/lab-cookbook.js", "assets/lab-cookbook.js", "text/javascript"},
		{"/lab-cookbook.css", "assets/lab-cookbook.css", "text/css"},
		{"/lab-cookbook-data.json", "assets/lab-cookbook-data.json", "application/json"},
	} {
		t.Run(item.path, func(t *testing.T) {
			q := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+item.path, nil)
			q.Header.Set("Sec-Fetch-Site", "same-origin")
			rec := httptest.NewRecorder()
			wb.ServeHTTP(rec, q)
			want, err := labCookbookAssets.ReadFile(item.file)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK ||
				!strings.HasPrefix(rec.Header().Get("Content-Type"), item.media) ||
				sha256.Sum256(rec.Body.Bytes()) != sha256.Sum256(want) {
				t.Fatal(rec.Code, rec.Header())
			}
			if rec.Header().Get("Cache-Control") != "no-store" ||
				rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
				t.Fatal("missing protective response headers", rec.Header())
			}
		})
	}
	for _, tc := range []struct {
		method, path, site, origin string
		code                       int
	}{
		{http.MethodGet, "/lab-cookbook", "none", "", 200},
		{http.MethodPost, "/lab-cookbook-data.json", "", "", 405},
		{http.MethodHead, "/lab-cookbook", "", "", 405},
		{http.MethodGet, "/lab-cookbook-data.json", "cross-site", "", 403},
		{http.MethodGet, "/lab-cookbook", "", "https://fixture.invalid", 403},
		{http.MethodGet, "/lab-cookbook-data.json", "none", "", 403},
		{http.MethodGet, "/lab-cookbook-data.json?path=other", "", "", 404},
		{http.MethodGet, "/lab-cookbook%2edata.json", "", "", 404},
		{http.MethodGet, "/lab-cookbook/unknown", "", "", 404},
	} {
		q := httptest.NewRequest(tc.method, "http://127.0.0.1"+tc.path, nil)
		q.Header.Set("Sec-Fetch-Site", tc.site)
		q.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		wb.ServeHTTP(rec, q)
		if rec.Code != tc.code {
			t.Errorf("%s %s: want %d got %d", tc.method, tc.path, tc.code, rec.Code)
		}
	}
}

func TestLabCookbookAssetInventory(t *testing.T) {
	b, err := labCookbookAssets.ReadFile("assets/lab-cookbook-data.json")
	if err != nil || len(b) == 0 || len(b) > maxLabCookbookAssetBytes {
		t.Fatal("asset unavailable or too large", err)
	}
	var data struct {
		Format      string `json:"format"`
		Version     int    `json:"version"`
		FixtureKind string `json:"fixture_kind"`
		Labs        []struct {
			ID       string `json:"id"`
			Variants []struct {
				ID        string `json:"id"`
				Workspace string `json:"workspace"`
				Expected  string `json:"expected"`
			} `json:"variants"`
		} `json:"labs"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		t.Fatal(err)
	}
	// Count pinned synthetic assets, not runtime or deployment claims.
	if data.Format != "atomloom.studio.lab-cookbook" || data.Version != 1 || data.FixtureKind != "synthetic" || len(data.Labs) != 13 {
		t.Fatal("unexpected catalog metadata")
	}
	ids := map[string]bool{}
	total := 0
	for _, lab := range data.Labs {
		if lab.ID == "" || ids[lab.ID] {
			t.Fatal("duplicate/empty lab id")
		}
		ids[lab.ID] = true
		variants := map[string]bool{}
		for _, v := range lab.Variants {
			if v.ID == "" || variants[v.ID] || !json.Valid([]byte(v.Workspace)) || !json.Valid([]byte(v.Expected)) {
				t.Fatal("invalid variant", lab.ID, v.ID)
			}
			variants[v.ID] = true
			total++
		}
	}
	if total != 41 {
		t.Fatal("want 41 variants, got", total)
	}
}
