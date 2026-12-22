package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestListingSourcesAccessAndAwaitingCaptures(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 2)}
	for _, tc := range []struct {
		name, method, origin, site, input string
		status                            int
	}{
		{"about-no-data", "POST", "http://127.0.0.1:49819", "same-origin", `{"op":"describe"}`, 200},
		{"blocked-at-start", "POST", "", "", `{"op":"run","avito":"","cian":""}`, 422},
		{"no-premature-stream", "POST", "", "", `{"op":"run_live","avito":"","cian":""}`, 422},
		{"cross-origin", "POST", "https://foreign.invalid", "same-origin", `{"op":"describe"}`, 403},
		{"cross-site", "POST", "http://127.0.0.1:49819", "cross-site", `{"op":"describe"}`, 403},
		{"not-get", "GET", "", "", "", 405},
		{"cannot-supply-a-formula", "POST", "", "", `{"op":"describe","formula":{}}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://127.0.0.1:49819/api/listing-sources", strings.NewReader(tc.input))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			wb.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected response %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Body)
			}
			if tc.status == 200 {
				var out map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if out["status"] != "awaiting_captures" || out["pack_sha256"] != listingSourcesPackSHA ||
					out["plan_sha256"] != listingSourcesPlanSHA || out["scope"] != listingSourcesScope ||
					out["outputs"] != nil || out["next_state"] != nil {
					t.Fatalf("invalid no-data response: %v", out)
				}
			}
		})
	}
}

func TestListingSourcesEmptyCaptureNativeStreamAndSeparatePrior(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 2)}
	// Empty byte-valid capture envelopes test transport only, without
	// fabricating a listing or claiming access to either marketplace.
	capture := func(source string, at int64) string {
		raw, err := json.Marshal(al.Inputs{"source": source, "scope": listingSourcesScope, "captured_at": at, "rows": []any{}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	call := func(m al.Inputs) *httptest.ResponseRecorder {
		t.Helper()
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:49819/api/listing-sources", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		return w
	}
	run := al.Inputs{"op": "run", "avito": capture("avito", 101), "cian": capture("cian", 102)}
	w := call(run)
	dev := func(b []byte) al.Inputs {
		t.Helper()
		out, err := al.Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		return out.(al.Inputs)
	}
	if w.Code != 200 {
		t.Fatalf("pure empty capture transport: %d %s", w.Code, w.Body)
	}
	want := dev(w.Body.Bytes())
	next := want["next_state"].(al.Inputs)
	run["op"] = "run_live"
	w = call(run)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-ndjson; charset=utf-8" {
		t.Fatalf("stream response: %d %s", w.Code, w.Body)
	}
	lines := bytes.Split(bytes.TrimSpace(w.Body.Bytes()), []byte{'\n'})
	ids := []string{"paired", "avito_branch", "cian_branch", "avito", "cian"}
	if len(lines) != len(ids)+1 {
		t.Fatalf("unexpected stream %s", w.Body)
	}
	for i, id := range ids {
		item := dev(lines[i])
		if len(item) != 4 || item["id"] != id || item["type"] != "completed" || item["state"] != "completed" {
			t.Fatalf("non-native progress metadata: %#v", item)
		}
	}
	last := dev(lines[len(ids)])
	if last["type"] != "result" || last["truncated"] != false || !reflect.DeepEqual(last["result"], want) {
		t.Fatalf("stream result differs from final JSON: %#v", last)
	}
	nextJSON, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	run["op"] = "run"
	run["previous"] = string(nextJSON)
	if w = call(run); w.Code != 422 {
		t.Fatalf("stale prior accepted: %d %s", w.Code, w.Body)
	}
	run["avito"], run["cian"] = capture("avito", 103), capture("cian", 104)
	if w = call(run); w.Code != 200 {
		t.Fatalf("exact exported states not reusable: %d %s", w.Code, w.Body)
	}
	mixed, err := json.Marshal(al.Inputs{"avito": next["cian"], "cian": next["avito"]})
	if err != nil {
		t.Fatal(err)
	}
	run["previous"] = string(mixed)
	if w = call(run); w.Code != 422 {
		t.Fatalf("swapped source prior accepted: %d %s", w.Code, w.Body)
	}
}

func TestListingSourcesDraftIsEditableButOnlyCompiled(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 2)}
	draft := strings.Replace(listingSourcesFormula, "output cian =", "output review =", 1)
	for _, tc := range []struct {
		input al.Inputs
		code  int
	}{
		{al.Inputs{"op": "inspect_draft", "formula": draft}, 200},
		{al.Inputs{"op": "inspect_draft", "formula": "invalid"}, 422},
		{al.Inputs{"op": "inspect_draft", "formula": draft, "avito": "{}"}, 400},
		{al.Inputs{"op": "run_live", "formula": draft, "avito": "", "cian": ""}, 422},
	} {
		body, err := json.Marshal(tc.input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:49819/api/listing-sources", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("%d != %d: %s", w.Code, tc.code, w.Body)
		}
		if tc.code != 200 {
			continue
		}
		var reply struct {
			Status    string
			PlanSHA   string `json:"plan_sha256"`
			Graph     graphView
			NextState json.RawMessage `json:"next_state"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if reply.Status != "compiled_not_executed" || reply.PlanSHA == listingSourcesPlanSHA ||
			!reflect.DeepEqual(reply.Graph.Inputs, al.Ports{"feeds": al.Object}) ||
			reply.Graph.Outputs["review"] != al.Object || len(reply.Graph.Steps) != 5 || len(reply.NextState) != 0 {
			t.Fatalf("unexpected draft response: %+v", reply)
		}
	}
}
