//go:build atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExperimentalNoPreviewSamples(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1)}
	for _, tc := range []struct {
		key string
		originRequired bool
	}{
		{"gpx_sample_plan", false},
		{"gpx_sample_bundle", false},
		{pngPairSamplePin, false},
		{wavMonoSamplePin, true},
		{jpegGeometrySamplePin, true},
		{srtTimingSamplePin, true},
	} {
		body := `{"`+tc.key+`":null,"formula":"synthetic-private-marker","execute":true}`
		call := func(method, path, origin string, want int, code al.Code) {
			t.Helper()
			r := httptest.NewRequest(method, "http://127.0.0.1:7071"+path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
			w := httptest.NewRecorder()
			wb.ServeHTTP(w, r)
			var response struct { Error struct { Code al.Code } }
			if w.Code != want || json.Unmarshal(w.Body.Bytes(), &response) != nil ||
				response.Error.Code != code || strings.Contains(w.Body.String(), "synthetic-private-marker") {
				t.Fatalf("fixture refusal: %s %d %s", tc.key, w.Code, w.Body.Bytes())
			}
		}
		const local = "http://127.0.0.1:7071"
		call(http.MethodGet, "/api/preview", local, 405, al.Denied)
		call(http.MethodPost, "/api/preview-stream", local, 400, al.Invalid)
		call(http.MethodPost, "/api/preview?", local, 400, al.Invalid)
		call(http.MethodPost, "/api/preview", "http://127.0.0.1:7072", 403, al.Denied)
		call(http.MethodPost, "/api/preview", local, 404, al.Unavailable)
		if tc.originRequired {
			call(http.MethodPost, "/api/preview", "", 403, al.Denied)
		} else {
			call(http.MethodPost, "/api/preview", "", 404, al.Unavailable)
		}
	}
}
