# Offline documentation link audit

Use [audit-doc-links.py](../scripts/audit-doc-links.py) before sharing a
source snapshot with other developers. It checks relative inline Markdown
file paths without opening a browser or fetching any URL. The default scope
is README.md and the Markdown files under docs/; missing relative targets
and unsafe path traversal produce a JSON issue list with source and line.
URLs, anchors, code fences, reference-style links and HTML are not fully
validated, so this is one documentation check, not a general Markdown linter.

For the focused beginner and Studio UX documentation gate:

```sh
python3 -B scripts/audit-doc-links.py --strict \
  --file README.md \
  --file docs/quickstart-ru.md \
  --file docs/studio-quickstart-ru.md \
  --file docs/product-workflows.md \
  --file docs/composable-labs-studio.md \
  --file docs/lab-cookbook-verifier.md
```

Run without `--strict` for an inventory of remaining link issues across
older documentation. Some older examples may be represented by a formula or
test rather than a standalone README in a curated source distribution. Do not
claim all examples are bundled or tested solely because a link exists.

The [synthetic editor quickstart workspaces](studio-quickstart-synthetic-workspaces.md)
make four previously missing editor inspection examples directly importable.
The document readiness and carry examples have explicit local Workspace
files, as does the two-axis audit report. The native/SDK validation checks
pure formula contracts and exact outputs for the included source fixtures;
interactive live Studio UX behavior still needs separate browser verification.

Standalone test (no native executable or network):

```sh
python3 -B scripts/test-audit-doc-links.py
```
