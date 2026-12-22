package studio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestControlTargetsNeverDisplaceRawPreview(t *testing.T) {
	graph := graphView{}
	targets := map[string][]compiledTarget{"x": {{Role: "main", Operation: "demo.atom@1.0.0"}}}
	reply := al.Inputs{"graph": graph, "outputs": strings.Repeat("x", maxResponse-90)}
	attachGraphControlTargets(reply, targets)
	if reply["graph"].(graphView).ControlTargets != nil {
		t.Fatal("added targets despite preview response ceiling")
	}
}

func TestIterateContextFromCompiledReadiness(t *testing.T) {
	src, err := os.ReadFile("../examples/alternate-document-readiness/flow.loom")
	if err != nil {
		t.Fatal(err)
	}
	h := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	for _, test := range []struct {
		ref        string
		expression string
	}{
		{"steps.start", "$steps.start"}, {"", `{"known":[]}`},
	} {
		const initial = "state = $steps.start, rules ="
		flow := strings.Replace(string(src), initial, "state = "+test.expression+", rules =", 1)
		if test.ref == "" && flow == string(src) {
			t.Fatal("literal fixture did not change")
		}
		for _, endpoint := range []string{"preview", "authoring"} {
			payload := al.Inputs{"formula": flow, "inputs": "", "execute": false}
			if endpoint == "authoring" {
				payload = al.Inputs{"formula": flow, "action": "visual_describe", "section": ""}
			}
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/"+endpoint, strings.NewReader(string(b)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var response struct {
				Graph   graphView `json:"graph"`
				Outputs *string   `json:"outputs"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != 200 || response.Outputs != nil {
				t.Fatalf("%s: %d %v %s", endpoint, rec.Code, err, rec.Body)
			}
			want := compiledTarget{Role: "main", Operation: "local.document_readiness_round@1.0.0", IterationLimit: 4}
			if actual := response.Graph.ControlTargets["saturate"]; len(actual) != 1 || actual[0] != want {
				t.Fatal(endpoint, actual)
			}
			found := false
			for _, b := range response.Graph.PortBindings["saturate"] {
				if b == (compiledPortBinding{Port: "state", Kind: al.Object, Ref: test.ref}) {
					found = true
				}
			}
			if !found {
				t.Fatal(endpoint, response.Graph.PortBindings["saturate"])
			}
			for id, targets := range response.Graph.ControlTargets {
				if id == "saturate" {
					continue
				}
				for _, target := range targets {
					if target.IterationLimit != 0 {
						t.Fatal(id, target)
					}
				}
			}
		}
	}
}
