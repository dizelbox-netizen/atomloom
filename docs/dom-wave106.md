# Saved structured DOM extraction-quality diagnostics

Eleven pure reusable operations for inspecting caller-supplied structured
DOM, extracted field occurrences, saved pagination links, image descriptors,
header paths and text runs. No parser replacement, site-specific extractor,
browser, network, URL request, download, credential, hidden interaction or
anti-bot behavior. The existing catalog already has HTML selectors,
card_fields, selector contracts, link extraction, srcset parsing, table
grids/header keys, JSON-LD and microdata. These operations add transparent
post-extraction evidence and structural algorithms, not a claim that an
arbitrary website has been successfully parsed.

## Common structured DOM contract

Nodes (1..128) are exactly {parent,tag,attributes,text}. Ordinal is array
index. Root ordinal0 has parent−1; every other parent is an earlier node.
This guarantees one acyclic rooted tree. Sibling order is array-index
order; full pre-order is not required. Tag is lowercase ASCII beginning
a..z, later lowercase/digits/hyphen. Attribute names use the same
characters plus underscore, colon and dot (including at first position);
these are the tool's explicit label grammar, not HTML validity rules.
Names≤128 bytes; attributes object≤32 string fields, values≤2048 bytes,
own node text≤4096 bytes. DOM encoded cap64KiB. Strings valid UTF-8,
excluding U+FFFD. No implicit entity decoding, layout, hidden/visible
interpretation, CSS engine, styles, DOM mutation or browser-equivalent
semantics.

- **bind_saved_dom_fields_to_nearest_owner**: distinct owner node ordinals,
  at most128 candidate rows {node,field,value}. Field nonempty≤128 bytes;
  value arbitrary normalized JSON≤2048 bytes. For each candidate find
  nearest selected ancestor **including itself**; return candidate ordinal,
  node, field, value, owner and edge distance, null when unowned. Candidate
  order and duplicate occurrences preserved. This prevents outer selected
  cards from also claiming inner-card fields; no selector is guessed.
- **group_repeated_sibling_subtree_shapes**: complete ordered subtree shape
  tag(childshape...) for each node, ignoring attributes and text; group
  same-shape siblings under each parent, emit groups with at least2.
  Parent ascending, canonical shape lexical, roots ascending. These are
  exact structural repetitions, not inferred semantic cards.
- **minimum_labeled_dom_predicate_conjunction**: nonempty positive and
  disjoint possibly empty negative node ordinal sets. ≤12 distinct
  supplied predicates {kind,name,value}; tag uses tag name and empty
  value, attribute_present uses attribute name and empty value,
  attribute_equals uses exact name/value (including empty). Finds smallest
  conjunction covering all positive and no negative labels, ties ascending
  numeric predicate bitmask (bit0 first supplied predicate). Empty
  conjunction allowed. Returns supplied predicate ordinals and all matching
  node ordinals, or null if none. Unlabeled nodes are not validation
  negatives; no generated CSS, training/generalization or reliability claim.
- **build_unique_anchor_relative_dom_address**: target ordinal and caller
  anchor attribute name. Nearest ancestor including self with a nonempty
  value unique over this entire tree is anchor; if none use root with
  null value. Relative steps {tag,same_tag_index} zero-based among all
  same-tag siblings. Returns structured address, not executable CSS/XPath
  and not a future stability claim.
- **audit_stable_identity_dom_changes**: before/after trees and identity
  attribute. Every node in each requires nonempty unique exact identity;
  duplicate identity conflicts. Align declared IDs (no inference), report
  added/removed sorted IDs and changed common nodes with before/after
  parent identity or null, tag/own-text change flags and changed attribute
  names including add/remove/empty changes. Sibling inversions only for
  pairs of common nodes sharing the same unchanged parent identity in both
  trees; output first/second sorted ID pair when relative order flips.
  Pure insertion/removal does not produce an inversion of retained siblings.
  No automatic patch or semantic change interpretation.

## Field extraction audit

