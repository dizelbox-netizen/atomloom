//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	stock "github.com/dizelbox-netizen/atomloom/examples/pinned-formula-replay"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioStockReplayClosedExercise(t *testing.T) {
	registry := new(al.Registry)
	if err := std.Register(registry); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	author := func(payload al.Inputs, origin string, want int) []byte {
		t.Helper()
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("want %d got %d: %s", want, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	const origin = "http://127.0.0.1:7071"
	author(al.Inputs{"action": "lab_replay_stock", "path": "cases.json"}, origin, 400)
	author(al.Inputs{"action": "lab_replay_stock"}, "https://outside.invalid", 403)
	raw := author(al.Inputs{"action": "lab_replay_stock"}, origin, 200)
	value, err := al.Decode(raw)
	source, contract, cases := stock.Fixture()
	want := al.Inputs{"schema": int64(1), "formula": source, "contract": contract,
		"cases": cases, "expected_plan": stock.PlanSHA256, "expected_cases": stock.CasesSHA256}
	if err != nil || !reflect.DeepEqual(value, want) {
		t.Fatal("not exact bundled exercise", err)
	}
	checker, err := os.ReadFile("../examples/pinned-formula-replay/check.py")
	if err != nil || !strings.Contains(string(checker), `PLAN = "`+stock.PlanSHA256+`"`) ||
		!strings.Contains(string(checker), `SUITE = "`+stock.CasesSHA256+`"`) {
		t.Fatal("exercise pin diverges from independent checker", err)
	}
	replay := al.Inputs{"action": "lab_replay_formula", "formula": source, "contract": contract,
		"cases": cases, "expected_plan": stock.PlanSHA256, "expected_cases": stock.CasesSHA256}
	var got struct {
		Report lab.FormulaReplayReport `json:"report"`
	}
	b := author(replay, origin, 200)
	if json.Unmarshal(b, &got) != nil || got.Report.Correct != 1 || got.Report.Wrong != 1 ||
		got.Report.Rejected != 1 || got.Report.PlanHash != stock.PlanSHA256 || got.Report.CasesSHA256 != stock.CasesSHA256 {
		t.Fatalf("reviewed exercise mismatched: %s", b)
	}
	replay["formula"] = strings.Replace(source, "right = 1", "right = 2", 1)
	author(replay, origin, 409)
}
