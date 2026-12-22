package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	avitocian "github.com/dizelbox-netizen/atomloom/examples/avito-cian-registry"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const (
	listingSourcesScope        = "Киров; квартиры; продажа"
	listingSourcesPackSHA      = "f48a3c8f14768cb946975f1e087294f1b3abd7435a50bca7d51b72293f3ac9ba"
	listingSourcesPlanSHA      = "53b80b02a83124715e44aed11fd693502f02e7c2e34876fb57eb09cea362f30f"
	listingSourcesCaptureBytes = 160 << 10
	listingSourcesPriorBytes   = 256 << 10
	listingSourcesMaxRows      = 256
	listingSourcesPriorRows    = 2048
	listingSourcesMaxUnixMS    = int64(253402300799999)
)

// The local browser may supply only normalized data. It cannot choose a
// formula, pack, operator, host, region, or execution profile.
var listingSourcesFormula, listingSourcesPack = avitocian.Workflow()

var listingSourcesNames = [...]string{"avito", "cian"}

func compileListingSourcesText(s al.Snapshot, source string) (*al.Plan, error) {
	if len(source) == 0 || len(source) > maxFormula {
		return nil, al.Reject(al.Invalid)
	}
	lib := packs.New(s)
	if err := lib.InstallPinned(listingSourcesPack, listingSourcesPackSHA); err != nil {
		return nil, err
	}
	formula, err := textdsl.Parse([]byte(source))
	if err != nil {
		return nil, err
	}
	if len(formula.Steps) > maxSteps {
		return nil, al.Reject(al.Limit)
	}
	return lib.Compiler().Compile(formula)
}

func listingSourcesPlan(s al.Snapshot) (*al.Plan, error) {
	plan, err := compileListingSourcesText(s, listingSourcesFormula)
	if err != nil {
		return nil, err
	}
	if plan.Hash() != listingSourcesPlanSHA {
		return nil, al.Reject(al.Conflict)
	}
	return plan, nil
}

func listingSourceShape() al.Inputs {
	return al.Inputs{
		"source": "avito | cian", "scope": listingSourcesScope,
		"captured_at": "positive int64 Unix milliseconds",
		"rows": al.Inputs{
			"external_id": "string", "title": "string", "currency": "RUB", "price_minor": "nonnegative int64",
			"status": "active | sold_confirmed (source-confirmed only)", "photo_ref": "opaque string",
			"listing_ref": "opaque string", "address": "string", "description": "string",
		},
		"previous": "optional next_state JSON previously exported by this form",
	}
}

func listingSourceText(v any, max int, emptyOK bool) bool {
	s, ok := v.(string)
	if !ok || (!emptyOK && s == "") || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return false
		}
	}
	return true
}

func listingSourceMS(v any) (int64, bool) {
	n, ok := v.(int64)
	return n, ok && n > 0 && n <= listingSourcesMaxUnixMS
}

func listingSourcePrice(v any) bool {
	price, ok := v.(al.Inputs)
	if !ok || len(price) != 2 || price["currency"] != "RUB" {
		return false
	}
	n, ok := price["minor"].(int64)
	return ok && n >= 0
}

