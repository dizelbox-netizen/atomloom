# Saved web contract composition

An editable synthetic flow for preparing an origin-free query, checking the
declared media contract, decoding two saved wire formats, choosing a language
offer, and checking authored table headers. No request, live stream, file
download or browser activity. Use a CLI that registers the six operations:

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Compare either result to the hand-authored typed `expected.json`.
