# Finite event protocol contract lab

This editable example compares two synthetic protocol schemas before an
application changes its event parser. Symbol 0 is a request token, 1 is finish.
The old contract accepts exactly [0,1]; the new one accepts any number of
request tokens followed by finish. The explicit epsilon-NFA is compiled to
one complete DFA, feeding all eight independent inspection steps.

Input and output formats are fully visible in `input.json` and
`expected.json`. Edit the text or portable JSON formula, and inspect the
atom names, dependencies, inputs and outputs in Studio; alternatively run an
installed matching CLI from this directory:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
```

The counterexample [1] is accepted only by the new contract, proving language
expansion rather than just a sampled disagreement. The prefix [0,0] has
shortest accepting suffix [1]. There is one accepted word of each positive
length 1–6. The constructive pumping witness proves infinite language,
the test generator enumerates fixed-length accepted strings without integer
overflow, and the prefix-free audit shows no accepted word extends another.
Synchronization to a rejecting sink illustrates mathematical convergence,
not real recovery or permission. No real system, event feed or network accessed.

See [contracts and limits](../../docs/finite-protocol-wave53.md).
