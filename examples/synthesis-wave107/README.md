# Synthetic typed formula research lab

Inspect formula.loom and edit input.json. The hypothetical signature
catalog contains Raw→A/B, a composition requiring both A values,
an alternate producer of C, a C→D step, a constant and an unreachable
cycle. Every operation label is invented. The formula computes research
evidence only; it never calls those named operations.

    atomloom run-text examples/synthesis-wave107/formula.loom --input examples/synthesis-wave107/input.json
    atomloom run examples/synthesis-wave107/formula.json --input examples/synthesis-wave107/input.json
    python3 examples/synthesis-wave107/check.py --oracle-only

Expected fixture: unification X=Y=Int, anti-unification Pair(G0,G0),
closure leaves E unreachable, additive expression tree cost7, shared
construction of C+D cost6, missing additions E+Raw cost3, exactly two
size5 syntax trees for C, five typed replacement candidates, nonconvex
cut reentry, structural sharing cost13→10, diverse score portfolio b+d
with worst declared scenario score8. These are synthetic mathematical
facts, not actual execution or evidence that a strategy works.

Independent Python equation rewriting, brute tree enumeration, exhaustive
type-building sequences/subsets, path interface/structural lineage and
portfolio combinations check 116 generated positive references and
11 native refusal cases. Pass locally built CLI path and independently
recorded SHA-256 instead of --oracle-only to check both native DSLs.
Source-only preparation is not native verification. See
docs/synthesis-wave107.md.
