# Synthetic selected-output table

Open [workspace.json](workspace.json), run Preview, and select the
output `next` in **«Таблица выбранного выхода»** as described in the
[Studio quickstart](../../docs/studio-quickstart-ru.md). A stock
`records.sort_by` operation sorts the two input rows by string ID,
preserving their typed fields exactly. The two rows deliberately
contrast:

- signed int64 minimum and maximum, with exact digits;
- an empty string versus JSON null in `blank_or_null`;
- absent versus present `present_only_second`;
- a nested array versus nested object in `nested`; and
- Boolean true versus false in `active`.

The table is a view of the already computed record output, not a
query or a second computation. The [expected JSON](expected.json)
contains only synthetic values. The shared checker verifies the
native result, but it does not exercise UI rendering.
