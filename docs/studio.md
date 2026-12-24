# Local AtomLoom Studio

From the module root:

```sh
go run ./cmd/atomloom studio
```

Open the address printed by the CLI (by default `http://127.0.0.1:7071/`).
Use **Inspect** for types, steps and dependencies without executing. Use
**Preview** for a bounded pure run on the input editor contents. Import
and export formula JSON use a local browser file picker and download; the
server does not read or write arbitrary paths. Stop Studio with Ctrl+C.
On a busy port use `studio --addr 127.0.0.1:7072`.

In **Каталог → Библиотека формул**, choose **Тематика** or search by title
or description. The filters combine, show the number of matching cards, and
can be cleared together with **Сбросить фильтры**.

The separate **Каталог атомов** has a **Тематика** shortcut. Choosing a
topic fills the editable **Имя или версия** field with an existing name
fragment, such as `mail.` for saved-mail operations. Nothing is searched
or run until **Найти атомы**. Input and output types narrow the read-only
list; **Дальше** and **Назад** page through the same query. Type your
own operation name to search outside the shortcuts.

When you open a built-in example from the catalog, the address points to
that formula, for example `/#sqlite-prepare-batch`. Opening the link
loads the editable formula and any bundled example inputs; it does not
run the formula. An authored draft in the current tab is not replaced
without confirmation.

For ordinary managed cards (status reconciliation, local Syslog summary
and changed-field counts), one native entry supplies picker, search and
link metadata. The local Studio service fetches the exact embedded formula
and sample only when the card is opened. Existing links, typed local file
pickers and explicit **Preview** are unchanged. These entries are
finite, bundled examples: the Gallery does not fetch a remote catalog,
resolve arbitrary paths, or execute a formula on selection.

A call to a definition in the same bundle has an **Open subformula**
button inside its step. This includes targets of control steps. The
button opens the definition's typed inputs, step expressions and
outputs without any run. Use the section picker to return to the entry.

For a flat `.loom` formula, open **Редактировать блоки формулы**, then
**Добавить типизированный вход**. Enter a name and select its type.
This edits the checked formula without a run; it does not fill or rewrite
**Sample inputs JSON**. Add a sample value yourself and use **Check sample
types**. To rename an existing input, open its block and use **Переименовать
вход**. That changes references to the input but not literal text or comments.
Update the sample key yourself; **Undo last visual edit** reverts the source
change only.

To open separate CLI files, go to **Редактор формулы → Перенести формулу
вместе со входами → Открыть два отдельных файла**. Choose, for example,
`examples/data-quality/flow.loom.json` and `examples/data-quality/input.json`,
then click **Открыть формулу и входы**. Choosing the files does not read them.
The button reads both in the browser and replaces both editors together after
confirmation. It does not send the files, save a draft or execute the formula.
Use **Inspect** to check the formula or **Preview** to compare the result with
`expected.json`.

Use UTF-8 without a BOM: up to 256 KiB for the formula and 512 KiB for the input
JSON object. JSON keys must be unique even when written with different escapes;
numbers must be signed 64-bit integers. Numeric tokens are copied as text, not
rounded. As with other editor imports, textareas normalize physical line endings
to LF; JSON escape sequences such as `\r\n` stay unchanged.

In the visual editor, select a named section of a pure authored bundle.
**Подготовить отдельную формулу** uses that section's inspected plan and
exact original source/entry pins to prepare a standalone Loom draft.
It retains required helpers (including alternate branches) and literals,
not samples or unused sections. The draft appears in a separate read-only
field; **Скачать черновик .loom** is a separate explicit action. Neither
action executes formulas or changes the original editor and inputs.

Studio listens on a numeric loopback address only. Requests use the exact
bound authority; cross-origin and cross-site preview and edit calls are rejected.
It uses the standard pure compiler and fixed resource limits. No provider
configuration, remote effects, checkpoints, credentials, live approval rules,
or persistent jobs are available in this profile. Only run a trusted build
locally; it is not a public multi-user deployment.


`scripts/check-local.sh` runs standalone JavaScript regressions for
example navigation and exact preview export when Node is on PATH (or
`NODE` is set). These checks do not install browser tooling.

## Compare served Studio assets with an offline build

Run `atomloom studio-assets` to print the identity of the three rendered
Studio assets embedded in that binary, using the same hashes as
`/api/studio-build`.

Run `atomloom studio-assets --compare REPORT.json` against an already
saved, local report. The file must use the exact schema-1 object with
`schema`, `html_sha256`, `js_sha256`, and `css_sha256` and be no larger
than 4 KiB. A valid comparison returns only the `status` field with
`match` or `mismatch`; either is a completed comparison. Invalid files
fail with the usual CLI error and no successful result.

The CLI does not connect to an endpoint, open a listener, or inspect
another process. Matching reports establish equality of the three
asset digests, not the provenance of the saved report, the state of
a launcher, the running backend, or readiness of a source tree.

To compare the default local Studio with a reviewed CLI binary, first save
a report from the Studio you already opened. This separate request only reads
its asset identity:

```sh
curl --fail --silent --show-error --noproxy '*' http://127.0.0.1:7071/api/studio-build > studio-served.json
atomloom studio-assets --compare studio-served.json
```

This check never changes the port or restarts Studio. A mismatch does not
establish why the assets differ.

## Open a local Arazzo import for review

Use the [synthetic Arazzo importer checker](../examples/arazzo-pure-import/check.py)
and a local AtomLoom binary. The importer compiles local declarations; it
does not call any API.

```sh
work=$(mktemp -d)
example=examples/arazzo-pure-import
atomloom import-arazzo "$example/workflow.json" "$example/source.json" \
  "$example/mapping.json" --source-alias ./fixture.json --workflow arithmetic \
  >"$work/report.json"
cat "$work/report.json"
```

Review the report and retain its plan SHA-256 separately. Replace the
placeholder with that reviewed pin and provide a separate input sample:

