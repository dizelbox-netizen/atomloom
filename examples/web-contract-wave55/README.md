# Editable saved web contract lab

A synthetic application's saved configuration evolves from version 1 to 2.
The formula computes an exact representable merge patch and applies it,
then applies a separate ordered JSON edit with explicit test, array move,
copy and replace. It derives a precise inverse on the same saved base and
replays that inverse to recover the merged document, not an external state.
Four explicit string-extraction atoms connect the intermediate JSON text
contracts. Independent branches audit a route table (including equal
priority ambiguity and exclusive path witnesses) and reassemble overlapping
saved byte fragments.

All 13 steps are visible, editable catalog atoms and operations. The exact
input and expected outputs are `input.json`, `expected.json`, the formula
exists in both `formula.loom` and `formula.json`. Matching local CLI:

```sh
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /path/to/atomloom
```

No server, live API, request routing, authentication or actual state change
occurs. This is deterministic inspection of explicit saved fixture data.
See [supported contracts and limits](../../docs/web-contract-wave55.md).
