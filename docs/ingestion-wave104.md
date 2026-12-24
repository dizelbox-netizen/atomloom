# Exact saved ingestion and incremental relational diagnostics

Eleven pure tools for saved structured data. No live input, database,
files, network, execution or persistence. Existing observed schema comparison,
field validation, snapshot/set diffs, sequence-frontier and watermark
replay, joins, group merge states and ordinal lineage do not supply these
stable-ID, signed-multiplicity and declared conservation contracts.

## Stable field IDs

Schema rows (max64) are exactly {id,name,kind,required,nullable,has_default,default}.
ID is unique positive int64; name unique nonempty string≤128 UTF-8 bytes,
excluding U+FFFD. Kinds: int64,bool,string,object,array,records. Nullable
is explicit; kind describes non-null values. has_default=false requires null
default; otherwise default must match kind/nullability. Defaults are capped
at 2KiB Go JSON, as are saved source rows. Field IDs are caller-declared
identities, not inferred from names.

- **audit_stable_field_id_compatibility**: old writer→new reader and new
  writer→old reader. Reader must accept every possible writer row under this
  finite contract: absent required reader ID needs default; optional writer
  supplying required reader needs default; nullable writer cannot become
  nonnullable; kinds must agree except records→array. Extra writer IDs may
  retire. Names can differ. Issues sorted ID then kind/nullability/optionality.
  No claim about richer schema standards or application semantics.
- **migrate_stable_field_id_rows**: refuses incompatible schemas, even when
  particular rows might fit. Validates saved rows (≤128) against closed writer
  shape; maps present values by ID into reader field names, fills missing
  reader fields only using explicit reader default. Absent optional stays
  absent unless default. Null is present, never replaced by default.
  Unknown writer fields refuse. Writer omissions are not first filled with
  writer defaults. Reports retired IDs; no coercion or persistence.

## Signed finite bag support

Bag rows exactly {row:object,count:int64}. Base distinct rows≤64 with
positive counts≤1,000,000; signed delta distinct rows≤64 with nonzero count
magnitude≤1,000,000. Row object≤2KiB Go JSON. Equality uses canonical
Go JSON encoding; int vs bool/string/null differ. Duplicate row values
within one bag are malformed. After support cannot become negative
(conflict); zero removes row; resulting support and distinct limits must
hold. Output order by encoded row bytes, not natural numeric or locale.
Signed derived-view deltas may exceed base count cap, so they are not
necessarily valid input deltas to the bounded base atom.

- **apply_signed_bag_multiplicity_delta_int**: materialize exact base+delta
  support; no expansion into repeated instances.
- **incremental_bag_inner_join_delta_int**: two base+delta bags, required
  scalar string/bool/int64 or null key fields. Missing/non-scalar refuses.
  Null never joins; other exact typed equal keys match. Signed changes of
  nested pairs {left:row,right:row} multiplied by multiplicities, exact
  bilinear dL⋈R + L⋈dR + dL⋈dR. No dropped cross term.
- **incremental_bag_left_outer_join_delta_int**: exact before/after
  weighted outer-view difference with right:null for no-match left
  support. Zero→positive right support retracts null extension; positive→zero
  adds it. Nonlinear, no inner bilinear shortcut. Bounded explicit sparse
  recomputation, not a performance guarantee.
- **incremental_bag_group_extrema_delta_int**: scalar group key (null
  separate), int64 value. Exact count, big-integer sum decimal string,
  min/max over positive support. Report only changed groups before/after,
  null if absent. Deletion of extrema recomputed from remaining bounded bag,
  not an inverse-min shortcut.
- **incremental_distinct_projection_support_int**: nonempty unique selected
  fields all present, structural projection. Changed rows report before/after
  total instance support and membership delta −1/0/+1 across zero threshold.
  Null present. Not ordinary dedup; support retained.
- **incremental_bag_top_k_membership_int**: integer score (all rows
  validated), k0..1,000,000 instances, descending score ties canonical row
  byte order; count multiplicity and partial admission at cutoff.
  Returns signed membership counts of top-k multiset, not rank moves or
  persistent priority queue. k greater than total includes all.

Bounded join pair serialization cap4160 bytes, products ≤10^12 per
base pair and bounded intermediate signed terms; at most 4096 pairs per
before/after view (delta intermediate may contain the union of old/new
distinct rows, at most128 per side). Global output cap applies; refusal
does not return partial view. Input maps are read-only.

## Declared partition barrier

**audit_partition_commit_batches_int** takes frontiers ≤32
{partition,start,end} signed half-open offsets, start≤end, unique key;
transactions ≤64 {tx,partitions,committed} with unique tx and nonempty
distinct known partition names; batches ≤128
{tx,partition,start,end,committed} with start<end, unique declared tx
partition membership. Every declared member must be observed; undeclared
members refuse. Status mismatch, missing members, clipped gaps,
overlap with earlier committed coverage and raw outside committed intervals
are reported in deterministic order. Committed flag on saved batch decides
claimed coverage; uncommitted intervals do not advance it. Overlap witness
is intersection with earlier union for each sorted batch, so multiple
witnesses may overlap. Zero-width frontier allowed. Any discrepancy marks
invalid. Audits supplied declarations only, no inferred offsets, database
atomicity or actual commit status; no expansion of signed ranges.

## Versioned before-image transaction replay

**replay_versioned_before_image_transactions_int** takes base ≤64
{id,version,value}, unique IDs, positive signed int64 versions, object
values≤2KiB. Ordered transactions ≤64 {tx,events}, distinct nonempty
IDs and 1..64 events each, total≤256. Event {id,before,after}; image null
(absent) or {version,value}. Before must equal current saved state exactly.
Creation version1, update increments exactly once without overflow,
deletion makes absent. Both absent invalid. Same ID may be modified
repeatedly. Recreate after deletion restarts version1; no tombstone or replay
protection across separate runs. Entire call refuses without output on any
failed event; no external write, database transaction, isolation or
durability guarantee. Returns sorted final state and transaction receipts
(event/row counts).

## Declared contribution mass

**propagate_declared_lineage_mass_int** takes 1..32 distinct named nodes,
≤32 sources {node,amount}, distinct zero-indegree node, nonnegative integer
amount≤10^12, ≤128 distinct directed acyclic edges
{from,to,numerator,denominator}, positive numerator≤denominator≤10^6.
Outgoing fractions per node sum ≤1; greater than1 refuses. Missing sources
at roots mean zero; zero sources contribute no nonzero provenance row.
Cycle anywhere refuses. Propagate each supplied source's exact rational
mass along every path, combine incoming contributions, retain
1−outgoing sum (all at sinks). Every node's received and retained mass,
per-source contribution and source/retained totals returned as reduced
rational strings (integer if denominator1). Conservation is exact. No
causal inference, real provenance authentication or source truth claim.
Rational growth bounded by finite DAG and denominators (product across
at most128 distinct edges). All operations respect cancellation and
bounded output serialization.
