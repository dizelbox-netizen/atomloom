//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"encoding/base64"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	jpeg "github.com/dizelbox-netizen/atomloom/examples/jpeg-orientation-report"
)

const (
	jpegGeometryStockPlan = "8200cbba5340b3eb78e5488f309da0c63ea3b9dfb517d039becc3604001d8888"
	jpegGeometrySampleMax = 256 << 10
)

// One-shot geometry for the exact stock source. Never emits the graph,
// filename, input bytes, or decoder diagnostics.
func (wb *local) previewJPEGGeometrySample(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	pin, pOK := m[jpegGeometrySamplePin].(string)
	if len(m) != 4 || !sOK || !iOK || !eOK || !execute || !pOK || !labSplitPin(pin) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	stock, _ := jpeg.Fixture()
	if source != stock || pin != jpegGeometryStockPlan {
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
	encoded, bOK := in["jpeg_base64"].(string)
	if e != nil || !ok || len(in) != 1 || !bOK || encoded == "" {
		deny(422, al.Invalid)
		return
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(jpegGeometrySampleMax) {
		deny(413, al.Limit)
		return
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
		deny(422, al.Invalid)
		return
	}
	if len(raw) > jpegGeometrySampleMax {
		deny(413, al.Limit)
		return
	}
	if len(raw) < 2 || raw[0] != 255 || raw[1] != 216 {
		deny(422, al.Invalid)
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
	out, e := p.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 128, Bytes: maxInputs, Workers: 1})
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	g, ok := jpegGeometryReply(out)
	if !ok {
		deny(500, al.Failed)
		return
	}
	respondJSON(w, al.Inputs{"hash": p.Hash(), "geometry": g})
}

func jpegGeometryReply(output al.Inputs) (al.Inputs, bool) {
	g, ok := output["geometry"].(al.Inputs)
	if len(output) != 1 || !ok || len(g) != 5 {
		return nil, false
	}
	sw, swOK := g["stored_width"].(int64)
	sh, shOK := g["stored_height"].(int64)
	dw, dwOK := g["display_width"].(int64)
	dh, dhOK := g["display_height"].(int64)
	orientation, oPresent := g["orientation"]
	if !swOK || !shOK || !dwOK || !dhOK || !oPresent || sw < 1 || sw > 16384 || sh < 1 || sh > 16384 || sw*sh > 32<<20 {
		return nil, false
	}
	if orientation != nil {
		o, isInt := orientation.(int64)
		if !isInt || o < 1 || o > 8 {
			return nil, false
		}
		if o >= 5 {
			sw, sh = sh, sw
		}
	}
	return g, dw == sw && dh == sh
}
