package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioPinnedReplayExactLocalSuite(t *testing.T) {
	reg := new(al.Registry)
	calls := 0
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.review", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			n := in["n"].(int64)
			if n < 0 {
				return nil, &al.Error{Code: al.Invalid, Message: "fixture-private-handler"}
			}
			return n, nil
		}}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	const source = "loom 1; formula fixture; input n: int64; let answer = test.review@1.0.0(n = $inputs.n); output out = $steps.answer;"
	plan, err := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: wb.snapshot})
	if err != nil {
		t.Fatal(err)
	}
	suite := strings.ReplaceAll(`[
{"case_id":"Тест-секрет","input":{"n":9223372036854775807},"expected":{"out":9223372036854775807}},
{"case_id":"Ошибка","input":{"n":3},"expected":{"out":4}},
{"case_id":"Отказ","input":{"n":-1},"expected":{"out":0}}
]`, "\n", "\r\n")
	pin := fmt.Sprintf("%x", sha256.Sum256([]byte(suite)))
	const contract = `{"description":"Проверка","inputs":{"n":"int64"},"outputs":{"out":"int64"},"allow":["test.review@1.0.0"]}`
	body := al.Inputs{"action": "lab_replay_formula", "formula": source, "contract": contract,
		"cases": suite, "expected_plan": plan.Hash(), "expected_cases": pin}
	call := func(m al.Inputs, origin string, status int) []byte {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got status %d; want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.Bytes()
	}
	const same = "http://127.0.0.1:7071"
	for _, tt := range []struct {
		field, value string
		code         int
	}{
		{"expected_plan", strings.Repeat("0", 64), 409},
		{"expected_cases", strings.Repeat("0", 64), 409},
		{"cases", strings.ReplaceAll(suite, "\r\n", "\n"), 409},
		{"cases", strings.Repeat(" ", maxStudioReplayCases+1), 413},
		{"expected_plan", strings.Repeat("A", 64), 400},
		{"extra", "", 400},
	} {
		m := maps.Clone(body)
		m[tt.field] = tt.value
		if got := call(m, same, tt.code); calls != 0 || bytes.Contains(got, []byte("report")) {
			t.Fatal("invalid request ran or leaked partial output", tt.field, calls)
		}
	}
	call(body, "https://outside.invalid", 403)
	if calls != 0 {
		t.Fatal("foreign request ran")
	}
	wb.slots <- struct{}{}
	call(body, same, 503)
	<-wb.slots
	if calls != 0 {
		t.Fatal("unavailable slot ran")
	}
	raw := call(body, same, 200)
	var data map[string]json.RawMessage
	var got lab.FormulaReplayReport
	expect := lab.FormulaReplayReport{Schema: 1, PlanHash: plan.Hash(), CasesSHA256: pin, Correct: 1, Wrong: 1, Rejected: 1,
		Cases: []lab.FormulaReplayCase{{CaseIndex: 0, Outcome: "correct"}, {CaseIndex: 1, Outcome: "wrong", WrongOutputs: []string{"out"}},
			{CaseIndex: 2, Outcome: "rejected", ErrorCode: al.Invalid}}}
	if calls != 3 || json.Unmarshal(raw, &data) != nil || len(data) != 1 ||
		json.Unmarshal(data["report"], &got) != nil || !reflect.DeepEqual(got, expect) {
		t.Fatalf("exact detached report expected: %s; calls=%d", raw, calls)
	}
	for _, private := range []string{"Тест-секрет", "fixture-private-handler", "9223372036854775807", "expected", `"input":`} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("report echoed fixture data")
		}
	}
}
