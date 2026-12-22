package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualRenameInputExactCompileOnly(t *testing.T) {
	const source = `loom 1;
formula rename;
# not $inputs.qty
input qty: int64;
input qty2: int64;
let qty = integer.add@1.0.0(left = $inputs.qty, right = $inputs.qty2);
output qty = $steps.qty;
output note = "$inputs.qty";
output direct = $inputs.qty;
`
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(m al.Inputs, origin string, want int) string {
		t.Helper()
		raw, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%d/%d %s", w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	m := al.Inputs{"action": "visual_rename_input", "formula": source, "old": "qty", "new": "units"}
	var got struct{ Formula, Hash string }
	e := json.Unmarshal([]byte(call(m, "", 200)), &got)
	expected := strings.NewReplacer("input qty:", "input units:", "left = $inputs.qty,", "left = $inputs.units,", "direct = $inputs.qty;", "direct = $inputs.units;").Replace(source)
	if e != nil || got.Formula != expected || len(got.Hash) != 64 {
		t.Fatal(e, got)
	}
	call(m, "http://127.0.0.1:7072", 403)
	m["profile"] = "kirov-live"
	call(m, "", 400)
	delete(m, "profile")
	m["new"] = "qty2"
	call(m, "", 422)
	m["new"] = "units"
	// A source with an already-dangling new name is not repaired implicitly.
	m["formula"] = strings.Replace(source, "direct = $inputs.qty;", "direct = $inputs.units;", 1)
	call(m, "", 422)
	m["formula"] = "loom bundle 1; entry { " + source + "}"
	call(m, "", 400)
}
