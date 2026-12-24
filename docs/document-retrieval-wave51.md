# Exact positional retrieval and finite-ranking evidence (Wave 51 source draft)

The eleven operations in this group support research on caller-supplied,
pre-tokenized documents and explicit ranked observations. They do not fetch
documents, choose tokenization, infer topical or semantic relevance, estimate
commercial outcomes, or assert that a retrieved item is true. All operations
are pure, bounded, deterministic, version `1.0.0`; no external service,
model, network or live data is involved.

## Positional index contract

The `documents: records` corpus is a list of closed `{id:string,tokens:array}`
rows. Identifiers are unique, tokens are literal nonempty UTF-8 strings,
including spaces or punctuation if the caller's tokenizer emits them.
Identifiers and tokens are at most 128 bytes; U+FFFD is refused. No implicit
case folding, Unicode normalization, stemming, stop-word filtering or text
segmentation. Maximum 128 documents, 512 tokens per document, 4,096 total
tokens. Empty corpus and empty documents are valid. Pairwise document analyses
use the tighter limit of 64 documents and 2,048 tokens total. Input and output
have a 1 MiB encoded-size ceiling. Cancellation is cooperatively checked
inside bounded loops; malformed, over-limit or inconsistent input refuses
the whole result.

`records.build_positional_token_index(documents)` returns object
`{documents:[{id,length}],postings:[{token,postings:[{id,positions}]}]}`.
Each exact zero-based token position belongs to exactly one term and
document, and empty documents remain in the inventory. Documents, terms and
nested postings ordered lexicographically by their respective string keys;
positions ascending. Distinct from scalar postings over single row values:
multiple positions and repeated tokens are preserved inside each document.

The next four operations consume this object. They validate the complete
partition: unique doc and term IDs, declared lengths, every indexed
position in range and covered exactly once, no extra fields, repeated
or missing positions, unknown IDs, duplicate term/doc posting rows or
empty posting lists. Ordering may be permuted without changing results;
the output is canonical. This closes a subtle failure mode where a forged
partial index could silently appear to have no matches.

| Operation | Exact behavior |
| --- | --- |
| `records.query_exact_phrase_positions(index,query)` | Nonempty query array ≤64 tokens; records `{id,starts}` for each matching document, with every exact contiguous occurrence start, including overlaps, in ascending order. No-match documents omitted. Literal cross-token phrase retrieval, not a text regex or a line search. |
| `records.query_ordered_token_minimum_windows(index,query)` | For every document containing the query as an ordered subsequence (gaps allowed), report `{id,span,windows:[{start,end}]}`, minimum token window length and **all** minimum half-open windows. A repeated query token requires a distinct subsequent token position. No-match docs omitted. Not longest common subsequence or exact phrase. |
| `records.query_unordered_token_minimum_windows(index,query)` | Same output shape; finds all shortest half-open windows containing the query multiset, including repeated required tokens, independently of order. Unlike ordered windows, `["a","b"]` can match `b,a`. A mere distinct-term quorum cannot express multiplicity or shortest proximity. |
| `records.rank_bm25_explicit_idf_int(index,weights,k1_num,k1_den,b_num,b_den)` | Computes the Okapi BM25 term-frequency saturation and length normalization for **explicit caller-supplied** nonnegative rational term weights, not empirical IDF itself. Distinct weighted token rows `{token,numerator,denominator}` 1–32; each integer magnitude ≤10^6, denominators positive, 0<k1≤100 and 0≤b≤1. Average length over all declared docs (including empty), refuse if total length zero. For term frequency f>0, exact contribution is w·f(k1+1)/(f+k1(1−b+b·dl/avgdl)). Absent term contributes 0. Results include every document with its length, reduced rational total score, and matching term frequencies/contributions; sorted descending score then literal ID. No floating log, IDF inference, normalization beyond the stated formula, or claim of semantic quality. |

## Ranked list fusion and evaluation

All rational outputs use reduced canonical `{numerator:string,denominator:string}`
with positive denominators. Inputs are explicit finite observations. No missing
ranked items are invented or labelled automatically.