```sh
reviewed_plan=REVIEWED_PLAN_SHA256
printf '%s\n' '{"a":2}' >"$work/sample.json"
atomloom import-arazzo "$example/workflow.json" "$example/source.json" \
  "$example/mapping.json" --source-alias ./fixture.json --workflow arithmetic \
  --expect-plan "$reviewed_plan" --workspace-inputs "$work/sample.json" \
  >"$work/workspace.json" &&
  atomloom check-workspace "$work/workspace.json"
```

In **Редактор → Перенести формулу вместе со входами**, open the generated
`workspace.json`. Confirm replacing editor contents if prompted, then choose
**Инспектировать формулу** to verify the plan without a run. The report itself
is not a workspace. The pinned command validates the sample without execution
and preserves the exact formula and sample JSON text, including signed 64-bit
integers.

## Review one integer parameter in Lab

In **Конструктор → Редактор блоков и дополнительные инструменты**, open
**Подобрать целый параметр в Lab**. **Подставить пример порога** fills the
published synthetic formula, exact source and plan pins, and calibration
request without running anything. **Проверить варианты** evaluates the
listed values. Only a unique improvement without a known regression or an
execution failure yields a candidate. Copy the candidate explicitly for
separate review; the tuner does not read fresh tests, replace a formula,
save a draft, or approve it. The source hash must match the exact pasted text.

## Run the fixed Lab comparison

In **Конструктор**, open **Проверить две версии формулы в Lab** and
click **Сравнить на 5 тестах**. The local server runs both pure drafts
on the same five synthetic cases and shows exact matches, native calls,
improvements and regressions. The button performs a new comparison;
it does not apply a draft to the working registry or access any source.

To compare a custom pair, open **Сравнить свои формулы в Lab** in the same
section. Paste two `.loom` or JSON formulas, one typed JSON contract with
the exact native atom versions allowed, and shared JSON cases with
`case_id`, `input`, and `expected`. **Подставить пример реестра** opens a
complete editable example without executing it. Click **Сравнить свои
формулы** to run. The browser keeps integer values as text until the Go
engine decodes them, and the result is aggregate only. Neither formula is
saved, promoted, or applied to a registry.

## Resume a saved exact-match Lab experiment

After a unique validation winner, save the frozen experiment artifact and
record its displayed SHA-256 separately. In a later Studio session open
**Конструктор → Продолжить сохранённый эксперимент Lab**. Select the original
artifact JSON (up to 384 KiB) and enter that previously recorded digest.
**Проверить закреплённый план без запуска** checks the digest, artifact shape
and native plan compilation without rerunning validation, selecting another
candidate, reading a holdout file, or changing the editor. The saved
winner, plan digest and committed holdout digest appear after success.

Only then select the separate holdout JSON (up to 256 KiB) and explicitly
choose **Проверить только закреплённый вариант**. The native verifier checks
the pinned artifact/plan/holdout and split constraints again, then scores
only the frozen winner; the result reports matched, unmatched and failed
cases. A mismatch, cancel or stale request cannot unlock a different plan.
Closing the panel or navigating away clears the local state. The original
artifact can be reopened without reconstructing the candidate generator.

This is the existing exact-match experiment artifact format, not the scored
profile or a general result archive. A digest binds exact bytes, not data
origin, real-world independence or authorization. No automatic execution,
candidate promotion, or publication occurs. Keep artifacts and holdout files
private if they contain private information.

## Start a formula in the interface

Open **Create a typed formula**, enter a name, add one to sixteen named typed
inputs, and choose an input for the first output. The starter is a pure
pass-through plan with no steps. **Create formula in editor** asks before
replacing existing source. The server validates the contract; a rejected
or stale response leaves the editor unchanged. Then use the typed step
form to add a real operation.

## Transfer a formula and its inputs together

In the editor, open **Перенести формулу вместе со входами**. Studio
downloads the source and input JSON as one local workspace file, as
text so exact integers are unchanged. Open that file in another Studio
tab and confirm replacing the current draft. Import does not run,
authorize, or copy the live registry profile. This is separate from
browser drafts, which keep only the source. Keep workspace files
private if their input contains private information or secrets.

A trusted local CLI can check the same file without running any steps:

```sh
atomloom check-workspace atomloom-workspace.json
atomloom run-workspace atomloom-workspace.json --expect-plan REVIEWED_PLAN_HASH
```

Copy `plan_hash` from the check only after reviewing the formula.
Running is explicit and constrained to the stock pure catalog; the file
cannot activate packs, provider credentials or the live registry.

Both Python clients expose the same separation through
`check_workspace(path)` and `run_workspace(path, expect_plan=...)`.
A plan hash pins the compiled formula, not the sample data. For an exact
reviewed copy, also pass `--expect-workspace WORKSPACE_SHA256` to either
command, or `expect_workspace=...` from Python. Use a hash obtained at review
time, not one recomputed after an unreviewed edit. A mismatch is rejected
before parsing or execution. This integrity check does not itself grant
permission to run a formula.

[Carry one reviewed result into the next Workspace](workspace-next.md)
with the standalone CLI. This prepares a new editable file and starts no run.

## Enter preview values without JSON

After creating or inspecting a formula, open **Build typed sample inputs**.
For formulas with only string, boolean, int64 and money inputs, fill in
the fields and select **Apply typed sample**. This replaces only the
sample input object; the formula is unchanged.
Use **Load sample values from JSON** to fill the fields from the current
sample without running steps, then change only the values you need.
Enter money as a
three-letter uppercase currency code and a signed whole number in its
minor units, for example RUB and 12550 for 125 roubles and 50 kopecks.
Both integer and money values are range-checked as text, not converted
to JavaScript numbers. Use the raw **Sample inputs JSON** editor when
the formula includes arrays, objects or another unsupported type.

## Edit .loom as blocks

Open a text formula and select **Редактировать блоки .loom**. Studio reads
its actual named inputs, steps and outputs. For ordinary atom calls, choose
a version and edit each typed argument as a reference or exact JSON. Open
the exact statement for language operators such as parallel or assertions.
Add inputs, steps and outputs or delete an unused block. Studio recompiles
each change without running the formula; a rejected change leaves the
source unchanged. Source comments and statements outside the changed
block are preserved. The existing save, export and undo controls use
the same edited document.

