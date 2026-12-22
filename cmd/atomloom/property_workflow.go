package main

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const (
	propertyWorkflowInputBytes = 1 << 20
	propertyWorkflowHeader     = "csv.require_header@1.0.0"
	propertyWorkflowTyped      = "csv.decode_typed@1.0.0"
	propertyWorkflowScan       = "property.scan_from_rows@1.0.0"
	propertyWorkflowCards      = "html.card_fields@1.0.0"
	propertyWorkflowCardsRows  = "property.rows_from_cards@1.0.0"
)

var propertyWorkflowColumns = al.Inputs{
	"external_id": "string", "title": "string", "currency": "string", "price_minor": "int64",
	"status": "string", "photo_ref": "string", "listing_ref": "string",
}

type propertyWorkflowHTMLPricing struct {
	Currency    string `json:"currency"`
	MinorDigits int64  `json:"minor_digits"`
}

func (p propertyWorkflowHTMLPricing) valid() bool {
	return p.MinorDigits >= 0 && p.MinorDigits <= 6 &&
		al.Matches(al.Money, al.Inputs{"currency": p.Currency, "minor": int64(0)})
}

type propertyWorkflowRun struct {
	Operation           string                       `json:"operation"`
	PackSHA256          string                       `json:"pack_sha256"`
	PlanSHA256          string                       `json:"plan_sha256"`
	InputSHA256         string                       `json:"input_sha256"`
	PreviousStateSHA256 string                       `json:"previous_state_sha256"`
	RunSHA256           string                       `json:"run_sha256"`
	HTMLProfile         *propertyWorkflowHTMLPricing `json:"html_profile,omitempty"`
}

func (r propertyWorkflowRun) digest() string {
	if r.HTMLProfile != nil {
		tuple, _ := json.Marshal([]any{"atomloom/property-html-workflow/v1", r.Operation, r.PackSHA256,
			r.PlanSHA256, r.InputSHA256, r.PreviousStateSHA256, r.HTMLProfile.Currency, r.HTMLProfile.MinorDigits})
		return appShadowSHA(tuple)
	}
	tuple, _ := json.Marshal([]string{"atomloom/property-workflow/v1", r.Operation, r.PackSHA256,
		r.PlanSHA256, r.InputSHA256, r.PreviousStateSHA256})
	return appShadowSHA(tuple)
}

func decodePropertyWorkflowRun(v any) (*propertyWorkflowRun, error) {
	m, ok := v.(al.Inputs)
	if !ok || (len(m) != 6 && len(m) != 7) {
		return nil, al.Reject(al.Conflict)
	}
	op, opOK := m["operation"].(string)
	if !opOK || !al.ValidOperationKey(op) {
		return nil, al.Reject(al.Conflict)
	}
	read := func(key string) string {
		pin, _ := m[key].(string)
		return pin
	}
	run := propertyWorkflowRun{Operation: op, PackSHA256: read("pack_sha256"), PlanSHA256: read("plan_sha256"),
		InputSHA256: read("input_sha256"), PreviousStateSHA256: read("previous_state_sha256"), RunSHA256: read("run_sha256")}
	if len(m) == 7 {
		html, ok := m["html_profile"].(al.Inputs)
		if !ok || len(html) != 2 {
			return nil, al.Reject(al.Conflict)
		}
		currency, currencyOK := html["currency"].(string)
		digits, digitsOK := html["minor_digits"].(int64)
		pricing := propertyWorkflowHTMLPricing{Currency: currency, MinorDigits: digits}
		if !currencyOK || !digitsOK || !pricing.valid() {
			return nil, al.Reject(al.Conflict)
		}
		run.HTMLProfile = &pricing
	}
	if !formulaPin(run.PackSHA256) || !formulaPin(run.PlanSHA256) || !formulaPin(run.InputSHA256) ||
		!formulaPin(run.PreviousStateSHA256) || !formulaPin(run.RunSHA256) || run.RunSHA256 != run.digest() {
		return nil, al.Reject(al.Conflict)
	}
	return &run, nil
}

type propertyWorkflowOptions struct {
	pack, packPin, operation, planPin, input string
	html                                     bool
}

