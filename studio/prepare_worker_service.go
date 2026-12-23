package studio

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"net/http"
)

// Only exact caller-supplied workspace bytes and explicit initial/config are
// admitted. No source path, state directory, sample execution or launch.
func (wb *local) prepareWorkerService(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(code int, err al.Code) { respondError(w, code, al.Reject(err)) }
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	if len(m) != 6 || m["action"] != "prepare_worker_service" {
		deny(400, al.Invalid)
		return
	}
	read := func(key string) (serviceartifact.Review, bool) {
		x, ok := m[key].(al.Inputs)
		if !ok || len(x) != 3 {
			return serviceartifact.Review{}, false
		}
		raw, a := x["workspace_base64"].(string)
		sha, b := x["expected_workspace"].(string)
		pin, c := x["expected_plan"].(string)
		return serviceartifact.Review{Workspace: raw, WorkspaceSHA: sha, PlanSHA: pin}, a && b && c && labSplitPin(sha) && labSplitPin(pin)
	}
	s, a := read("schedule")
	t, b := read("worker")
	initial, c := m["initial_base64"].(string)
	config, d := m["config_base64"].(string)
	cfg, e := m["settings"].(al.Inputs)
	if !a || !b || !c || !d || !e || len(cfg) != 4 {
		deny(400, al.Invalid)
		return
	}
	ev, a := cfg["every_seconds"].(int64)
	slots, b := cfg["max_slots"].(int64)
	n, c := cfg["worker_attempts"].(int64)
	node, d := cfg["node"].(string)
	if !a || !b || !c || !d {
		deny(400, al.Invalid)
		return
	}
	// All data-bearing bytes travel as Base64 so the enclosing JSON decoder
	// cannot normalize invalid escape sequences in the supplied originals.
	for _, item := range []struct {
		value *string
		limit int
	}{
		{&s.Workspace, serviceartifact.MaxWorkspaceBytes}, {&t.Workspace, serviceartifact.MaxWorkspaceBytes},
		{&initial, serviceartifact.MaxObjectBytes}, {&config, serviceartifact.MaxObjectBytes},
	} {
		decoded, err := serviceartifact.DecodeTransport(*item.value, item.limit)
		if err != nil {
			code := 422
			if al.Is(err, al.Limit) {
				code = 413
			}
			deny(code, al.CodeOf(err))
			return
		}
		*item.value = decoded
	}
	raw, rep, err := serviceartifact.Build(r.Context(), wb.snapshot, s, t, initial, config, serviceartifact.Settings{EverySeconds: ev, MaxSlots: slots, WorkerAttempts: n, Node: node})
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	reply, err := json.Marshal(al.Inputs{"package": string(raw), "report": rep})
	if err != nil {
		deny(500, al.Failed)
		return
	}
	if len(reply) > maxResponse {
		deny(422, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(reply)
}
