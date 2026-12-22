package std

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

type housePoint struct{ x, y int64 }

func registerPropertyHouses(r *al.Registry) error {
	if err := add(r, "geo.filter_polygon_e6", al.Ports{"rows": al.Records, "polygon": al.Array}, al.Records, filterPolygonE6); err != nil {
		return err
	}
	if err := add(r, "property.prepare_house_polygon", al.Ports{
		"polygon": al.Array, "capture": al.Object, "source": al.String, "previous": al.Object,
	}, al.Object, propertyPrepareHouses); err != nil {
		return err
	}
	if err := add(r, "property.reconcile_house_capture", al.Ports{"prepared": al.Object}, al.Object, propertyReconcileHouses); err != nil {
		return err
	}
	return add(r, "property.combine_house_registry", al.Ports{"avito": al.Object, "cian": al.Object, "avito_context": al.Object, "cian_context": al.Object}, al.Object, propertyCombineHouses)
}

// Coordinates are signed integer microdegrees. The bounds make all products
// and differences below fit int64, so decisions at an edge never round.
func houseReadPoint(lon, lat any) (housePoint, bool) {
	x, a := lon.(int64)
	y, b := lat.(int64)
	return housePoint{x, y}, a && b && x >= -180000000 && x <= 180000000 && y >= -90000000 && y <= 90000000
}

func houseCross(a, b, p housePoint) int64 {
	return (b.x-a.x)*(p.y-a.y) - (b.y-a.y)*(p.x-a.x)
}

func houseOn(a, b, p housePoint) bool {
	return houseCross(a, b, p) == 0 && p.x >= min(a.x, b.x) && p.x <= max(a.x, b.x) &&
		p.y >= min(a.y, b.y) && p.y <= max(a.y, b.y)
}

func houseIntersects(a, b, c, d housePoint) bool {
	if houseOn(a, b, c) || houseOn(a, b, d) || houseOn(c, d, a) || houseOn(c, d, b) {
		return true
	}
	opposite := func(x, y int64) bool { return (x < 0 && y > 0) || (x > 0 && y < 0) }
	return opposite(houseCross(a, b, c), houseCross(a, b, d)) &&
		opposite(houseCross(c, d, a), houseCross(c, d, b))
}

func housePolygon(raw []any) ([]housePoint, string, error) {
	if len(raw) < 3 || len(raw) > 64 {
		return nil, "", al.Reject(al.Invalid)
	}
	points := make([]housePoint, 0, len(raw))
	seen := make(map[housePoint]bool, len(raw))
	for _, value := range raw {
		p, ok := value.(al.Inputs)
		if !ok || len(p) != 2 {
			return nil, "", al.Reject(al.Invalid)
		}
		point, ok := houseReadPoint(p["lon_e6"], p["lat_e6"])
		if !ok || seen[point] {
			return nil, "", al.Reject(al.Invalid)
		}
		points = append(points, point)
		seen[point] = true
	}
	nonCollinear := false
	origin, second := points[0], points[1]
	for _, p := range points[2:] {
		nonCollinear = nonCollinear || houseCross(origin, second, p) != 0
	}
	if !nonCollinear {
		return nil, "", al.Reject(al.Invalid)
	}
	left, right := origin.x, origin.x
	for i, a := range points {
		left, right = min(left, a.x), max(right, a.x)
		b := points[(i+1)%len(points)]
		for j := i + 2; j < len(points); j++ {
			if i == 0 && j == len(points)-1 {
				continue
			}
			if houseIntersects(a, b, points[j], points[(j+1)%len(points)]) {
				return nil, "", al.Reject(al.Invalid)
			}
		}
	}
	if right-left >= 180000000 { // this local planar profile does not cross the antimeridian
		return nil, "", al.Reject(al.Invalid)
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	digest := sha256.Sum256(b)
	return points, "house-sale/polygon/" + hex.EncodeToString(digest[:]), nil
}

func houseInside(poly []housePoint, p housePoint) bool {
	inside := false
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		if houseOn(a, b, p) {
			return true
		}
		if (a.y > p.y) != (b.y > p.y) {
			d := houseCross(a, b, p)
			if (d > 0) == (b.y > a.y) {
				inside = !inside
			}
		}
	}
	return inside
}