**Редактировать отдельную формулу сверки** in the Kirov example opens a
portable copy of the reconciliation, with only standard atoms. It accepts
records and a polygon; it does not fetch or persist data. This does not
change the protected source acquisition and registry-writing workflow.

The Kirov gallery opens one `loom bundle 1` document with named sections
for both catalogs, both card parsers and reconciliation. Choose
**Редактировать блоки .loom** and switch sections in the block editor.
The top-level entry calls the submitted read, parallel acquisition, comparison, snapshot preparation and guarded publication sections in one execution. The inspection graph and actual top-level progress use this entry. The working run consumes the submitted definitions, not separate copies.
A changed network read or invalid result contract is rejected. The local
bundle now includes parallel branch launch and recovery of an unavailable source. The host still enforces source access and reports measured read counts. Snapshot assembly and price history are visible blocks; atomic publication is a guarded write step with a fixed file and a locally verified receipt. Catalog page
iteration and paced card queues run in the bundle through `iterate` and
`map`. Network guards still enforce the original scopes and ceilings.

The portable M2bomber card parser with `url` and `html` inputs is
[examples/kirov-houses/m2bomber-card.loom](../examples/kirov-houses/m2bomber-card.loom).
It parses but does not fetch photographs; its output contains their URLs.

## Add a typed step without editing JSON

1. Start from a valid JSON formula and select **Discover atoms** in the visual step editor. The
   operation picker lists exact versions of available pure atoms.
2. Choose an atom, an unused step ID and an unused formula output name.
   Bind every named argument to a type-compatible formula input or step
   result, or choose a fixed scalar for string, boolean, int64 or null ports.
   For the demo, try `text.rune_count@1.0.0` with `steps.trimmed`
   for its `text` port and `count_again` for the step and output.
3. Select **Add step**, then **Preview** and **Download canonical JSON**. The demo's
   `count_again` should be 8 without changing its original outputs.
   The downloaded formula can be run with the CLI and the same sample
   inputs.

The browser sends references, literal JSON and the formula as text. The server
validates the declared port type, appends the step and output, and recompiles
without running. A failed or stale edit leaves the editor text unchanged.
For example, a capacity check can bind the window and workload to external
inputs while keeping capacity `11` in the formula. Int64 bounds are exact;
empty string and false are distinct from an unspecified value. Composite
values still use typed references. **Step timeout (ms)** can attach a
cooperative deadline of 1–30,000 ms to the new pure step. Leave it blank
for an ordinary unwrapped step. Authoring checks the same native rule as
JSON/text and does not preview or execute. An invalid or stale response
leaves the editor unchanged. This form is not a nested-block or
text-DSL editor.

## Add an output to an existing formula

Under **Map a named output**, choose **Discover output sources**. Give the
new output an unused name and select a typed formula input or a terminal
step result (one no later step depends on). **Add output mapping** changes
only the output bindings; it does not execute the formula or overwrite an
existing mapping. Use Preview to see the additional field, then export
and run the canonical JSON with the same input via the CLI.

**Undo last visual edit** restores the exact prior formula after a visual
create, append or mapping operation. It works only for the latest edit
in the current tab when the previous source was at most 256 KiB. Manual
formula edits, loading another source and restoring the demo clear the
undo entry. The block editor also supports this undo. Changing only sample inputs does not. Undo does not persist
across a reload.

## Try a built-in example

The gallery is at the top of the editor, above the JSON fields.

Choose Unicode text, exact int64 addition, money allocation, **Fixed-width
audit**, **Capacity over time**, or **Newly open items**, and select
**Load selected example**.
The fixed-width example displays decoded rows and layout diagnostics.
The capacity example provides an interval timeline and a table of
overloads. The task example compares two synthetic task lists and never
updates tasks. These three are embedded from the same fixtures as the CLI;
Studio does not open files from the repository at runtime. Selecting a different example
does not change either editor. Replacing an existing formula or sample
asks for confirmation; Cancel preserves both editors and your latest
preview or export. These examples are local pure formulas. In the amount
example, the minor-unit split is 2, 2 and 1; it does not move money.

Use **Trace output** to highlight a selected output's static sources.
Studio distinguishes a literal value from a direct input or step
reference. It highlights transitive dependencies, including ordering
constraints, but does not assert which conditional branch actually ran.
Importing or editing the formula clears an old trace.

Preview also shows a read-only table for a small rectangular records
output with scalar cells. Each table is capped at 20 rows and 12 columns.
Integers are rendered exactly as text; HTML-like cell values are displayed
literally. Larger, nested or ragged outputs remain available as raw JSON.
The table is a convenience and does not change the canonical export.

For larger selected typed `records` outputs, open **Таблица выбранного
выхода**, choose a declared records output and click **Показать таблицу**.
The editor validates the entire selected array before showing any rows:
up to 512 records, 12 columns across all records, 64 KiB of selected JSON,
256 UTF-8 bytes per field name or decoded string cell. It then renders
at most 20 rows per page; Previous and Next move in original row order
and show the exact current range and total. Column order and union are
consistent on every page, missing fields stay distinct from `null` and
text, and int64 values are displayed without converting them to JavaScript
numbers. Nested arrays and objects are marked as such, not expanded. A
malformed row anywhere in the array or a limit violation prevents any
table from being shown. The full original JSON remains available and
unchanged. Paging is local, never starts another run or sends data, and
a formula/input change, new run, or navigation discards the old table.

When Preview rejects a formula or a sample input, Studio offers an
explicit jump to the relevant editor. If the server can identify a
unique structured source token, the button selects that token even
after non-ASCII characters; otherwise it focuses the editor without
guessing a location or moving your caret. Diagnostics show a stable
code, stage or known node, not a source excerpt or file path.

