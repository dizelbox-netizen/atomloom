# Exact randomization and optimization

This synthetic example exposes six separate pure atom results and explicit typed inputs. Modify costs, weights, or observed groups without changing a hidden extractor.

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Both formula outputs should match expected.json. The independent checker computes direct pair comparisons, empirical CDFs and Fraction means across all combinations, brute run histograms, all small assignment permutations and nonadjacent membership masks; it also tests finite bounds and degenerate inputs. See ../../docs/exact-randomization-optimization.md for the actual null assumptions and deterministic tie conventions.