// filterPolygonE6 only filters points. It does not repair coordinates or
// infer coordinates from an address, and preserves original rows and order.
func filterPolygonE6(in al.Inputs) (any, error) {
	poly, _, err := housePolygon(in["polygon"].([]any))
	if err != nil {
		return nil, err
	}
	rows := in["rows"].([]any)
	if len(rows) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, v := range rows {
		row := v.(al.Inputs)
		point, ok := houseReadPoint(row["lon_e6"], row["lat_e6"])
		if !ok {
			return bad()
		}
		if houseInside(poly, point) {
			out = append(out, row)
		}
	}
	return out, nil
}

func propertyPrepareHouses(in al.Inputs) (any, error) {
	poly, scope, err := housePolygon(in["polygon"].([]any))
	if err != nil {
		return nil, err
	}
	source := in["source"].(string)
	if source != "avito" && source != "cian" {
		return bad()
	}
	cap := in["capture"].(al.Inputs)
	priorAll := in["previous"].(al.Inputs)
	var prior al.Inputs
	if len(priorAll) == 0 {
		prior = al.Inputs{"source": source, "scope": scope, "captured_at": nil, "listings": []any{}}
	} else {
		avito, a := priorAll["avito"].(al.Inputs)
		cian, c := priorAll["cian"].(al.Inputs)
		if len(priorAll) != 2 || !a || !c || avito["scope"] != scope || cian["scope"] != scope ||
			avito["source"] != "avito" || cian["source"] != "cian" {
			return nil, al.Reject(al.Conflict)
		}
		prior = priorAll[source].(al.Inputs)
	}
	if mode, present := cap["availability"]; present {
		candidates, ok := cap["candidates"].([]any)
		reason, named := cap["reason"].(string)
		if len(cap) != 3 || mode != "not_obtained" || !ok || !named ||
			(reason != "access_unconfirmed" && reason != "captcha") || len(candidates) > 16 {
			return bad()
		}
		if err := propertyReconcileBytes(cap, 24<<10); err != nil {
			return nil, err
		}
		safe := make([]any, 0, len(candidates))
		for _, value := range candidates {
			item, ok := value.(al.Inputs)
			label, hasLabel := item["title"].(string)
			ref, hasRef := item["listing_ref"].(string)
			price, hasPrice := item["price_minor"].(int64)
			if !ok || len(item) != 3 || !hasLabel || !propertyReconcileLabel(label, 256) ||
				!hasRef || !propertyReconcileLabel(ref, 512) || !hasPrice || price < 0 {
				return bad()
			}
			safe = append(safe, al.Inputs{"title": label, "listing_ref": ref, "price_minor": price, "currency": "RUB"})
		}
		return al.Inputs{"previous": prior, "availability": "not_obtained", "reason": reason,
			"unverified_candidates": safe, "outside": []any{}, "unknown_location": []any{},
			"not_house_for_sale": []any{}, "details": []any{}}, nil
	}
	rows, rowsOK := cap["rows"].([]any)
	at, atOK := cap["captured_at"].(int64)
	if !rowsOK || !atOK || at <= 0 || len(cap) != 2 {
		return bad()
	}
	if len(rows) > propertyListingLimit {
		return nil, al.Reject(al.Limit)
	}
	if err := propertyReconcileBytes(cap, propertyScanBytes); err != nil {
		return nil, err
	}
	stock := make([]any, 0, len(rows))
	details := make([]any, 0, len(rows))
	outside, unknown, other := []any{}, []any{}, []any{}
	seen := make(map[string]bool, len(rows))
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || !propertyReconcileLabel(row["external_id"], 256) {
			return bad()
		}
		id := row["external_id"].(string)
		if seen[id] {
			return bad()
		}
		seen[id] = true
		kind, k := row["kind"].(string)
		deal, d := row["deal"].(string)
		if !k || !d || kind == "" || deal == "" {
			return bad()
		}
		if kind != "house" || deal != "sale" {
			other = append(other, id)
			continue
		}
		if row["lat_e6"] == nil && row["lon_e6"] == nil {
			unknown = append(unknown, id)
			continue
		}
		p, ok := houseReadPoint(row["lon_e6"], row["lat_e6"])
		if !ok {
			return bad()
		}
		if !houseInside(poly, p) {
			outside = append(outside, id)
			continue
		}
		item := al.Inputs{}
		for _, key := range []string{"external_id", "title", "currency", "price_minor", "status", "photo_ref", "listing_ref"} {
			if v, exists := row[key]; exists {
				item[key] = v
			}
		}
		stock = append(stock, item)
		detail := al.Inputs{"external_id": id, "lat_e6": p.y, "lon_e6": p.x}
		for _, key := range []string{"address", "description"} {
			if v, ok := row[key]; ok {
				text, acceptable := v.(string)
				if !acceptable || len(text) > 8192 {
					return bad()
				}
				detail[key] = text
			}
		}
		details = append(details, detail)
	}
	scan, err := propertyScanFromRows(al.Inputs{
		"rows": stock, "source": source, "scope": scope, "captured_at": at, "complete": false,
	})
	if err != nil {
		return nil, err
	}
	return al.Inputs{"scan": scan, "previous": prior, "availability": "provided", "outside": outside, "unknown_location": unknown, "not_house_for_sale": other, "details": details}, nil
}