func parsePropertyWorkflowImport(args []string) (propertyWorkflowOptions, error) {
	if len(args) != 12 || args[0] != "property-import" || args[1] != "--store" || !packWrapPath(args[2]) ||
		(args[3] != "--workflow" && args[3] != "--html-workflow") || !packWrapPath(args[4]) || !formulaPin(args[5]) ||
		args[6] != "--operation" || !al.ValidOperationKey(args[7]) ||
		args[8] != "--expect-plan" || !formulaPin(args[9]) ||
		args[10] != "--input" || !packWrapPath(args[11]) {
		return propertyWorkflowOptions{}, al.Reject(al.Invalid)
	}
	return propertyWorkflowOptions{pack: args[4], packPin: args[5], operation: args[7], planPin: args[9], input: args[11], html: args[3] == "--html-workflow"}, nil
}

type propertyWorkflowStep struct {
	id   string
	with al.Inputs
}

func propertyWorkflowRef(v any, ref string) bool {
	arg, ok := v.(al.Inputs)
	return ok && len(arg) == 1 && arg["ref"] == ref
}

func propertyWorkflowValue(v any) any {
	arg, ok := v.(al.Inputs)
	if !ok || len(arg) != 1 {
		return nil
	}
	return arg["value"]
}

func propertyWorkflowValidHeader(v any) bool {
	a, ok := v.([]any)
	if !ok || len(a) != len(propertyWorkflowColumns) {
		return false
	}
	seen := map[string]bool{}
	for _, x := range a {
		name, ok := x.(string)
		if !ok || propertyWorkflowColumns[name] == nil || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

type propertyWorkflowSignature struct {
	inputs al.Ports
	output al.Kind
}

func propertyWorkflowSteps(s al.Snapshot, p *al.Plan, inputs al.Ports,
	allow map[string]propertyWorkflowSignature,
) (map[string]propertyWorkflowStep, error) {
	if !maps.Equal(p.Inputs(), inputs) || !maps.Equal(p.Explain().Outputs, al.Ports{"report": al.Object}) {
		return nil, al.Reject(al.Conflict)
	}
	raw, err := al.Decode(p.Canonical())
	if err != nil {
		return nil, err
	}
	doc, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Conflict)
	}
	steps, ok := doc["steps"].([]any)
	if !ok || len(steps) != 4 {
		return nil, al.Reject(al.Denied)
	}
	byOp := map[string]propertyWorkflowStep{}
	for _, row := range steps {
		step, ok := row.(al.Inputs)
		if !ok || len(step) != 3 {
			// Controls and extra dependencies are outside either commit profile.
			return nil, al.Reject(al.Denied)
		}
		key, hasUse := step["use"].(string)
		id, hasID := step["id"].(string)
		with, hasWith := step["with"].(al.Inputs)
		if !hasUse || !hasID || !hasWith {
			return nil, al.Reject(al.Conflict)
		}
		desc, allowed := allow[key]
		a, found := s.Lookup(key)
		if !allowed || !found || a.Effect != al.Pure || len(a.Capabilities) != 0 {
			return nil, al.Reject(al.Denied)
		}
		if _, exists := byOp[key]; exists || len(with) != len(desc.inputs) || !maps.Equal(a.Inputs, desc.inputs) || a.Output != desc.output {
			return nil, al.Reject(al.Conflict)
		}
		byOp[key] = propertyWorkflowStep{id: id, with: with}
	}
	scan, reducer := byOp[propertyWorkflowScan], byOp[propertyRegistryAtom]
	outputs, ok := doc["outputs"].(al.Inputs)
	if !ok || len(outputs) != 1 || !propertyWorkflowRef(outputs["report"], "steps."+reducer.id) ||
		!propertyWorkflowRef(reducer.with["previous"], "inputs.previous") ||
		!propertyWorkflowRef(reducer.with["scan"], "steps."+scan.id) {
		return nil, al.Reject(al.Conflict)
	}
	return byOp, nil
}

func propertyWorkflowScanSignature() propertyWorkflowSignature {
	return propertyWorkflowSignature{al.Ports{
		"rows": al.Records, "source": al.String, "scope": al.String, "captured_at": al.Int, "complete": al.Bool,
	}, al.Object}
}

