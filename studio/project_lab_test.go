package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestProjectLabSynthetic(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := std.Registry().Snapshot()
	slots := make(chan struct{}, 2)
	p := newProjectLab(ctx, s, slots)
	if len(p.projects) != 2 || len(p.datasets) != 4 {
		t.Fatal("embedded fixtures unavailable")
	}
	var held, validation atomic.Int64
	p.readSample = func(name string) ([]byte, error) {
		if strings.HasSuffix(name, "-holdout.json") {
			held.Add(1)
		} else if strings.HasSuffix(name, "-validation.json") {
			validation.Add(1)
		}
		return projectLabSamples.ReadFile(name)
	}
	request := func(action string, m al.Inputs) (any, error) {
		t.Helper()
		m["action"] = "lab_project_" + action
		return p.request(m, "lab_project_"+action)
	}
	ok := func(action string, m al.Inputs) al.Inputs {
		t.Helper()
		v, e := request(action, m)
		if e != nil {
			t.Fatal(action, e)
		}
		return v.(al.Inputs)
	}
	refuse := func(action string, m al.Inputs, code al.Code) {
		t.Helper()
		_, e := request(action, m)
		if e == nil || al.CodeOf(e) != code {
			t.Fatalf("%s wrong refusal %v", action, e)
		}
	}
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
	for _, tc := range []struct {
		id, winner, status string
		score, hold        int64
	}{{"calibration", "calibrated", "passed", 400, 200}, {"maintenance", "conservative", "not_passed", 38, 29}} {
		q := p.projects[tc.id]
		before := held.Load()
		bind := func() al.Inputs { return al.Inputs{"project_id": q.doc.ID, "expected_project": q.pin} }
		inspect := wait(ok("inspect", bind())).Result.(al.Inputs)
		if inspect["executed"] != false || len(inspect["documents"].([]any)) != len(q.doc.Candidates)+1 || held.Load() != before {
			t.Fatal("inspect dispatched or missing graph")
		}
		report := wait(ok("select", bind())).Result.(al.Inputs)
		sel := report["selection"].(lab.BudgetedExperimentSelection)
		if sel.Winner != tc.winner || sel.Status != "selected" || held.Load() != before {
			t.Fatal(sel, "holdout read during select")
		}
		found := false
		for _, row := range sel.Scores {
			if row.ID == tc.winner && row.TotalScore == tc.score {
				found = true
			}
		}
		if !found {
			t.Fatal(sel)
		}
		binding := report["freeze_binding"].(projectLabBinding)
		pin := report["freeze_sha256"].(string)
		verify := func() al.Inputs {
			m := bind()
			m["expected_freeze"] = pin
			m["expected_artifact"] = binding.Native.ArtifactSHA256
			m["expected_plan"] = binding.Native.PlanSHA256
			m["expected_scorer"] = binding.Native.ScorerPlanSHA256
			m["holdout_dataset_id"] = binding.HoldoutID
			m["expected_holdout"] = binding.HoldoutSHA256
			m["holdout_base64"] = ""
			return m
		}
		wrong := verify()
		wrong["expected_plan"] = strings.Repeat("0", 64)
		refuse("verify", wrong, al.Conflict)
		wrong = verify()
		wrong["holdout_dataset_id"] = "unregistered"
		refuse("verify", wrong, al.Conflict)
		if held.Load() != before {
			t.Fatal("holdout touched on refusal")
		}
		download := bind()
		download["expected_freeze"] = pin
		files := ok("download", download)
		f, _ := base64.StdEncoding.DecodeString(files["freeze_base64"].(string))
		a, _ := base64.StdEncoding.DecodeString(files["artifact_base64"].(string))
		if studioExperimentDigest(f) != pin || studioExperimentDigest(a) != binding.Native.ArtifactSHA256 {
			t.Fatal("download pin")
		}
		check := wait(ok("verify", verify())).Result.(al.Inputs)["verification"].(lab.BudgetedExperimentEvaluation)
		if check.Status != tc.status || check.TotalScore != tc.hold || held.Load() != before+1 {
			t.Fatal(check, held.Load())
		}
	}
	q0 := p.projects["calibration"]
	h0 := p.datasets[q0.doc.HoldoutDatasetID]
	delete(p.datasets, q0.doc.HoldoutDatasetID)
	refuse("select", al.Inputs{"project_id": q0.doc.ID, "expected_project": q0.pin}, al.Unavailable)
	hBad := h0
	hBad.Revision = "v2"
	p.datasets[q0.doc.HoldoutDatasetID] = hBad
	refuse("select", al.Inputs{"project_id": q0.doc.ID, "expected_project": q0.pin}, al.Conflict)
	p.datasets[q0.doc.HoldoutDatasetID] = h0
	if validation.Load() != 2 || held.Load() != 2 {
		t.Fatal("split read counts")
	}
	// Exact revision metadata mismatch is refused before the resolver reads.
	d := p.datasets["calibration-holdout"]
	if _, e := p.dataset(d.ID, "holdout", d.Dataset, "v2", d.SHA256); al.CodeOf(e) != al.Conflict {
		t.Fatal(e)
	}
	if held.Load() != 2 {
		t.Fatal("wrong revision read")
	}
	// A new immutable project cannot overwrite its old ID or mutate the freeze.
	q := p.projects["calibration"]
	refuse("register", al.Inputs{"project_base64": base64.StdEncoding.EncodeToString(q.raw), "expected_project": q.pin}, al.Conflict)
	refuse("register_dataset", al.Inputs{"id": "custom-held", "dataset": "calibration", "revision": "v2", "role": "holdout", "expected_dataset": d.SHA256, "data_base64": "e30="}, al.Invalid)
	ok("register_dataset", al.Inputs{"id": "custom-held", "dataset": "calibration", "revision": "v2", "role": "holdout", "expected_dataset": d.SHA256, "data_base64": ""})
	if p.datasets["custom-held"].raw != nil {
		t.Fatal("custom holdout retained before verify")
	}
	// Deterministic cancel while waiting for the shared runtime semaphore.
	slots <- struct{}{}
	slots <- struct{}{}
	job := ok("inspect", al.Inputs{"project_id": q.doc.ID, "expected_project": q.pin})
	refuse("select", al.Inputs{"project_id": q.doc.ID, "expected_project": q.pin}, al.Conflict)
	other := p.projects["maintenance"]
	refuse("status", al.Inputs{"job_id": job["job_id"], "project_id": other.doc.ID, "expected_project": other.pin}, al.Unavailable)
	refuse("status", al.Inputs{"job_id": int64(0), "project_id": other.doc.ID, "expected_project": other.pin}, al.Unavailable)
	refuse("cancel", al.Inputs{"job_id": job["job_id"], "project_id": other.doc.ID, "expected_project": other.pin}, al.Unavailable)
	recovered := ok("status", al.Inputs{"job_id": int64(0), "project_id": q.doc.ID, "expected_project": q.pin})["job"].(projectLabJob)
	if recovered.ID != job["job_id"] || recovered.State != "running" {
		t.Fatal(recovered)
	}
	ok("cancel", al.Inputs{"job_id": job["job_id"], "project_id": job["project_id"], "expected_project": job["project_sha256"]})
	<-slots
	<-slots
	for deadline := time.Now().Add(time.Second); ; {
		j := ok("status", al.Inputs{"job_id": job["job_id"], "project_id": job["project_id"], "expected_project": job["project_sha256"]})["job"].(projectLabJob)
		if j.State == "canceled" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(j)
		}
		time.Sleep(time.Millisecond)
	}
	if held.Load() != 2 {
		t.Fatal("cancel touched holdout")
	}
}

