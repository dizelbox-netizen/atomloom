//go:build atomloom_experimental_no_property_demo

package studio

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestExperimentalNoPropertyDemoFailsClosed(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	configurePublicProperty(&wb)
	if wb.publicPropertySaved != nil || wb.publicPropertyRefresh != nil || wb.propertyReceiptRead != nil || wb.propertyReceiptWrite != nil {
		t.Fatal("disabled build configured property callbacks")
	}
	// Even explicit test-injected callback values are never reached.
	calls := 0
	wb.publicPropertySaved = func() (al.Inputs, bool, error) { calls++; return nil, false, nil }
	wb.publicPropertyRefresh = func(context.Context, func(string, int, int)) (al.Inputs, error) { calls++; return nil, nil }
	wb.propertyReceiptRead = func() (*propertyReceipt, error) { calls++; return nil, nil }
	wb.propertyReceiptWrite = func(propertyReceipt) error { calls++; return nil }
	call := func(method, path, origin, site, media, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:7071"+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		r.Header.Set("Content-Type", media)
		r.Header.Set("Accept", "application/x-ndjson")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		return w
	}
	const api = "/api/public-property"
	const localOrigin = "http://127.0.0.1:7071"
	for _, tc := range []struct {
		method, path, origin, site, media, body string
		status                                  int
		code                                    al.Code
	}{
		{"GET", "/public-property", "", "", "", "", 404, al.Unavailable},
		{"GET", "/public-property.js", "", "", "", "", 404, al.Unavailable},
		{"HEAD", "/public-property", "", "", "", "", 405, al.Denied},
		{"GET", api, "", "", "", "", 405, al.Denied},
		{"POST", api, "", "", "application/json", `{"op":"saved"}`, 403, al.Denied},
		{"POST", api, localOrigin, "cross-site", "application/json", `{"op":"saved"}`, 403, al.Denied},
		{"POST", api, localOrigin, "same-origin", "text/plain", `{"op":"saved"}`, 415, al.Invalid},
		{"POST", api, localOrigin, "same-origin", "application/json", `{"op":"saved","private":"do-not-echo"}`, 400, al.Invalid},
		{"POST", api, localOrigin, "same-origin", "application/json", `{"op":"saved"}`, 404, al.Unavailable},
		{"POST", api, localOrigin, "same-origin", "application/json", `{"op":"refresh"}`, 404, al.Unavailable},
	} {
		w := call(tc.method, tc.path, tc.origin, tc.site, tc.media, tc.body)
		var out struct{ Error struct{ Code al.Code } }
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Error.Code != tc.code ||
			strings.Contains(w.Body.String(), "do-not-echo") || w.Header().Get("Content-Type") != "application/json" || calls != 0 {
			t.Fatalf("%s %s: %d, calls=%d, %s", tc.method, tc.path, w.Code, calls, w.Body.String())
		}
	}
	body, e := json.Marshal(al.Inputs{"formula": `loom 1; formula synthetic; input n: int64; let same = integer.add@1.0.0(left=$inputs.n,right=0); output result=$steps.same;`,
		"inputs": `{"n":9223372036854775807}`, "execute": true})
	if e != nil {
		t.Fatal(e)
	}
	w := call(http.MethodPost, "/api/preview", localOrigin, "same-origin", "application/json", string(body))
	var out struct{ Outputs string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("ordinary preview: %d %s", w.Code, w.Body.String())
	}
	decoded, e := al.Decode([]byte(out.Outputs))
	fields, ok := decoded.(al.Inputs)
	value, integer := fields["result"].(int64)
	if e != nil || !ok || len(fields) != 1 || !integer || value != math.MaxInt64 || calls != 0 {
		t.Fatalf("ordinary preview result: %v (%v), calls=%d", decoded, e, calls)
	}
}
