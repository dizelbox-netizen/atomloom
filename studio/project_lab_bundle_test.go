package studio

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Wrap an existing synthetic formula as an editable local definition and
// extract its exact result. No new handler, effect, input or dataset source.
func projectLabTestWrap(t *testing.T, s al.Snapshot, raw string, out, extract string) (string, string) {
	t.Helper()
	inner, e := al.Parse([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	entry := al.New("bundle_entry", inner.Inputs)
	args := al.Args{}
	for k := range inner.Inputs {
		args[k] = al.Ref("inputs." + k)
	}
	local := entry.Add("local_value", "local.inner@1.0.0", args)
	entry.Outputs[out] = entry.Add("result", extract, al.Args{"object": local, "field": al.Value(out)})
	b := textdsl.Bundle{Entry: entry, Definitions: map[string]al.Formula{"local.inner@1.0.0": inner}}
	plan, e := b.Compile(al.Compiler{Atoms: s})
	if e != nil {
		t.Fatal(e)
	}
	wire, e := json.Marshal(b.JSONDocument(plan))
	if e != nil {
		t.Fatal(e)
	}
	return string(wire), plan.Hash()
}

func TestProjectLabPortableBundleInspectSelectFrozenVerify(t *testing.T) {
	s := std.Registry().Snapshot()
	p := newProjectLab(t.Context(), s, make(chan struct{}, 2))
	old := p.projects["maintenance"]
	if old == nil {
		t.Fatal("synthetic fixture missing")
	}
	doc := old.doc
	doc.Candidates = append([]projectLabCandidate(nil), doc.Candidates...)
	spec := old.spec
	spec.Experiment.Contract.Allow = append(append([]string(nil), spec.Experiment.Contract.Allow...), "object.get_bool@1.0.0")
	spec.Experiment.Scorer.Allow = append(append([]string(nil), spec.Experiment.Scorer.Allow...), "object.get_int64@1.0.0")
	wide := lab.ExperimentResourceBudget{NativeCalls: lab.MaxBudgetedExperimentCounter, StepBudgetUsed: lab.MaxBudgetedExperimentCounter, OutputByteBudgetUsed: lab.MaxBudgetedExperimentCounter}
	spec.ValidationBudget, spec.HoldoutBudget = wide, wide
	for i := range doc.Candidates {
		c := &doc.Candidates[i]
		c.FormulaText, _ = projectLabTestWrap(t, s, c.FormulaText, "alert", "object.get_bool@1.0.0")
		c.FormulaSHA256 = studioExperimentDigest([]byte(c.FormulaText))
	}
	doc.ScorerText, spec.Experiment.Scorer.PlanSHA256 = projectLabTestWrap(t, s, doc.ScorerText, "score", "object.get_int64@1.0.0")
	doc.ScorerSHA256 = studioExperimentDigest([]byte(doc.ScorerText))
	spec.Experiment.Scorer.SHA256 = doc.ScorerSHA256
	sr, e := json.Marshal(spec)
	if e != nil {
		t.Fatal(e)
	}
	doc.SpecText = string(sr)
	doc.SpecSHA256 = studioExperimentDigest(sr)
	doc.ID = "maintenance-bundle"
	doc.Title = "Synthetic local definitions"
	raw, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	q, e := parseProjectLab(raw)
	if e != nil {
		t.Fatal("bundle import", e)
	}
	p.projects[q.doc.ID] = q
	var held, validation atomic.Int64
	p.readSample = func(name string) ([]byte, error) {
		if strings.HasSuffix(name, "-holdout.json") {
			held.Add(1)
		} else if strings.HasSuffix(name, "-validation.json") {
			validation.Add(1)
		}
		return projectLabSamples.ReadFile(name)
	}
	request := func(action string, args al.Inputs) (any, error) {
		args["action"] = "lab_project_" + action
		return p.request(args, "lab_project_"+action)
	}
	ok := func(action string, args al.Inputs) al.Inputs {
		t.Helper()
		v, e := request(action, args)
		if e != nil {
			t.Fatal(action, e)
		}
		return v.(al.Inputs)
	}
	bind := func() al.Inputs { return al.Inputs{"project_id": q.doc.ID, "expected_project": q.pin} }
	wait := func(start al.Inputs) projectLabJob {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			j := ok("status", al.Inputs{"job_id": start["job_id"], "project_id": start["project_id"], "expected_project": start["project_sha256"]})["job"].(projectLabJob)
			if j.State != "running" {
				if j.State != "completed" {
					t.Fatal(j.State, j.Code)
				}
				return j
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("job did not finish")
		return projectLabJob{}
	}
	inspect := wait(ok("inspect", bind())).Result.(al.Inputs)
	if inspect["executed"] != false || len(inspect["documents"].([]any)) != 3 || held.Load() != 0 || validation.Load() != 0 {
		t.Fatal("inspect must be inert")
	}
	for _, d := range inspect["documents"].([]any) {
		view := d.(al.Inputs)
		if view["plan_sha256"] == "" {
			t.Fatal("missing plan")
		}
	}
	report := wait(ok("select", bind())).Result.(al.Inputs)
	chosen := report["selection"].(lab.BudgetedExperimentSelection)
	if chosen.Winner != "conservative" || chosen.Scores[0].TotalScore != 38 || chosen.Scores[1].TotalScore != 31 || held.Load() != 0 || validation.Load() != 1 {
		t.Fatal(chosen, held.Load(), validation.Load())
	}
	binding := report["freeze_binding"].(projectLabBinding)
	pin := report["freeze_sha256"].(string)
	verify := func() al.Inputs {
		a := bind()
		a["expected_freeze"] = pin
		a["expected_artifact"] = binding.Native.ArtifactSHA256
		a["expected_plan"] = binding.Native.PlanSHA256
		a["expected_scorer"] = binding.Native.ScorerPlanSHA256
		a["holdout_dataset_id"] = binding.HoldoutID
		a["expected_holdout"] = binding.HoldoutSHA256
		a["holdout_base64"] = ""
		return a
	}
	wrong := verify()
	wrong["expected_plan"] = strings.Repeat("0", 64)
	if _, e = request("verify", wrong); !al.Is(e, al.Conflict) || held.Load() != 0 {
		t.Fatal("holdout read on wrong pin", e)
	}
	result := wait(ok("verify", verify())).Result.(al.Inputs)["verification"].(lab.BudgetedExperimentEvaluation)
	if result.Status != "not_passed" || result.TotalScore != 29 || held.Load() != 1 {
		t.Fatal(result, held.Load())
	}
}
