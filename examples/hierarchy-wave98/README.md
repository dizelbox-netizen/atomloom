# Exact hierarchy comparison lab

Open either formula and the structured input JSON in Studio; inspect all
eleven pure operations and deliberately Preview edits. The supplied four
abstract leaf labels have two different hierarchical groupings. The first
distance matrix has exact additive tree representation; UPGMA heights
1,1,3 and neighbor-joining internal edge length 4, zero cophenetic distortion.
The alternative grouping differs by four rooted proper clusters and one
resolved quartet. The exact state model has two optimal assignments at cost
2, while the maximum common restricted topology retains two leaves. Ordered
label-tree edit cost is one, and the abstract reconciliation counts one
duplication and four path-accounted losses. These are deterministic finite
model results, not real biological or empirical inferences.

Run `python3 check.py --oracle-only` for independent Python references, or
give the script a reviewed CLI path and exact binary SHA-256 for actual
dual-DSL regression. See `docs/hierarchy-wave98.md` for precise contracts.
