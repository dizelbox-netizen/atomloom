package studio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

type kirovResponse struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (r *kirovResponse) SetWriteDeadline(deadline time.Time) error {
	r.deadline = deadline
	return nil
}

func TestKirovStudioReadAndManualRefreshAreSeparate(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	calls, reads := 0, 0
	ops := kirovOperations{
		path: func() (string, error) { return "/isolated/state.json", nil },
		saved: func(path string) (al.Inputs, error) {
			reads++
			if path != "/isolated/state.json" {
				t.Fatal(path)
			}
			return nil, nil
		},
		refresh: func(ctx context.Context, path, source string, onStep func(string, int, int), onSource func(kirov.SourceProgress)) (al.Inputs, error) {
			calls++
			if !strings.HasPrefix(source, "# studio editor") && source != kirov.FormulaJSON() {
				t.Fatal("missing editor source")
			}
			if path != "/isolated/state.json" {
				t.Fatal(path)
			}
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 25*time.Second {
				t.Fatal("live deadline missing")
			}
			onSource(kirov.SourceProgress{Source: "m2bomber", Status: "read", Candidates: 1, DocumentSteps: al.Inputs{"catalog_fetched": int64(1), "catalog_parsed": int64(1), "card_fetched": int64(2), "card_parsed": int64(1)}})
			plan, err := kirov.InspectFormula(source)
			if err != nil {
				t.Fatal(err)
			}
			nodes := plan.Explain().Nodes
			for i, node := range nodes {
				onStep(node.ID, i+1, len(nodes))
			}
			return al.Inputs{"listings": []any{}, "changes": []any{}}, nil
		},
	}
	editorSource := "# studio editor\n" + kirov.Formula()
	payload, _ := json.Marshal(al.Inputs{"op": "refresh", "formula": editorSource})
	jsonRequest := func(op string) string {
		body, _ := json.Marshal(al.Inputs{"op": op, "formula": kirov.FormulaJSON()})
		return string(body)
	}
	for _, tt := range []struct {
		method, path, from, body             string
		status, expectedCalls, expectedReads int
		snippet                              string
	}{
		{"GET", "/kirov-houses", "", "", 307, 0, 0, "/#kirov-live"},
		{"GET", "/api/kirov-houses", "", "", 405, 0, 0, ""},
		{"POST", "/api/kirov-houses", "https://example.test", `{"op":"refresh"}`, 403, 0, 0, ""},
		{"POST", "/api/kirov-houses", origin, `{"op":"refresh","url":"https://example.test"}`, 400, 0, 0, ""},
		{"POST", "/api/kirov-houses", origin, `{"op":"saved"}`, 200, 0, 1, `"saved":null`},
		{"POST", "/api/kirov-houses", origin, `{"op":"check","formula":"invalid"}`, 422, 0, 1, "diagnostic"},
		{"POST", "/api/kirov-houses", origin, `{"op":"refresh","formula":"invalid"}`, 422, 0, 1, "diagnostic"},
		{"POST", "/api/kirov-houses", origin, strings.Replace(string(payload), "refresh", "check", 1), 200, 0, 1, "input_schema"},
		{"POST", "/api/kirov-houses", origin, string(payload), 200, 1, 1, `"type":"result"`},
		{"POST", "/api/kirov-houses", origin, jsonRequest("inspect"), 200, 1, 1, `"details"`},
		{"POST", "/api/kirov-houses", origin, jsonRequest("inspect-saved"), 200, 1, 2, `"kirov_count":-1`},
		{"POST", "/api/kirov-houses", origin, jsonRequest("execute"), 200, 2, 2, `"type":"result"`},
	} {
		req := httptest.NewRequest(tt.method, origin+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Origin", tt.from)
		req.Header.Set("Content-Type", "application/json")
		w := &kirovResponse{ResponseRecorder: httptest.NewRecorder()}
		serveKirovHouses(w, req, ops)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.snippet) || calls != tt.expectedCalls || reads != tt.expectedReads {
			t.Fatalf("%+v: %d calls %d reads %d body %.180s", tt, w.Code, calls, reads, w.Body.String())
		}
		if strings.Contains(tt.snippet, "result") {
			if !w.Flushed || time.Until(w.deadline) < 30*time.Second {
				t.Fatal("missing stream allowance")
			}
			l := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
			if len(l) != 14 || l[0] != `{"type":"accepted"}` || !strings.Contains(l[1], `"type":"source"`) || !strings.Contains(l[1], `"card_fetched":2`) || !strings.Contains(strings.Join(l[2:len(l)-1], "\n"), `"id":"groups"`) {
				t.Fatal(l)
			}
		}
	}
}
