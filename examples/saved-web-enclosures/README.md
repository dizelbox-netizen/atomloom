# Postprocess saved publication metadata

This editable synthetic formula extracts selected article properties, authored
download metadata and declared enclosure facts, and independently reports saved
media, response-body and OpenAPI link metadata. It neither requests nor opens
anything. All identifiers and content are fictional.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both results should equal the independent typed fixture `expected.json`.
