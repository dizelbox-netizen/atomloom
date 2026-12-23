# Saved web evidence

An editable synthetic flow for reading six independent pieces of saved
metadata and structured input. No network, browser operation, form
submission, or interpretation of actual site behavior.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

When the six operations are registered, both formats should equal the
hand-authored typed result in `expected.json`.