func TestProjectLabHTTPGuards(t *testing.T) {
	s := std.Registry().Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 2)}
	wb.projectLab = newProjectLab(t.Context(), s, wb.slots)
	post := func(origin, raw string) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{origin}, []byte(raw))
	}
	_ = post
	raw, _ := json.Marshal(al.Inputs{"action": "lab_project_list"})
	good := post("http://127.0.0.1:7071", string(raw))
	if good.Code != 200 {
		t.Fatal(good.Code, good.Body.String())
	}
	studioMaterializationDenied(t, post("https://example.invalid", string(raw)), 403, al.Denied)
	studioMaterializationDenied(t, post("http://127.0.0.1:7071", "{\"action\":\"lab_project_list\",\"extra\":1}"), 422, al.Invalid)
	// Duplicate and malformed Unicode outer envelope never reach operations.
	for _, bad := range []string{`{"action":"lab_project_list","action":"lab_project_list"}`, `{"action":"lab_project_list","extra":"\ud800"}`} {
		if x := post("http://127.0.0.1:7071", bad); x.Code != 400 {
			t.Fatal(x.Code, x.Body.String())
		}
	}
}

func TestProjectLabRevisionAndAbstain(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := newProjectLab(ctx, std.Registry().Snapshot(), make(chan struct{}, 2))
	old := p.projects["calibration"]
	x := old.spec.Experiment
	v, _ := projectLabSamples.ReadFile("project_lab_samples/calibration-validation.json")
	h, _ := projectLabSamples.ReadFile("project_lab_samples/calibration-holdout.json")
	v = []byte(strings.Replace(string(v), `"revision":"v1"`, `"revision":"v2"`, 1))
	h = []byte(strings.Replace(string(h), `"revision":"v1"`, `"revision":"v2"`, 1))
	clone := old.doc
	clone.ID = "calibration-v2"
	clone.ValidationDatasetID = "calibration-validation-v2"
	clone.HoldoutDatasetID = "calibration-holdout-v2"
	clone.SpecText = strings.NewReplacer(`"revision":"v1"`, `"revision":"v2"`, x.ValidationSHA256, studioExperimentDigest(v), x.HoldoutSHA256, studioExperimentDigest(h)).Replace(clone.SpecText)
	clone.SpecSHA256 = studioExperimentDigest([]byte(clone.SpecText))
	raw, _ := json.Marshal(clone)
	q, e := parseProjectLab(raw)
	if e != nil {
		t.Fatal(e)
	}
	p.projects[q.doc.ID] = q
	p.datasets[q.doc.ValidationDatasetID] = projectLabDataset{ID: q.doc.ValidationDatasetID, Dataset: x.Dataset, Revision: "v2", Role: "validation", SHA256: studioExperimentDigest(v), raw: v}
	p.datasets[q.doc.HoldoutDatasetID] = projectLabDataset{ID: q.doc.HoldoutDatasetID, Dataset: x.Dataset, Revision: "v2", Role: "holdout", SHA256: studioExperimentDigest(h)}
	oldV := p.datasets[old.doc.ValidationDatasetID]
	_, oldFreeze, e := p.selectProject(ctx, old, oldV)
	if e != nil || oldFreeze == nil {
		t.Fatal(e)
	}
	_, newFreeze, e := p.selectProject(ctx, q, p.datasets[q.doc.ValidationDatasetID])
	if e != nil || newFreeze == nil || studioExperimentDigest(oldFreeze.raw) == studioExperimentDigest(newFreeze.raw) {
		t.Fatal(e)
	}
	if _, _, e = p.verify(ctx, old, *oldFreeze, p.datasets[q.doc.HoldoutDatasetID], ""); al.CodeOf(e) != al.Conflict {
		t.Fatal(e)
	}
	if _, _, e = p.verify(ctx, q, *newFreeze, p.datasets[q.doc.HoldoutDatasetID], ""); al.CodeOf(e) != al.Unavailable {
		t.Fatal(e)
	}
	result, _, e := p.verify(ctx, q, *newFreeze, p.datasets[q.doc.HoldoutDatasetID], base64.StdEncoding.EncodeToString(h))
	if e != nil || result.(al.Inputs)["verification"].(lab.BudgetedExperimentEvaluation).TotalScore != 200 {
		t.Fatal(e, result)
	}
	result, _, e = p.verify(ctx, old, *oldFreeze, p.datasets[old.doc.HoldoutDatasetID], "")
	if e != nil || result.(al.Inputs)["verification"].(lab.BudgetedExperimentEvaluation).TotalScore != 200 {
		t.Fatal(e, result)
	}
	// Impossible floor must produce no frozen project binding.
	abstain := *old
	abstain.spec.Experiment.ValidationMinMean = 1_000_000
	result, f, e := p.selectProject(ctx, &abstain, oldV)
	if e != nil || f != nil || result.(al.Inputs)["selection"].(lab.BudgetedExperimentSelection).Status != "no_selection" {
		t.Fatal(e, result)
	}
}

func TestProjectLabPanicReleasesSlot(t *testing.T) {
	p := newProjectLab(t.Context(), std.Registry().Snapshot(), make(chan struct{}, 1))
	q := p.projects["calibration"]
	p.mu.Lock()
	result, e := p.start(q, "inspect", func(context.Context) (any, *projectLabFreeze, error) { panic("private panic must not escape") })
	p.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	m := al.Inputs{"action": "lab_project_status", "project_id": q.doc.ID, "expected_project": q.pin, "job_id": result.(al.Inputs)["job_id"]}
	for deadline := time.Now().Add(time.Second); ; {
		v, e := p.request(m, "lab_project_status")
		if e != nil {
			t.Fatal(e)
		}
		j := v.(al.Inputs)["job"].(projectLabJob)
		if j.State != "running" {
			if j.State != "failed" || j.Code != al.Failed || j.Result != nil || len(p.freezes) != 0 || len(p.slots) != 0 {
				t.Fatal(j)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(j)
		}
		time.Sleep(time.Millisecond)
	}
	m["action"] = "lab_project_inspect"
	delete(m, "job_id")
	if _, e = p.request(m, "lab_project_inspect"); e != nil {
		t.Fatal(e)
	}
}