While Inspect or Preview is pending, **Cancel request** stops waiting in
the browser and returns focus to the initiating button. Editing the
formula or starting a new request discards the earlier response. A local
eight-second wait timeout also discards it. None of these actions
overwrites the editors; stopping the browser's wait is not a guarantee
that server-side work has already stopped.

**Скачать результат JSON** saves the exact successful preview output as a local file. It is unavailable before a result or after editing or clearing the current result. Studio does not parse and re-encode the output in JavaScript, start another run, or upload the file.

**Скачать текстовый выход (.txt)** is a separate action for an ordinary
successful pure Preview that declares exactly one string output; it may
also declare non-string outputs. It saves just that string as
`atomloom-output.txt`, preserving UTF-8 characters and line endings
without rendering or rerunning the formula. The string may be empty,
must not contain NUL, and is limited to 256 KiB and the overall Preview
response budget. The button is unavailable for failed, streaming,
step-value or IF inspection runs, and edits invalidate the download.
Specialized fixture downloads and the complete JSON result remain available
under their existing rules.

### Read a supported LibreOffice sheet by name

Open **Выбрать лист по имени из XLSX LibreOffice**, then use ordinary
**Preview** to try the prepared, independently generated workbook. The
editor shows seven native operations. **Файл XLSX** replaces only the
archive input, not the editable sheet name, and does not run the formula.
Use ordinary Preview to see only the selected worksheet results. The
separate opt-in step-value view can display shared strings or workbook
metadata that also cover other sheets.

This is a bounded [LibreOffice export profile](worksheet-exported.md).
It does not evaluate workbook formulas or accept arbitrary Excel files.
The stock editor does not require a LibreOffice installation.

### Try direct paragraphs from a local DOCX

Open **Прочитать простые абзацы DOCX** and use **Inspect** to
see the ZIP selection, paragraph decoder and counter. For the unchanged
example, choose **Подставить DOCX из файла**, select a local file up to
192 KiB and apply it to the input. Apply and Undo stay in the browser;
the file is not sent to local Studio before ordinary **Preview**.
Inspect checks the formula without sending the sample. This narrow
[WordprocessingML paragraph checker](../examples/direct-docx-paragraphs/check.py)
does not render Word content or resolve relationships, and refuses
unsupported tables, fields or revisions rather than returning a fragment.

**Сравнить абзацы двух DOCX** offers the same browser-local staging for
the **До** and **После** slots. Each file is limited to 192 KiB and the
combined JSON sample to 512 KiB. Run ordinary **Preview** after both
files are staged. The result is an exact paragraph comparison, not a
visual or formatting comparison.

**Прочитать простые абзацы ODT** supports the same browser-local staging
for the narrow ODT profile: Inspect → **Подставить ODT из файла** →
**Подставить ODT во вход** → **Preview**. The file is limited to 192 KiB;
a ZIP signature alone does not validate the document. The Preview shows
logical paragraph text, not rendered layout.

**Проверить текст при переносе DOCX в ODT** accepts the two different
formats in their named slots. Each Apply stays in the browser. Preview
compares exact supported paragraph text by ordinal, and reports both
counts plus any different ordinals. This checks text after a conversion;
it does not convert a document or compare its visual appearance.

### View intermediate values from one run

**Запустить и показать значения шагов** is a separate local action for flat
pure formulas. It runs the current formula once and reveals the completed
steps' results as exact JSON text, not their input arguments. Use it only
with data you want to inspect on your screen: values are not redacted.
Ordinary Preview is unchanged.

This view accepts at most 64 top-level steps, shows at most 4 KiB per value
and 32 KiB of values in total, and identifies omissions. Nested formulas
and control blocks are not supported in this mode. A rejected run exposes
no partial values; opening or editing a formula does not run it.
The panel does not save intermediate values or add them to the ordinary
result download.

### Work with local calendar exports

**Сверить две локальные выгрузки календаря** compares two explicitly
selected narrow-profile .ics texts, by event UID. It performs no calendar
writes. **Сформировать календарный файл ICS** encodes typed UTC/all-day
records using the supplied timestamp and reopens the text as a check.
The exact shipped export example offers a separate **Скачать ICS** action
after a successful Preview; this saves a local file without opening a
calendar application. An input or source edit invalidates the old result.
See [the supported local calendar subset](calendar-ics.md).
**Скачать повторяющиеся даты работ в ICS** offers the same separate download
after previewing a finite all-day schedule with exclusions. No events are
opened or imported automatically.

### Inspect the IF branch that actually ran

The separate IF inspection action executes a flat pure formula once. For
each completed top-level IF it shows the step, THEN or ELSE, and the exact
selected atom version. It never reports conditions, input values, execution
paths, or unselected branches. Both alternatives must pass the pure-plan
check; other controls, nested plans and more than 64 steps are outside this
mode. A failed run returns no partial branch report.

Use **Select canonical JSON to copy** or **Select preview JSON to copy**
to select exact text for Ctrl+C or Command+C. Studio does not read or
write the clipboard. Editing clears the selection controls until a
fresh result is available.

When some input types cannot be filled by the scalar helper, Studio
shows the exact required names and kinds with JSON examples, plus a
keyboard-accessible way to focus the existing raw sample editor. The
examples are inert hints: they do not rewrite data or guarantee that
every atom's additional validation will pass.

For a compiled control step, **Possible targets** lists the exact
versioned operation for each branch or arm. This is static plan
metadata, not a trace of which branch executed. It clears along with
the rest of the plan when the editor changes.

Within each compiled step, use **Reads formula inputs** and **Requires
earlier steps** to focus an exact referenced input or step by keyboard.
The two namespaces remain distinct even when labels match. A required
step may be an ordering prerequisite; these links describe the
compiled graph, not a runtime execution trace.

**Check sample types** validates the exact JSON sample and its inputs
without executing any steps. This is stronger than Inspect alone and
different from Preview: a well-typed number can still cause arithmetic
overflow when a formula runs. The check never replaces the sample.

### Preview exact interval records

