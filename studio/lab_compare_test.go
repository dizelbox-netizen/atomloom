package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioLabCompareExactCasesAndNoDispatchOnBadPlan(t *testing.T) {
	registry := std.Registry()
	calls := 0
	if err := registry.Register(al.Func{Descriptor: al.Spec{Name: "sample.identity", Version: "1.0.0",
		Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	const incumbent = `loom 1; formula base; input n: int64; let v = integer.add@1.0.0(left = $inputs.n, right = -1); output value = $steps.v;`
	const candidate = `loom 1; formula checked; input n: int64; let v = sample.identity@1.0.0(n = $inputs.n); output value = $steps.v;`
	const contract = `{"description":"compare exact","inputs":{"n":"int64"},"outputs":{"value":"int64"},"allow":["integer.add@1.0.0","sample.identity@1.0.0"]}`
	const cases = `[{"case_id":"unshared-label","input":{"n":9223372036854775807},"expected":{"value":9223372036854775807}}]`
	call := func(a, b, c, d, origin string, detail ...any) *httptest.ResponseRecorder {
		payload := al.Inputs{"incumbent": a, "candidate": b, "contract": c, "cases": d}
		if len(detail) != 0 {
			payload["details"] = detail[0]
		}
		data, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/lab-compare", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct {
		a, b, c, d, origin string
		code               int
	}{
		{candidate, "invalid formula", contract, cases, "", 422},
		{candidate, strings.ReplaceAll(candidate, "sample.identity@1.0.0", "sample.identity@999.0.0"), contract, cases, "", 422},
		{incumbent, candidate, contract, strings.Replace(cases, `{"n":`, `{"n":1,"n":`, 1), "", 422},
		{incumbent, candidate, contract, cases, "http://127.0.0.1:7878", 403},
		{incumbent, candidate, strings.Repeat(" ", (64<<10)+1), cases, "", 413},
	} {
		got := call(tc.a, tc.b, tc.c, tc.d, tc.origin)
		if got.Code != tc.code || calls != 0 {
			t.Fatalf("bad input dispatched or wrong status %d/%d; calls=%d %s", got.Code, tc.code, calls, got.Body)
		}
	}
	out := call(incumbent, candidate, contract, cases, "http://127.0.0.1")
	var data struct {
		Schema int                         `json:"schema"`
		Report lab.MeasuredDraftComparison `json:"report"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &data) != nil || data.Schema != 1 || calls != 1 {
		t.Fatal(out.Code, out.Body, calls)
	}
	r := data.Report
	if r.Comparison.Cases != 1 || r.Comparison.Incumbent.Wrong != 1 ||
		r.Comparison.Candidate.Correct != 1 || r.Comparison.Improvements != 1 ||
		r.PairedSuccesses != 1 || strings.Contains(out.Body.String(), "unshared-label") ||
		strings.Contains(out.Body.String(), "9223372036854775807") {
		t.Fatal(r)
	}
	if strings.Contains(out.Body.String(), "differences") {
		t.Fatal("default disclosed per-case details")
	}
	for _, invalid := range []any{false, "true", nil} {
		if bad := call(incumbent, candidate, contract, cases, "", invalid); bad.Code != 400 || calls != 1 {
			t.Fatalf("malformed opt-in dispatched: %d / %d", bad.Code, calls)
		}
	}
	if bad := call(incumbent, candidate, contract, cases, "http://127.0.0.1:7878", true); bad.Code != 403 || calls != 1 {
		t.Fatalf("cross-origin opt-in dispatched: %d / %d", bad.Code, calls)
	}
	out = call(incumbent, candidate, contract, cases, "", true)
	var detailed struct {
		Schema int                         `json:"schema"`
		Report lab.DetailedDraftComparison `json:"report"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &detailed) != nil || detailed.Schema != 1 || calls != 2 {
		t.Fatal(out.Code, out.Body, calls)
	}
	if len(detailed.Report.Differences) != 1 ||
		detailed.Report.Differences[0].CaseIndex != 0 || detailed.Report.Differences[0].Incumbent != "wrong" ||
		strings.Join(detailed.Report.Differences[0].IncumbentWrongOutputs, ",") != "value" ||
		detailed.Report.Differences[0].Candidate != "correct" ||
		strings.Contains(out.Body.String(), "unshared-label") ||
		strings.Contains(out.Body.String(), "9223372036854775807") {
		t.Fatal(out.Body)
	}
}
