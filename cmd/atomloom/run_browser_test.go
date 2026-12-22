package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestBrowserCommands(t *testing.T) {
	dir := "../../examples/browser-action/"
	base := []string{"browser-plan", dir + "formula.json", "--input", dir + "input.json"}
	run := func(args []string, dst any) {
		t.Helper()
		var out, diag bytes.Buffer
		if code := execute(t.Context(), args, &out, &diag); code != 0 || diag.Len() != 0 || json.Unmarshal(out.Bytes(), dst) != nil {
			t.Fatal(code, diag.String())
		}
	}
	var plan webdata.BrowserPlan
	run(base, &plan)
	if len(plan.Actions) != 4 || !formulaPin(plan.Scope) || plan.Actions[2].Op != "click" {
		t.Fatal(plan)
	}
	base[0] = "run-browser"
	replay := append(base, "--replay", dir+"replay.json")
	var result webdata.BrowserResult
	run(replay, &result)
	if result.Scope != plan.Scope || result.PlanHash != plan.Plan.Hash || result.Outputs["verified"] != true || result.Delivery != "simulated" || result.Mode != "replay" {
		t.Fatal(result)
	}
	var catalog struct {
		Atoms      []any             `json:"atoms"`
		Operations map[string]string `json:"operations"`
	}
	run([]string{"browser-atoms"}, &catalog)
	if len(catalog.Atoms) != 5 || len(catalog.Operations) != len(catalog.Atoms) {
		t.Fatal(catalog)
	}
	for _, a := range plan.Actions {
		if catalog.Operations[a.Atom] != a.Op {
			t.Fatal(a, catalog)
		}
	}
	for _, args := range [][]string{
		base, append(replay, "--operation", "other"), append(base, "--python", "relative", "--driver", "relative"),
		append(base, "--replay", actionFile(t, t.TempDir(), "replay.json", `{"ready":true,"check":1}`)),
		append(base, "--replay", dir+"input.json"), append(base, "--replay", dir+"replay.json", "--replay", dir+"replay.json"),
		{"run", base[1], "--input", base[3]}, {"browser-atoms", base[1], "--input", base[3]},
		append(base, "--operation", "op", "--store", filepath.Join(t.TempDir(), "ledger"), "--allow-scope", plan.Scope, "--driver", "relative.py", "--python", "/bin/false"),
	} {
		rejectAction(t, args)
	}
}
