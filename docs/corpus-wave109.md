# Finite saved corpus retrieval and evidence diagnostics

Eleven pure operations for caller-supplied token arrays, explicit partial
term observations, declared relevance and evidence labels. No external
corpus, network, model-generated claims, semantic truth inference or
private documents. Existing positional exact phrase/minimum windows,
BM25 supplied-IDF, shingle Jaccard, shared contiguous passage, single LCS,
local affine gap alignment, rank fusion and generic clustering have
different contracts.

Ordinary corpus: 1..16 distinct documents {id,tokens}, tokens array≤64
(possibly empty), exact nonempty UTF-8 strings≤128 bytes excluding U+FFFD.
IDs same string contract. No case-folding, stemming, Unicode
normalization, inferred synonyms or tokenization. Documents sorted by
exact UTF-8 lexical ID unless specified. Output caps and cancellation
refuse whole call. All arithmetic exact integer/reduced rational.

## Positional search

- **query_ordered_slop_phrase_alignments_int**: query1..8 exact tokens,
  max_slop0..16. Strictly increasing positions matching query, total
  internal skipped tokens=end−start−query length ≤ slop. Enumerates
  all feasible start/end-exclusive span pairs, groups distinct index
  alignments per exact span and counts exactly, reports lexical first
  position vector. Different internal positions count separately;
  query length1 yields each matching token with count1. Within document
  starts/ends ascending. No unordered/reversal matching or edit cost.
  Cap4096 output span pairs, refusal not partial enumeration.
- **align_weighted_ordered_query_units_int**: 1..8 rows
  {alternatives,required,weight}, alternatives1..16 distinct exact
  tokens, explicit bool required, weight0..1,000,000. Select increasing
  matching positions, optionally omit nonrequired units (−1 position),
  all required must match; overall span width≤max_span1..64. Maximize sum
  of matched unit weights, then shorter width, then lexical position
  vector (−1 before actual positions). Empty alignment permitted
  if no required units and optimal, null start/end; impossible returns
  found=false and null score/positions/start/end. Budget250,000
  search calls across documents, overflow refuses instead of best-so-far.

## Declared partial term query

**evaluate_partial_boolean_term_query**: documents1..16
{id,present,absent}; each term set≤64 distinct disjoint exact tokens.
Query AST closed {term:string} or {op,args:[queries]}, and/or with1..8
children, not with exactly1. ≤128 AST nodes/depth12.
Strong Kleene compositional truth: term present true, explicitly absent
false, otherwise unknown; AND min, OR max, NOT reverses false/true and
keeps unknown. This is three-valued predicate evaluation, not exhaustive
Boolean simplification under possible worlds (unknown p OR NOT p
remains unknown). Returns overall truth and sorted distinct query-term
truth per document. Omission is never treated as false.

## Exact finite lexical scores

- **rank_bm25f_explicit_field_idf_int**: fielded documents1..16
  {id,fields:object} mapping exact field names to token arrays≤64.
  Fields1..8 distinct rule rows {field,weight_num,weight_den,b_num,b_den},
  nonnegative field weights; 0≤b≤1. Every document has exactly declared
  fields (empty allowed). Distinct term IDF rows1..16
  {term,numerator,denominator}, nonnegative supplied weights, positive k1.
  Numerators/denominators≤1,000,000 and positive denominators.
  Normalize each term frequency per field by 1−b+b×field_length/
  corpus_average_field_length; mean includes empty fields. Zero term
  frequency contributes zero even if field norm would be zero. Sum
  field-weighted normalized frequencies f across fields before saturating
  one time: IDF×(k1+1)×f/(k1+f), zero if f=0. Sum terms, output exact
  per-term contributions and score, descending score then ID.
  BM25F-style convention fixed here, no inferred IDF or measured relevance.
- **rank_dirichlet_query_likelihood_int**: ordinary corpus with at least
  one total token, query1..32 tokens including repeats, μ1..1,000,000.
  For each query occurrence multiply (tf_doc(term)+μ×tf_corpus(term)/
  total_corpus_tokens)/(doc_length+μ). Exact rational product (not log),
  zero for a term absent from entire corpus, empty document may score from
  smoothing. Descending score then ID. Not linguistic probability or
  calibrated relevance claim.
