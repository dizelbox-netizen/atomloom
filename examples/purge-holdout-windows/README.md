# Purge candidates whose supplied windows overlap holdout

Three visible pure steps exclude complete fictional candidate observations
whose declared information windows intersect any declared holdout window,
then expose the kept and excluded rows. Run either
`atomloom run-text flow.loom --input input.json` or
`atomloom run flow.loom.json --input input.json`.

Touching half-open endpoints are not overlaps. The duplicate candidate
is retained as a separate exclusion, and duplicate holdout windows count
as separate hits. Candidate ordinal and first holdout ordinal are
zero-based positions in the original arrays; the first holdout means
first in input order, not earliest timestamp. Extra candidate fields
are preserved as decoded JSON values, not raw source bytes or lexical spellings. The example uses both signed int64 endpoints.

This is a deterministic purge of caller-supplied windows, not automatic
validation of a backtest, proof of absence of look-ahead/leakage, an
embargo policy, or evidence that any strategy is profitable.
