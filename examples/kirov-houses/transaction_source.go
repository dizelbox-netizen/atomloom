package kirovhouses

// The coordinator is authored, while the Go adapter only binds the
// instances that grant permission, reconcile measurements, and enforce
// the registry lock and write target.
const transactionKey = "kirov.refresh_transaction@1.0.0"
const reconciliationKey = "kirov.reconcile_registry@1.0.0"

const transactionFormula = `loom 1;
formula refresh_transaction;
input timestamp: int64;
input polygon: array;

let old = kirov.read_registry@1.0.0();
let prior = object.get_object@1.0.0(object = $steps.old, field = "snapshot");
let old_rows = object.get_records@1.0.0(object = $steps.prior, field = "listings");
let old_history = object.get_object@1.0.0(object = $steps.prior, field = "price_history");
let old_at = object.get_int64@1.0.0(object = $steps.prior, field = "saved_at");
let can_scan = logic.has@1.0.0(object = $steps.old, field = "snapshot");
assert scan when $steps.can_scan then kirov.parallel_sources@1.0.0();
let report = kirov.certify_observation@1.0.0(report = $steps.scan);
let candidates = object.get_records@1.0.0(object = $steps.report, field = "rows");
let compared = kirov.reconcile_registry@1.0.0(candidates = $steps.candidates, previous = $steps.old_rows, polygon = $inputs.polygon);
let observed = object.get_records@1.0.0(object = $steps.compared, field = "observed");
let measured = kirov.observation_counts@1.0.0(report = $steps.report, observed = $steps.observed);
let prepared = kirov.prepare_registry@1.0.0(reconciled = $steps.compared, report = $steps.measured, previous = $steps.old_rows, previous_history = $steps.old_history, previous_at = $steps.old_at, now = $inputs.timestamp);
let draft = object.get_object@1.0.0(object = $steps.prepared, field = "document");
let document = kirov.approve_snapshot@1.0.0(document = $steps.draft, reconciled = $steps.compared, timestamp = $inputs.timestamp);
let publication = kirov.publish_registry@1.0.0(document = $steps.document);
output document = $steps.document;
output publication = $steps.publication;
`