func propertyWorkflowReducerSignature() propertyWorkflowSignature {
	return propertyWorkflowSignature{al.Ports{"previous": al.Object, "scan": al.Object}, al.Object}
}

// The v1 CSV profile binds source/scope/coverage from the typed request.
func sealPropertyWorkflow(s al.Snapshot, p *al.Plan) error {
	byOp, err := propertyWorkflowSteps(s, p, al.Ports{
		"csv": al.String, "previous": al.Object, "source": al.String, "scope": al.String,
		"captured_at": al.Int, "complete": al.Bool,
	}, map[string]propertyWorkflowSignature{
		propertyWorkflowHeader: {al.Ports{"text": al.String, "columns": al.Array}, al.String},
		propertyWorkflowTyped:  {al.Ports{"text": al.String, "schema": al.Object}, al.Records},
		propertyWorkflowScan:   propertyWorkflowScanSignature(),
		propertyRegistryAtom:   propertyWorkflowReducerSignature(),
	})
	if err != nil {
		return err
	}
	header, typed, scan := byOp[propertyWorkflowHeader], byOp[propertyWorkflowTyped], byOp[propertyWorkflowScan]
	if !propertyWorkflowRef(header.with["text"], "inputs.csv") ||
		!propertyWorkflowValidHeader(propertyWorkflowValue(header.with["columns"])) ||
		!propertyWorkflowRef(typed.with["text"], "steps."+header.id) ||
		!reflect.DeepEqual(propertyWorkflowValue(typed.with["schema"]), propertyWorkflowColumns) ||
		!propertyWorkflowRef(scan.with["rows"], "steps."+typed.id) ||
		!propertyWorkflowRef(scan.with["source"], "inputs.source") ||
		!propertyWorkflowRef(scan.with["scope"], "inputs.scope") ||
		!propertyWorkflowRef(scan.with["captured_at"], "inputs.captured_at") ||
		!propertyWorkflowRef(scan.with["complete"], "inputs.complete") {
		return al.Reject(al.Conflict)
	}
	return nil
}

type propertyHTMLWorkflowProfile struct {
	source, scope string
	pricing       propertyWorkflowHTMLPricing
}

var propertyHTMLWorkflowSource = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)

func propertyHTMLWorkflowScope(s string) bool {
	return propertyRegistryLabel(s, 256) && s == strings.TrimSpace(s) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) < 0
}

func propertyHTMLWorkflowFields(card string, fields []any) error {
	if err := webdata.ValidateHTMLCardLayout(card, fields); err != nil {
		return err
	}
	if len(fields) < 4 || len(fields) > 6 {
		return al.Reject(al.Conflict)
	}
	must := map[string]bool{"external_id": true, "title": true, "price_decimal": true, "status": true}
	seen := map[string]bool{}
	for _, raw := range fields {
		field := raw.(al.Inputs) // validated by the same layout parser used by the atom
		name := field["name"].(string)
		if field["required"] != must[name] || (!must[name] && name != "photo_ref" && name != "listing_ref") {
			return al.Reject(al.Conflict)
		}
		seen[name] = true
	}
	for name := range must {
		if !seen[name] {
			return al.Reject(al.Conflict)
		}
	}
	return nil
}

