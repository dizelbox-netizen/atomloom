# Synthetic corpus evidence and retrieval lab

Inspect formula.loom and input.json. All token sequences and evidence
labels are fabricated. No web lookup, reading private documents or model
judgment occurs.

    atomloom run-text examples/corpus-wave109/formula.loom --input examples/corpus-wave109/input.json
    atomloom run examples/corpus-wave109/formula.json --input examples/corpus-wave109/input.json
    python3 examples/corpus-wave109/check.py --oracle-only

Expected synthetic findings: document A has two alignments of one slop
span; ordered optional query fits document B with score6; partial Boolean
truth differs by explicit absence; exact field score A=21728/6061;
Dirichlet rank B first; MMR chooses A,C,D; complete-link clusters A+B;
two optimal LCS alignments share one mandatory pair; shortest unique
anchors vary by corpus; stale citation can relocate uniquely or be
ambiguous; evidence family F1 both supports and contradicts one declared
requirement, place has no declared support.

Independent Python references enumerate token index alignments, calculate
rational ranking scores, pairwise cluster merges, exact corpus anchors
and saved quote positions. 115 generated positive references and 11
native refusal fixtures. Pass the locally built CLI path and its
independently recorded SHA-256 instead of --oracle-only to compare both
native DSLs. Source-only preparation is not native verification.
See docs/corpus-wave109.md for assumptions and limits.