**audit_owned_field_cardinality_and_uniqueness** accepts the exact binding
rows returned by nearest-owner operation (≤128), explicit distinct owner
ordinals0..127, and 1..32 rules {field,min,max,unique_across_owners} with
distinct names, 0≤min≤max≤128. Candidate IDs distinct0..127, node and
distance ordinals bounded; owner null requires distance null, otherwise
declared owner and nonnegative distance. The caller can wire the preceding
binding result directly via object.get_records. This atom validates
binding shape, not ancestry independently. All fields must have supplied
rules. Count occurrences, including null and empty values. For uniqueness
rules group exact normalized structural values (encoded canonical Go JSON)
across distinct owners, not duplicate occurrences within one owner.
Report per-owner/field count/pass, duplicate values with owner ordinals,
and unowned count; every unowned occurrence prevents global pass.
Absence differs from explicit null/empty.

## Saved image evidence

Candidate row exactly {url,mode,value}, url is nonempty caller label
≤2048 UTF-8 bytes, not parsed or resolved, mode w (width pixels) or x
(density in thousandths), positive descriptor≤1,000,000. One homogeneous
mode per candidate list.

- **choose_declared_responsive_image_candidate_int**: 1..64 candidates with
  unique descriptor values; supplied slot_width and dpr_milli1..10,000.
  For w, compare descriptor×1000 to slot_width×dpr_milli; for x compare
  descriptor to dpr_milli. Choose smallest descriptor meeting target,
  else largest and meets_target=false. Exact simple caller policy, not
  browser selection (no media queries, bandwidth or browser heuristics).
- **audit_saved_image_descriptor_dimensions_int**: 0..64 observations
  extending candidate by intrinsic_width,height; both null (unknown) or
  both int64 1..1,000,000. Width descriptor must equal supplied intrinsic
  width, x is not comparable without a display-specific model. Also
  duplicate descriptors, same-url conflicting known dimensions, reduced
  aspect groups and unknown ordinals. No image decoding, lookup, request
  or claim supplied sizes/URLs are authentic.

## Saved page evidence

**audit_saved_pagination_link_graph** accepts start page ID and 1..64 page
rows {id,next,card_ids}. Unique page IDs, start supplied. Labels nonempty
≤512 bytes; next≤16 distinct IDs, card_ids≤128 occurrences (duplicates
preserved). Traverses reachable supplied captures, lists missing link
targets, branch nodes (>1 distinct next), all reachable nodes lying on a
nonempty directed cycle, terminal pages (empty next), unreachable saved
captures, repeated card occurrence counts across/within reached pages.
Complete_linear_chain means all supplied captures reachable, no missing,
branch/cycle and exactly one terminal. Repeated cards are separately
reported, not a graph incompleteness condition. No URL normalization,
fetching, inferred page completeness outside this saved graph, sale/status
or freshness claim.

## Header paths and source text

- **align_saved_hierarchical_header_rows**: before/after arrays of 1..64
  distinct nonempty header-path arrays, depth1..8 of exact nonempty
  strings≤128 bytes. Duplicate identical whole path conflicts (no guessing).
  Rows≤128, each array exact old width and ≤8192 JSON bytes. Match by
  entire path (not final label), return matched old/new indexes, added/
  removed descriptors and values reprojected to after order. Added
  columns are filled null, present_columns distinguishes these from a
  matched old column containing null. All source values untouched; no
  header inference or coercion.
- **normalize_saved_text_runs_with_source_spans**: ≤128 rows exactly
  {node,text,break_before}, node ordinal0..127, text≤4096 bytes, input
  encoded cap32KiB, explicit bool break. Order is caller's supplied
  order, a node may recur. Collapse Unicode White_Space and explicit
  breaks to one space between nonempty tokens; trim edges. Without a
  boundary consecutive fragments concatenate (inline). Tokens have
  output start/end and ordered source spans {run,node,source_start,source_end},
  zero-based half-open Unicode code-point offsets, not UTF-8 bytes or
  UTF-16 units. Inserted separators are not assigned source spans.
  No Unicode normalization, case folding, semantic tokenization or
  inference about visual block boundaries. Empty text gives empty tokens.

All algorithms are bounded, pure and deterministic for supplied normalized
inputs. Cancellation and global output limits refuse rather than return
partial evidence.
