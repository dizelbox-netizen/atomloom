# Editable exact finite model lab

Run the six independent native operations with synthetic inputs:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

The independent checker uses augmented affine Taylor polynomial for RK4, rank and equation residual for Lyapunov, centered residuals for repeated measures ANOVA, normalized exact combinatorial odds, direct Bayes weights and exhaustive hidden-state path enumeration. It checks both DSL forms, exact sample values and refusal boundaries. No continuous-solution or empirical claims.
