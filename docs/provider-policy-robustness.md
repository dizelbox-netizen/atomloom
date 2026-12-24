# Saved provider priority and outage evidence
Four pure records atoms use explicit declared keys (0–128 distinct literal
strings), rows (0–512 closed {key,source,values} unique key/source tuples)
and ordered field rules (1–16 closed {field,kind,null_policy,sources}).
Kind exact string, int64 or bool; null policy skip/prefer; each source list
has 1–16 unique labels in priority order. A field value must be declared
and the provider must be allowed for that field. Missing, null and values
false, 0 and empty string remain distinct. Unknown keys/sources/fields,
duplicate rows/rules/labels, malformed types and caps refuse wholly.
Keys ≤256 UTF-8 bytes, names ≤128, string values ≤4096; U+FFFD refused.
Input/output limited to 1 MiB, 4096 output rows, base work ≤32768
declared key×rule-source cells, scenario/witness work separately bounded.
Order keys, fields, union source roster by byte lexical order and
per-rule candidates by supplied priority. Cancellation checked throughout.

- **records.project_source_field_fallback_paths**: per key/field,
  baseline {state,source,value} and candidates ordered by source
  priority, each {source,reason,value,rank} (zero-based rank).
  Reasons unsupplied_row, missing_field, skipped_null, eligible_null,
  eligible_value; ineligible value null. Baseline missing means no eligible
  value, not absence outside the saved input.
- **records.audit_source_failure_policy_scenarios**: additional closed
  scenarios records 1–16, each {id,excluded_sources} with distinct
  nonempty id, unique known sources (empty/all allowed). Per scenario
  input order then key/field, baseline and after choice, value_or_state_changed,
  provenance_changed, after eligible_count. Simulates explicit exclusion,
  not observed outage, automatic policy selection or reliability estimates.
- **records.audit_resolved_tuple_source_witnesses**: per key selected_fields,
  complete, matching_sources, source_witnesses (per union source matching,
  mismatching, unavailable field arrays), jointly_witnessed. A tuple
  witness must supply all selected field values under the actual field rules.
  It does not establish source truth, entity identity, existence or availability.
- **records.group_source_field_admissibility_counts_int**: per field/source
  counts of unsupplied_row, missing_field, skipped_null, eligible_null,
  eligible_value across declared keys; selected_count, same_as_selected_count,
  different_from_selected_count. The five reason counts partition keys;
  comparison counts partition eligible values only. No inferred missingness
  mechanism, trust score or automatic exclusion.

See [the synthetic checker and formula example](../examples/data-transform-wave48/README.md).