A bounded table output can also show an **Interval timeline** when every
row contains typed int64 `start` and `end` values with `start < end`.
Rows keep their original order. Exact endpoints and durations are text;
the relative bars are decorative and do not imply a calendar or timezone.
The original table and raw JSON remain available. The timeline is
omitted for string look-alikes, incompatible rows, or browsers without
exact integer support.

### See how a compiled step gets its inputs

Expand **Port bindings** in the compiled dependency view to see each
accepted port, its declared type, and the input or earlier step it uses.
For example, subtraction can show separate `left` and `right` sources
even when both are money. A fixed literal is identified without revealing
its value in this view. Bindings describe the compiled version, not a
new execution, and are omitted if the optional metadata budget is exceeded.
In **Инспектировать формулу**, an output or a bound port can jump directly
to its source in the same inspector. A producing step opens automatically
and receives keyboard focus; a direct formula input gets focus on its own
label. Literal outputs have no jump. The links neither rerun the compiler
nor execute the formula.

### Inspect a frozen Lab draft with its local receipt

Open the **Inspect a draft and receipt** inspector and explicitly select **Guarded
pair** (the default), **Fanout**, or **Backward expression**. Select the frozen artifact and
its separately generated receipt and paste the two expected SHA-256 pins from
your trusted local review context. Studio checks the exact selected bytes,
reconstructs the plan against its native catalog, and verifies that the
passing receipt belongs to that particular artifact and plan.

A match does not rerun the holdout or edit the current formula.
**Load checked formula into editor** is a separate action; preview or
execution is never automatic. Editing the formula or changing the selected
profile, files, or pins clears the earlier evidence. The receipt matches a local
verification record; it is not a publisher signature or approval to run.

See the [guarded-pair checker](../examples/guarded-pair-synthesis/smoke.py) [fanout checker](../examples/typed-fanout-synthesis/smoke.py) and
[backward-expression checker](../examples/backward-expression/smoke.py) examples for creating
the two files with the CLI. The profiles are not interchangeable.

### Measure one local pure execution

**Measure pure run** explicitly runs the current formula against the sample
input (use `{}` for an empty input object). It is different from **Inspect**
and **Check sample types**, which do not run the formula, and from
**Preview**, which shows values.

The measurement view shows only logical step usage, actual native calls,
cache hits and charged output bytes, matching the local CLI `run-stats`
report. It does not show result values, identifiers or timings. Limits
still apply, and no partial counters are shown after an error. Editing
the formula or sample clears the previous report. Editable pure bundles
and their portable JSON documents use the same compilation and counters;
plans that contain effectful steps cannot be measured.

With the [step cache counter checker](../examples/text-step-cache/measure.py), the
two explicit cache steps use one native call rather than two. This is
evidence of reuse on that fixture, not a general runtime speedup claim.


### Work with a large formula

Import the Workspace through **Перенести формулу вместе со входами → Открыть
файл формулы и входов**, then select **Инспектировать формулу**. Import fills
the two editors; it does not check that the plan fits or execute anything.
Inspect shows typed ports, dependencies and top-level steps, including calls
to named subformulas. Use the authored editor to read the complete bodies of
those subformulas. Use **Check sample types** to separately check the sample.

| When you need… | Choose | What it actually does |
| --- | --- | --- |
| Final outputs | **Preview** | One bounded pure run; shows the declared outputs. |
| Progress while running | **Preview with live progress** | One pure run; streams completed top-level steps and opt-in observed intervals of actual `parallel` branches. No intermediate values. Both metadata streams may truncate independently. Wait for the final result before using output. |
| Counters without values | **Measure pure run** | One separate run; reports logical step charges, native calls, cache hits and charged output bytes, not elapsed time or memory. |
| Values for debugging | **Запустить и показать значения шагов** | One run of a flat pure formula, with at most 64 steps, 4 KiB per value and 32 KiB of intermediate values total. It is not the live progress mode. |
| Actual inputs and output of one step | **Запустить и посмотреть шаг** | Runs the entire eligible formula once. At most 64 entry steps; shows the selected native step's arguments and result, each capped at 4 KiB. A supported pure authored bundle may call sibling subformulas, but the selected step must be native and entry control blocks are outside this profile. |

### Actual parallel branch evidence

The live Preview requests `parallel_trace: "branches_v1"` on the existing
`/api/preview-stream` endpoint. It still runs the submitted pure formula
exactly once. The server emits an opaque run identity, compiled groups and
their expected named branches, then start/end events from the worker
actually chosen by the execution pool. A nested/repeated group has its own
ordinal and, when nested inside a parallel branch, its parent's group and
branch. The visible path uses only compiled step IDs, not input identifiers,
runtime digests, arguments or results.

The start/end times share one real monotonic origin and measure branch
invocation wall time, not CPU occupancy, scheduling predictions, provider
request timings or arrival time of HTTP messages. Top-level logical
completion events retain their old meaning. Separate bounded nonblocking
branch metadata (up to 256 events and 32 KiB of encoded messages) is
truncated independently of normal output; lost metadata is explicitly marked. A complete
successful same-run trace lets Studio compare half-open intervals: touching
endpoints are not overlap. Truncation, invalid identities, missing ends,
failure, cancellation or an abandoned/replaced request never imply zero
overlap. The model covers the explicit `parallel` operator (including
nested instances), not inferred concurrency of independent top-level
steps, MAP workers or external actions. Non-opt-in stream clients keep
their original wire format.

The native test holds two actual pure handlers on channels until both
have entered, then checks overlapping intervals. A workers=1 control
returns the same values sequentially. No timing is inferred from static
dependency links or a second execution.

These limits are separate:

- **Browser Workspace**: 4 MiB container, with at most 256 KiB of formula text
  and 512 KiB of sample JSON. The Preview request, with those strings escaped,
  must still fit 1 MiB; so must the encoded server response.
- **Studio compiler**: at most 128 authored steps in a flat formula, or
  128 in the entry and 128 in each definition of a bundle. This is not a
  limit on the number of atoms in the catalog or the number of calls at run
  time. Splitting steps into named pure subformulas can keep each section
  readable and within its source limit; it does not remove runtime work.
