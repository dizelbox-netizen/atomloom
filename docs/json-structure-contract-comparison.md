# Compare reviewed JSON structural contracts

`json.compare_structure_contracts(before: object, after: object) -> object`
compares the accepted value sets of two object-root rules in AtomLoom's existing
`json.validate_structure` dialect. Its only fields are `before_in_after`
and `after_in_before` (Booleans). Both true means equivalent value sets.

For example, adding an optional string field to an open object narrows that
contract: the old contract would also have accepted a number at the same
key. Making an existing field required narrows it as well. Array item rules
apply independently to all items.

Every admitted rule is inhabited: scalars have a representative, arrays can
be empty, and an object can be constructed from witnesses for its required
fields alone. Thus a missing required field, a forbidden optional key, or a
child-domain counterexample can always be witnessed; a violating array item
witness can be put in a singleton. Open objects also allow a fresh key outside
both finite declarations. No counterexample contents are emitted.

Both schema inputs must satisfy existing compiler caps and the JSONL Unicode
guard (invalid UTF-8 and U+FFFD refuse, including repaired surrogate escapes).
Errors and cancellation refuse the whole report. This compares the abstract
dialect rules, not transport or diagnostic size limits, external JSON Schema,
data quality, API deployment, or operational backward compatibility. It reads
no instances and performs no network or other effects.
