//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	mono "github.com/dizelbox-netizen/atomloom/examples/mono-pcm16-summary"
)

const (
	wavMonoSampleMax = 192 << 10
)

// previewWAVMonoSample consumes one bounded staged value for the immutable
// stock recipe only. Rejects never return authored/input snippets.
func (wb *local) previewWAVMonoSample(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	source, sOK := m["formula"].(string)
	inputs, iOK := m["inputs"].(string)
	execute, eOK := m["execute"].(bool)
	pin, pOK := m[wavMonoSamplePin].(string)
	if len(m) != 4 || !sOK || !iOK || !eOK || !execute || !pOK || !labSplitPin(pin) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	stock, _ := mono.Fixture()
	if source != stock {
		deny(422, al.Conflict)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	p, bundle, e := wb.compilePreviewDocument(source)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if p.Hash() != pin {
		deny(422, al.Conflict)
		return
	}
	if bundle || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		deny(422, al.Denied)
		return
	}
	v, e := al.Decode([]byte(inputs))
	in, ok := v.(al.Inputs)
	encoded, bOK := in["data"].(string)
	if e != nil || !ok || len(in) != 1 || !bOK || encoded == "" {
		deny(422, al.Invalid)
		return
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(wavMonoSampleMax) {
		deny(413, al.Limit)
		return
	}
	bytes, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.StdEncoding.EncodeToString(bytes) != encoded ||
		len(bytes) < 12 || string(bytes[:4]) != "RIFF" || string(bytes[8:12]) != "WAVE" {
		deny(422, al.Invalid)
		return
	}
	if len(bytes) > wavMonoSampleMax {
		deny(413, al.Limit)
		return
	}
	canonical := p.Canonical()
	graph, e := compiledGraph(p, canonical)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	targets, bindings := graph.ControlTargets, graph.PortBindings
	graph.ControlTargets, graph.PortBindings = nil, nil
	out, e := p.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 1})
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	b, e := json.MarshalIndent(out, "", "  ")
	if e != nil {
		deny(500, al.Failed)
		return
	}
	reply := al.Inputs{"hash": p.Hash(), "canonical": string(canonical), "graph": graph, "outputs": string(b)}
	attachGraphControlTargets(reply, targets)
	attachGraphPortBindings(reply, bindings)
	respondJSON(w, reply)
}
