# Exact rational approximation

Six editable mathematical algorithms consume explicit synthetic numerical inputs:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py "$(command -v atomloom)"
```

Compare expected.json with results. Checker uses independent determinant/Cramer equations, Bernstein evaluation identity, direct polynomial sign checks, Lagrange extrapolation in squared step sizes, enumeration of linear-program vertices, and direct cofactor determinants. Includes actual caps and expected whole refusals. Read ../../docs/exact-rational-approximation.md for limitations.