// The HTML commit profile admits the exact partial plan produced by
// listing-html-profile, without tying author-owned step IDs to one example.
func sealPropertyHTMLWorkflow(s al.Snapshot, p *al.Plan) (propertyHTMLWorkflowProfile, error) {
	var empty propertyHTMLWorkflowProfile
	byOp, err := propertyWorkflowSteps(s, p, al.Ports{"html": al.String, "previous": al.Object, "captured_at": al.Int},
		map[string]propertyWorkflowSignature{
			propertyWorkflowCards:     {al.Ports{"html": al.String, "card_selector": al.String, "fields": al.Records}, al.Records},
			propertyWorkflowCardsRows: {al.Ports{"cards": al.Records, "currency": al.String, "minor_digits": al.Int}, al.Records},
			propertyWorkflowScan:      propertyWorkflowScanSignature(),
			propertyRegistryAtom:      propertyWorkflowReducerSignature(),
		})
	if err != nil {
		return empty, err
	}
	cards, rows, scan := byOp[propertyWorkflowCards], byOp[propertyWorkflowCardsRows], byOp[propertyWorkflowScan]
	source, sourceOK := propertyWorkflowValue(scan.with["source"]).(string)
	scope, scopeOK := propertyWorkflowValue(scan.with["scope"]).(string)
	currency, currencyOK := propertyWorkflowValue(rows.with["currency"]).(string)
	digits, digitsOK := propertyWorkflowValue(rows.with["minor_digits"]).(int64)
	selector, selectorOK := propertyWorkflowValue(cards.with["card_selector"]).(string)
	fields, fieldsOK := propertyWorkflowValue(cards.with["fields"]).([]any)
	pricing := propertyWorkflowHTMLPricing{Currency: currency, MinorDigits: digits}
	if !sourceOK || !propertyHTMLWorkflowSource.MatchString(source) || !scopeOK || !propertyHTMLWorkflowScope(scope) ||
		!currencyOK || !digitsOK || !pricing.valid() || !selectorOK || !fieldsOK ||
		!propertyWorkflowRef(cards.with["html"], "inputs.html") ||
		!propertyWorkflowRef(rows.with["cards"], "steps."+cards.id) ||
		!propertyWorkflowRef(scan.with["rows"], "steps."+rows.id) ||
		!propertyWorkflowRef(scan.with["captured_at"], "inputs.captured_at") ||
		propertyWorkflowValue(scan.with["complete"]) != false {
		return empty, al.Reject(al.Conflict)
	}
	if err := propertyHTMLWorkflowFields(selector, fields); err != nil {
		return empty, err
	}
	return propertyHTMLWorkflowProfile{source: source, scope: scope, pricing: pricing}, nil
}