func listingSourcePrior(v any, name string, captured int64) (al.Inputs, error) {
	prior, ok := v.(al.Inputs)
	if !ok || len(prior) != 4 || prior["source"] != name || prior["scope"] != listingSourcesScope {
		return nil, al.Reject(al.Conflict)
	}
	rows, ok := prior["listings"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > listingSourcesPriorRows {
		return nil, al.Reject(al.Limit)
	}
	if prior["captured_at"] == nil {
		if _, found := prior["captured_at"]; !found || len(rows) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		return prior, nil
	}
	at, ok := listingSourceMS(prior["captured_at"])
	if !ok || at >= captured {
		return nil, al.Reject(al.Conflict)
	}
	ids := make(map[string]bool, len(rows))
	for _, raw := range rows {
		m, ok := raw.(al.Inputs)
		if !ok || !listingSourceText(m["external_id"], 256, false) || !listingSourceText(m["title"], 1024, false) ||
			!listingSourcePrice(m["price"]) {
			return nil, al.Reject(al.Invalid)
		}
		id := m["external_id"].(string)
		if ids[id] {
			return nil, al.Reject(al.Invalid)
		}
		ids[id] = true
		status := m["status"]
		if status != "active" && status != "missing" && status != "sold_confirmed" {
			return nil, al.Reject(al.Invalid)
		}
		want := 7
		for _, name := range []string{"photo_ref", "listing_ref"} {
			if ref, found := m[name]; found {
				want++
				if !listingSourceText(ref, 1024, false) {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		first, goodFirst := listingSourceMS(m["first_seen"])
		last, goodLast := listingSourceMS(m["last_seen"])
		history, goodHistory := m["price_history"].([]any)
		if len(m) != want || !goodFirst || !goodLast || first > last || last > at || !goodHistory ||
			len(history) < 1 || len(history) > 256 {
			return nil, al.Reject(al.Invalid)
		}
		var previous, previousMinor int64
		for i, item := range history {
			entry, ok := item.(al.Inputs)
			if !ok || len(entry) != 2 || !listingSourcePrice(entry["price"]) {
				return nil, al.Reject(al.Invalid)
			}
			when, ok := listingSourceMS(entry["at"])
			minor := entry["price"].(al.Inputs)["minor"].(int64)
			if !ok || when > last || i == 0 && when != first ||
				i > 0 && (when <= previous || minor == previousMinor) {
				return nil, al.Reject(al.Invalid)
			}
			previous, previousMinor = when, minor
		}
		if m["price"].(al.Inputs)["minor"] != previousMinor {
			return nil, al.Reject(al.Invalid)
		}
	}
	return prior, nil
}

func listingSourceCapture(raw, name string, previous any) (al.Inputs, error) {
	if len(raw) == 0 {
		return nil, al.Reject(al.Unavailable)
	}
	if len(raw) > listingSourcesCaptureBytes {
		return nil, al.Reject(al.Limit)
	}
	data, err := al.Decode([]byte(raw))
	if err != nil {
		return nil, err
	}
	m, ok := data.(al.Inputs)
	if !ok || len(m) != 4 || m["source"] != name || m["scope"] != listingSourcesScope {
		return nil, al.Reject(al.Invalid)
	}
	at, haveAt := listingSourceMS(m["captured_at"])
	rows, haveRows := m["rows"].([]any)
	if !haveAt || !haveRows {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > listingSourcesMaxRows {
		return nil, al.Reject(al.Limit)
	}
	ids := make(map[string]bool, len(rows))
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 9 || row["currency"] != "RUB" ||
			!listingSourceText(row["external_id"], 256, false) || !listingSourceText(row["title"], 1024, false) ||
			!listingSourceText(row["photo_ref"], 1024, true) || !listingSourceText(row["listing_ref"], 1024, true) ||
			!listingSourceText(row["address"], 1024, true) || !listingSourceText(row["description"], 8<<10, true) {
			return nil, al.Reject(al.Invalid)
		}
		price, numeric := row["price_minor"].(int64)
		id, status := row["external_id"].(string), row["status"]
		if !numeric || price < 0 || ids[id] || (status != "active" && status != "sold_confirmed") {
			return nil, al.Reject(al.Invalid)
		}
		ids[id] = true
	}
	if previous == nil {
		previous = al.Inputs{"source": name, "scope": listingSourcesScope, "captured_at": nil, "listings": []any{}}
	}
	prior, err := listingSourcePrior(previous, name, at)
	if err != nil {
		return nil, err
	}
	return al.Inputs{"rows": rows, "previous": prior, "captured_at": at}, nil
}

func listingSourceInput(m al.Inputs) (al.Inputs, error) {
	a, haveA := m["avito"].(string)
	c, haveC := m["cian"].(string)
	previous, withPrevious := m["previous"]
	size := 3
	prior := al.Inputs{}
	if withPrevious {
		size++
		encoded, ok := previous.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(encoded) > listingSourcesPriorBytes {
			return nil, al.Reject(al.Limit)
		}
		if encoded != "" {
			data, err := al.Decode([]byte(encoded))
			if err != nil {
				return nil, err
			}
			prior, ok = data.(al.Inputs)
			if !ok || len(prior) != 2 || prior["avito"] == nil || prior["cian"] == nil {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if len(m) != size || !haveA || !haveC {
		return nil, al.Reject(al.Invalid)
	}
	aFeed, err := listingSourceCapture(a, "avito", prior["avito"])
	if err != nil {
		return nil, err
	}
	cFeed, err := listingSourceCapture(c, "cian", prior["cian"])
	if err != nil {
		return nil, err
	}
	return al.Inputs{"feeds": al.Inputs{"avito": aFeed, "cian": cFeed}}, nil
}

func (wb *local) listingSources(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	plan := func() (*al.Plan, bool) {
		p, err := listingSourcesPlan(wb.snapshot)
		if err != nil {
			respondError(w, 500, al.Reject(al.Unavailable))
			return nil, false
		}
		return p, true
	}
	switch m["op"] {
	case "describe":
		if len(m) != 1 {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		p, ok := plan()
		if !ok {
			return
		}
		respondJSON(w, al.Inputs{
			"status": "awaiting_captures", "scope": listingSourcesScope, "shape": listingSourceShape(),
			"plan_sha256": listingSourcesPlanSHA, "pack_sha256": listingSourcesPackSHA,
			"formula": listingSourcesFormula, "canonical": string(p.Canonical()),
			"max_capture_bytes": listingSourcesCaptureBytes, "max_previous_bytes": listingSourcesPriorBytes,
		})
	case "inspect_draft":
		source, ok := m["formula"].(string)
		if !ok || len(m) != 2 {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		p, err := compileListingSourcesText(wb.snapshot, source)
		if err != nil {
			respondError(w, 422, err)
			return
		}
		view, err := compiledGraph(p, p.Canonical())
		if err != nil {
			respondError(w, 500, al.Reject(al.Failed))
			return
		}
		respondJSON(w, al.Inputs{"status": "compiled_not_executed", "plan_sha256": p.Hash(), "graph": view})
	case "run", "run_live":
		in, err := listingSourceInput(m)
		if err != nil {
			respondError(w, 422, al.Reject(al.CodeOf(err)))
			return
		}
		p, ok := plan()
		if !ok {
			return
		}
		if err := p.ValidateInputs(in); err != nil {
			respondError(w, 422, al.Reject(al.CodeOf(err)))
			return
		}
		ctx := r.Context()
		limits := al.Limits{Timeout: 4 * time.Second, Steps: 8192, Bytes: maxResponse, Workers: 2}
		var stream *previewStream
		if m["op"] == "run_live" {
			graph, err := compiledGraph(p, p.Canonical())
			if err != nil {
				respondError(w, 500, al.Reject(al.Failed))
				return
			}
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			stream = startPreviewStream(w, cancel)
			if stream == nil {
				respondError(w, 500, al.Reject(al.Unavailable))
				return
			}
			limits.OnStep = stream.observer(graph.Steps)
		}
		fail := func(status int, code al.Code) {
			if stream != nil {
				stream.fail(code)
			} else {
				respondError(w, status, al.Reject(code))
			}
		}
		out, err := p.Execute(ctx, in, limits)
		if err != nil {
			fail(422, al.CodeOf(err))
			return
		}
		next := make(al.Inputs, 2)
		for _, name := range listingSourcesNames {
			view, ok := out[name].(al.Inputs)
			report, reportOK := view["report"].(al.Inputs)
			state, stateOK := report["state"].(al.Inputs)
			if !ok || !reportOK || !stateOK || state["source"] != name || state["scope"] != listingSourcesScope {
				fail(500, al.Failed)
				return
			}
			next[name] = state
		}
		rawState, err := json.Marshal(next)
		if err != nil {
			fail(500, al.Failed)
			return
		}
		if len(rawState) > listingSourcesPriorBytes {
			fail(422, al.Limit)
			return
		}
		reply := al.Inputs{
			"status": "completed", "scope": listingSourcesScope,
			"plan_sha256": listingSourcesPlanSHA, "pack_sha256": listingSourcesPackSHA,
			"outputs": out, "next_state": next,
		}
		if stream != nil {
			stream.finish(reply)
			return
		}
		respondJSON(w, reply)
	default:
		respondError(w, 400, al.Reject(al.Invalid))
	}
}
