package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioBuildIdentityMatchesServedBytes(t *testing.T) {
	wb := new(local)
	invoke := func(method, path, origin, site string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:7071"+path, nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		return w
	}
	meta := invoke("GET", "/api/studio-build", "http://127.0.0.1:7071", "same-origin")
	if meta.Code != http.StatusOK || meta.Header().Get("Cache-Control") != "no-store" || meta.Header().Get("Content-Type") != "application/json" {
		t.Fatal(meta.Code, meta.Header())
	}
	report, e := EmbeddedAssetReport()
	if e != nil {
		t.Fatal(e)
	}
	wire, e := json.Marshal(report)
	if e != nil || string(wire) != meta.Body.String() {
		t.Fatal("offline and endpoint reports differ", e)
	}
	var keys map[string]any
	if e := json.Unmarshal(meta.Body.Bytes(), &keys); e != nil || len(keys) != 4 || keys["schema"] != float64(1) {
		t.Fatal(keys, e)
	}
	for route, name := range map[string]string{"/": "html_sha256", "/studio.js": "js_sha256", "/studio.css": "css_sha256"} {
		body := invoke("GET", route, "", "")
		sum := sha256.Sum256(body.Body.Bytes())
		if body.Code != 200 || keys[name] != hex.EncodeToString(sum[:]) {
			t.Fatal(route, body.Code, keys[name])
		}
		if route == "/" && (!strings.Contains(body.Body.String(), `id="embedded-example-data"`) || strings.Contains(body.Body.String(), galleryMarker)) {
			t.Fatal("did not hash a hydrated page")
		}
	}
	for _, test := range []struct {
		m, p, o, s string
		status     int
	}{
		{"POST", "/api/studio-build", "", "", 405}, {"HEAD", "/api/studio-build", "", "", 405},
		{"GET", "/api/studio-build", "http://127.0.0.1:7072", "", 403},
		{"GET", "/api/studio-build", "", "cross-site", 403}, {"GET", "/api/studio-build?q=x", "", "", 404},
	} {
		w := invoke(test.m, test.p, test.o, test.s)
		if w.Code != test.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "sha256") {
			t.Fatal(test, w.Code, w.Body.String())
		}
	}
}

func TestStudioBuildIdentityChangesForOneAssetAndFailsClosed(t *testing.T) {
	files := fstest.MapFS{"assets/index.html": {Data: []byte("synthetic page")}, "assets/studio.js": {Data: []byte("synthetic JS")}, "assets/studio.css": {Data: []byte("synthetic CSS")}}
	identityBootstrap := func(page []byte) []byte { return page }
	first, e := buildEditorAssetsWithBootstrap(files, identityBootstrap)
	if e != nil {
		t.Fatal(e)
	}
	files["assets/studio.js"] = &fstest.MapFile{Data: []byte("new JS")}
	after, e := buildEditorAssetsWithBootstrap(files, identityBootstrap)
	if e != nil || first.identity.JS == after.identity.JS || first.identity.HTML != after.identity.HTML || first.identity.CSS != after.identity.CSS {
		t.Fatal(first.identity, after.identity, e)
	}
	delete(files, "assets/studio.css")
	missing, e := buildEditorAssetsWithBootstrap(files, identityBootstrap)
	if e == nil || missing.identity.Schema != 0 || missing.routes != nil {
		t.Fatal("partial identity")
	}
}

func TestStudioBootstrapBoundary(t *testing.T) {
	names := func(files fs.FS) []string {
		t.Helper()
		entries, e := fs.ReadDir(files, "assets")
		if e != nil {
			t.Fatal(e)
		}
		out := make([]string, 0, len(entries))
		for _, entry := range entries {
			out = append(out, entry.Name())
		}
		return out
	}
	if got := names(editorAssetFiles); !slices.Equal(got, []string{"index.html", "studio.css", "studio.js"}) {
		t.Fatalf("generic assets: %v", got)
	}

	raw, e := fs.ReadFile(editorAssetFiles, "assets/index.html")
	if e != nil {
		t.Fatal(e)
	}
	legacy := embedLabTuneExample(embedLabExample(embedGallery(raw)))
	full, e := editorAssets()
	if e != nil || !bytes.Equal(full.routes["/"].body, legacy) {
		t.Fatal("full bootstrap differs from the previous render", e)
	}
	w := httptest.NewRecorder()
	new(local).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), legacy) {
		t.Fatal("served full bootstrap differs", w.Code)
	}

	markers := []string{galleryMarker, "ATOMLOOM_LAB_EDITOR_EXAMPLE", "ATOMLOOM_LAB_SPLIT_EXAMPLE", "ATOMLOOM_LAB_TUNE_EXAMPLE"}
	calls := 0
	clean, e := buildEditorAssetsWithBootstrap(editorAssetFiles, func(page []byte) []byte {
		calls++
		for _, marker := range markers {
			if bytes.Count(page, []byte(marker)) != 1 {
				t.Fatalf("marker %q not unique", marker)
			}
			page = bytes.Replace(page, []byte(marker), []byte("{}"), 1)
		}
		return page
	})
	if e != nil || calls != 1 {
		t.Fatal("fixture-free renderer", calls, e)
	}
	html := clean.routes["/"].body
	for _, id := range []string{"embedded-example-data", "lab-editor-example", "lab-split-example", "lab-tune-example"} {
		if !bytes.Contains(html, []byte(`id="`+id+`" type="application/json">{}</script>`)) {
			t.Fatalf("missing inert empty slot %s", id)
		}
	}
	for _, marker := range markers {
		if bytes.Contains(html, []byte(marker)) {
			t.Fatalf("unresolved marker %q", marker)
		}
	}
	sum := sha256.Sum256(html)
	if clean.identity.HTML != hex.EncodeToString(sum[:]) || clean.identity.HTML == full.identity.HTML ||
		clean.identity.JS != full.identity.JS || clean.identity.CSS != full.identity.CSS ||
		!bytes.Equal(clean.routes["/studio.js"].body, full.routes["/studio.js"].body) ||
		!bytes.Equal(clean.routes["/studio.css"].body, full.routes["/studio.css"].body) {
		t.Fatal("only rendered HTML and its digest should differ")
	}
	for _, tc := range []struct {
		render func([]byte) []byte
		code   al.Code
	}{
		{nil, al.Invalid},
		{func([]byte) []byte { return nil }, al.Unavailable},
		{func([]byte) []byte { return make([]byte, maxEditorBootstrapBytes+1) }, al.Limit},
	} {
		got, e := buildEditorAssetsWithBootstrap(editorAssetFiles, tc.render)
		if !al.Is(e, tc.code) || got.routes != nil || got.identity.Schema != 0 {
			t.Fatalf("unexpected partial identity or error: %v %v", got.identity, e)
		}
	}
}
