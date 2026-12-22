//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	gpx "github.com/dizelbox-netizen/atomloom/examples/saved-gpx-segment-summary"
)

func (wb *local) previewGPXSample(w http.ResponseWriter, r *http.Request, request al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	source, sOK := request["formula"].(string)
	input, iOK := request["inputs"].(string)
	execute, eOK := request["execute"].(bool)
	pin, pOK := request["gpx_sample_plan"].(string)
	bundlePin, bOK := request["gpx_sample_bundle"].(string)
	if len(request) != 5 || !sOK || !iOK || !eOK || !execute || !pOK || !bOK || !labSplitPin(pin) || !labSplitPin(bundlePin) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(input) > maxInputs {
		deny(413, al.Limit)
		return
	}
	stock, _ := gpx.Fixture()
	if source != stock || visualBundleIdentity(stock) != bundlePin {
		deny(422, al.Conflict)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	p, bundle, err := wb.compilePreviewDocument(source)
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if p.Hash() != pin {
		deny(422, al.Conflict)
		return
	}
	if !bundle || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		deny(422, al.Denied)
		return
	}
	v, err := al.Decode([]byte(input))
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	in, ok := v.(al.Inputs)
	text, textOK := in["text"].(string)
	if !ok || len(in) != 1 || !textOK || len(text) == 0 {
		deny(422, al.Invalid)
		return
	}
	if len(text) > 256<<10 {
		deny(413, al.Limit)
		return
	}
	canonical := p.Canonical()
	graph, err := compiledGraph(p, canonical)
	if err != nil {
		deny(500, al.Failed)
		return
	}
	targets, bindings := graph.ControlTargets, graph.PortBindings
	graph.ControlTargets, graph.PortBindings = nil, nil
	out, err := p.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 4096, Bytes: 2 << 20, Workers: 2})
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		deny(500, al.Failed)
		return
	}
	reply := al.Inputs{"hash": p.Hash(), "canonical": string(canonical), "graph": graph, "bundle": true, "outputs": string(b)}
	attachGraphControlTargets(reply, targets)
	attachGraphPortBindings(reply, bindings)
	attachRecordPreview(reply, graph.Outputs, out)
	respondJSON(w, reply)
}
