# Local request and saved document data

Six independent editable operations over synthetic inputs. Construct only a
literal origin-free request record, decode a saved body under a closed schema,
and inspect supplied HTML/XML/header declarations. No request is sent and no
document or browser is opened.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

Both formats should match the typed `expected.json` as JSON.
