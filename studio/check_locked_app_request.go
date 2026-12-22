package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/applock"
)

// checkLockedAppRequest checks only the reviewed stock JSON POST route's
// admission. It never invokes that route or promotes the supplied sample.
func (wb *local) checkLockedAppRequest(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	manifest, mok := m["manifest"].(string)
	lock, lok := m["lock"].(string)
	lockSHA, pok := m["lock_sha256"].(string)
	method, methOK := m["method"].(string)
	path, pathOK := m["path"].(string)
	plan, planOK := m["expect_plan"].(string)
	sample, sampleOK := m["sample_json"].(string)
	if len(m) != 8 || !mok || !lok || !pok || !methOK || !pathOK || !planOK || !sampleOK ||
		manifest == "" || lock == "" || sample == "" || method != http.MethodPost ||
		!applock.ValidPin(lockSHA) || !applock.ValidPin(plan) || !applock.ValidPath(path) {
		deny(400, al.Invalid)
		return
	}
	if len(manifest) > applock.MaxBytes || len(lock) > applock.MaxBytes || len(sample) > applock.MaxBytes {
		deny(413, al.Limit)
		return
	}
	ctx := r.Context()
	app, err := applock.ReviewStock(ctx, wb.snapshot, []byte(manifest), []byte(lock), lockSHA)
	if err == nil {
		err = app.CheckPureJSONRoute(ctx, method, path, plan)
	}
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	raw, err := al.Decode([]byte(sample))
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	input, ok := raw.(al.Inputs)
	if !ok {
		deny(422, al.Invalid)
		return
	}
	if err = app.CheckPOSTRequest(ctx, path, plan, input); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"status": "admitted", "method": method, "path": path, "plan_sha256": plan})
}
