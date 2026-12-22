package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	purescan "github.com/dizelbox-netizen/atomloom/examples/pure-scan"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualScanMetadataAndExactCompileOnlyEdit(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	raw, _ := purescan.Fixture()
	source := strings.Replace(raw, "  scan balances", "  let seed = integer.add@1.0.0(left = $inputs.initial, right = 0);\n  scan balances", 1)
	source = strings.Replace(source, "state = $inputs.initial);", "state = $inputs.initial) after seed;", 1)
	invoke := func(m al.Inputs, want int) []byte {
		t.Helper()
		payload, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%d/%d %s", w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	describe := func(text string) visualStatement {
		t.Helper()
		var r struct{ Statements []visualStatement }
		if e := json.Unmarshal(invoke(al.Inputs{"action": "visual_describe", "formula": text}, 200), &r); e != nil {
			t.Fatal(e)
		}
		for _, s := range r.Statements {
			if s.Name == "balances" && s.Role == "step" {
				return s
			}
		}
		t.Fatal("missing SCAN row")
		return visualStatement{}
	}
	original := describe(source)
	if original.Scan == nil || original.Scan.Target != "local.add_row@1.0.0" || original.Scan.Items != "rows" ||
		original.Scan.StateInput != "initial" || len(original.After) != 1 || original.After[0] != "seed" || original.Operation != "" {
		t.Fatal(original)
	}
	if row := describe(strings.Replace(source, "then local.add_row@", "then # keep this comment\n local.add_row@", 1)); row.Scan != nil {
		t.Fatal("commented scan should use raw source editor")
	}
	if row := describe(strings.Replace(source, "state = $inputs.initial", "state = $steps.seed", 1)); row.Scan != nil {
		t.Fatal("step binding not supported in reduced editor")
	}
	stitch := func(statement string) al.Inputs {
		return al.Inputs{"action": "visual_edit", "formula": source, "mode": "replace", "role": "step", "name": "balances", "statement": statement}
	}
	const edited = `scan balances then local.add_row@1.0.0(items = $inputs.rows, state = 9223372036854775802) after seed;`
	var r struct{ Formula string }
	if e := json.Unmarshal(invoke(stitch(edited), 200), &r); e != nil || r.Formula != strings.Replace(source, original.Syntax, edited, 1) {
		t.Fatal(e, r)
	}
	if row := describe(r.Formula); row.Scan == nil || row.Scan.StateLiteral != "9223372036854775802" {
		t.Fatal(row)
	}
	invoke(stitch(strings.Replace(edited, "9223372036854775802", "9223372036854775808", 1)), 422)
	invoke(stitch(strings.Replace(edited, "items = $inputs.rows", "items = $inputs.initial", 1)), 422)
}
