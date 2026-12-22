package studio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualTransformCallerAndObjectOutput(t *testing.T) {
	reg := std.Registry()
	calls := 0
	if e := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "visual.clean", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Object, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["item"], nil },
	}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	const source = `loom bundle 1;
def local.clean@1.0.0 { loom 1; formula clean; input item:object; let edited=visual.clean@1.0.0(item=$inputs.item); output row=$steps.edited; }
entry { loom 1; formula entry; input rows:records; transform ready then local.clean@1.0.0(items=$inputs.rows); output rows=$steps.ready; }`
	describe := func(section string) al.Inputs {
		request, _ := json.Marshal(al.Inputs{"action": "visual_describe", "section": section, "formula": source})
		r := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", strings.NewReader(string(request)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != 200 || e != nil {
			t.Fatal(w.Code, w.Body.String(), e)
		}
		return v.(al.Inputs)
	}
	outer := describe("")
	row := outer["statements"].([]any)[1].(al.Inputs)
	graph := outer["graph"].(al.Inputs)
	node := graph["steps"].([]any)[0].(al.Inputs)
	target := graph["control_targets"].(al.Inputs)["ready"].([]any)[0].(al.Inputs)
	if row["sections"].([]any)[0] != "local.clean@1.0.0" || node["control"] != "transform" || node["output"] != "records" || target["operation"] != "local.clean@1.0.0" {
		t.Fatal(row, node, target)
	}
	inner := describe("local.clean@1.0.0")["graph"].(al.Inputs)
	if inner["inputs"].(al.Inputs)["item"] != "object" || inner["outputs"].(al.Inputs)["row"] != "object" || calls != 0 {
		t.Fatal(inner, calls)
	}
}
