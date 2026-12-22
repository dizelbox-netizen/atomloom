package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioStarter(t *testing.T) {
	var r al.Registry
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 2)}
	post := func(raw string, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()
		wb.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("status %d want %d: %s", rec.Code, status, rec.Body.String())
		}
		data, e := al.Decode(rec.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return data.(al.Inputs)
	}
	const valid = `{"action":"starter","name":"initial","inputs":{"n":"int64","rows":"records"},"output":"result","source":"inputs.n"}`
	got := post(valid, 200)
	document, ok := got["formula"].(string)
	if !ok || len(got) != 1 {
		t.Fatal(got)
	}
	f, e := al.Parse([]byte(document))
	if e != nil || f.Name != "initial" || len(f.Steps) != 0 || !reflect.DeepEqual(f.Inputs, al.Ports{"n": al.Int, "rows": al.Records}) || len(f.Outputs) != 1 {
		t.Fatal(f, e)
	}
	p, e := (al.Compiler{Atoms: r.Snapshot()}).CompileJSON([]byte(document))
	if e != nil || string(p.Canonical()) != document {
		t.Fatal(e, document)
	}
	result, e := p.Run(context.Background(), al.Inputs{"n": int64(math.MaxInt64), "rows": []any{}})
	if e != nil || !reflect.DeepEqual(result, al.Inputs{"result": int64(math.MaxInt64)}) {
		t.Fatal(result, e)
	}
	for _, bad := range []string{
		strings.Replace(valid, `"initial"`, `"invalid name"`, 1),
		strings.Replace(valid, `"n":"int64"`, `"1x":"int64"`, 1),
		strings.Replace(valid, `"int64"`, `"float64"`, 1),
		strings.Replace(valid, `"int64"`, `1`, 1),
		strings.Replace(valid, `{"n":"int64","rows":"records"}`, `{}`, 1),
		strings.Replace(valid, `"result"`, `"bad.output"`, 1),
		strings.Replace(valid, `"inputs.n"`, `"inputs.missing"`, 1),
		strings.Replace(valid, `"inputs.n"`, `"steps.n"`, 1),
		strings.Replace(valid, `"inputs.n"`, `"inputs.n.extra"`, 1),
		strings.Replace(valid, `"inputs.n"`, `{"value":1}`, 1),
		strings.Replace(valid, `"action":"starter"`, `"action":"starter","formula":"x"`, 1),
		strings.Replace(valid, `"n":"int64"`, `"n":"int64","n":"int64"`, 1),
	} {
		out := post(bad, 400)
		if out["formula"] != nil || out["error"] == nil {
			t.Fatal(out)
		}
	}
	ports := al.Inputs{}
	for i := 0; i < maxStarterInputs+1; i++ {
		ports[fmt.Sprintf("p%d", i)] = "string"
	}
	raw, e := json.Marshal(al.Inputs{"action": "starter", "name": "many", "inputs": ports, "output": "result", "source": "inputs.p0"})
	if e != nil {
		t.Fatal(e)
	}
	post(string(raw), 413)
	delete(ports, fmt.Sprintf("p%d", maxStarterInputs))
	raw, e = json.Marshal(al.Inputs{"action": "starter", "name": "many", "inputs": ports, "output": "result", "source": "inputs.p0"})
	if e != nil {
		t.Fatal(e)
	}
	post(string(raw), 200)
}
