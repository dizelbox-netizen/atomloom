# Provider field pre-admission review
Import `workspace.json` in Studio to inspect and edit the single formula and
run the **synthetic** sample, or use a pinned local binary:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 -B check.py /path/to/atomloom --expected-cli-sha256 SHA256
```

Input rows are caller-supplied identity keys and source labels with optional
nullable integer `price_minor` and string `status`. Price is in a common
caller-supplied minor unit, not a currency conversion. Field priorities are
two explicit rules, in price_minor/status order, kinds int64/string,
per-field ordered source labels and null policy skip/prefer. Invalid outer
policy or unsupported surviving key/source/value causes whole refusal.
Input and output are bounded by underlying atoms. No actual source access.

Unlike a raw resolver or two-snapshot comparison, this formula:
1. Quarantines invalid row shapes with original input ordinal and issue codes.
2. Detects same key/source collisions among shape-valid rows, quarantines all
   copies, and preserves the remaining source observations. Collision ordinals
   refer to the shape-valid sequence, not the raw input.
3. Resolves remaining fields by explicit caller priorities, keeping source,
   state, eligible count and disagreement evidence. A quarantined row does
   not contribute, and a selected candidate is not a trusted fact.
4. Exposes missing, null, conflicting, out-of-range selected prices (outside
   1..10^12) and empty selected statuses in separate review arrays. It does
   not classify words such as “reported-removed” as true removal.
5. Derives a review flag from counts and absence of valid rows; flags may
   overlap. No record is automatically admitted or written. An unflagged
   result only means no discrepancy detected by this exact policy and data.

The fixture intentionally includes conflicts, invalid rows, duplicate source
reports, unknown fields, empty and null values. Priority order is not proof
of identity, accuracy, availability, sale, source authority or provenance
outside the saved records.
