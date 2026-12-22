# Audit two-sided reconciliation hypotheses with blind paired tests

This is a local, synthetic review example for `audit-draft-relations`. It tests three metamorphic properties of a candidate's declared `remaining:int64`: reordering records and changing irrelevant fields preserve the result; inserting one new unmatched record on the right increases it by one. The fourth family is a deliberate missing-key input that is structurally a records input but incomplete for key-based hypotheses. A property pass neither proves correct counts nor authorizes promotion, deployment, or merging.

Run the checker with just the path to the already built trusted stock binary:

```sh
python3 -I -B examples/draft-relations-reconciliation/check.py /absolute/path/to/atomloom
```

All reviewed fixtures are beside the script:

- `contract.json` and `roster.json`: exact bytes from the frozen candidate-side package. The roster pins exact candidate plans and the contract. No candidate runs or calls a provider outside the stock evaluator.
- `policy.json`, `blind.json`, `oracle.json`: independently authored synthetic policy, ordered case pairs and handwritten reference counts. The neutral release replacement is a synthetic regression suite authored after the candidate roster was known, not new blinded evidence. No real records, user data or feeds are included.
- `check.py`: verifies every frozen fixture digest, exact closed report shape and statuses, repeatability, redaction, and the absence of ranking. A derivative excluding the incomplete pair checks counters only (not fresh evidence). Temporary invalid fixtures cover duplicate normalized pairs, reverse/reused sides, bad input shape and exact-byte pin mismatches; no malformed request may emit a result.

Saying a result is comparable means a common evaluation workload completed, not that candidates are equivalent, accurate or ready to use. Native counts are not timings. The output carries only ordinal statuses and aggregate counts, never the blind inputs or raw results. This example does not select a winner or modify a candidate.
