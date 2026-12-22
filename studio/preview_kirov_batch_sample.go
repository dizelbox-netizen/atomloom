package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	kirovBatchSamplePin       = "kirov_batch_sample_plan"
	kirovBatchPhotoScopeKey   = "kirov_batch_photo_scope"
	kirovBatchSampleStockPlan = "6cd8275790a80d7013ceda0c56d7e63a7fc2bbe3ea1c6d67171a5ae3fe67dbd6"
	kirovBatchSampleHTMLBytes = 32 << 10
	kirovBatchSampleURLBytes  = 256
)

var (
	kirovBatchM2ID  = regexp.MustCompile(`^m2bomber:[0-9]{3,20}$`)
	kirovBatchMirID = regexp.MustCompile(`^mirkvartir:[0-9]{7,20}$`)
)

func kirovBatchSampleIdentity(source, id, url string) bool {
	if len(url) > kirovBatchSampleURLBytes {
		return false
	}
	switch source {
	case "m2bomber":
		if !kirovBatchM2ID.MatchString(id) || !kirovStageM2URL.MatchString(url) {
			return false
		}
		rest, _ := strings.CutPrefix(url, "https://ru.m2bomber.com/obj/")
		return strings.HasPrefix(rest, strings.TrimPrefix(id, "m2bomber:")+"/")
	case "mirkvartir":
		return kirovBatchMirID.MatchString(id) && kirovStageMirURL.MatchString(url) &&
			url == "https://dom.mirkvartir.ru/"+strings.TrimPrefix(id, "mirkvartir:")+"/"
	}
	return false
}

func kirovBatchSamplePoint(row al.Inputs) bool {
	lat, a := row["lat_e6"].(int64)
	lon, b := row["lon_e6"].(int64)
	return a && b && lat >= -90000000 && lat <= 90000000 && lon >= -180000000 && lon <= 180000000
}

// The reviewed private export profile has no arbitrary extra fields or raw
// page HTML. Descriptive fields and refs are inert strings in the private
// JSON only, not data to render or follow.
func kirovBatchSampleRecords(rows []any) bool {
	if len(rows) > kirovLocalSummaryMax {
		return false
	}
	seen := make(map[string]bool, len(rows))
	for _, item := range rows {
		row, ok := item.(al.Inputs)
		source, _ := row["source"].(string)
		id, _ := row["id"].(string)
		price, priceOK := row["price_rub"].(int64)
		if !ok || !priceOK || price <= 0 || !kirovBatchSamplePoint(row) || seen[id] ||
			!(source == "m2bomber" && kirovBatchM2ID.MatchString(id) || source == "mirkvartir" && kirovBatchMirID.MatchString(id)) {
			return false
		}
		seen[id] = true
		for field, v := range row {
			switch field {
			case "id", "source", "price_rub", "lat_e6", "lon_e6":
			case "status":
				if v != "observed" {
					return false
				}
			case "url":
				s, ok := v.(string)
				if !ok || !kirovBatchSampleIdentity(source, id, s) {
					return false
				}
			case "title", "address", "description":
				s, ok := v.(string)
				if !ok || len(s) > 4096 || strings.ContainsRune(s, 0) {
					return false
				}
			case "photos":
				list, ok := v.([]any)
				if !ok || len(list) > 8 {
					return false
				}
				prefix := "https://media.mirkvartir.me/"
				if source == "m2bomber" {
					prefix = "https://ru.m2bomber.com/storage/obj/"
				}
				for _, item := range list {
					s, ok := item.(string)
					if !ok || len(s) > 384 || !strings.HasPrefix(s, prefix) || len(s) == len(prefix) ||
						strings.ContainsAny(s, "\x00\r\n") {
						return false
					}
				}
			default:
				return false
			}
		}
	}
	return true
}

func validateKirovBatchSampleInputs(in al.Inputs) (al.Code, bool) {
	cards, cOK := in["cards"].([]any)
	previous, pOK := in["previous"].([]any)
	points, gOK := in["polygon"].([]any)
	if len(in) != 3 || !cOK || !pOK || !gOK || len(cards) != 2 || len(points) < 3 || len(points) > 64 {
		return al.Invalid, false
	}
	if len(previous) > kirovLocalSummaryMax {
		return al.Limit, false
	}
	if !kirovBatchSampleRecords(previous) {
		return al.Invalid, false
	}
	for _, point := range points {
		vertex, _ := point.(al.Inputs)
		if len(vertex) != 2 || !kirovBatchSamplePoint(vertex) {
			return al.Invalid, false
		}
	}
	for i, item := range cards {
		row, _ := item.(al.Inputs)
		source, _ := row["source"].(string)
		id, _ := row["id"].(string)
		url, _ := row["url"].(string)
		text, _ := row["html"].(string)
		if len(text) > kirovBatchSampleHTMLBytes || len(url) > kirovBatchSampleURLBytes {
			return al.Limit, false
		}
		if len(row) != 4 || source != [...]string{"m2bomber", "mirkvartir"}[i] ||
			!kirovBatchSampleIdentity(source, id, url) || strings.TrimSpace(text) == "" ||
			strings.ContainsRune(text, 0) || strings.HasPrefix(text, "\ufeff") {
			return al.Invalid, false
		}
	}
	return "", true
}

