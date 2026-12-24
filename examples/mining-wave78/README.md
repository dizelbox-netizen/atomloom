# Finite pattern discovery laboratory

Synthetic binary context, categorical rows, token sequences, points and
undirected graph demonstrate concept lattice and canonical implication
basis, gapped subsequences, absent words, equal-support motifs, WRAcc
subgroups, distinguishing features, DBSCAN ambiguity/noise, squared
LOF, graphlet census and exact halfspace depth. No external records or
anomaly decisions.

Example: implication [1]→[0], absent [0,0] and [1,1], subgroup WRAcc 1/4,
minimal distinguishing sets [1] and [0,2], squared LOF 4 at ordinal 2,
induced path graphlet code13, center halfspace depth1/2. All conclusions
refer only to supplied finite data.

Independent Python reference uses set closure/Hasse comparisons,
implication saturation on every seed, exhaustive subsequence embeddings,
direct substring checks, exhaustive categorical conjunctions and
minimal contrast sets, core-set fixed-point expansion, direct reachability
means, full permutations for graphlet code and maximum half-open
semicircle for depth. Both DSL raw stdout and exact typed JSON must agree.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 99 case oracles and eleven-operation fixture.
Native dual-DSL, 11 whole refusals and focused Go checks remain pending.
