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
)

func TestVisualRenameSampleKeyIsExactPinnedAndPure(t *testing.T) {
	const formula = `loom 1;
formula migrate_sample;
input units: int64;
input money: money;
input obj: object;
let returned = sample.echo@1.0.0(n = $inputs.units);
output units = $steps.returned;
output obj = $inputs.obj;
`
	const raw = `{
 "obj": {"quantity":9223372036854775807,"string":"quantity"}, 
 "\u0071uantity" : -9223372036854775808,
 "money": { "currency": "RUB", "minor": 9223372036854775807 }
}`
	r := new(al.Registry)
	calls := 0
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "sample.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	plan, e := wb.compileVisualFlat([]byte(formula))
	if e != nil {
		t.Fatal(e)
	}
	req := al.Inputs{"action": "visual_rename_sample_key", "formula": formula, "sample": raw, "old": "quantity", "new": "units", "expected_plan": plan.Hash()}
	call := func(origin string, status int) string {
		t.Helper()
		b, _ := json.Marshal(req)
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(b))
		request.Header.Set("Content-Type", "application/json")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, request)
		if w.Code != status || calls != 0 {
			t.Fatalf("status=%d want=%d calls=%d: %s", w.Code, status, calls, w.Body)
		}
		return w.Body.String()
	}
	var got struct {
		Sample string
		Pin    string `json:"plan_hash"`
	}
	if e := json.Unmarshal([]byte(call("", 200)), &got); e != nil || got.Pin != plan.Hash() ||
		got.Sample != strings.Replace(raw, `"\u0071uantity"`, `"units"`, 1) {
		t.Fatal(e, got)
	}
	call("http://127.0.0.1:7072", 403)
	req["expected_plan"] = strings.Repeat("0", 64)
	call("", 422)
	req["expected_plan"] = plan.Hash()
	req["sample"] = strings.Replace(raw, `"money":`, `"units":0,"money":`, 1)
	call("", 422)
	req["sample"] = strings.Replace(raw, `"money":`, `"quantity":0,"money":`, 1)
	call("", 422) // escaped duplicate
	req["sample"] = strings.Replace(raw, `"\u0071uantity"`, `"other"`, 1)
	call("", 422)
	req["sample"] = strings.Replace(raw, "-9223372036854775808", `"-9223372036854775808"`, 1)
	call("", 422)
	req["sample"] = raw
	req["profile"] = "kirov-live"
	call("", 400)
}
