# Saved replay evidence

Six independent editable operations over synthetic saved data. The fixtures
never run a replay, issue requests, open a browser, or prove provenance.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both typed outputs should match hand-authored expected.json.
