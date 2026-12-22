//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/json"
	"net/http"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	caption "github.com/dizelbox-netizen/atomloom/examples/caption-timing-summary"
)

const (
	srtTimingStockPlan = "025540c591b386f4354dc1423f8b735b5ee705d69d148137f090be2a2c3aff1d"
	srtTimingSampleMax = 128 << 10
)

// This profile sends no diagnostics, input, graph, or traces to the browser.
func (wb *local) previewSRTTimingSample(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	pin, pOK := m[srtTimingSamplePin].(string)
	if len(m) != 4 || !sOK || !iOK || !eOK || !execute || !pOK || !labSplitPin(pin) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	stock, _ := caption.Fixture()
	if source != stock || pin != srtTimingStockPlan {
		deny(422, al.Conflict)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	v, e := al.Decode([]byte(inputs))
	in, ok := v.(al.Inputs)
	text, tOK := in["srt"].(string)
	gap, gOK := in["short_gap_ms"].(int64)
	limit, lOK := in["witness_limit"].(int64)
	if e != nil || !ok || len(in) != 3 || !tOK || text == "" || !utf8.ValidString(text) || !gOK || gap <= 0 || !lOK || limit < 0 || limit > 64 {
		deny(422, al.Invalid)
		return
	}
	if len(text) > srtTimingSampleMax {
		deny(413, al.Limit)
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
	if len(b) > 256<<10 {
		deny(422, al.Limit)
		return
	}
	respondJSON(w, al.Inputs{"hash": p.Hash(), "outputs": string(b)})
}
