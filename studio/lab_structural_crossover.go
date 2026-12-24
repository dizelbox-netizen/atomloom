package studio

import (
	"encoding/json"
	"net/http"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Both phases compile exact caller-selected bytes against the same stock
// catalog as the native CLI. No filesystem publication, dispatch or scoring.
func (wb *local) labStructuralCrossover(w http.ResponseWriter, r *http.Request, m al.Inputs, action string) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	refuse := func(e error) {
		code := al.CodeOf(e)
		status := 422
		if code == al.Limit {
			status = 413
		} else if code == al.Conflict {
			status = 409
		}
		deny(status, code)
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	prepare := action == "lab_structural_crossover_prepare"
	if m["action"] != action || (!prepare && (action != "lab_structural_crossover_inspect" || len(m) != 7)) || (prepare && (len(m) != 10 || m["allow_ack"] != true)) {
		deny(400, al.Invalid)
		return
	}
	read := func(role string, limit int) ([]byte, string, error) {
		raw, a := m[role+"_base64"].(string)
		pin, b := m[role+"_sha256"].(string)
		if !a || !b || raw == "" || !labSplitPin(pin) {
			return nil, "", al.Reject(al.Invalid)
		}
		v, e := serviceartifact.DecodeTransport(raw, limit)
		if e != nil {
			return nil, "", e
		}
		bytes := []byte(v)
		if serviceartifact.Digest(bytes) != pin {
			return nil, "", al.Reject(al.Conflict)
		}
		return bytes, pin, nil
	}
	rp, a := m["receiver_plan"].(string)
	dp, b := m["donor_plan"].(string)
	if !a || !b || !labSplitPin(rp) || !labSplitPin(dp) {
		deny(400, al.Invalid)
		return
	}
	receiver, rsha, e := read("receiver", lab.MaxDraftBytes)
	if e != nil {
		refuse(e)
		return
	}
	donor, dsha, e := read("donor", lab.MaxDraftBytes)
	if e != nil {
		refuse(e)
		return
	}
	var request []byte
	var qsha string
	var q lab.CrossoverRequest
	if prepare {
		request, qsha, e = read("request", lab.MaxCrossoverRequestBytes)
		if e != nil {
			refuse(e)
			return
		}
		q, e = lab.ParseCrossoverRequest(request)
		if e != nil {
			refuse(e)
			return
		}
		if q.ReceiverPlan != rp || q.DonorPlan != dp {
			deny(409, al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	reg := std.Registry()
	if e = webdata.Register(reg); e != nil {
		deny(500, al.Failed)
		return
	}
	snapshot := reg.Snapshot()
	ins, e := lab.InspectStructuralCrossover(r.Context(), snapshot, receiver, rsha, rp, donor, dsha, dp)
	if e != nil {
		refuse(e)
		return
	}
	var result any = ins
	if prepare {
		// Require the exact contracts/allowlist just inspected, not an
		// arbitrary broader allowlist, even when all extras would be pure.
		if !reflect.DeepEqual(q.ReceiverContract, ins.Receiver.Contract) || !reflect.DeepEqual(q.DonorContract, ins.Donor.Contract) {
			deny(409, al.Conflict)
			return
		}
		result, e = lab.PrepareStructuralCrossover(r.Context(), snapshot, receiver, rsha, donor, dsha, request, qsha)
		if e != nil {
			refuse(e)
			return
		}
	}
	raw, e := json.Marshal(result)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	if len(raw) > maxResponse {
		deny(413, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}
