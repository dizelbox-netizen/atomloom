# Editable exact transforms and evidence

Run either equivalent source, then the independent checker:

```sh
atomloom run-text formula.loom --input input.json
atomloom run formula.json --input input.json
python3 check.py /path/to/atomloom
```

The forward and inverse NTT are composed explicitly; the other steps provide independent count and survival receipts. Inputs are synthetic and have no external dependencies. Check output against expected.json. The oracle uses direct modular summation instead of butterflies, binomial identities, inclusion-exclusion partitions, factorial-based predictive probability, and direct risk-set/pair enumeration. Both DSL forms are exercised with exact boundaries and whole refusals.
