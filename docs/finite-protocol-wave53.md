# Finite protocol contracts

These pure, deterministic atoms operate on explicit finite automata supplied as
data. They support event-protocol regression tests, accepted sequence generation,
comparison of old and new contracts, and completeness analysis for application
design. They do not execute events, infer a real protocol, authenticate a caller,
authorize a request, validate arbitrary network traffic, or prove application
security. The alphabet is an ordered list of caller-defined symbol ordinals,
not bytes, characters or interpreted instructions.

All atoms are version 1.0.0. A DFA object is **exactly**
`{"start":0,"transitions":[[0,1],[1,1]],"accepting":[false,true]}`
with 1–64 states, 0–8 alphabet symbols, a complete rectangular transition
matrix, a Boolean accepting flag per state and valid zero-based start/target
indices. A zero-symbol alphabet is supported; its only possible word is empty.
All indices are typed signed int64 nonnegative ordinals, except NFA epsilon as
specified below. All words are arrays of symbol ordinals; empty is a real word,
not null. Directly supplied words and requested lengths are capped at 256.
Malformed types/indices/closed objects or incompatible alphabets refuse the
whole operation. Cap excess refuses rather than truncating. All work is
bounded in memory/time by these limits; context cancellation returns no
partial result. No filesystem, clock, network, external process or randomness.

## Contracts and witnesses

| Atom | Inputs | Output object/semantics |
|---|---|---|
| `logic.determinize_epsilon_nfa` | `state_count` int64 (1–16), `alphabet_size` int64 (0–8), `start` int64, `accepting` array of distinct state ordinals, `edges` records (≤1024 distinct closed `{from,to,symbol}` rows, symbol -1 epsilon or valid symbol ordinal) | Complete DFA exactly in the shape above, reachable subset states only, BFS discovery and ascending symbols, epsilon closure initially/after each symbol, acceptance iff subset intersects accepting states. Empty subset is an absorbing rejecting state if reached. Refuses upon discovering a 65th subset; operation does not minimize (use the separate existing minimization atom if wanted). |
| `logic.compare_dfa_languages` | `left`, `right` DFA objects with same alphabet size | `equivalent`, `left_subset_of_right`, `right_subset_of_left` Booleans, `left_only`, `right_only` shortest counterexample words in the respective directional differences (ascending lexicographic symbols among shortest; null when none, [] for empty witness). Complete search over ≤4096 paired states, not a bounded sample. Returned words can have length up to 4095, independently of the direct input word cap. |
| `logic.shortest_dfa_completion` | `dfa` object, `prefix` array | `prefix_state` int64, `prefix_accepted`, `extendable` Booleans, `suffix` shortest lexicographic accepting continuation or null, `accepting_state` destination or null. [] if already accepted; null means no accepting extension exists. |
| `logic.count_dfa_words_by_length` | `dfa` object, `max_length` int64 (0–256) | `length_counts` closed records `{length,count}`, inclusive lengths 0..max_length, `total_count` sum. Counts are exact canonical decimal strings; counts distinct words, not distinct destination states. |
| `logic.analyze_dfa_language_finiteness` | `dfa` object | `finite` Boolean. If finite, exact decimal `count`, `maximum_length` int64 or null for empty language; `pumping` null. If infinite, count/maximum_length null and `pumping={state,prefix,loop,suffix}`: prefix reaches state, nonempty loop returns there, suffix reaches acceptance. Therefore prefix + loop repeated any nonnegative number of times + suffix is accepted. Picks first reachable productive cycle state in ascending ordinal, first symbol enabling a loop, then shortest lexicographic return, prefix and suffix. This is deterministic, not necessarily globally shortest pumping certificate. |
| `logic.rank_dfa_accepted_word` | `dfa` object, `word` array | `accepted` Boolean, `rank` zero-based exact decimal string among accepted words of the **same length** in lexicographic order, or null if rejected; `length_count` exact count. |
| `logic.unrank_dfa_accepted_word` | `dfa` object, `length` int64 (0–256), `rank` string (canonical nonnegative decimal, ≤256 digits) | `exists` Boolean, `word` matching accepted word or null if rank ≥ length_count, `length_count` exact count. Out-of-range rank is a valid negative result, never wraps or clamps. Rank/unrank are inverses on accepted words. |
| `logic.audit_dfa_prefix_free` | `dfa` object | `prefix_free` Boolean, `shorter` and `longer` accepted words or null. A violation requires proper prefix (strictly shorter), chooses shortest then lexicographically smallest shorter word, then shortest lexicographic nonempty extension. Empty language and single empty word are prefix-free. |
| `logic.shortest_dfa_synchronizing_word` | `dfa` object (≤16 states), `states` array (nonempty distinct valid state ordinals) | `synchronizable` Boolean, `word` shortest then lexicographically smallest word sending all supplied states to one state, and `state` destination; null for impossible. Subset cardinalities are not collapsed incorrectly; full search over at most 65535 nonempty subsets. A singleton has empty witness. Destination need not be accepting. Mathematical synchronization is not a safe state reset for any real system. |

Finiteness uses the complete reachable/productive graph; a cycle outside that
intersection has no bearing on language finiteness. For finite languages no
accepted word needs length ≥state_count, so the exact length dynamic program
sums the entire language. Counts at length 256 can exceed int64; no floating
arithmetic is used.

## Editable example

See [finite protocol contract lab](../examples/finite-protocol-wave53/README.md)
for an explicit two-symbol event schema revision, compile, comparison,
completion, counts, pumping witness, accepted test sequence rank/unrank,
prefix-free and synchronizing evidence. The shared compiled DFA feeds all
eight subsequent atoms. Neither the example nor these atoms contact a server.
