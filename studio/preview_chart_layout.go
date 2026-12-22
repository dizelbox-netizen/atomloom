package studio

import (
	"encoding/json"
	"math/bits"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const chartLayoutAtom = "chart.bar_layout_int@1.0.0"
const chartLayoutMaxBytes = 64 << 10
const (
	chartLeft      = 216
	chartRight     = 160
	chartTop       = 46
	chartBottom    = 24
	chartBarHeight = 12
)

func (wb *local) previewChartLayout(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Get("Origin"); len(r.Header.Values("Origin")) > 1 ||
		(len(r.Header.Values("Origin")) == 1 && origin != "http://"+r.Host) {
		deny(403, al.Denied)
		return
	}
	source, sOK := m["formula"].(string)
	inputs, iOK := m["inputs"].(string)
	execute, xOK := m["execute"].(bool)
	selectLayout, cOK := m["chart_layout"].(al.Inputs)
	pin, pOK := selectLayout["expected_plan"].(string)
	output, oOK := selectLayout["output"].(string)
	if len(m) != 4 || !sOK || !iOK || !xOK || !execute || !cOK || len(selectLayout) != 2 ||
		!pOK || !labSplitPin(pin) || !oOK || !authorID.MatchString(output) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	raw := []byte(source)
	if textdsl.IsBundle(raw) {
		deny(422, al.Denied)
		return
	}
	if !isTextFormula(source) {
		if _, bundle, _ := textdsl.ParseBundleDocumentJSON(raw); bundle {
			deny(422, al.Denied)
			return
		}
	}
	plan, bundle, err := wb.compilePreviewDocument(source)
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if bundle {
		deny(422, al.Denied)
		return
	}
	if pin != plan.Hash() {
		deny(422, al.Conflict)
		return
	}
	if err = plan.RequirePure(); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if err = selectNativeChart(plan, output); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	v, err := al.Decode([]byte(inputs))
	in, ok := v.(al.Inputs)
	if err != nil || !ok {
		deny(422, al.Invalid)
		return
	}
	ctx := r.Context()
	out, err := plan.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 1})
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	dto, ok := out[output].(al.Inputs)
	if !ok || !validChartLayout(dto) {
		deny(422, al.Invalid)
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"chart_layout": dto})
}

func selectNativeChart(plan *al.Plan, output string) error {
	graph, err := compiledGraph(plan, plan.Canonical())
	if err != nil {
		return al.Reject(al.Failed)
	}
	ref, ok := strings.CutPrefix(graph.OutputRefs[output], "steps.")
	if !ok || graph.Outputs[output] != al.Object {
		return al.Reject(al.Denied)
	}
	for _, node := range plan.Explain().Nodes {
		if node.ID != ref {
			continue
		}
		if node.Control != nil || len(node.Plans) != 0 || node.Atom.Key() != chartLayoutAtom ||
			node.Atom.Output != al.Object || !authorPure(node.Atom) || len(node.Targets) != 1 ||
			node.Targets["main"].Key() != chartLayoutAtom || !authorPure(node.Targets["main"]) {
			return al.Reject(al.Denied)
		}
		return nil
	}
	return al.Reject(al.Denied)
}

func closedChartText(s string, maxBytes, maxRunes int) bool {
	if len(s) > maxBytes || strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxRunes {
		return false
	}
	for _, v := range s {
		if unicode.IsControl(v) || unicode.Is(unicode.Bidi_Control, v) || v >= 0xfdd0 && v <= 0xfdef || v&0xfffe == 0xfffe {
			return false
		}
	}
	return true
}

func validChartLayout(m al.Inputs) bool {
	w, wOK := m["width"].(int64)
	h, hOK := m["height"].(int64)
	axis, xOK := m["axis_x"].(int64)
	title, tOK := m["title"].(string)
	rows, rOK := m["rows"].([]any)
	if len(m) != 5 || !wOK || !hOK || !xOK || !tOK || !rOK || w < 480 || w > 1600 || h < 120 || h > 2048 ||
		axis < chartLeft || axis > w-chartRight || !closedChartText(title, 192, 64) || len(rows) < 1 || len(rows) > 64 {
		return false
	}
	band := (h - chartTop - chartBottom) / int64(len(rows))
	if band < 18 {
		return false
	}
	var nums [64]int64
	var xs, widths [64]int64
	var low, high int64
	for i, raw := range rows {
		row, ok := raw.(al.Inputs)
		label, lOK := row["label"].(string)
		dec, dOK := row["decimal_value"].(string)
		sign, sOK := row["sign"].(string)
		x, xOK := row["x"].(int64)
		width, wOK := row["width"].(int64)
		y, yOK := row["y"].(int64)
		if !ok || len(row) != 6 || !lOK || !dOK || !sOK || !xOK || !wOK || !yOK ||
			!closedChartText(label, 96, 24) || len(dec) < 1 || len(dec) > 20 ||
			x < chartLeft || x > w-chartRight || width < 0 || width > w-chartRight-x ||
			y != chartTop+int64(i)*band+band/2-chartBarHeight/2 || y+chartBarHeight > h-chartBottom {
			return false
		}
		n, e := strconv.ParseInt(dec, 10, 64)
		if e != nil || strconv.FormatInt(n, 10) != dec {
			return false
		}
		want := "zero"
		if n < 0 {
			want = "negative"
		} else if n > 0 {
			want = "positive"
		}
		if sign != want {
			return false
		}
		low, high = min(low, n), max(high, n)
		nums[i], xs[i], widths[i] = n, x, width
	}
	// All observations and zero lie in [low,high]. Unsigned subtraction retains
	// the exact distance across both signed endpoints. The quotient is at most
	// plotWidth, so bits.Div64 cannot overflow; zero span has its own branch.
	plotWidth := w - chartLeft - chartRight
	coord := func(v int64) int64 {
		if low == high {
			return chartLeft + plotWidth/2
		}
		hi, lo := bits.Mul64(uint64(v)-uint64(low), uint64(plotWidth))
		q, _ := bits.Div64(hi, lo, uint64(high)-uint64(low))
		return chartLeft + int64(q)
	}
	if axis != coord(0) {
		return false
	}
	for i := range rows {
		x := coord(nums[i])
		if xs[i] != min(x, axis) || widths[i] != max(x, axis)-min(x, axis) {
			return false
		}
	}
	data, err := json.Marshal(m)
	return err == nil && len(data) <= chartLayoutMaxBytes
}
