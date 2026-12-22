package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/applock"
)

func (wb *local) inspectLockedAppRoute(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	pin, pok := m["lock_sha256"].(string)
	method, methOK := m["method"].(string)
	path, pathOK := m["path"].(string)
	if len(m) != 6 || !mok || !lok || !pok || !methOK || !pathOK || manifest == "" || lock == "" ||
		!applock.ValidPin(pin) || (method != "GET" && method != "POST") || !applock.ValidPath(path) {
		deny(400, al.Invalid)
		return
	}
	if len(manifest) > applock.MaxBytes || len(lock) > applock.MaxBytes {
		deny(413, al.Limit)
		return
	}
	app, err := applock.ReviewStock(r.Context(), wb.snapshot, []byte(manifest), []byte(lock), pin)
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	contract := app.Contract()
	report := app.Report()
	for i, route := range contract.Routes {
		if route.Method != method || route.Path != path {
			continue
		}
		in, ie := json.Marshal(route.InputSchema)
		out, oe := json.Marshal(route.OutputSchema)
		if ie != nil || oe != nil {
			deny(500, al.Failed)
			return
		}
		if r.Context().Err() != nil {
			deny(422, al.Canceled)
			return
		}
		respondJSON(w, al.Inputs{"contract_version": contract.Version, "name": contract.Name, "method": method, "path": path,
			"plan_sha256": route.PlanHash, "output_name": report.Routes[i].Output, "request_encoding": route.Request,
			"response_media_type": route.ResponseType, "input_schema_json": string(in), "output_schema_json": string(out)})
		return
	}
	deny(422, al.Denied)
}
