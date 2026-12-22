package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const (
	MaxListingHTMLProfileBytes = 16 << 10
	maxListingHTMLScopes       = 32
)

var (
	listingHTMLProfileID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)
	listingHTMLSourceID  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)
)

type ListingHTMLProfileReview struct {
	Status        string   `json:"status"`
	Mode          string   `json:"mode"`
	Coverage      string   `json:"coverage"`
	ProfileID     string   `json:"profile_id"`
	ProfileSHA256 string   `json:"profile_sha256"`
	Source        string   `json:"source"`
	Scope         string   `json:"scope"`
	Currency      string   `json:"currency"`
	MinorDigits   int64    `json:"minor_digits"`
	Inputs        al.Ports `json:"inputs"`
	PlanSHA256    string   `json:"plan_sha256"`
	Formula       string   `json:"formula"`
	Canonical     string   `json:"canonical"`
}

func listingHTMLSource(card, fields, currency, source, scope []byte, digits int64) string {
	return fmt.Sprintf(`loom 1;
formula listing-html-profile-preview;

input html: string;
input previous: object;
input captured_at: int64;

let cards = html.card_fields@1.0.0(
  html = $inputs.html, card_selector = %s, fields = %s
);
let rows = property.rows_from_cards@1.0.0(
  cards = $steps.cards, currency = %s, minor_digits = %d
);
let scan = property.scan_from_rows@1.0.0(
  rows = $steps.rows, source = %s, scope = %s,
  captured_at = $inputs.captured_at, complete = false
);
let reconciled = property.reconcile_scan@1.0.0(
  previous = $inputs.previous, scan = $steps.scan
);
output report = $steps.reconciled;
`, card, fields, currency, digits, source, scope)
}

// ReviewListingHTMLProfile binds a selected scope to a separately pinned saved
// layout. It does not accept HTML, infer selectors, resolve URLs, execute a
// handler, or give permission to save/collect anything.
func ReviewListingHTMLProfile(ctx context.Context, s al.Snapshot, raw []byte, expectedProfileSHA256, selectedScope string) (ListingHTMLProfileReview, error) {
	var zero ListingHTMLProfileReview
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if len(raw) > MaxListingHTMLProfileBytes || len(selectedScope) > 256 {
		return zero, al.Reject(al.Limit)
	}
	if !validDigest(expectedProfileSHA256) || !listingHeader(selectedScope) {
		return zero, al.Reject(al.Invalid)
	}
	profile := bytes.Clone(raw)
	if chainDigest(profile) != expectedProfileSHA256 {
		return zero, al.Reject(al.Conflict)
	}
	data, err := al.Decode(profile)
	if err != nil {
		return zero, err
	}
	m, ok := data.(al.Inputs)
	if !ok || len(m) != 8 || m["schema"] != int64(1) {
		return zero, al.Reject(al.Invalid)
	}
	id, idOK := m["id"].(string)
	source, sourceOK := m["source"].(string)
	scopes, scopesOK := m["scopes"].([]any)
	currency, currencyOK := m["currency"].(string)
	digits, digitsOK := m["minor_digits"].(int64)
	card, cardOK := m["card_selector"].(string)
	fields, fieldsOK := m["fields"].([]any)
	if !idOK || !listingHTMLProfileID.MatchString(id) || !sourceOK || !listingHTMLSourceID.MatchString(source) ||
		!scopesOK || len(scopes) == 0 || !currencyOK || !al.Matches(al.Money, al.Inputs{"currency": currency, "minor": int64(0)}) ||
		!digitsOK || digits < 0 || digits > 6 || !cardOK || !fieldsOK || len(fields) < 4 || len(fields) > 6 {
		return zero, al.Reject(al.Invalid)
	}
	if len(scopes) > maxListingHTMLScopes {
		return zero, al.Reject(al.Limit)
	}
	known := make(map[string]bool, len(scopes))
	for _, field := range scopes {
		name, ok := field.(string)
		if !ok || !listingHeader(name) || known[name] {
			return zero, al.Reject(al.Invalid)
		}
		if len(name) > 256 {
			return zero, al.Reject(al.Limit)
		}
		known[name] = true
	}
	if !known[selectedScope] {
		return zero, al.Reject(al.Denied)
	}
	must := map[string]bool{"external_id": true, "title": true, "price_decimal": true, "status": true}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		row, ok := field.(al.Inputs)
		if !ok {
			return zero, al.Reject(al.Invalid)
		}
		name, nameOK := row["name"].(string)
		required, requiredOK := row["required"].(bool)
		if !nameOK || !requiredOK || seen[name] || required != must[name] ||
			(!must[name] && name != "photo_ref" && name != "listing_ref") {
			return zero, al.Reject(al.Invalid)
		}
		seen[name] = true
	}
	for name := range must {
		if !seen[name] {
			return zero, al.Reject(al.Invalid)
		}
	}
	if err := webdata.ValidateHTMLCardLayout(card, fields); err != nil {
		return zero, err
	}
	for _, desc := range []struct {
		key    string
		inputs al.Ports
		output al.Kind
	}{
		{"html.card_fields@1.0.0", al.Ports{"html": al.String, "card_selector": al.String, "fields": al.Records}, al.Records},
		{"property.rows_from_cards@1.0.0", al.Ports{"cards": al.Records, "currency": al.String, "minor_digits": al.Int}, al.Records},
		{"property.scan_from_rows@1.0.0", al.Ports{"rows": al.Records, "source": al.String, "scope": al.String, "captured_at": al.Int, "complete": al.Bool}, al.Object},
		{"property.reconcile_scan@1.0.0", al.Ports{"previous": al.Object, "scan": al.Object}, al.Object},
	} {
		if err := availabilityReviewAtom(s, desc.key, desc.inputs, desc.output); err != nil {
			return zero, err
		}
	}
	literal := func(v any) []byte {
		raw, _ := json.Marshal(v) // decoded, validated JSON shapes only
		return raw
	}
	formula := listingHTMLSource(literal(card), literal(fields), literal(currency), literal(source), literal(selectedScope), digits)
	f, err := textdsl.Parse([]byte(formula))
	if err != nil {
		return zero, err
	}
	p, err := al.Compile(s, f)
	if err != nil {
		return zero, err
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	return ListingHTMLProfileReview{
		Status: "review_candidate", Mode: "local_preview_only", Coverage: "partial_only",
		ProfileID: id, ProfileSHA256: expectedProfileSHA256, Source: source, Scope: selectedScope,
		Currency: currency, MinorDigits: digits, Inputs: p.Inputs(), PlanSHA256: p.Hash(),
		Formula: formula, Canonical: string(p.Canonical()),
	}, nil
}
