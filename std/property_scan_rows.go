package std

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPropertyScanRows(r *al.Registry) error {
	return add(r, "property.scan_from_rows", al.Ports{"rows": al.Records, "source": al.String, "scope": al.String, "captured_at": al.Int, "complete": al.Bool}, al.Object, propertyScanFromRows)
}

// The input is caller-supplied typed rows from an authorized export. Completeness
// is a caller assertion, never inferred from row count, media, or references.
func propertyScanFromRows(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > propertyListingLimit {
		return nil, al.Reject(al.Limit)
	}
	if !propertyReconcileLabel(in["source"], 128) || !propertyReconcileLabel(in["scope"], 256) {
		return bad()
	}
	normalized := make([]any, 0, len(rows))
	for _, raw := range rows {
		row := raw.(al.Inputs)
		id, iOK := row["external_id"].(string)
		title, tOK := row["title"].(string)
		ccy, cOK := row["currency"].(string)
		minor, mOK := row["price_minor"].(int64)
		status, sOK := row["status"].(string)
		if !iOK || !tOK || !cOK || !mOK || !sOK {
			return bad()
		}
		out := al.Inputs{"external_id": id, "title": title, "price": al.Inputs{"currency": ccy, "minor": minor}, "status": status}
		want := 5
		for _, key := range []string{"photo_ref", "listing_ref"} {
			if value, has := row[key]; has {
				want++
				s, ok := value.(string)
				if !ok {
					return bad()
				}
				if s != "" {
					out[key] = s
				}
			}
		}
		if len(row) != want {
			return bad()
		}
		normalized = append(normalized, out)
	}
	scan := al.Inputs{"source": in["source"], "scope": in["scope"], "captured_at": in["captured_at"], "complete": in["complete"], "listings": normalized}
	if err := propertyReconcileBytes(scan, propertyScanBytes); err != nil {
		return nil, err
	}
	index, err := propertyReconcileReadRows(scan, false, in["captured_at"].(int64))
	if err != nil {
		return nil, err
	}
	for i, id := range slices.Sorted(maps.Keys(index)) {
		normalized[i] = index[id]
	}
	return scan, nil
}