func loadPropertyWorkflow(ctx context.Context, s al.Snapshot, o propertyWorkflowOptions) (*al.Plan, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(o.pack, 1<<20)
	if err != nil {
		return nil, err
	}
	lib := packs.New(s)
	if err = lib.InstallPinned(raw, o.packPin); err != nil {
		return nil, err
	}
	plan, found := lib.Lookup(o.operation)
	if !found {
		return nil, al.Reject(al.Version)
	}
	if plan.Hash() != o.planPin {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return plan, nil
}

func propertyWorkflowInput(path string, html bool) (al.Inputs, string, error) {
	raw, err := readHubFile(path, propertyWorkflowInputBytes)
	if err != nil {
		return nil, "", err
	}
	v, err := al.Decode(raw)
	if err != nil {
		return nil, "", err
	}
	input, ok := v.(al.Inputs)
	if !ok {
		return nil, "", al.Reject(al.Invalid)
	}
	if html {
		source, hasHTML := input["html"].(string)
		_, hasAt := input["captured_at"].(int64)
		if len(input) != 2 || !hasHTML || !hasAt || source == "" {
			return nil, "", al.Reject(al.Invalid)
		}
		return input, appShadowSHA(raw), nil
	}
	if len(input) != 5 || !propertyRegistryLabel(input["source"], 128) || !propertyRegistryLabel(input["scope"], 256) {
		return nil, "", al.Reject(al.Invalid)
	}
	csv, csvOK := input["csv"].(string)
	_, atOK := input["captured_at"].(int64)
	_, completeOK := input["complete"].(bool)
	if !csvOK || !atOK || !completeOK {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(csv) > propertyRegistryScanBytes {
		return nil, "", al.Reject(al.Limit)
	}
	return input, appShadowSHA(raw), nil
}

func propertyHTMLWorkflowEventsAllowed(events []al.Inputs) bool {
	for _, event := range events {
		switch event["kind"] {
		case "new", "changed", "reappeared":
		default:
			return false
		}
	}
	return true
}

// A caller-supplied HTML page is not independent sales or coverage evidence.
func propertyHTMLWorkflowResult(previous, state al.Inputs, batch propertyRegistryBatch, pricing propertyWorkflowHTMLPricing) error {
	if batch.Complete || !propertyHTMLWorkflowEventsAllowed(batch.Events) {
		return al.Reject(al.Denied)
	}
	old := map[string]al.Inputs{}
	for _, raw := range previous["listings"].([]any) {
		row := raw.(al.Inputs)
		old[row["external_id"].(string)] = row
	}
	current := map[string]al.Inputs{}
	observations := 0
	for _, raw := range state["listings"].([]any) {
		row := raw.(al.Inputs)
		id := row["external_id"].(string)
		current[id] = row
		if row["status"] == "sold_confirmed" && !reflect.DeepEqual(old[id], row) {
			return al.Reject(al.Denied)
		}
		if row["status"] == "active" && row["last_seen"] == batch.CapturedAt {
			if row["price"].(al.Inputs)["currency"] != pricing.Currency {
				return al.Reject(al.Conflict)
			}
			observations++
		}
	}
	for id, original := range old {
		if original["status"] == "sold_confirmed" && !reflect.DeepEqual(current[id], original) {
			return al.Reject(al.Denied)
		}
	}
	if observations == 0 {
		// An empty extraction could mean a broken layout or a blocked page.
		// Do not publish a successful capture or consume its timestamp.
		return al.Reject(al.Unavailable)
	}
	return nil
}

func propertyWorkflowImport(ctx context.Context, s al.Snapshot, args []string) (propertyRegistryImportReport, error) {
	var empty propertyRegistryImportReport
	o, err := parsePropertyWorkflowImport(args)
	if err != nil {
		return empty, err
	}
	p, err := loadPropertyWorkflow(ctx, s, o)
	if err != nil {
		return empty, err
	}
	var htmlProfile propertyHTMLWorkflowProfile
	if o.html {
		htmlProfile, err = sealPropertyHTMLWorkflow(s, p)
	} else {
		err = sealPropertyWorkflow(s, p)
	}
	if err != nil {
		return empty, err
	}
	request, inputPin, err := propertyWorkflowInput(o.input, o.html)
	if err != nil {
		return empty, err
	}
	metadata := request
	if o.html {
		metadata = al.Inputs{"source": htmlProfile.source, "scope": htmlProfile.scope, "captured_at": request["captured_at"], "complete": false}
	}
	return propertyRegistryCommit(ctx, args[2], func(prior propertyRegistryRecord) (propertyRegistryRecord, propertyRegistryBatch, error) {
		var empty propertyRegistryRecord
		var noBatch propertyRegistryBatch
		if len(prior.History) >= propertyRegistryMaxImports {
			return empty, noBatch, al.Reject(al.Limit)
		}
		previous := prior.State
		if previous == nil {
			previous = al.Inputs{"source": metadata["source"], "scope": metadata["scope"], "captured_at": nil, "listings": []any{}}
		} else if previous["source"] != metadata["source"] || previous["scope"] != metadata["scope"] ||
			previous["captured_at"].(int64) >= metadata["captured_at"].(int64) {
			return empty, noBatch, al.Reject(al.Conflict)
		}
		if o.html {
			for _, batch := range prior.History {
				if batch.Run != nil && batch.Run.HTMLProfile != nil && *batch.Run.HTMLProfile != htmlProfile.pricing {
					return empty, noBatch, al.Reject(al.Conflict)
				}
			}
		}
		rawPrevious, err := json.Marshal(previous)
		if err != nil {
			return empty, noBatch, al.Reject(al.Conflict)
		}
		run := propertyWorkflowRun{Operation: o.operation, PackSHA256: o.packPin, PlanSHA256: p.Hash(),
			InputSHA256: inputPin, PreviousStateSHA256: appShadowSHA(rawPrevious)}
		if o.html {
			run.HTMLProfile = &htmlProfile.pricing
		}
		run.RunSHA256 = run.digest()

		// The single authored graph performs both normalization and
		// reconciliation. The host only validates and commits its report.
		in := maps.Clone(request)
		in["previous"] = previous
		result, err := p.Execute(ctx, in, al.Limits{Steps: 8, Bytes: 8 << 20, Timeout: 5 * time.Second})
		if err != nil {
			return empty, noBatch, err
		}
		if len(result) != 1 {
			return empty, noBatch, al.Reject(al.Conflict)
		}
		next, batch, err := propertyRegistryApplyResult(prior, metadata, result["report"], &run)
		if err != nil {
			return empty, noBatch, err
		}
		if o.html {
			if err := propertyHTMLWorkflowResult(previous, next.State, batch, htmlProfile.pricing); err != nil {
				return empty, noBatch, err
			}
		}
		return next, batch, nil
	})
}