- `records.fuse_partial_reciprocal_ranks_int(rankings,rank_constant)`:
  source rows `{id,documents:array}`, unique source identifiers,
  max 64 lists, ≤128 unique doc IDs in each list, ≤4,096 positions total,
  ≤512 distinct docs across sources. Nonnegative integer rank constant
  k≤10^6; score sum of 1/(k+one-based rank) over observed lists only.
  Missing list entries contribute zero; empty lists valid. Output records
  `{id,score,source_count,positions:[{source,rank}]}`, sorted by exact
  descending score then ID, with source positions sorted source ID. This
  is partial-list RRF with exact rational rank evidence, not complete-ranking
  integer preference scoring, and does not infer relevance or resolve list
  quality.

- `metrics.rank_biased_precision_int(relevance,p_num,p_den)`:
  up to 128 explicit booleans in rank order; rational 0≤p<1 with
  numerator/denominator ≤10^6. Report `observed` =
  (1−p)·Σ p^(i−1)·rel_i and `unobserved_tail_mass` = p^n. The latter is
  maximum possible unmet gain for a completely unobserved continuation,
  not predicted relevance. Empty prefix 0/1 observed, tail 1/1.
  Distinct from rank-prefix overlap and reciprocal rank.

- `metrics.expected_reciprocal_rank_int(grades,max_grade)`:
  up to 128 integer ordinal relevance grades 0…max_grade, maximum
  declared grade 1…16. For rank i, satisfaction probability modeled as
  R_i=(2^g_i−1)/2^max_grade, survival S_i=product of earlier (1−R).
  Return `err`=Σ S_i·R_i/i (one-based rank) and
  `continuation_probability`=product of all (1−R). Exact finite cascade
  model, not observed user success. Zero grades give no satisfaction;
  empty grade sequence score 0, continuation 1.

- `metrics.average_precision_unjudged_bounds_int(labels)`: up to 128
  complete ordered positions of a finite corpus, each literal
  `relevant`, `nonrelevant`, or `unjudged`. Consider every completion
  assigning each unjudged position a binary label; AP equals mean
  precision at relevant ranks, divided by total relevant count in this
  **supplied full ranking**. Return sharp attainable `minimum` and
  `maximum` (each object with exact `score` and witness
  `unjudged_positive_positions`, zero-based), conditional on at least one
  relevant item. Also return `possible_no_relevant` flag. If no assignment
  has any relevant item both bounds null. For a fixed number k of unjudged
  positives, earliest placement maximizes AP and latest minimizes;
  enumerate k to produce sharp bounds without exponential enumeration.
  Ties use smallest k, then earliest/max or latest/min placement.
  No outside-ranking relevance guarantee, tie-aware AP or probabilistic
  imputation. This differs from binary-score AUC/AP with known outcomes.

## Cross-document reuse

- `records.compare_document_shingle_jaccard_int(documents,shingle_size)`:
  caller-declared contiguous token shingle length 1…32. For every
  unordered pair of distinct document IDs, count intersection and union
  of the sets of **distinct** shingle tuples; return
  `{left,right,intersection,union,jaccard}` where Jaccard exact rational
  or null when both sets are empty. Pairwise documents sorted by ID.
  Literal tuple framing prevents concatenation-delimiter collisions.
  Duplicate shingle frequency is intentionally ignored. Similarity is
  not a duplicate, authorship or plagiarism determination.

- `records.find_document_shared_contiguous_passage_int(documents)`:
  for every distinct unordered document pair find maximum contiguous
  shared token sequence length using exact equality. Return
  `{left,right,length,left_start,right_start}`, zero-based witness
  starts null if no shared token; if ties choose smallest left start,
  then smallest right start. Reports positions rather than copying
  content. Distinct from noncontiguous shared subsequences and repeated
  blocks within one sequence. Caller must assess what reuse means.

The [composed source example](../examples/document-retrieval-wave51/README.md)
uses synthetic documents and explicit judgments. A single positional index
feeds the three exact match queries and score computation; the same corpus
feeds shingle and passage diagnostics; supplied rankings and labels feed
the research metrics. The independent oracle checks exhaustive subwindows,
literal tuple sets and shared substrings, exact rational ranking math, and
all binary completions of small unjudged rank patterns.
