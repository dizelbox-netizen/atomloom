package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const MaxListingRecipeBytes = 4096
const maxListingHeaderBytes = 128

var listingRecipeFields = [...]struct {
	name string
	kind al.Kind
}{
	{"external_id", al.String}, {"title", al.String}, {"currency", al.String},
	{"price_minor", al.Int}, {"status", al.String}, {"photo_ref", al.String}, {"listing_ref", al.String},
}

type ListingRecipeField struct {
	Field        string  `json:"field"`
	SourceColumn string  `json:"source_column"`
	Kind         al.Kind `json:"kind"`
}

type ListingRecipeReview struct {
	Status     string               `json:"status"`
	Mode       string               `json:"mode"`
	Coverage   string               `json:"coverage"`
	Fields     []ListingRecipeField `json:"fields"`
	Inputs     al.Ports             `json:"inputs"`
	PlanSHA256 string               `json:"plan_sha256"`
	Formula    string               `json:"formula"`
	Canonical  string               `json:"canonical"`
}

func listingHeader(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) < 0
}

func listingRecipeSource(columns, schema, mapping []byte) string {
	return fmt.Sprintf(`loom 1;
formula listing-recipe-preview;

input csv: string;
input previous: object;
input source: string;
input scope: string;
input captured_at: int64;

let checked = csv.require_header@1.0.0(
  text = $inputs.csv, columns = %s
);
let typed = csv.decode_typed@1.0.0(
  text = $steps.checked, schema = %s
);
let mapped = records.project_mapping@1.0.0(
  rows = $steps.typed, columns = %s
);
let scan = property.scan_from_rows@1.0.0(
  rows = $steps.mapped, source = $inputs.source, scope = $inputs.scope,
  captured_at = $inputs.captured_at, complete = false
);
let reconciled = property.reconcile_scan@1.0.0(
  previous = $inputs.previous, scan = $steps.scan
);
output report = $steps.reconciled;
`, columns, schema, mapping)
}

// ReviewListingRecipe compiles an explicit field mapping from one approved
// offline CSV layout. It neither reads CSV rows nor runs the proposed plan.
// The generated plan is preview-only: coverage is always partial and it is
// not the sealed durable CSV v1 commit profile.
func ReviewListingRecipe(ctx context.Context, s al.Snapshot, raw []byte) (ListingRecipeReview, error) {
	var zero ListingRecipeReview
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if len(raw) > MaxListingRecipeBytes {
		return zero, al.Reject(al.Limit)
	}
	data, err := al.Decode(raw)
	if err != nil {
		return zero, err
	}
	obj, ok := data.(al.Inputs)
	if !ok || len(obj) != 3 || obj["schema"] != int64(1) {
		return zero, al.Reject(al.Invalid)
	}
	columns, okColumns := obj["columns"].([]any)
	mapping, okMap := obj["mapping"].(al.Inputs)
	if !okColumns || !okMap || len(columns) != len(listingRecipeFields) || len(mapping) != len(listingRecipeFields) {
		return zero, al.Reject(al.Invalid)
	}
	colNames := make(map[string]bool, len(columns))
	for _, raw := range columns {
		name, ok := raw.(string)
		if !ok || !listingHeader(name) || colNames[name] {
			return zero, al.Reject(al.Invalid)
		}
		if len(name) > maxListingHeaderBytes {
			return zero, al.Reject(al.Limit)
		}
		colNames[name] = true
	}
	fields := make([]ListingRecipeField, 0, len(listingRecipeFields))
	schema := al.Inputs{}
	for _, field := range listingRecipeFields {
		alias, ok := mapping[field.name].(string)
		if !ok || !colNames[alias] || schema[alias] != nil {
			return zero, al.Reject(al.Invalid)
		}
		schema[alias] = string(field.kind)
		fields = append(fields, ListingRecipeField{Field: field.name, SourceColumn: alias, Kind: field.kind})
	}

	for _, desc := range []struct {
		key    string
		inputs al.Ports
		output al.Kind
	}{
		{"csv.require_header@1.0.0", al.Ports{"text": al.String, "columns": al.Array}, al.String},
		{"csv.decode_typed@1.0.0", al.Ports{"text": al.String, "schema": al.Object}, al.Records},
		{"records.project_mapping@1.0.0", al.Ports{"rows": al.Records, "columns": al.Object}, al.Records},
		{"property.scan_from_rows@1.0.0", al.Ports{"rows": al.Records, "source": al.String, "scope": al.String, "captured_at": al.Int, "complete": al.Bool}, al.Object},
		{"property.reconcile_scan@1.0.0", al.Ports{"previous": al.Object, "scan": al.Object}, al.Object},
	} {
		if err := availabilityReviewAtom(s, desc.key, desc.inputs, desc.output); err != nil {
			return zero, err
		}
	}
	// Literal escaping is delegated to JSON; none of the aliases can supply
	// parser directives, operation names, paths to read or instructions.
	headerBytes, _ := json.Marshal(columns)
	schemaBytes, _ := json.Marshal(schema)
	mappingBytes, _ := json.Marshal(mapping)
	formula := listingRecipeSource(headerBytes, schemaBytes, mappingBytes)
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
	return ListingRecipeReview{
		Status: "review_candidate", Mode: "local_preview_only", Coverage: "partial_only",
		Fields: fields, Inputs: p.Inputs(), PlanSHA256: p.Hash(), Formula: formula, Canonical: string(p.Canonical()),
	}, nil
}
