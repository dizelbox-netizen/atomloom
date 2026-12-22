package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualInventoryCompiledBranchesWithoutDispatch(t *testing.T) {
	registry := std.Registry()
	calls := 0
	if err := registry.Register(al.Func{Descriptor: al.Spec{Name: "sample.echo_text", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"text": al.String}, Output: al.String}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["text"], nil }}); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	request := func(source string, profile bool, origin string, want int) []inventorySection {
		t.Helper()
		m := al.Inputs{"action": "visual_inventory", "formula": source}
		if profile {
			m["profile"] = "kirov-live"
		}
		raw, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || calls != 0 {
			t.Fatalf("HTTP %d/%d; calls=%d; %.200s", w.Code, want, calls, w.Body)
		}
		if want != 200 {
			return nil
		}
		if strings.Contains(w.Body.String(), "private-literal-123") || strings.Contains(w.Body.String(), `"source":"loom`) {
			t.Fatal("inventory exposed values or source")
		}
		var v struct {
			Schema   int
			Sections []inventorySection
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Schema != 1 {
			t.Fatal(err)
		}
		return v.Sections
	}
	const multi = `loom bundle 1;
def local.shared@1.0.0 { loom 1; formula shared; input text: string; let echoed = sample.echo_text@1.0.0(text = $inputs.text); output echoed = $steps.echoed; }
def local.unused@1.0.0 { loom 1; formula unused; let echoed = sample.echo_text@1.0.0(text = "private-literal-123"); output echoed = $steps.echoed; }
entry { loom 1; formula branching; input choice: string; input text: string; switch selected when $inputs.choice default local.shared@1.0.0 case optional = local.shared@1.0.0 (text = $inputs.text); output selected = $steps.selected; }`
	request(multi, false, "http://127.0.0.1:7072", 403)
	got := request(multi, false, "http://127.0.0.1", 200)
	if len(got) != 3 || got[0].Key != "" || !got[0].Reachable || !got[1].Reachable || got[2].Reachable {
		t.Fatalf("wrong declaration topology: %+v", got)
	}
	step := got[0].Steps[0]
	if step.Control != "switch" || len(step.Targets) != 2 || step.Targets[0].Role != "main" || step.Targets[1].Role != "optional" || step.Targets[0].Operation != step.Targets[1].Operation || step.Targets[1].Implementation != "formula" || got[1].Outputs["echoed"] != al.String || step.Targets[1].Inputs["text"] != al.String {
		t.Fatalf("wrong branch metadata: %+v", step)
	}
	request(strings.ReplaceAll(multi, "sample.echo_text@1.0.0", "sample.unknown@1.0.0"), false, "", 422)

	raw, err := os.ReadFile("../examples/text-filter/flow.loom")
	if err != nil {
		t.Fatal(err)
	}
	got = request(string(raw), false, "", 200)
	if len(got) != 2 || got[0].Steps[0].Targets[0].Catalog || !got[1].Steps[0].Targets[0].Catalog || got[0].Inputs["rows"] != al.Records || got[0].Outputs["kept"] != al.Records || got[0].Steps[0].Control != "filter" || got[0].Steps[0].Targets[0].Operation != "local.keep@1.0.0" || got[1].Outputs["keep"] != al.Bool || len(got[1].Steps) != 3 {
		t.Fatalf("filter metadata: %+v", got)
	}

	got = request(kirov.WorkflowFormula(), true, "", 200)
	seen := map[string]al.Effect{}
	bothSources, attempt := false, false
	for _, section := range got {
		for _, step := range section.Steps {
			for _, target := range step.Targets {
				seen[target.Operation] = target.Effect
				if target.Catalog && (target.Effect != al.Pure || target.Implementation != "native") {
					t.Fatalf("effect, local or domain target exposed in catalog: %+v", target)
				}
				if step.Control == "parallel" && target.Role == "mirkvartir" && target.Operation == "kirov.mirkvartir_attempt@1.0.0" {
					bothSources = true
				}
				if step.Control == "attempt" {
					attempt = true
				}
			}
		}
	}
	if len(got) < 20 || !bothSources || !attempt || seen["source.http_read_html@1.0.0"] != al.Read || seen["state.read_bound_json@1.0.0"] != al.Read || seen["state.replace_bound_json@1.0.0"] != al.Write || seen["kirov.m2bomber_attempt@1.0.0"] != al.Read || seen["kirov.mirkvartir_attempt@1.0.0"] != al.Read {
		t.Fatalf("missing Kirov inspected branches/effects (sections=%d parallel=%t): %v", len(got), bothSources, seen)
	}
}
