package kirovhouses

import (
	"context"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const prepareKey = "kirov.prepare_registry@1.0.0"

const prepareFormula = `loom 1;
formula prepare_registry;
input reconciled: object;
input report: object;
input previous: records;
input previous_history: object;
input previous_at: int64;
input now: int64;

# История берётся только из ранее сохранённых и нынешних наблюдений.
let observed = object.get_records@1.0.0(object = $inputs.reconciled, field = "observed");
let seeded = history.seed_int_points@1.0.0(history = $inputs.previous_history, rows = $inputs.previous, key = "id", value = "price_rub", point_value = "price_rub", at = $inputs.previous_at, capacity = 24);
let prices = history.append_int_changes@1.0.0(history = $steps.seeded, rows = $steps.observed, key = "id", value = "price_rub", point_value = "price_rub", at = $inputs.now, capacity = 24);
let observation = object.set_records@1.0.0(object = $inputs.report, field = "rows", value = $steps.observed);
let retained = object.remove@1.0.0(object = $inputs.reconciled, fields = ["observed"]);
let scoped = object.set_string@1.0.0(object = $steps.retained, field = "scope", value = "m2bomber-yuryansky-houses-kirov-outline-v1");
let timed = object.set_int64@1.0.0(object = $steps.scoped, field = "saved_at", value = $inputs.now);
let enriched = object.set_object@1.0.0(object = $steps.timed, field = "observation", value = $steps.observation);
let snapshot = object.set_object@1.0.0(object = $steps.enriched, field = "price_history", value = $steps.prices);
output document = $steps.snapshot;
`

func compilePreparation(source string) (*al.Plan, error) {
	want, e := textdsl.Parse([]byte(prepareFormula))
	if e != nil {
		return nil, e
	}
	f, e := textdsl.Parse([]byte(source))
	if e != nil {
		return nil, e
	}
	if f.Name != want.Name || !reflect.DeepEqual(f.Inputs, want.Inputs) {
		return nil, al.Reject(al.Invalid)
	}
	p, e := al.Compile(std.Registry().Snapshot(), f)
	if e != nil {
		return nil, e
	}
	out := p.Explain().Outputs
	if len(out) != 1 || out["document"] != al.Object {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}

func preparationSource(source string) (string, error) {
	if !textdsl.IsBundle([]byte(source)) {
		return prepareFormula, nil
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return "", e
	}
	for _, d := range b.Declarations {
		if d.Key == prepareKey {
			return source[d.Start:d.End], nil
		}
	}
	return prepareFormula, nil
}

func prepareRegistry(ctx context.Context, source string, reconciled, report, previous al.Inputs, now int64) (al.Inputs, error) {
	p, e := compilePreparation(source)
	if e != nil {
		return nil, e
	}
	history, e := readPriceHistory(previous["price_history"])
	if e != nil {
		return nil, e
	}
	old := []any{}
	if rows, ok := previous["listings"].([]any); ok {
		old = rows
	}
	saved, _ := previous["saved_at"].(int64)
	result, e := p.Execute(ctx, al.Inputs{"reconciled": reconciled, "report": report, "previous": old, "previous_history": history, "previous_at": saved, "now": now},
		al.Limits{Bytes: 8 << 20})
	if e != nil {
		return nil, e
	}
	doc := result["document"].(al.Inputs)
	if e = validatePrepared(doc, reconciled, now); e != nil {
		return nil, e
	}
	return doc, nil
}

func validatePrepared(doc, reconciled al.Inputs, now int64) error {
	observation, ok := doc["observation"].(al.Inputs)
	if !ok || doc["scope"] != scope || doc["saved_at"] != now || !reflect.DeepEqual(doc["listings"], reconciled["listings"]) ||
		!reflect.DeepEqual(doc["changes"], reconciled["changes"]) || !reflect.DeepEqual(doc["groups"], reconciled["groups"]) ||
		!reflect.DeepEqual(observation["rows"], reconciled["observed"]) {
		return al.Reject(al.Invalid)
	}
	if _, e := readPriceHistory(doc["price_history"]); e != nil {
		return e
	}
	return nil
}
