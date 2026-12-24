# Provider field admission review
See [editable Workspace, input and independent checker](../examples/provider-field-admission-review/README.md).
This pure laboratory implements a data-quality boundary before candidate
reconciliation: closed schema partition, collision witness and full duplicate
quarantine, explicit per-field provider order and null preference, flattened
candidate provenance, missingness/disagreement and selected-value policy
reviews. It returns 21 structured outputs, not a hidden script. No external
data acquisition or registry mutation occurs.

The selected prices and statuses are evidence from named providers chosen
under caller policy; the workflow neither verifies actual identity nor
asserts existence, sale, availability or source accuracy. Invalid shapes
are recorded; illegal surviving source/policy inputs refuse wholly. The
default result is a manual-review report, with exact expected JSON, plus
24 independent exact fixture cases and 9 whole refusal cases in both DSL
forms. The checker compares compiled portable structure and full outputs.