- **Ordinary Studio Preview and Measure runtime**: 2 s deadline, 2 worker
  slots, 2,048 logical step charges and 512 KiB of charged serialized outputs.
  Nested calls, loop iterations and cache hits can consume step budget.
  Output bytes include intermediate charges and the final result, not only
  the bytes in the download. These are local budgets, not throughput claims.

If a section exceeds the editor limit, split it only at a typed boundary where
that preserves behavior, or check the unchanged trusted document through CLI:

~~~sh
atomloom run-text flow.loom --input sample.json
atomloom run-stats flow.loom --input sample.json
~~~

The CLI commands above use the core runtime defaults, not the Studio host
profile. A CLI success does not prove that the document fits Studio. Use the
same small representative sample when comparing; a result beyond a host limit
does not imply a missing atom.

Implementation: [Studio compiler and Preview limits](../studio/studio.go),
[browser file import](../studio/assets/studio.js),
[completion stream](../studio/preview_stream.go),
[Measure handler](../studio/measurement.go),
[selected-step profile](../preview_step_detail.go) and [runtime counters and
defaults](../run.go).

### Open a text formula in the same editor

The formula editor accepts either JSON or the .loom source format. Open
**Падение запаса** from the catalog for a small .loom example or import
your own .loom file. Inspect, sample validation, preview (including live
progress), and measurement use the same typed plan as the CLI. The
canonical download is JSON in either case. When inspecting a pure bundle,
it includes the entry and its reachable definitions, so it can be
re-imported and run with the same native atom versions. **Скачать текст
формулы** preserves the authored source, including comments and all
definitions, and is the format to keep if you want to visually edit its
named sections. To edit an imported pure JSON bundle, choose
**Редактировать блоки формулы**. Studio recreates the source, verifies the
compiled plan identity, and opens the same block editor. Conversion never
runs the formula and can be undone. Importing or downloading a formula
does not grant effects.


### Inspect what a formula actually calls

**Инспектировать формулу** opens an inspector inline in the editor. Expand
a step to see the resolved operation/version, its argument bindings,
output type and declared effect. Known operations also identify the
implementation in the public Go source tree. It distinguishes Go
operations, host-specific rules and real nested formula/control targets.
A compiled Go operation is an execution unit, not evidence that its
algorithm is itself authored in .loom. The Kirov listing adapters sit
outside the pure formula. Inspection never invokes them or any atom.

In **Редактор блоков → Схема вызовов и атомов**, expand a compiled section
and choose **Открыть шаг в редакторе: <id>** next to a step. This opens and
focuses the exact editable row in the selected definition. Identically
named steps in another definition are not confused. If the section is
already open, the link focuses the row locally; otherwise Studio uses a
compile-only Describe and checks the original source, entry plan, target
section plan and exact returned step before navigation. The map covers
the bounded compiled reachable subformulas from the currently selected
section; return to the main formula with the section selector to see the
whole reachable call tree. No formula or input bytes are changed, no atom
is run, and a stale source, closed panel or section switch refuses navigation.


For a portable JSON bundle, use **Inspect**, open the exact declared local
call or control branch, and expand a step in the child section. The
breadcrumb identifies the call path; this is a static compiled view, not
a trace of executed child calls. Port types and source references are shown
by default, but literal payloads are not included in the ordinary graph.
Choose **Показать исходные выражения портов** to reveal only the selected
step's canonical expressions. The local endpoint rechecks the exact source,
entry plan, call-site path and child plan. It does not receive sample
inputs or execute any operation. Literals are raw text (including exact
signed int64 values), references are prefixed with `$`, and the selected
step's type is shown next to each port. Individual expressions over 4 KiB,
stale pins or unsupported metadata are refused rather than showing partial
values. This does not show resolved runtime arguments, actual branch choices
or execution trace. Use the separate execution controls for those available
runtime observations.

For the Kirov profile the inspector opens the complete program, all
input and output names, actual argument expressions, intermediate
outputs and exact default polygon. It describes the nested listing,
change and group fields separately from what the host adds to the
saved JSON. Opening the inspector does not read that JSON or the
catalogues. The separate **Показать сохранённое** action reads the
previously committed data without executing the formula.

### Inspect a bounded ITERATE loop

Open the [document-readiness workspace](../examples/alternate-document-readiness/AtomLoom-Alternate-Document-Readiness-Workspace.json),
select **Inspect**, and expand **Как работает цикл · ITERATE** on
`saturate`. The compiled step names one round, shows the initial state
source, the cap of four rounds, and how each returned `state` and
`done` feeds or stops the loop. A literal state is labelled as fixed
without showing its value in this disclosure; it remains in the source.
The result fields are `state`, `done`, and `iterations`. Reaching the
cap with `done: false` does not prove that further rounds could not finish.

In **Редактировать блоки формулы**, open the same step, then choose
**Открыть подформулу** marked **один раунд**. The editor shows its input
and output types and the atoms that calculate the round. Neither action
runs the formula. The separate **Preview** runs the supplied sample.

For a supported pure named bundle, expand the iteration step in the
block editor, enter a whole number from 1 to 64, and click
**Применить лимит ITERATE**. Only that number changes. Studio recompiles
the bundle without running it, leaves the inputs untouched, and lets you
undo the edit. In the sample, changing 4 to 2 makes the next explicit
Preview stop after two rounds before reaching saturation.

### Find atoms in your local catalog

Open **Каталог атомов** below the built-in formulas. Search by an
operation name or version, or enter a named port such as `rows:records`
and choose an output type. The list is paged and shows exact versions,
required port types and one result type. This view lists pure native atoms
and does not run a formula or load input files.

### Check which Studio page is being served

A local `GET /api/studio-build` returns schema 1 and the SHA-256 hashes
`html_sha256`, `js_sha256`, and `css_sha256` for the actual response bodies
of `/`, `/studio.js`, and `/studio.css`. The HTML hash includes the built-in
examples injected into the served page. Requests must use the existing
loopback authority and be same-origin; the response is not cacheable.
There is no automatic browser request. This is an asset identity, not a
version of the executable or a report about the launcher or source checkout.
An older Studio that predates this endpoint can still be checked by hashing
the three downloads independently.

