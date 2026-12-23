# Compare directions of matched measurements

This offline formula uses twelve fictional pairs of integer measurements.
The caller supplies already matched cases with stable `case_id`, `left`,
and `right`. The formula rejects duplicate case IDs, projects the two
integer values, then calculates direction counts and an exact conditional
two-sided sign probability using three reusable atoms.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Repeat the bounded acceptance cases with a previously verified CLI digest:

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

Both forms should match `expected.json`: 8 right-greater, 2 right-less,
2 ties, and 10 non-tied. The doubled lower-tail probability under
independent fair signs is 2 × (1 + 10 + 45) / 1,024 = 7/64.
The tie rows are counted but excluded from that calculation.

Change the values and rerun; leave each case ID unique. The output is
not a verdict about which measurement method is better. Unique IDs
do not prove that the samples are independent, that the data came from
the claimed source, or that the fair-sign model is appropriate. The
formula makes no prediction or trading recommendation.
