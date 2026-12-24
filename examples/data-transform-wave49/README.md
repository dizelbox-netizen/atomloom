# Categorical partition evidence
Inspect the [editable formula](flow.loom), [synthetic input](input.json) and
[expected output](expected.json). Checker:
python3 -B check.py /path/to/atomloom --expected-cli-sha256 SHA256.
The formula audits cross-split exact/near signatures, target-only categories
and nearest reference label tie evidence. This is not proof of leakage,
model accuracy, or common entity identity; it surfaces review candidates.
