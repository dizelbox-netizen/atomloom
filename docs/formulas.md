# Formula guide

A formula is data. An operation is a Go implementation selected from an
immutable registry snapshot. The [working document](../examples/new-open-items/flow.loom.json)
compares snapshots of a queue. It selects open rows in both snapshots,
subtracts the previous IDs from the current ones, and counts the result.
A reopened item is included. The order comes from the current snapshot.

For a compact authoring format that produces the same document and plan,
see [Text formulas](text-formulas.md).

## Load and check

```go
f, err := atomloom.Parse(raw)
if err != nil { return err }
compiler := atomloom.Compiler{Atoms: std.Registry().Snapshot()}
p, err := compiler.Compile(f)
if err != nil { return err }
preview := p.Explain()
fmt.Println(preview.Hash, preview.Outputs)
out, err := p.Run(ctx, inputs)
```

Use [the JSON Schema](../loom.schema.json) for editor feedback. The parser
also rejects duplicate names, trailing tokens, non-integer number syntax,
invalid UTF-8 and excessive depth. The compiler checks signatures, effect
ceilings, dependencies, cycles and exact versions. `Compiler.Gaps` lists
missing keys and static capabilities. Actual authority is checked at dispatch.
Inspect `*atomloom.Error` with `errors.As` or use `atomloom.Is(err, code)`.
The node identifies the step or field when available.

- `schema` must be 1. Formula and port identifiers start with an ASCII
  letter followed by up to 63 letters, digits, underscores or hyphens.
  Operation names can contain multiple such components separated by dots.
  Use exact numeric versions such as `records.count@1.0.0`.
- `inputs` declares the complete set of named ports. Each step has `id`,
  `use` and `with`. Every argument and named output contains exactly one
  of `{"value": ...}` or `{"ref":"inputs.name"}` or `{"ref":"steps.id"}`.
  A literal object containing `ref` remains data inside `value`.
- References create edges. Use `depends_on` for ordering without a value
  edge. Unrelated ready steps use stable lexical passes. Every declared
  step executes unless an earlier error stops the plan.
- Kinds are `bool`, `string`, `int64`, `object`, `array`, `records`, `money`
  and `null`. Records are arrays of objects. Money is exactly an integer
  `minor` and a three-letter uppercase `currency`. A missing field differs
  from explicit null. Use `object.get_string` or another typed accessor for
  nested values. A literal array infers `array` when used directly as an
  output. Named ports can require the more specific `records` kind.
- Decode external inputs with `atomloom.Decode` to preserve signed 64-bit
  integers. Values cross a JSON boundary. Give each concurrent call its own
  context, limits, input and checkpoint. Registered handlers must be
  concurrency-safe, respect cancellation and avoid retaining input references.
- `Plan.Canonical` emits normalized JSON. The SHA-256 plan identity includes
  the document, resolved signatures, branch targets and nested plan hashes.
  A handler implementation is a host trust decision. Change its version
  whenever semantics change.

## Control blocks

Use `Formula.Block` or a step's `control` object. All targets in `cases`
must have compatible port and output signatures. Only the selected branch
runs. Other branch results have no addressable names. The target can be
a registered atom or a document in `Compiler.Formulas` keyed by exact
version. A nested document yields its output object. Recursion is rejected.

| Operator | Additional fields and behavior |
| --- | --- |
| `call` | Invoke the selected operation or child plan. |
| `if` | Bind boolean `when` in `with`. False selects `cases.else`. |
| `switch` | A string `when` selects a case. Unmatched values use the main target. |
| `assert` | False `when` stops with `invalid_input` before dispatch. |
| `map`, `foreach` | Bind `items` to records. The target receives one object as `item`. Unique, nonempty string IDs are required. Specify `workers` and `batch`. Optional `rate` limits starts per second. With `collect`, eligible item errors become error codes in ordered rows. Authorization and uncertain outcomes stop execution. |
| `parallel` | Run main and named cases with explicit `workers`. Join as an object keyed by branch. |
| `retry` | Up to `attempts` calls on temporary failure. Exponential backoff starts at `delay_ms` with bounded default jitter. |
| `fallback` | Temporary failure selects `cases.else` once. Both targets must be pure or read-only. The same restriction applies to retry, including nested targets. |

For a data-dependent example, see [bulk-check](../examples/bulk-check/flow.loom.json).
A single operation can be reused in any number of formulas. A new target
requires a Go registration. Changing only the wiring requires a new document.

## Bounds

Documents are limited to 1 MiB, individual decoded values to 4 MiB and
JSON nesting to 48 levels. A document has at most 1,024 steps and 128
ports per map. Expansion is limited to 12 nested calls and a combined
8,192 documents plus steps. Default execution allows 30 seconds, 100,000
calls, 32 retries, 32 MiB of counted results and one worker. A host can set
`Limits` explicitly. Worker counts are at most 128. Batches have 1–10,000
items. Nested calls share the same worker slots, deadline and counters.

These counters measure serialized results and calls. They do not impose a
hard process memory limit or preempt arbitrary Go code. Use bounded pages
and process isolation for large or untrusted workloads.


## Export the input and output contract

`atomloom contract FORMULA.json` (or `atomloom contract-text FORMULA.loom`)
compiles a formula without running it and reports its name and exact plan hash
with separate `input_schema` and `output_schema` documents in
[JSON Schema 2020-12](https://json-schema.org/draft/2020-12/json-schema-validation).
Both commands accept the same pinned `--pack FILE SHA256` options as other
formula commands and never accept an input data file.

Each named port is required, including a port of kind `null`; unexpected
top-level properties are refused by the schema. The projection preserves signed
64-bit bounds as exact decimal JSON numbers. Generic object and array contents
are not inferred; records are arrays of objects, and money has exact integer
minor units and a three-letter uppercase currency code. This is a structural
interface, not a full emulation of the native decoder or atom semantics.
Use an exact-capable JSON/parser stack for int64; ordinary JavaScript Number
cannot preserve all such values. The native validator still checks raw JSON
integer spelling, duplicate keys, byte limits and all other runtime constraints.
Compiled contract generation never evaluates a step or authorizes an effect.
