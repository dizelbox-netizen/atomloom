# Check a saved Content-Type before reading a JSON object

This offline formula uses a captured response field value and an already
saved JSON body string. The caller requires exactly the media type
`application/json` and an explicit `charset=UTF-8`. This is a narrow example
policy, not a claim that JSON generally requires a charset parameter.

The first atom decodes the declaration. Ordinary transparent operators
then inspect the media type, check it exactly, extract the parameters,
obtain the literal charset and compare it case-insensitively with utf-8.
Only then does the formula decode the body as a JSON object. The sample
preserves the string ID `0007`, exact signed 64-bit maximum
`9223372036854775807`, Boolean and Unicode label. Wrong media type, missing
or wrong explicit charset, malformed field or invalid JSON fail without
outputs. This does not fetch or decode raw HTTP bytes, prove that the
declared charset is truthful, sniff a media type, transcode a response,
or verify provenance.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

The separate decode-only formula exercises the generic atom without the
JSON caller policy. See the documented strict saved-header profile in
[Data paths](../../docs/data-paths.md). Inputs are already-separated
field values, not a full HTTP header block.
