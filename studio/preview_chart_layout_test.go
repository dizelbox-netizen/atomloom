package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioOptInChartLayoutProjection(t *testing.T) {
	const chartStep = `let plot = chart.bar_layout_int@1.0.0(rows=$inputs.rows,label="label",value="n",width=640,height=200,title="Склад <b>");`
	const source = `loom 1; formula chart; input rows: records;
 input secret: string;
 ` + chartStep + `
 let side = test.side@1.0.0(s=$inputs.secret);
 output chart=$steps.plot; output unrelated=$steps.side;`
	const sentinel = "unrelated-privately-supplied-value"
	const input = `{"rows":[{"label":"<rect>","n":9223372036854775807},{"label":"negative","n":-9223372036854775808},{"label":"zero","n":0}],"secret":"` + sentinel + `"}`
	var calls int
	r := std.Registry()
	for _, s := range []al.Spec{
		{Name: "test.side", Version: "1.0.0", Inputs: al.Ports{"s": al.String}, Output: al.String, Effect: al.Pure},
		{Name: "test.failed", Version: "1.0.0", Inputs: al.Ports{"s": al.String}, Output: al.String, Effect: al.Pure},
		{Name: "test.write", Version: "1.0.0", Inputs: al.Ports{"s": al.String}, Output: al.String, Effect: al.Write, Capabilities: []string{"test.write"}},
		{Name: "test.object", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object, Effect: al.Pure},
	} {
		if e := r.Register(al.Func{Descriptor: s, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls++
			if s.Name == "test.failed" {
				return nil, al.Reject(al.Invalid)
			}
			return in["s"], nil
		}}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	pin := func(s string) string {
		t.Helper()
		p, _, e := wb.compilePreviewDocument(s)
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	post := func(ctx context.Context, body al.Inputs, path, origin string, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%d want %d: %s", w.Code, status, w.Body.String())
		}
		if _, ok := body["chart_layout"]; ok && strings.Contains(w.Body.String(), sentinel) {
			t.Fatal("unrelated sample disclosed")
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		res := v.(al.Inputs)
		if status != 200 && (len(res) != 1 || res["error"] == nil) {
			t.Fatal("partial chart result")
		}
		return res
	}
	request := func(s, expected, output string) al.Inputs {
		return al.Inputs{"formula": s, "inputs": input, "execute": true, "chart_layout": al.Inputs{"output": output, "expected_plan": expected}}
	}
	pp := pin(source)
	check := func(s, p, o string, status int) {
		t.Helper()
		post(t.Context(), request(s, p, o), "/api/preview", "", status)
	}
	check(source, strings.Repeat("0", 64), "chart", 422)
	check(source, pp, "unrelated", 422)
	check(source, pp, "missing", 422)
	for _, s := range []string{
		strings.Replace(source, "output chart=$steps.plot", "output chart={\"width\":640}", 1),
		strings.Replace(source, chartStep, `let plot = test.object@1.0.0();`, 1),
		strings.Replace(source, "let plot =", "timeout plot within_ms 100 then", 1),
	} {
		check(s, pin(s), "chart", 422)
	}
	check(strings.Replace(source, "test.side", "test.write", 1), pp, "chart", 422)
	check("loom bundle 1; entry {"+source+"\n}", pp, "chart", 422)
	post(t.Context(), request(source, pp, "chart"), "/api/preview-stream", "", 400)
	post(t.Context(), request(source, pp, "chart"), "/api/preview?", "", 400)
	post(t.Context(), request(source, pp, "chart"), "/api/preview", "http://127.0.0.1:7072", 403)
	malformed := request(source, pp, "chart")
	malformed["trace"] = "top_level"
	post(t.Context(), malformed, "/api/preview", "", 400)
	cancel, cancelFn := context.WithCancel(t.Context())
	cancelFn()
	post(cancel, request(source, pp, "chart"), "/api/preview", "", 422)
	if calls != 0 {
		t.Fatal("unsupported chart request dispatched")
	}
	selected := post(t.Context(), request(source, pp, "chart"), "/api/preview", "http://127.0.0.1:7071", 200)
	chart := selected["chart_layout"].(al.Inputs)
	if len(selected) != 1 || calls != 1 || !validChartLayout(chart) {
		t.Fatal("wrong explicit result")
	}
	want := func(label, decimal, sign string, x, width, y int64) al.Inputs {
		return al.Inputs{"label": label, "decimal_value": decimal, "sign": sign, "x": x, "y": y, "width": width}
	}
	expected := al.Inputs{"width": int64(640), "height": int64(200), "axis_x": int64(348), "title": "Склад <b>", "rows": []any{
		want("<rect>", "9223372036854775807", "positive", 348, 132, 61),
		want("negative", "-9223372036854775808", "negative", 216, 132, 104),
		want("zero", "0", "zero", 348, 0, 147),
	}}
	if !reflect.DeepEqual(chart, expected) {
		t.Fatalf("chart mismatch: %v", chart)
	}
	for _, alter := range []func(al.Inputs){
		func(m al.Inputs) { m["extra"] = "forged" },
		func(m al.Inputs) { m["axis_x"] = int64(349) },
		func(m al.Inputs) { m["title"] = "control\u202e" },
		func(m al.Inputs) { m["rows"].([]any)[0].(al.Inputs)["x"] = int64(349) },
		func(m al.Inputs) { m["rows"].([]any)[1].(al.Inputs)["y"] = int64(125) },
		func(m al.Inputs) { m["rows"].([]any)[0].(al.Inputs)["decimal_value"] = "9223372036854775808" },
		func(m al.Inputs) { m["rows"].([]any)[2].(al.Inputs)["decimal_value"] = "-0" },
		func(m al.Inputs) { m["rows"].([]any)[0].(al.Inputs)["sign"] = "negative" },
	} {
		data, _ := json.Marshal(chart)
		v, _ := al.Decode(data)
		clone := v.(al.Inputs)
		alter(clone)
		if validChartLayout(clone) {
			t.Fatal("forged DTO accepted")
		}
	}
	fail := strings.Replace(source, "test.side", "test.failed", 1)
	check(fail, pin(fail), "chart", 422)
	if calls != 2 {
		t.Fatal("later failing step was not used")
	}
	ordinary := post(t.Context(), al.Inputs{"formula": source, "inputs": input, "execute": true}, "/api/preview", "", 200)
	if ordinary["chart_layout"] != nil || !strings.Contains(ordinary["outputs"].(string), sentinel) {
		t.Fatal("ordinary preview drift")
	}
}
