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
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualStockSubstitutionPreservesExactStatement(t *testing.T) {
	r := std.Registry()
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "sample.checked", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "sample.changed", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "sample.changed", Version: "1.0.1", Inputs: al.Ports{"left": al.Int, "other": al.Int}, Output: al.Int, Effect: al.Pure},
	} {
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	send := func(m al.Inputs, want int) []byte {
		t.Helper()
		raw, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || calls != 0 {
			t.Fatalf("HTTP %d wanted %d; invoked %d; %s", w.Code, want, calls, w.Body)
		}
		return w.Body.Bytes()
	}
	const statement = `let calc = # preserve original comment
 sample.checked@1.0.0(right = 9223372036854775807, left = $inputs.factor) after seed;`
	const source = `loom 1;
formula exact_substitution;
input factor: int64;
let seed = integer.add@1.0.0(left = $inputs.factor, right = 0);
` + statement + `
output result = $steps.calc;
`
	var described struct {
		Atoms      []visualAtom
		Statements []visualStatement
	}
	raw := send(al.Inputs{"action": "visual_describe", "formula": source}, 200)
	if err := json.Unmarshal(raw, &described); err != nil {
		t.Fatal(err)
	}
	matched := map[string]bool{}
	for _, atom := range described.Atoms {
		if atom.Substitute {
			matched[atom.Key] = true
		}
	}
	if !matched["sample.checked@1.0.0"] || !matched["sample.changed@1.0.0"] || !matched["sample.changed@1.0.1"] {
		t.Fatal("missing stock metadata")
	}
	var args visualStatement
	for _, row := range described.Statements {
		if row.Name == "calc" {
			args = row
		}
	}
	if args.Args["right"] != "9223372036854775807" || args.Syntax != statement || len(args.After) != 1 || args.After[0] != "seed" {
		t.Fatalf("%+v", args)
	}
	expected := strings.Replace(source, "sample.checked@1.0.0", "sample.changed@1.0.0", 1)
	payload := al.Inputs{"action": "visual_edit", "formula": source, "mode": "replace", "role": "step", "name": "calc", "statement": strings.Replace(statement, "sample.checked@1.0.0", "sample.changed@1.0.0", 1)}
	var revised struct{ Formula string }
	if err := json.Unmarshal(send(payload, 200), &revised); err != nil || revised.Formula != expected {
		t.Fatal(err, revised.Formula)
	}
	payload["statement"] = strings.Replace(statement, "sample.checked@1.0.0", "sample.changed@1.0.1", 1)
	send(payload, 422)
}
