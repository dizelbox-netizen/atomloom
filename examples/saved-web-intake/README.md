# Saved web intake

Editable synthetic formula in `flow.loom` and equivalent `flow.loom.json`.
Each typed operation has its own explicitly declared input and result port.
Using a built AtomLoom CLI with these registered operations:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both should match `expected.json` as typed JSON. This fixture includes leading
zero IDs, absent versus explicitly empty attributes, a signed int64 boundary,
a short saved response body, and a redacted server-template inventory. URLs are
reserved synthetic placeholders. No fetching, dispatch, or deployment.
