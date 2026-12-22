//go:build !atomloom_experimental_no_property_demo

package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPublicPropertyManualRunBoundary(t *testing.T) {
	calls := 0
	wb := &local{publicPropertyRefresh: func(ctx context.Context, _ func(string, int, int)) (al.Inputs, error) {
		calls++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 20*time.Second {
			t.Error("missing bounded live-run deadline")
		}
		return al.Inputs{"listings": []any{al.Inputs{"address": "fixture"}}, "changes": []any{}}, nil
	}}
	const localOrigin = "http://127.0.0.1:7071"
	for _, tt := range []struct {
		method, path, origin, site, media, body string
		status, count                           int
		contains                                string
	}{
		{"GET", "/public-property", "", "", "", "", 200, 0, "records.snapshot_diff@1.0.0"},
		{"GET", "/public-property.js", "", "", "", "", 200, 0, "mode: \"same-origin\""},
		{"GET", "/api/public-property", "", "", "", "", 405, 0, ""},
		{"POST", "/api/public-property", "", "", "application/json", `{"op":"refresh"}`, 403, 0, ""},
		{"POST", "/api/public-property", "https://example.org", "cross-site", "application/json", `{"op":"refresh"}`, 403, 0, ""},
		{"POST", "/api/public-property", localOrigin, "cross-site", "application/json", `{"op":"refresh"}`, 403, 0, ""},
		{"POST", "/api/public-property", localOrigin, "same-origin", "text/plain", `{"op":"refresh"}`, 415, 0, ""},
		{"POST", "/api/public-property", localOrigin, "same-origin", "application/json", `{"op":"describe"}`, 400, 0, ""},
		{"POST", "/api/public-property", localOrigin, "same-origin", "application/json", `{"op":"refresh","path":"/tmp/registry"}`, 400, 0, ""},
		{"POST", "/api/public-property?x=1", localOrigin, "same-origin", "application/json", `{"op":"refresh"}`, 404, 0, ""},
		{"POST", "/api/public-property", localOrigin, "same-origin", "application/json", `{"op":"refresh"}`, 200, 1, "fixture"},
	} {
		req := httptest.NewRequest(tt.method, localOrigin+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Origin", tt.origin)
		req.Header.Set("Sec-Fetch-Site", tt.site)
		req.Header.Set("Content-Type", tt.media)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if tt.path == "/public-property" && w.Code == 200 && w.Header().Get("Referrer-Policy") != "same-origin" {
			t.Fatal("manual local POST must preserve same-origin authority")
		}
		if w.Code != tt.status || calls != tt.count || !strings.Contains(w.Body.String(), tt.contains) {
			t.Fatalf("%+v: status %d, calls %d, body %s", tt, w.Code, calls, w.Body.String())
		}
	}
}

func TestPublicPropertyManualRunReportsConflict(t *testing.T) {
	wb := &local{publicPropertyRefresh: func(context.Context, func(string, int, int)) (al.Inputs, error) {
		return nil, al.Reject(al.Conflict)
	}}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/public-property", strings.NewReader(`{"op":"refresh"}`))
	req.Header.Set("Origin", "http://127.0.0.1:7071")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	wb.ServeHTTP(w, req)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "conflict") || strings.Contains(w.Body.String(), "listings") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestPublicPropertyStreamReportsStepsAndWriteOutcomeSeparately(t *testing.T) {
	for _, failWrite := range []bool{false, true} {
		wb := &local{publicPropertyRefresh: func(_ context.Context, onStep func(string, int, int)) (al.Inputs, error) {
			onStep("published", 1, 2)
			onStep("changes", 2, 2)
			if failWrite {
				return nil, al.Reject(al.Unavailable)
			}
			return al.Inputs{"listings": []any{}, "changes": []any{}}, nil
		}}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/public-property", strings.NewReader(`{"op":"refresh"}`))
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/x-ndjson")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		if !w.Flushed || len(lines) != 4 || lines[0] != `{"type":"accepted"}` || !strings.Contains(lines[1], `"id":"published"`) || !strings.Contains(lines[2], `"id":"changes"`) {
			t.Fatal(w.Flushed, lines)
		}
		if failWrite && !strings.Contains(lines[3], `"type":"error"`) || !failWrite && !strings.Contains(lines[3], `"type":"result"`) {
			t.Fatal(lines)
		}
	}
}

func TestPublicPropertySavedAndDiagnosticUseDifferentCallbacks(t *testing.T) {
	loads, runs := 0, 0
	wb := &local{
		publicPropertySaved: func() (al.Inputs, bool, error) {
			loads++
			return al.Inputs{"listings": []any{}, "history": []any{}}, true, nil
		},
		publicPropertyRefresh: func(context.Context, func(string, int, int)) (al.Inputs, error) {
			runs++
			return nil, &al.Error{Code: al.Unavailable, Stage: "property_source", Node: "timeout", Message: "private detail"}
		},
	}
	for _, row := range []struct {
		op, contains string
		loads, runs  int
	}{
		{"saved", `"found":true`, 1, 0},
		{"refresh", `"diagnostic":"timeout"`, 1, 1},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/public-property", strings.NewReader(`{"op":"`+row.op+`"}`))
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/x-ndjson")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if loads != row.loads || runs != row.runs || !strings.Contains(w.Body.String(), row.contains) || strings.Contains(w.Body.String(), "private detail") {
			t.Fatal(loads, runs, w.Code, w.Body.String())
		}
	}
}