## Replay a reviewed formula against local cases

To try the stock exercise first, choose **Подставить учебный набор**,
confirm formula replacement if needed, then **Запустить учебный набор**.
The stock formula is visible in the ordinary editor; its three synthetic
cases produce one match, one mismatch and one rejection. It keeps the
manual file/pin fields and the editor sample inputs unchanged. Any source
edit invalidates the exercise selection rather than reusing its pins.

In the ordinary editor, open **Конструктор** and expand
**Проверить формулу на сохранённом наборе тестов** in the composition
tools. The formula is the current editor source; its sample inputs are
not used. Choose the local UTF-8 contract JSON and the exact UTF-8 cases
JSON, then paste the independently reviewed compiled-plan hash and the
hash of the raw cases file. The files and current source go only to local
Studio when you press **Запустить набор тестов**. Case-file bytes are
not normalized; changing CRLF to LF invalidates the previous case pin.

The report shows a numbered outcome for each case, not its input,
expected value or actual value. A wrong result or intentional formula
rejection is not a successful case. Editing the source, pins or selected
files hides outdated evidence. The browser limit is 256 KiB for the
suite, 64 KiB for the contract, and 1 MiB for the complete request.
Use the [pinned CLI replay checker](../examples/pinned-formula-replay/check.py)
to obtain review materials; the hashes establish identity, not authorship
or approval. This action neither installs nor publishes the formula.

## Extract exact frames from a local PCM16 WAV

Open **Вырезать точный фрагмент WAV**, inspect, and choose
**Подставить WAV из файла**. Use a local simple PCM16 WAV up to 192 KiB
and apply it to the `data` port. Set the integer frame interval
`start_frame` (included) and `end_frame` (excluded). The file stays in
the tab until you explicitly press **Preview**. The original file is not
changed. After a successful preview, **Скачать WAV** saves the exact
excerpt. A subsequent edit invalidates the download. Studio neither
plays nor records audio.

This is the bounded local profile in the
[PCM16 checker](../examples/local-pcm16-excerpt/check.py), not a general
audio converter or multimedia editor.

**Найти и вырезать первый громкий участок WAV** uses the same local
file staging. Set the window size in frames and the PCM16 peak threshold.
Inspect shows the window analysis, the search predicate and the clip.
A match must be strictly above the threshold. If no window matches, no
WAV is produced; a threshold edit also clears any earlier download.
The operation measures sample peaks, not perceived loudness. See the
[offline window-and-clip checker](../examples/pcm16-level-clip/check.py).

## Download XLSX from your own formula

Import `examples/typed-xlsx-report/workspace.json` or open your own flat
formula and inputs. Run ordinary **Preview** without tracing or a temporary
file substitution. In a formula built from ordinary native steps without
control blocks, if a declared string output comes directly from the
native `worksheet.encode_xlsx_typed@1.0.0` operation, open **Скачать XLSX из
результата**, select that output, then click **Скачать выбранный выход
(.xlsx)**. Studio saves at most 512 KiB as `atomloom-output.xlsx`; Preview
limits may be lower. The download does not start another run or open the
file. Other outputs, including the raw result JSON, are unchanged. The
size and ZIP signature checks are not a security or provenance check.
Edits, navigation and a new run clear the previous download choice.

## Download a literal XLSX report

Open **Собрать текстовый отчёт XLSX**, edit the sheet name, columns and
rows in the sample inputs, then use **Preview → Скачать XLSX**. A cell
value is a string or null. Keep large exact integers and leading-zero
identifiers as strings. An empty string emits a cell; null omits it.
Formula-looking text stays literal. Studio does not open the workbook
automatically, and edits invalidate the previous download.

The [text workbook checker](../examples/text-xlsx-report/check.py) tests this
intentionally bounded profile: a single sheet with no formulas, links, styles
or macros.

The warehouse CSV example instead starts from a local UTF-8 file (up to
128 KiB) with the exact header `sku,description,quantity,location`. In
**Inspect**, choose **Подставить CSV из файла**, apply it into the text
input, then **Preview → Скачать XLSX**. File selection and Apply stay in
the tab; only the explicit preview passes bytes into the local runtime.
The formula validates the header, parses each quantity as an exact
signed integer, and explicitly formats it as text before export. The
[warehouse CSV/XLSX checker](../examples/warehouse-csv-xlsx/check.py) exercises
CSV parsing and independent worksheet comparison. CSV has no null type.

## Download a local text report as EML

Open **Собрать локальный текстовый отчёт EML**, edit the subject and body,
and choose **Preview → Скачать EML**. The formula writes a plain MIME
artifact and reads its text back to verify it. This does not add delivery
headers, recipients or attachments. Studio does not open a mail application
or send the artifact. The [local EML checker](../examples/local-eml-report/check.py)
checks exact subject/body text and canonical CRLF physical lines.

## Download a plain DOCX with reviewed paragraphs

Open **Собрать текстовый отчёт DOCX**, edit the ordered `paragraphs`
array, and choose **Preview**. The formula creates the DOCX, reads its
document back, and shows the paragraph count and text. **Скачать DOCX**
appears only when that text matches the submitted paragraphs exactly.
The profile preserves spaces, empty paragraphs, tabs and LF breaks,
but does not copy styling or add active fields, links or images.
Studio does not open a word processor. See the
[plain DOCX checker](../examples/plain-docx-report/check.py).

## Remove an unused step without running the formula

In a flat, pure Loom formula with ordinary `let` declarations, expand the
step in the visual editor. **Удалить неиспользуемый шаг** appears only if
no surviving step, explicit dependency or named output refers to it, and
the formula will still have a step. Studio checks the reviewed plan,
removes just the declaration, and recompiles without execution. The input
sample stays unchanged; **Undo last visual edit** restores the prior
source. If the editor changes while the edit is pending, Studio discards
the resulting response.

