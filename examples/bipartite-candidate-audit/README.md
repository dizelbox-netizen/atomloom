# Review candidate links without choosing matches

Two fictional offline lists have already been linked by a caller's rule. The
formula audits the supplied candidate links; it does not look up records,
estimate similarity, merge anything, or verify a match.

Using an already-built AtomLoom CLI that includes the new atom, from this
directory:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both should return the report in `expected.json`. One candidate is reciprocally
unique in the supplied list: it is the only candidate of both endpoints. Each
side also has one isolated item and one item with multiple candidates. Three
links are contested; the report shows the first two, in input order, using
one-based positions. Increase `witness_limit` from 2 to 3 to see the third.

Reciprocal uniqueness is not a claim of real-world identity, completeness of
the supplied candidates, or uniqueness of a global matching. In the contested
region a matching algorithm could force a choice, but this audit leaves the
ambiguity visible. The fixture names and links are invented and no network
calls are made.
