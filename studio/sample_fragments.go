package studio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

const (
	maxStructuredSample   = 384 << 10
	maxStructuredFragment = 256 << 10
	maxStructuredPorts    = 64
)

// The ordinary al.Decode transport intentionally retains its legacy JSON
// behavior. Only this opt-in editor mode additionally rejects malformed
// escaped Unicode scalars in the raw outer envelope before using decoded
// strings or verifying their pins. The body reader has already capped 1 MiB.
func checkStructuredSampleOuterJSON(raw []byte) error {
	if len(raw) > maxBody {
		return al.Reject(al.Limit)
	}
	if !utf8.Valid(raw) {
		return al.Reject(al.Invalid)
	}
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' || i+1 >= len(raw) {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return al.Reject(al.Invalid)
		}
		u, e := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		i += 4
		if u >= 0xdc00 && u <= 0xdfff {
			return al.Reject(al.Invalid)
		}
		if u >= 0xd800 && u <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return al.Reject(al.Invalid)
			}
			lo, e := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if e != nil || lo < 0xdc00 || lo > 0xdfff {
				return al.Reject(al.Invalid)
			}
			i += 6
		}
	}
	return nil
}

// structuredSampleFragments is an inert compile/validate/recompose boundary.
// Raw source/sample pins identify exact submitted UTF-8 strings; the plan
// pin is independently checked against the current stock compiler snapshot.
// No atom executes, no filesystem or workspace is read/written by this path.
func (wb *local) structuredSampleFragments(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	src, sok := m["formula"].(string)
	sample, iok := m["inputs"].(string)
	execute, eok := m["execute"].(bool)
	op, ook := m["sample_fragments"].(al.Inputs)
	if len(m) != 4 || !sok || !iok || !eok || execute || !ook || src == "" || sample == "" {
		deny(400, al.Invalid)
		return
	}
	action, aok := op["action"].(string)
	sp, spok := op["expected_source"].(string)
	ip, ipok := op["expected_sample"].(string)
	pp, ppok := op["expected_plan"].(string)
	if !aok || !spok || !ipok || !ppok || !labSplitPin(sp) || !labSplitPin(ip) || !labSplitPin(pp) || (action != "load" && action != "recompose") || (action == "load" && len(op) != 4) || (action == "recompose" && len(op) != 5) {
		deny(400, al.Invalid)
		return
	}
	if len(src) > maxFormula || len(sample) > maxStructuredSample {
		deny(413, al.Limit)
		return
	}
	var changes al.Inputs
	if action == "recompose" {
		var ok bool
		changes, ok = op["changes"].(al.Inputs)
		if !ok || len(changes) == 0 {
			deny(400, al.Invalid)
			return
		}
		if len(changes) > maxStructuredPorts {
			deny(413, al.Limit)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	if !carryPin(src, sp) || !carryPin(sample, ip) {
		deny(409, al.Conflict)
		return
	}
	plan, _, err := wb.compilePreviewDocument(src)
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if plan.Hash() != pp {
		deny(409, al.Conflict)
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	ports := plan.Inputs()
	if len(ports) > maxStructuredPorts {
		deny(413, al.Limit)
		return
	}
	// Leave legacy scalar-only builder unchanged. This endpoint explicitly
	// targets contracts containing at least one structured or null port.
	mixed := false
	for _, k := range ports {
		switch k {
		case al.Object, al.Array, al.Records, al.Null:
			mixed = true
		}
	}
	if !mixed {
		deny(422, al.Invalid)
		return
	}
	if err = lab.CheckExperimentScalarJSON([]byte(sample)); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	raw, err := al.Decode([]byte(sample))
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	in, ok := raw.(al.Inputs)
	if !ok {
		deny(422, al.Invalid)
		return
	}
	if err = plan.ValidateInputs(in); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	// Build per-port fragments using exact Go values; never round-trip numeric
	// data through browser numbers. Apply only named replacements to the
	// freshly decoded original. Lexical formatting is intentionally not pinned.
	fragments := func(in al.Inputs) (al.Inputs, error) {
		fields := al.Inputs{}
		size := 0
		for _, name := range slices.Sorted(maps.Keys(ports)) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b, e := json.MarshalIndent(in[name], "", "  ")
			if e != nil {
				return nil, al.Reject(al.Failed)
			}
			if len(b) > maxStructuredFragment {
				return nil, al.Reject(al.Limit)
			}
			size += len(b)
			if size > maxStructuredSample {
				return nil, al.Reject(al.Limit)
			}
			fields[name] = al.Inputs{"kind": string(ports[name]), "json": string(b)}
		}
		return fields, nil
	}
	reply := al.Inputs{"source_sha256": sp, "plan_hash": pp, "sample_sha256": ip}
	if action == "load" {
		fields, e := fragments(in)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		reply["status"] = "loaded"
		reply["fields"] = fields
	} else {
		size := 0
		for _, name := range slices.Sorted(maps.Keys(changes)) {
			if ctx.Err() != nil {
				deny(422, al.Canceled)
				return
			}
			kind, exists := ports[name]
			fragment, ok := changes[name].(string)
			if !exists || !ok || fragment == "" {
				deny(422, al.Invalid)
				return
			}
			size += len(fragment)
			if len(fragment) > maxStructuredFragment || size > maxStructuredSample {
				deny(413, al.Limit)
				return
			}
			if e := lab.CheckExperimentScalarJSON([]byte(fragment)); e != nil {
				deny(422, al.CodeOf(e))
				return
			}
			v, e := al.Decode([]byte(fragment))
			if e != nil {
				deny(422, al.CodeOf(e))
				return
			}
			if !al.Matches(kind, v) {
				deny(422, al.Invalid)
				return
			}
			in[name] = v
		}
		if e := plan.ValidateInputs(in); e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		// The composed sample must also fit the editor and per-port bounds.
		if _, e := fragments(in); e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		candidate, e := json.MarshalIndent(in, "", "  ")
		if e != nil {
			deny(500, al.Failed)
			return
		}
		if len(candidate) > maxStructuredSample {
			deny(413, al.Limit)
			return
		}
		reply["status"] = "recomposed"
		reply["candidate_json"] = string(candidate)
		reply["candidate_sha256"] = studioExperimentDigest(candidate)
	}
	rawReply, e := json.Marshal(reply)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	if len(rawReply) > maxResponse {
		deny(422, al.Limit)
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(rawReply)
}