An unused step can still fail or consume execution resources. Removing it
can therefore change future run behavior. The guard does not claim runtime
equivalence, and does not replace existing editors for bundles or controls.

**Дублировать шаг** adds a separately named copy of an ordinary pure step in
a supported flat formula. Its operation, arguments and explicit dependencies
are kept. The original source remains unchanged at the front of the resulting
document, and the copy has no consumers until you wire it. Studio focuses
the copy, does not run the formula or change its sample inputs, and offers
**Undo last visual edit**. As with any added computation, a copy can affect
run time, limits, or errors even before a result consumes it.

For a pure Loom bundle, select a named definition in the constructor.
**Дублировать шаг** is also available when that definition contains only
ordinary `let` steps. Studio checks both the current definition plan and the
exact bytes of the entire bundle. The copy is inserted only inside the
selected definition; other definitions and the entry source stay untouched.
Switching sections or editing the text invalidates a pending edit. The
entry and definitions with control blocks do not offer this action.

## Inspect the actual inputs and result of one step

Use **Inspect** on a supported flat pure formula, choose a step, and press
**Запустить и посмотреть шаг**. Inspect itself does not run the formula.
The button explicitly executes the whole formula once, and this mode returns
only the selected call's resolved arguments and validated result. It does
not return the ordinary formula outputs. Exact JSON numbers are displayed
as text. Values over 4 KiB are marked as omitted; an unsuccessful or canceled
run shows no partial step values.

This temporary view can contain sensitive values. Studio does not add them
to downloads, copied result exports, or a saved draft. Editing the formula,
changing its sample or selected step, or canceling clears the view. The mode
is off for file-backed input staging and does not change ordinary **Preview**.

For a pure text Loom bundle, the picker also supports native steps in an
ordinary entry formula, even when a sibling step calls a pure subformula.
Studio verifies the exact text bundle and the compiled entry plan. The
values shown are from the chosen entry call only, not an internal step
with the same name. Nested calls and loop occurrences cannot be selected,
and this mode does not accept a portable JSON bundle.

## Prepare a bounded scheduled Worker service

In **Конструктор → Редактор блоков и дополнительные инструменты →
Подготовить расписание + Worker**, select two previously saved Workspace
files and enter their exact file SHA-256 values and independently reviewed
plan pins. Each original byte sequence reaches only the local Studio
authoring endpoint as canonical Base64 (also used for the input JSON),
is rehashed by the Go server, and is checked for valid UTF-8 and paired
Unicode escapes before interpretation. Valid supplementary characters,
literal U+FFFD and escaped backslashes remain unchanged. Both sample
contracts are type-checked without executing samples; the separate
initial/config JSON objects, not the samples, become service bindings.

The explicit preparation button verifies both pure plans and the
native schedule/Worker route in memory. It displays the typed inputs and
outputs, exact plan and package pins and immutable service settings.
It never opens a state directory or starts a Worker. An edit, change of
selected files, cancellation or navigation invalidates the download.
The actual object emitted by a schedule slot must match the Worker input
ports; that dynamic payload is checked only at admission during a real run.
The private canonical JSON package preserves exact signed integers,
contains no launch paths and omits the Workspace samples. Do not put
credentials or secrets in formula literals or the configured data. The plan and
package pins are identity checks, not authorization or provenance.

After downloading, use the displayed inert check and separate manual
CLI launch commands with a private dedicated directory you choose.
The CLI independently verifies package bytes, canonical form, settings
and native pure plans before opening that directory. For the exact
[example and acceptance checker](../examples/studio-worker-service-package/),
see the [foreground service contract](scheduled-jobs.md#bounded-foreground-scheduled-worker-service).
This is not a Studio process launcher, persistent service dashboard or
live Preview: no automatic launch, stop, or remote execution is implied.


### Save one completed preview with its formula and data

Use ordinary **Preview** with the completed-step trace enabled. On a complete
bounded response, **Скачать архив предпросмотра** downloads a local JSON record
only when explicitly clicked. The server must confirm the entire compiled plan
is pure and requires no capabilities, including unexecuted branches. It contains the exact authored formula, exact
input and output JSON **as strings**, their UTF-8 SHA-256 hashes, the returned
compiled plan hash and observed top-level logical step completions in order.
JSON strings avoid rounding signed 64-bit integers in a browser. The trace
includes cached logical completions and is not a branch or timing trace.

The export is unavailable for Inspect, live streaming, special Kirov routes,
staged files, incomplete or malformed traces, edits, navigation or canceled
requests. Text is limited to 768 KiB before encoding and the complete archive
to 1 MiB. No result is rerun, uploaded or automatically stored by this action.
This is a local observation, not a signed provenance receipt, environment lock,
or proof that a future replay will produce the same results. The archive
contains the entire submitted data and returned values; keep it private when
those contain private information.


### Reopen an editable formula from a preview archive

In **Перенести формулу вместе со входами**, choose the exact JSON downloaded by
Studio's preview-evidence export. Click **Сверить архив и текущий план**.
The browser validates the closed canonical v1 archive, its three embedded
UTF-8 SHA-256 pins, literal signed-integer JSON and complete top-level step
inventory. It then sends only the archived formula for a compile-only Inspect,
requiring the exact plan hash and matching step identifiers/types. The
sample and historical result stay local. The old result is separately labeled
as archived; it never becomes the result of the current editor.
The stricter JSON scan also limits input/output depth to 48 and nodes to
10,000 each; unsupported large archived structures may still be read
externally as JSON but cannot be reopened through this profile.

After successful review, explicitly choose **Открыть формулу и входы из архива**
and confirm replacement if needed. The raw source and input strings are
restored without parsing their integer values into browser numbers. An edit,
navigation, changed file, closure or cancellation invalidates a pending review.
Inspect and Preview are separate actions. The archive is supplied by the
operator and could be forged with recomputed checksums: these checks show
internal consistency and current plan compatibility only, not authenticity,
proof of previous execution, sample type validation or successful replay.
