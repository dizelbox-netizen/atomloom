# Budgeted Lab portable JSON bundle draft

The native Budgeted Scored Experiment profile accepts either an existing
flat JSON formula or a self-contained portable JSON bundle. Both candidate
and scorer may use a bundle. This is not a new generic script executor: only
the supplied native snapshot's explicitly allowed pure no-capability
operations, versioned local definitions in the supplied bundle and existing
native control operators are resolved. No paths, network, registry imports,
host permissions, external orders or effects are added. The ordinary legacy
draft/scored/experiment profiles retain their prior document policy.

Each document remains bounded by MaxDraftBytes, with up to 24 supplied
definitions, at most 256 steps per formula and 1024 total including entry
and definition roots. Every supplied definition, reachable or not, is
parsed, checked against the explicit native allowlist/local definitions,
compiled and required pure, including control alternatives. Names cannot
shadow an established operation. The entry must match exact typed candidate
ports; scorer is Object actual + Object expected -> Int score and the
independent semantic plan pin. No raw textual DSL is accepted by this gate.
JSON numbers remain signed exact integers; duplicate properties or malformed
bundle scalar Unicode refuse. Existing flat parser/plan format is retained.

On selection the winner and scorer are frozen as canonical PortableJSON.
For flat plans this byte representation is exactly the old canonical entry.
For bundles, all reachable resolved definitions travel with the plan,
including alternatives. Supplied but unreachable definitions were validated
and do not travel as executable artifact contents. Frozen reopen recompiles
both documents under the same gates, requires exact canonical portable
bytes and exact winner/scorer plan identity. Native resource counters,
per-case bounds, predeclared scores/floors/ceilings, tie abstention and
separate holdout pins remain unchanged. A caller-provided digest is not a
proof of provenance or independence.

Studio project import validates the same structural format; explicit
Inspect uses exactly the candidate/scorer compile-only gates and renders the
native graph. No automatic execution or new dataset source is introduced.
Selection consumes only the validation split; the existing independent
freeze/plan/scorer/holdout pin gate precedes holdout resolution. The current
registry is still the existing bounded in-memory project registry, not
durable storage or actual user dataset import. Native and browser acceptance
are required before deployment.

Synthetic source tests exercise a local SCAN/FOLD reducer and nested scoring
formula, independent input groups/temporal validation and holdout, exact
array/total output, frozen canonical re-open, wrong pins and unreachable
unlisted/read/unknown/shadow/alternative/over-cap/duplicate/invalid cases.
Flat legacy artifact documents are checked against exact canonical bytes.
Studio synthetic maintenance fixtures are wrapped in local definitions,
explicitly inspected, selected and separately verified, with zero holdout
reader calls before an admitted Verify; no actual user data.
