package std

import (
	"encoding/json"
	"maps"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	propertyListingLimit = 2048
	propertyHistoryLimit = 256
	propertyStateBytes   = 768 << 10
	propertyScanBytes    = 512 << 10
	propertyResultBytes  = 1 << 20
)

func registerPropertyReconciliation(r *al.Registry) error {
	return add(r, "property.reconcile_scan", al.Ports{"previous": al.Object, "scan": al.Object}, al.Object, reconcilePropertyScan)
}

func propertyReconcileBytes(v any, limit int) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(raw) > limit {
		return al.Reject(al.Limit)
	}
	return nil
}

func propertyReconcileLabel(v any, limit int) bool {
	s, ok := v.(string)
	return ok && s != "" && len(s) <= limit && utf8.ValidString(s)
}

func propertyReconcilePrice(v any) bool {
	if !al.Matches(al.Money, v) {
		return false
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return false
	}
	minor, ok := m["minor"].(int64)
	return ok && minor >= 0
}

func propertyReconcileReadRows(doc al.Inputs, stored bool, captured int64) (map[string]al.Inputs, error) {
	rows, ok := doc["listings"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > propertyListingLimit {
		return nil, al.Reject(al.Limit)
	}
	out := make(map[string]al.Inputs, len(rows))
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || !propertyReconcileLabel(row["external_id"], 256) || !propertyReconcileLabel(row["title"], 1024) || !propertyReconcilePrice(row["price"]) {
			return nil, al.Reject(al.Invalid)
		}
		id := row["external_id"].(string)
		status := row["status"]
		if status != "active" && status != "sold_confirmed" && (!stored || status != "missing") {
			return nil, al.Reject(al.Invalid)
		}
		want := 4
		for _, ref := range []string{"photo_ref", "listing_ref"} {
			if v, has := row[ref]; has {
				want++
				if !propertyReconcileLabel(v, 1024) {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		if stored {
			want += 3
			first, fOK := row["first_seen"].(int64)
			last, lOK := row["last_seen"].(int64)
			h, hOK := row["price_history"].([]any)
			if !fOK || !lOK || !hOK || first > last || last > captured || len(h) == 0 {
				return nil, al.Reject(al.Invalid)
			}
			if len(h) > propertyHistoryLimit {
				return nil, al.Reject(al.Limit)
			}
			var atPrev int64
			var pricePrev any
			for i, v := range h {
				p, pOK := v.(al.Inputs)
				if !pOK {
					return nil, al.Reject(al.Invalid)
				}
				at, aOK := p["at"].(int64)
				price := p["price"]
				if len(p) != 2 || !aOK || !propertyReconcilePrice(price) || at > last ||
					i == 0 && at != first || i > 0 && (at <= atPrev || jsonLeafValueEqual(price, pricePrev)) {
					return nil, al.Reject(al.Invalid)
				}
				atPrev, pricePrev = at, price
			}
			if !jsonLeafValueEqual(row["price"], pricePrev) {
				return nil, al.Reject(al.Invalid)
			}
		}
		if len(row) != want {
			return nil, al.Reject(al.Invalid)
		}
		if _, dupe := out[id]; dupe {
			return nil, al.Reject(al.Invalid)
		}
		out[id] = row
	}
	return out, nil
}

func reconcilePropertyScan(in al.Inputs) (any, error) {
	previous, scan := in["previous"].(al.Inputs), in["scan"].(al.Inputs)
	if err := propertyReconcileBytes(previous, propertyStateBytes); err != nil {
		return nil, err
	}
	if err := propertyReconcileBytes(scan, propertyScanBytes); err != nil {
		return nil, err
	}
	if len(previous) != 4 || len(scan) != 5 || !propertyReconcileLabel(previous["source"], 128) || !propertyReconcileLabel(previous["scope"], 256) ||
		!propertyReconcileLabel(scan["source"], 128) || !propertyReconcileLabel(scan["scope"], 256) {
		return bad()
	}
	if previous["source"] != scan["source"] || previous["scope"] != scan["scope"] {
		return nil, al.Reject(al.Conflict)
	}
	seenAt, hasPrevious := previous["captured_at"]
	at, aOK := scan["captured_at"].(int64)
	complete, cOK := scan["complete"].(bool)
	if !hasPrevious || !aOK || !cOK {
		return bad()
	}
	prevAt, known := seenAt.(int64)
	if !known && seenAt != nil {
		return bad()
	}
	if known && at <= prevAt {
		return nil, al.Reject(al.Conflict)
	}
	state, err := propertyReconcileReadRows(previous, true, prevAt)
	if err != nil {
		return nil, err
	}
	if !known && len(state) != 0 {
		return bad()
	}
	observed, err := propertyReconcileReadRows(scan, false, at)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]bool, len(state)+len(observed))
	for k := range state {
		keys[k] = true
	}
	for k := range observed {
		keys[k] = true
	}
	if len(keys) > propertyListingLimit {
		return nil, al.Reject(al.Limit)
	}
	rows, events := make([]any, 0, len(keys)), []any{}
	for _, id := range slices.Sorted(maps.Keys(keys)) {
		old, had := state[id]
		fresh, has := observed[id]
		kind := ""
		var next al.Inputs
		switch {
		case !has:
			next = old
			if complete && old["status"] == "active" {
				next = maps.Clone(old)
				next["status"] = "missing"
				kind = "missing"
			}
		case !had:
			next = maps.Clone(fresh)
			next["first_seen"], next["last_seen"] = at, at
			next["price_history"] = []any{al.Inputs{"at": at, "price": fresh["price"]}}
			kind = "new"
			if fresh["status"] == "sold_confirmed" {
				kind = "sold_confirmed"
			}
		default:
			status := fresh["status"]
			if old["status"] == "sold_confirmed" && status != "sold_confirmed" {
				return nil, al.Reject(al.Conflict)
			}
			next = maps.Clone(fresh)
			next["first_seen"], next["last_seen"] = old["first_seen"], at
			history := old["price_history"].([]any)
			priceChanged := !jsonLeafValueEqual(fresh["price"], old["price"])
			if priceChanged {
				if len(history) == propertyHistoryLimit {
					return nil, al.Reject(al.Limit)
				}
				history = append(slices.Clone(history), al.Inputs{"at": at, "price": fresh["price"]})
			}
			next["price_history"] = history
			switch {
			case status == "sold_confirmed" && old["status"] != "sold_confirmed":
				kind = "sold_confirmed"
			case old["status"] == "missing" && status == "active":
				kind = "reappeared"
			case priceChanged || fresh["title"] != old["title"] || fresh["photo_ref"] != old["photo_ref"] || fresh["listing_ref"] != old["listing_ref"]:
				kind = "changed"
			}
		}
		rows = append(rows, next)
		if kind != "" {
			events = append(events, al.Inputs{"external_id": id, "kind": kind})
		}
	}
	resultState := al.Inputs{"source": scan["source"], "scope": scan["scope"], "captured_at": at, "listings": rows}
	if err := propertyReconcileBytes(resultState, propertyStateBytes); err != nil {
		return nil, err
	}
	result := al.Inputs{"state": resultState, "events": events}
	if err := propertyReconcileBytes(result, propertyResultBytes); err != nil {
		return nil, err
	}
	return result, nil
}
