# Unicode text and grammar lab

Open/edit formula.loom or equivalent formula.json. Inputs are synthetic strings, small grammar productions and explicit base-relative edits. The transform output passes through generic typed getters to inverse; other steps show text matching, grammar analysis and parse counts.

```
atomloom run formula.json --input input.json
atomloom run-text formula.loom --input input.json
python3 check.py /absolute/path/to/atomloom
```
`python3 check.py --oracle-only` executes independent references only, not native operations. See docs/text-wave71.md for exact limits.