func (wb *local) previewKirovBatchSample(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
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
	pin, pOK := m[kirovBatchSamplePin].(string)
	photoScope, optsIn := m[kirovBatchPhotoScopeKey]
	if !(len(m) == 4 && !optsIn || len(m) == 5 && optsIn && photoScope == true) ||
		!sOK || !iOK || !eOK || !execute || !pOK || !labSplitPin(pin) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	_, stock := kirovSummarySources()
	if stock == "" || source != stock || pin != kirovBatchSampleStockPlan {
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
	if e != nil || !ok {
		deny(422, al.Invalid)
		return
	}
	if code, ok := validateKirovBatchSampleInputs(in); !ok {
		status := 422
		if code == al.Limit {
			status = 413
		}
		deny(status, code)
		return
	}
	p, bundle, e := wb.compilePreviewDocument(stock)
	if e != nil {
		deny(422, al.CodeOf(e))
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
	out, e := p.Execute(ctx, in, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 2})
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	receipt, code := kirovBatchSampleReceipt(out, in["cards"].([]any))
	if code != "" {
		status := 500
		if code == al.Limit {
			status = 422
		}
		deny(status, code)
		return
	}
	if optsIn {
		ids, err := wb.privatePhotoScope(ctx, out, in["polygon"].([]any))
		if err != nil {
			deny(422, al.CodeOf(err))
			return
		}
		receipt["photo_scope_ids"] = ids
	}
	receipt["hash"] = pin
	respondJSON(w, receipt)
}

func kirovBatchSampleReceipt(out al.Inputs, cards []any) (al.Inputs, al.Code) {
	summary := describeKirovLocalResult("saved_card_batch", out)
	rows, rOK := out["next_snapshot"].([]any)
	outcomes, oOK := out["card_outcomes"].([]any)
	if len(out) != 6 || summary == nil || !rOK || !oOK || len(outcomes) != 2 || len(cards) != 2 || !kirovBatchSampleRecords(rows) {
		return nil, al.Failed
	}
	for i, item := range outcomes {
		row, _ := item.(al.Inputs)
		state, stateOK := row["state"].(string)
		card, _ := cards[i].(al.Inputs)
		source, sOK := row["source"].(string)
		id, iOK := row["id"].(string)
		if len(row) != 3 || !stateOK || !sOK || !iOK || !(state == "observed" || state == "no_positive_observation") ||
			source != card["source"] || id != card["id"] {
			return nil, al.Failed
		}
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		return nil, al.Failed
	}
	if len(raw) > maxSampleTextFile {
		return nil, al.Limit
	}
	return al.Inputs{kirovLocalSummaryKey: summary, "card_outcomes": outcomes, "next_snapshot": string(raw)}, ""
}

// privatePhotoScope projects exact current in-polygon IDs from the pinned
// formula's existing typed results. Inside(next_snapshot) is current plus
// untouched old rows inside; the latter are exactly unobserved. Intersect
// with positive card outcomes and expose IDs only, never positional data.
func (wb *local) privatePhotoScope(ctx context.Context, out al.Inputs, polygon []any) ([]string, error) {
	const atom = "geo.filter_polygon_e6@1.0.0"
	spec, ok := wb.snapshot.Lookup(atom)
	if !ok || spec.Effect != al.Pure {
		return nil, al.Reject(al.Denied)
	}
	unobserved, uOK := out["unobserved"].([]any)
	outcomes, oOK := out["card_outcomes"].([]any)
	next, nOK := out["next_snapshot"].([]any)
	if !uOK || !oOK || !nOK || len(outcomes) != 2 || len(unobserved) > kirovLocalSummaryMax || len(next) > kirovLocalSummaryMax {
		return nil, al.Reject(al.Failed)
	}
	old := make(map[string]bool, len(unobserved))
	for _, item := range unobserved {
		row, _ := item.(al.Inputs)
		id, ok := row["id"].(string)
		if !ok || old[id] {
			return nil, al.Reject(al.Failed)
		}
		old[id] = true
	}
	positive := make([]string, 0, 2)
	rows := make([]any, 0, 2)
	for _, item := range outcomes {
		outcome, _ := item.(al.Inputs)
		id, _ := outcome["id"].(string)
		if outcome["state"] != "observed" || old[id] {
			continue
		}
		for _, candidate := range next {
			row, _ := candidate.(al.Inputs)
			if row["id"] == id {
				// Schema and identity of candidate were already checked for
				// the private receipt; don't dispatch descriptive values.
				rows = append(rows, al.Inputs{"id": id, "lat_e6": row["lat_e6"], "lon_e6": row["lon_e6"]})
				positive = append(positive, id)
				break
			}
		}
	}
	result, err := (al.Compiler{Atoms: wb.snapshot}).Invoke(ctx, atom, al.Inputs{"rows": rows, "polygon": polygon},
		al.Limits{Timeout: 500 * time.Millisecond, Steps: 1, Bytes: 16 << 10, Workers: 1})
	if err != nil {
		return nil, err
	}
	filtered, ok := result.([]any)
	ids := make([]string, 0, 2)
	if !ok || len(filtered) > len(rows) {
		return nil, al.Reject(al.Failed)
	}
	index := 0
	for _, value := range filtered {
		row, _ := value.(al.Inputs)
		id, _ := row["id"].(string)
		for index < len(positive) && positive[index] != id {
			index++
		}
		if index == len(positive) {
			return nil, al.Reject(al.Failed)
		}
		index++
		ids = append(ids, id)
	}
	return ids, nil
}
