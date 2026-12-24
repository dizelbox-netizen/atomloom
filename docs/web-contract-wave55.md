# Saved web contract and structured change atoms

These pure operations manipulate caller-supplied saved JSON documents, symbolic
decoded route tables, and byte fragments. They do not send HTTP requests,
discover real routes, dispatch handlers, authorize requests, fetch credentials,
prove URL safety, or perform external changes. An editable lab can reason about
an application contract before the caller decides whether to act.

## Exact integer JSON changes

All document/patch inputs are strings containing one saved JSON value, decoded
using AtomLoom's existing strict integer JSON decoder: signed int64 numerals
only, no fractional/exponent numbers, duplicate decoded object keys refused.
Raw UTF-8 must be valid; comparisons use decoded JSON values (including the
decoder's Unicode handling), not original lexemes, whitespace, escapes or
object order. Input and intermediate canonical JSON values are separately
bounded to 128 KiB, ≤8192 value nodes, depth ≤32, member-key bytes ≤1024.
Result text is deterministic compact Go JSON encoding, not a claim of a
cross-platform signing canonicalization. Context cancellation and malformed
or oversized data cause whole-operation refusal; no partial document escapes.

- **`json.apply_saved_merge_patch(document:string, patch:string) -> object`**:
  integer JSON Merge Patch-style semantics. A nonobject patch replaces the
  entire root or nested value (arrays replaced as units); an object patch
  merges recursively into a target object or an empty object if target was
  nonobject. Null member values delete keys, including absent keys as no-op.
  Returns `{document,document_json}` with arbitrary decoded JSON nested in
  object wrapper and deterministic serialized text. No actual PATCH request.
- **`json.build_representable_merge_patch(before:string, after:string) -> object`**:
  synthesizes an exact representable merge patch using the same contract.
  For object targets omit unchanged keys, delete removed keys, recursively
  patch changed members. A desired null object member cannot be newly added
  or changed from a non-null value via this merge dialect; unchanged existing
  null can remain, and null within a whole replacement array or at the root
  is representable. If impossible, return
  `{representable:false,patch:null,patch_json:null,unrepresentable_paths}`
  with exact escaped pointer paths to the obstructing desired members in
  depth-first sorted-key order. Otherwise `representable:true`,
  decoded `patch`, serialized `patch_json`, empty paths. A valid root-null
  patch is distinguished by `representable:true,patch_json:"null"`. The
  synthesized patch is reapplied and its decoded output checked for exact
  equality before reporting success. Does not claim a globally smallest
  lexical patch.
- **`json.apply_ordered_saved_patch(document:string, patch:string) -> object`**:
  applies a closed, ordered list of ≤128 operations in the supported
  integer JSON Patch-style subset. Every operation has `op,path`; add,
  replace, test additionally require exactly `value`; copy/move exactly
  `from`; remove has no other fields. Pointers use the existing bounded
  JSON Pointer escape grammar (root empty string, `~0`/ `~1`, up to 4096
  bytes, 64 segments), no URI fragments. Parent must exist and be object or
  array. Array indices are canonical decimal ordinals (no leading zeros);
  add inserts at index≤length or appends with `-`, while other array
  operations need an existing index. Object keys such as `-` are literal.
  Replace/remove require existing targets; add may overwrite an object
  member. Root add/replace permitted, root remove refused because no JSON
  document would remain. Copy uses a detached deep clone. Move requires a
  valid source, same decoded path is no-op, proper descendant destination
  refused; remove source first, then resolve destination on the resulting
  document so array indices follow actual sequence order. A move from root
  to descendant is refused, a valid child move to root is allowed.
  Test compares exact typed decoded values (Boolean unequal to integer);
  failed test raises conflict and refuses the entire operation. Returns
  `{document,document_json,operation_count}`; count includes valid no-op
  and test operations. No partial result on failure.
- **`json.invert_ordered_saved_patch(document:string, patch:string) -> object`**:
  runs the same accepted sequence on the supplied actual base and generates
  precise undo primitives in reverse order, retrieving old values only
  from supplied base/intermediate data. Array append records the resolved
  numeric ordinal; overwritten object member is restored, new member removed,
  deletion inverted by insertion, and move inverted by the two reversed
  primitive edits. Test/no-op generates no inverse edit. Root replacement
  uses a whole-root replacement only when a root mutation actually occurred.
  Result includes all apply fields plus `inverse` operation array and
  `inverse_json` string. Inverse must itself fit ≤128 operations and the
  same bounded JSON and pointer constraints (including resolved append
  ordinal length); oversized or nonrepresentable receipts refuse rather
  than truncate. A forward append can succeed while inverse generation
  refuses if its resolved numeric path exceeds 4096 bytes. Combined apply/inverse reply ≤512 KiB encoded, and inverse
  is intended for exactly the returned changed document, not arbitrary
  externally modified data. It does not authenticate the base or check an
  external object's current version.

These contracts are deliberately narrower than general RFC JSON Patch/Merge
Patch implementation: integer JSON only, closed operation members, bounded
depth and size, root remove excluded, no external content or mutable server.

## Symbolic route table

All route operations consume `routes:records`, ≤12 closed records in caller
order `{id,method,segments,tail,priority}`. Distinct IDs, methods literal
uppercase ASCII A–Z, 1–16 chars (GET and HEAD distinct, no implicit aliases).
`segments` array ≤8, each literal string or closed
`{name,values}` parameter, distinct parameter names per route, ≤8 distinct
enumerated values; empty values array matches any valid segment.
`tail:bool` permits zero or more remaining valid segments after prefix,
otherwise exact length. `priority:int64` caller-provided ranking. Valid
segment/name/ID is 1–64 ASCII unreserved characters [A-Za-z0-9._~-], excluding
dot and dot-dot. These are already decoded segment values; no percent
decoding, slash, origin, port, query, path normalization, regex or URL parsing.

- **`api.audit_route_table_intersections(routes) -> records`**: each
  same-method unordered pair in input order produces
  `{left,right,method,overlap,witness,left_subset_of_right,right_subset_of_left}`.
  Relations are exact over the declared finite-prefix/optional-tail language,
  not sampled routes. Witness is shortest length, per-position smallest
  allowed listed value or "0" when both unrestricted; null when disjoint.
  [] denotes a root path. Cross-method pairs omitted, priorities irrelevant.
- **`api.dispatch_decoded_route_table(routes,method:string,segments:array) -> object`**:
  saved path ≤32 already-decoded valid segments (root []). Returns all
  matching records in caller table order `{id,priority,captures,tail}`;
  captures explicit named parameters, tail remaining array (empty allowed).
  `top_priority_ids` lists greatest-priority matching IDs, `winner` unique
  ID or null when absent/tied, `ambiguous` true on top tie. Never silently
  assigns priority or dispatches a real request. No authorization.
- **`api.synthesize_exclusive_route_paths(routes) -> records`**: for each
  route in caller order, `{id,method,exclusive,segments}` shortest-length
  path accepted by target but no other same-method rule, or null if none.
  Exact finite symbolic search partitions each unrestricted position into
  listed competitor literals/enum values plus one fresh valid segment
  ("~0","~1",… first unlisted). Candidate values sorted lexicographically
  within these representatives; not a claim of globally lex-smallest string
  in the full alphabet. For a tail, consider lengths up to maximum same-method
  declared prefix+1; beyond that all remaining candidates have no additional
  constrained position, so no new exclusivity can arise. Dynamic memoization
  of failed position/surviving competitor masks; max 2,000,000 candidate
  transitions across the entire operation, exceeding limit refuses all
  results. Numeric priorities intentionally ignored: this is exclusive
  language coverage, not priority-selected reachability.
  Empty route table returns empty records for pair/exclusive, no matches
  for dispatch.

## Saved byte fragments

**`http.reassemble_saved_byte_fragments(total_bytes:int64,fragments:records)
 -> object`**: total 0–262144 bytes; ≤256 closed `{offset,data_base64}`
 records with nonnegative absolute offset, nonempty canonical padded standard
 Base64 (strict decode and exact re-encode), each entirely within declared
 total, aggregate decoded ≤1 MiB. No range request made, no entity identity
 or real content integrity verification, caller must supply fragments from
 intended single saved byte representation.
 Exact covered bytes include conflicting cells; any disagreeing byte across
 overlap marks that cell conflicted permanently, independent of fragment
 order. Outputs `{complete,total_bytes,covered_bytes,missing_ranges,
 conflict_ranges,data_base64}`. Missing and conflict ranges are maximal
 half-open integer `{start,end}` runs sorted by start; combined ≤4096 runs
 or whole refusal, no truncation. Only full coverage with zero disagreement
 yields complete true and canonical reconstructed Base64; otherwise null.
 Empty total with no fragments yields complete true and empty data string.
 Byte fragments are intended caller data, not an extraction from external
 media.

The independent checker enumerates 81 small merge-patch representability
source/target pairs against a finite candidate set and exercises every pair
through the matching native CLI in both DSL forms; it also checks the
maximum fragment aggregate/range count and route priority/long-tail
witness boundaries. These are finite synthetic fixtures, not general RFC
conformance or a real API test.

See [editable saved web contract lab](../examples/web-contract-wave55/README.md)
for a composed schema change, reversible ordered patch, route-table collision
and exclusive-path evidence, and full overlapping fragment reconstruction.
