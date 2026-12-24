# Saved document transfer consistency Lab

An offline transfer audit for a document described in three different interoperable representations. The user supplies an RFC 8187 extended value for its display label, an inert RFC 2397 Base64 data URL containing bytes, a GNU sha256sum-style manifest, and the expected display label and media type. The formula verifies literal agreement and byte digest; it neither accesses a file nor transfers a payload.

**Open and run**: import `workspace.json` into Studio to populate the exact editable formula and synthetic input. Or run from the CLI:

```sh
atomloom run-text examples/saved-document-transfer-lab/flow.loom --input examples/saved-document-transfer-lab/input.json
atomloom run examples/saved-document-transfer-lab/flow.loom.json --input examples/saved-document-transfer-lab/input.json
```

Both forms expose the same 32 atom steps. Independent branches decode the three saved representations. The typed field getters expose display name, language, declared media type and byte string. The SHA-256 atom computes over decoded bytes, not the Base64 characters. Name filtering followed by digest filtering and binary-mode filtering produces three counts without collapsing duplicates. The formula then re-encodes each representation and checks exact wire equality, and compares the two expected metadata fields literally.

`decision=consistent` means exact expected name and media type, exactly one manifest row with that name, exactly one binary row with the computed digest among those rows, and all three wire roundtrips. `review` means a well-formed input failed one or more checks; output lists which and the observed counts. Malformed/unsupported/noncanonical wire, wrong input types and atom caps refuse the complete run. Additional unrelated manifest rows are allowed. Duplicate same-name rows are ambiguous even when one or both digest matches. The text-mode checksum marker never substitutes for a binary-mode match.

The four paired inputs/expected results illustrate a consistent document, ambiguous duplicates, incorrect digest and text-mode-only manifest. They use constructed content and display labels only. The independent Python oracle uses standard-library URI quoting, Base64 decoding and SHA-256; `check.py` compares both DSLs against vectors, verifies exact portable compilation and workspace strings, and tests whole-run refusals:

```sh
python3 -B examples/saved-document-transfer-lab/check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256
```

**Limits**: this is a consistency check, not a statement about provenance, sender identity, malware, media semantics, file safety, actual transfer or authorization. A manifest and payload from the same untrusted source can both be altered. The display label is never interpreted as a path; even a path-like string is just a label in this lab. No browser, actual file read/write, cryptographic signature verification, network or external action occurs. See `docs/saved-pem-dataurl-extvalue.md` for strict wire profiles and their limits.