// An unavailable source is not an empty observation: it cannot advance
// capture time, generate a removal event, or alter that source's prior state.
func propertyReconcileHouses(in al.Inputs) (any, error) {
	prepared := in["prepared"].(al.Inputs)
	prior, ok := prepared["previous"].(al.Inputs)
	if !ok {
		return bad()
	}
	switch prepared["availability"] {
	case "provided":
		scan, ok := prepared["scan"].(al.Inputs)
		if !ok {
			return bad()
		}
		return reconcilePropertyScan(al.Inputs{"previous": prior, "scan": scan})
	case "not_obtained":
		if err := propertyReconcileBytes(prior, propertyStateBytes); err != nil {
			return nil, err
		}
		if len(prior) != 4 || !propertyReconcileLabel(prior["source"], 128) || !propertyReconcileLabel(prior["scope"], 256) {
			return bad()
		}
		at, known := prior["captured_at"].(int64)
		if value, exists := prior["captured_at"]; !exists || (!known && value != nil) {
			return bad()
		}
		rows, err := propertyReconcileReadRows(prior, true, at)
		if err != nil {
			return nil, err
		}
		if !known && len(rows) != 0 {
			return bad()
		}
		return al.Inputs{"state": prior, "events": []any{}}, nil
	}
	return bad()
}

func propertyCombineHouses(in al.Inputs) (any, error) {
	states := al.Inputs{}
	diagnostics := al.Inputs{}
	rows, events := []any{}, []any{}
	scope := ""
	observed := int64(0)
	for _, source := range []string{"avito", "cian"} {
		branch := in[source+"_context"].(al.Inputs)
		report := in[source].(al.Inputs)
		state, s := report["state"].(al.Inputs)
		branchRows, r := state["listings"].([]any)
		branchEvents, e := report["events"].([]any)
		branchScope, b := state["scope"].(string)
		if !s || !r || !e || !b || state["source"] != source || (scope != "" && scope != branchScope) {
			return bad()
		}
		scope = branchScope
		states[source] = state
		view := al.Inputs{"outside": branch["outside"], "unknown_location": branch["unknown_location"], "not_house_for_sale": branch["not_house_for_sale"], "observed_details": branch["details"]}
		if availability := branch["availability"]; availability == "not_obtained" {
			view["availability"] = availability
			view["reason"] = branch["reason"]
			view["unverified_candidates"] = branch["unverified_candidates"]
		} else {
			view["availability"] = "provided"
			observed++
		}
		diagnostics[source] = view
		for _, row := range branchRows {
			rows = append(rows, al.Inputs{"source": source, "listing": row})
		}
		for _, event := range branchEvents {
			events = append(events, al.Inputs{"source": source, "event": event})
		}
	}
	out := al.Inputs{"scope": scope, "listings": rows, "events": events, "diagnostics": diagnostics, "observed_sources": observed, "next_state": states}
	if err := propertyReconcileBytes(out, 900<<10); err != nil {
		return nil, err
	}
	return out, nil
}
