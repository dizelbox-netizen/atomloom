//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	pngpixelregression "github.com/dizelbox-netizen/atomloom/examples/png-pixel-regression"
)

const pngPairSampleFileBytes = 180 << 10

// A private pair is sent only to the exact stock recipe when explicitly
// previewed. Its two values never become authoring fields, paths or tokens.
func (wb *local) previewPNGPairSample(w http.ResponseWriter, r *http.Request, request al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	source, sOK := request["formula"].(string)
	input, iOK := request["inputs"].(string)
	execute, eOK := request["execute"].(bool)
	pin, pOK := request[pngPairSamplePin].(string)
	if len(request) != 4 || !sOK || !iOK || !eOK || !execute || !pOK || !labSplitPin(pin) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(input) > maxInputs {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	stock, _ := pngpixelregression.Fixture()
	if source != stock {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	in, err := decodePNGPairSample(input)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if al.Is(err, al.Limit) {
			status = http.StatusRequestEntityTooLarge
		}
		deny(status, al.CodeOf(err))
		return
	}
	plan, bundle, err := wb.compilePreviewDocument(source)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if plan.Hash() != pin {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	if bundle || plan.RequirePure() != nil || len(plan.Capabilities()) != 0 {
		deny(http.StatusUnprocessableEntity, al.Denied)
		return
	}
	canonical := plan.Canonical()
	graph, err := compiledGraph(plan, canonical)
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	targets, bindings := graph.ControlTargets, graph.PortBindings
	graph.ControlTargets, graph.PortBindings = nil, nil
	out, err := plan.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 2})
	if err != nil {
		// Never relay source fragments, input bytes or atom error strings.
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	reply := al.Inputs{"hash": plan.Hash(), "canonical": string(canonical), "graph": graph, "outputs": string(b)}
	attachGraphControlTargets(reply, targets)
	attachGraphPortBindings(reply, bindings)
	respondJSON(w, reply)
}

func decodePNGPairSample(input string) (al.Inputs, error) {
	v, err := al.Decode([]byte(input))
	if err != nil {
		return nil, err
	}
	in, ok := v.(al.Inputs)
	if !ok || len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	for _, key := range []string{"before", "after"} {
		value, ok := in[key].(string)
		if !ok || value == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(value) > base64.StdEncoding.EncodedLen(pngPairSampleFileBytes) {
			return nil, al.Reject(al.Limit)
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(value)
		if err != nil || len(raw) == 0 || base64.StdEncoding.EncodeToString(raw) != value {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > pngPairSampleFileBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	return in, nil
}
