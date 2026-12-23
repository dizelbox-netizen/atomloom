# Inventory values in an unfamiliar nested report

The fictional source report contains nested arrays, typed prices and
identifiers, explicit nulls/empty containers and a key containing a slash
and tilde. The three visible pure atoms decode the supplied JSON text,
enumerate concrete terminal pointers, and select the string-valued paths.
No source-specific extractor or pre-known field list is required.

```sh
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 CLI_SHA256
```

Both formula representations produce `expected.json`. The key
`metadata.a` remains a literal key, distinct from a nested field;
`a/b~key` becomes `a~1b~0key` in its pointer. Numbers stay int64, including
the exact signed maximum, while a string ID with leading zeroes remains
a string. Empty containers and explicit nulls each have a terminal
record; missing locations are not invented. The path inventory helps
an operator discover a report's fields before writing a precise
projection. It does not establish identity or authenticity of sources,
fetch a report, infer availability, or hide any supplied values.

Edit the `report_text` JSON string and rerun. The core accepts object JSON
with exact signed int64 numbers only. The leaf inventory is bounded and
fails closed rather than silently truncating. The checker uses independent
Python traversal and checks both formula formats on fictional inputs.
