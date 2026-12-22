package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
)

// prepareWorkspaceJob checks only exact supplied bytes and never opens a queue.
func (wb *local) prepareWorkspaceJob(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	raw, rawOK := m["workspace"].(string)
	pin, pinOK := m["expected_workspace"].(string)
	plan, planOK := m["expected_plan"].(string)
	id, idOK := m["id"].(string)
	attempts, attemptsOK := m["max_attempts"].(int64)
	if len(m) != 6 || m["action"] != "prepare_workspace_job" || !rawOK ||
		!pinOK || !planOK || !labSplitPin(pin) || !labSplitPin(plan) || !idOK ||
		!authorID.MatchString(id) || !attemptsOK || attempts < 1 || attempts > 16 {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	formula, sample, err := workspacejob.DecodeWorkspace([]byte(raw), pin)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	job, identity, err := workspacejob.Build(ctx, wb.snapshot, formula, sample, plan, id, int(attempts))
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	wire, err := json.Marshal(job)
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	reply, err := json.Marshal(al.Inputs{
		"job": string(wire) + "\n", "plan_sha256": identity.PlanHash, "task_sha256": identity.TaskHash,
	})
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if len(reply) > maxResponse {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(reply)
}