- **rerank_maximal_marginal_relevance_int**: ordinary corpus plus exactly
  one distinct relevance row per document {id,numerator,denominator},
  rational relevance and λ each 0..1, integer components≤1,000,000.
  Greedily select requested count1..doc count maximizing
  λ×relevance − (1−λ)×max Jaccard(token-set, previously selected set).
  Max redundancy0 before first; both-empty Jaccard defined0 (no evidence).
  Ties exact lexical document ID. Returns selection order, exact greedy
  score and max redundancy. Not globally optimal portfolio selection,
  inferred relevance or actual user quality guarantee.

## Duplicate structure and alignment

- **cluster_document_shingles_complete_link_int**: shingle size1..8,
  rational threshold0..1 with components≤1,000,000. Sets of contiguous
  ordered token tuples; shorter doc gives empty set. Jaccard uses zero
  when both empty, otherwise intersection/union. Start singleton clusters;
  pair similarity = minimum cross-cluster member-pair similarity. Merge
  greatest eligible similarity≥threshold; ties lexical ordered cluster
  member-ID lists, resort after merge. Report final sets and merge history.
  All member pairs in non-singleton cluster meet threshold; no single-link
  chain. Greedy deterministic maximal complete-link clustering, not unique
  global minimum cluster cover or semantic duplicate proof.
- **audit_all_optimal_token_lcs_alignment_support**: two exact token arrays
  length0..32. Count distinct optimal increasing equal-token *index-pair
  chains* (not edit paths or distinct token strings). Matching pair DAG
  forward/backward longest chain lengths and counts; a pair possible iff
  forward+backward−1 equals optimal length, count through it is product
  of forward/backward counts. Mandatory iff count equals total optimal
  alignments. Output length, total decimal count, all possible pairs in
  left/right index order with decimal count and mandatory flag. Empty
  LCS has one empty alignment; no pairs. Different repeated-token index
  choices remain distinct.
- **find_shortest_corpus_unique_token_anchors**: for every actual token
  position, choose shortest nonempty contiguous token sequence of length
  ≤max_length1..16 occurring exactly once across all supplied documents
  (including overlapping occurrences within same document). Report
  document/start/end-exclusive/tokens, null end/tokens if none. This is
  exact corpus-relative uniqueness, not stable future anchor or citation
  truth; no result rows for empty doc.

## Evidence positioning and declared coverage

- **audit_saved_token_citation_offsets**: 0..128 distinct citation rows
  {id,document,start,end,tokens}, nonnegative signed indexes start≤end,
  quote token array1..32. Compare saved document at half-open offsets
  and find all exact quote start positions (overlapping allowed).
  offset_status exact/mismatch/out_of_range or missing_document. If exact
  state verified (even if duplicate quote elsewhere, matches still listed);
  otherwise unique relocation/ambiguous/not_found, or missing document.
  No automatic relocation, text extraction, source fetch, quote authorship
  or factual assertion. Exact token-level
  verification is only within supplied corpus.
- **audit_declared_claim_evidence_family_coverage**: claims1..32 distinct
  {id,requirements} with 1..16 distinct caller requirement labels; evidence
  ≤256 rows {claim,requirement,document,family,status}, known
  claim/requirement and nonempty document/family labels, status support/
  contradict/unknown. One document label must map to one family across
  the call (conflict otherwise). Deduplicate by family for each requirement
  and status, preserve unique exact document/status observation pairs in
  family details. A family may have multiple statuses and is flagged
  conflicting if support+contradict. Report requirement support, contradict,
  unknown/conflicting family sets, documents and observations, claims
  having all requirements with some declared support, any declared
  contradiction and requirements without support. Explicit unknown and
  contradictions preserved even with support. Families are caller
  declarations, not verified independent sources; no inferred evidence
  strength, factual truth, entailment or recommendation.
