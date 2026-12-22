package std

import (
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPropertyCardsRows(r *al.Registry) error {
	return add(r, "property.rows_from_cards", al.Ports{"cards": al.Records, "currency": al.String, "minor_digits": al.Int}, al.Records, propertyRowsFromCards)
}

// Canonical ASCII major-unit decimal, converted using the caller's explicit
// scale. No locale inference, currency inference, truncation, or rounding.
func propertyCardMinor(text string, digits int) (int64, bool) {
	if len(text) == 0 || len(text) > 26 {
		return 0, false
	}
	major, frac, dot := strings.Cut(text, ".")
	if major == "" || len(major) > 1 && major[0] == '0' || dot && (len(frac) == 0 || len(frac) > digits) {
		return 0, false
	}
	if strings.ContainsFunc(major+frac, func(r rune) bool { return r < '0' || r > '9' }) {
		return 0, false
	}
	minor, err := strconv.ParseInt(major+frac+strings.Repeat("0", digits-len(frac)), 10, 64)
	return minor, err == nil
}

func propertyRowsFromCards(in al.Inputs) (any, error) {
	cards := in["cards"].([]any)
	currency := in["currency"].(string)
	digits := in["minor_digits"].(int64)
	if len(cards) > propertyListingLimit {
		return nil, al.Reject(al.Limit)
	}
	if err := propertyReconcileBytes(cards, propertyScanBytes); err != nil {
		return nil, err
	}
	if digits < 0 || digits > 6 || !propertyReconcilePrice(al.Inputs{"currency": currency, "minor": int64(0)}) {
		return bad()
	}
	rows := make([]any, 0, len(cards))
	seen := make(map[string]bool, len(cards))
	for _, raw := range cards {
		card := raw.(al.Inputs)
		if !propertyReconcileLabel(card["external_id"], 256) || !propertyReconcileLabel(card["title"], 1024) {
			return bad()
		}
		id := card["external_id"].(string)
		title := card["title"].(string)
		price, ok := card["price_decimal"].(string)
		status, sOK := card["status"].(string)
		if !ok || !sOK || (status != "active" && status != "sold_confirmed") || seen[id] {
			return bad()
		}
		minor, ok := propertyCardMinor(price, int(digits))
		if !ok {
			return bad()
		}
		seen[id] = true
		row := al.Inputs{"external_id": id, "title": title, "currency": currency, "price_minor": minor, "status": status}
		want := 4
		for _, k := range []string{"listing_ref", "photo_ref"} {
			if ref, has := card[k]; has {
				want++
				if !propertyReconcileLabel(ref, 1024) {
					return bad()
				}
				row[k] = ref
			}
		}
		if len(card) != want {
			return bad()
		}
		rows = append(rows, row)
	}
	if err := propertyReconcileBytes(rows, propertyScanBytes); err != nil {
		return nil, err
	}
	return rows, nil
}
