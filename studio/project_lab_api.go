package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func (wb *local) projectLabAuthoring(w http.ResponseWriter, r *http.Request, m al.Inputs, action string) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	if wb.projectLab == nil {
		deny(503, al.Unavailable)
		return
	}
	reply, e := wb.projectLab.request(m, action)
	if e != nil {
		status := 422
		switch al.CodeOf(e) {
		case al.Conflict:
			status = 409
		case al.Limit:
			status = 413
		case al.Unavailable:
			status = 503
		}
		deny(status, al.CodeOf(e))
		return
	}
	raw, e := json.Marshal(reply)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	if len(raw) > maxResponse {
		deny(413, al.Limit)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (p *projectLab) request(m al.Inputs, action string) (any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	invalid := func() (any, error) { return nil, al.Reject(al.Invalid) }
	stringField := func(k string) string { v, _ := m[k].(string); return v }
	// Registry objects are immutable; no registration mutates an active job.
	busy := p.job != nil && p.job.State == "running"
	switch action {
	case "lab_project_list":
		if !projectLabKeys(m, "action") {
			return invalid()
		}
		return p.list(), nil
	case "lab_project_register":
		if !projectLabKeys(m, "action", "project_base64", "expected_project") {
			return invalid()
		}
		if busy {
			return nil, al.Reject(al.Conflict)
		}
		raw, e := studioExperimentBytes(m, "project_base64", 384<<10, stringField("expected_project"))
		if e != nil {
			return nil, e
		}
		q, e := parseProjectLab(raw)
		if e != nil {
			return nil, e
		}
		if _, ok := p.projects[q.doc.ID]; ok {
			return nil, al.Reject(al.Conflict)
		}
		if len(p.projects) >= 8 {
			return nil, al.Reject(al.Limit)
		}
		p.projects[q.doc.ID] = q
		return al.Inputs{"schema": 1, "project_id": q.doc.ID, "project_sha256": q.pin}, nil
	case "lab_project_register_dataset":
		if !projectLabKeys(m, "action", "id", "dataset", "revision", "role", "expected_dataset", "data_base64") {
			return invalid()
		}
		if busy {
			return nil, al.Reject(al.Conflict)
		}
		d := projectLabDataset{ID: stringField("id"), Dataset: stringField("dataset"), Revision: stringField("revision"), Role: stringField("role"), SHA256: stringField("expected_dataset")}
		if !authorID.MatchString(d.ID) || !authorID.MatchString(d.Dataset) || !authorID.MatchString(d.Revision) || !labSplitPin(d.SHA256) {
			return invalid()
		}
		data, ok := m["data_base64"].(string)
		if !ok {
			return invalid()
		}
		if _, ok := p.datasets[d.ID]; ok {
			return nil, al.Reject(al.Conflict)
		}
		if len(p.datasets) >= 16 {
			return nil, al.Reject(al.Limit)
		}
		switch d.Role {
		case "validation":
			raw, e := studioExperimentBytes(m, "data_base64", lab.MaxExperimentSplitBytes, d.SHA256)
			if e != nil {
				return nil, e
			}
			raw, e = projectLabCheckSplit(d, raw)
			if e != nil {
				return nil, e
			}
			d.raw = raw
		case "holdout":
			// Holdout content may only enter the resolver at explicit Verify.
			if data != "" {
				return invalid()
			}
		default:
			return invalid()
		}
		p.datasets[d.ID] = d
		return al.Inputs{"schema": 1, "dataset": d}, nil

	}
	id, pin := stringField("project_id"), stringField("expected_project")
	if !authorID.MatchString(id) || !labSplitPin(pin) {
		return invalid()
	}
	q, ok := p.projects[id]
	if !ok {
		return nil, al.Reject(al.Unavailable)
	}
	if q.pin != pin {
		return nil, al.Reject(al.Conflict)
	}
	switch action {
	case "lab_project_status", "lab_project_cancel":
		if !projectLabKeys(m, "action", "project_id", "expected_project", "job_id") {
			return invalid()
		}
		id, ok := m["job_id"].(int64)
		if !ok || id < 0 || (id == 0 && action != "lab_project_status") {
			return invalid()
		}
		if p.job == nil || p.job.ProjectID != q.doc.ID || p.job.ProjectSHA256 != q.pin || (id != 0 && p.job.ID != id) {
			return nil, al.Reject(al.Unavailable)
		}
		if action == "lab_project_cancel" && p.job.State == "running" {
			p.job.cancel()
		}
		copy := *p.job
		copy.cancel = nil
		return al.Inputs{"schema": 1, "job": copy}, nil
	case "lab_project_open":
		if !projectLabKeys(m, "action", "project_id", "expected_project") {
			return invalid()
		}
		return al.Inputs{"schema": 1, "project_id": id, "project_sha256": pin, "project_base64": base64.StdEncoding.EncodeToString(q.raw)}, nil
	case "lab_project_inspect":
		if !projectLabKeys(m, "action", "project_id", "expected_project") {
			return invalid()
		}
		return p.start(q, "inspect", func(ctx context.Context) (any, *projectLabFreeze, error) { return p.inspect(ctx, q) })
	case "lab_project_select":
		if !projectLabKeys(m, "action", "project_id", "expected_project") {
			return invalid()
		}
		if busy {
			return nil, al.Reject(al.Conflict)
		}
		x := q.spec.Experiment
		// Holdout metadata admission is inert; never resolve bytes during Select.
		if _, e := p.dataset(q.doc.HoldoutDatasetID, "holdout", x.Dataset, x.Revision, x.HoldoutSHA256); e != nil {
			return nil, e
		}
		d, e := p.dataset(q.doc.ValidationDatasetID, "validation", x.Dataset, x.Revision, x.ValidationSHA256)
		if e != nil {
			return nil, e
		}
		return p.start(q, "select", func(ctx context.Context) (any, *projectLabFreeze, error) { return p.selectProject(ctx, q, d) })
	case "lab_project_download":
		if !projectLabKeys(m, "action", "project_id", "expected_project", "expected_freeze") {
			return invalid()
		}
		k := stringField("expected_freeze")
		if !labSplitPin(k) {
			return invalid()
		}
		f, ok := p.freezes[k]
		if !ok {
			return nil, al.Reject(al.Unavailable)
		}
		if f.binding.ProjectSHA256 != pin || f.binding.ProjectID != id || studioExperimentDigest(f.raw) != k {
			return nil, al.Reject(al.Conflict)
		}
		return al.Inputs{"schema": 1, "project_id": id, "project_sha256": pin, "freeze_sha256": k, "freeze_base64": base64.StdEncoding.EncodeToString(f.raw), "artifact_sha256": f.binding.Native.ArtifactSHA256, "artifact_base64": base64.StdEncoding.EncodeToString(f.artifact)}, nil
	case "lab_project_verify":
		if !projectLabKeys(m, "action", "project_id", "expected_project", "expected_freeze", "expected_artifact", "expected_plan", "expected_scorer", "holdout_dataset_id", "expected_holdout", "holdout_base64") {
			return invalid()
		}
		if busy {
			return nil, al.Reject(al.Conflict)
		}
		k := stringField("expected_freeze")
		if !labSplitPin(k) {
			return invalid()
		}
		f, ok := p.freezes[k]
		if !ok {
			return nil, al.Reject(al.Unavailable)
		}
		b := f.binding
		if studioExperimentDigest(f.raw) != k || b.ProjectID != id || b.ProjectSHA256 != pin || b.CatalogSHA256 != p.catalog || b.Native.ArtifactSHA256 != stringField("expected_artifact") || b.Native.PlanSHA256 != stringField("expected_plan") || b.Native.ScorerPlanSHA256 != stringField("expected_scorer") || b.HoldoutID != stringField("holdout_dataset_id") || b.HoldoutSHA256 != stringField("expected_holdout") {
			return nil, al.Reject(al.Conflict)
		}
		d, e := p.dataset(b.HoldoutID, "holdout", b.Dataset, b.Revision, b.HoldoutSHA256)
		if e != nil {
			return nil, e
		}
		encoded, ok := m["holdout_base64"].(string)
		if !ok {
			return invalid()
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(lab.MaxExperimentSplitBytes) {
			return nil, al.Reject(al.Limit)
		}
		return p.start(q, "verify", func(ctx context.Context) (any, *projectLabFreeze, error) { return p.verify(ctx, q, f, d, encoded) })
	}
	return invalid()
}
