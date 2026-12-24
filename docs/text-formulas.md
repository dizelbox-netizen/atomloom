# Text formulas (syntax version 1)

The text format compiles to the same version 1 formula document and
uses the same type, dependency, version and effect checks as JSON. It
does not evaluate arbitrary expressions or confer additional authority.

```loom
loom 1;
formula due-date;

input received: string;
input holidays: array;

let due = civil.add_business_days@1.0.0(
  date = $inputs.received, days = 2, holidays = $inputs.holidays
);
output due = $steps.due;
```

The header and formula declaration are required. Statements end in a
semicolon. Put a `#` comment between tokens, not within a JSON literal.
Inputs declare names and types. A `let` binds a named call with named
arguments and an exact version. An expression is a reference to an input
or step, or a strict JSON literal. Strings, arrays, objects, booleans,
null and signed int64 literals use the same rules as the JSON format;
fractional and exponent-form numbers are not accepted. Use `output`
to name a result. Source errors include the 1-based line and byte column; type and
execution errors still identify the relevant plan step when available.

```sh
go run ./cmd/atomloom compile-text examples/civil-sla/flow.loom
go run ./cmd/atomloom run-text examples/civil-sla/flow.loom --input examples/civil-sla/input.json
```

`compile-text` prints canonical formula JSON; it does not execute the
formula. Source and generated JSON must each fit in 1 MiB. `run-text` compiles and executes a pure formula with the normal
runtime limits. Identical text and JSON formula structures have identical
plan hashes. See the [calendar fixture](../examples/civil-sla/flow.loom)
for eight outputs from the same formula as the JSON version.

## Assertions and branches

```loom
assert checked when $inputs.valid then integer.add@1.0.0(left = $inputs.base, right = 0);
if selected when $inputs.multiply then integer.multiply@1.0.0 else integer.add@1.0.0(
  left = $steps.checked, right = $inputs.factor
);
switch secondary when $inputs.mode default integer.add@1.0.0
  case scaled = integer.multiply@1.0.0(left = $steps.checked, right = $inputs.factor);
```

`assert` stops the plan when its boolean condition is false, before the
target call. `if` selects one of two targets using a boolean condition.
`switch` matches a string against exact case labels and uses its default
target when no case matches. Put one named argument list after the last
target. All branch targets share that list and must have identical port
and output types. The compiler checks every target before execution,
even one that cannot be selected by this run. Neither `when` in the
argument list nor `main` as a case label can be used. A case label is
an ASCII identifier; a label named `default` is an ordinary match for
the string `"default"`, not a replacement for the fallback target.
A switch requires 1 to 128 cases.

See [text-capacity](../examples/text-capacity/flow.loom) and its
[equivalent JSON](../examples/text-capacity/flow.loom.json).
## Map and parallel

```loom
map checks workers 3 batch 2 collect then sample.check@1.0.0(items = $inputs.rows);
parallel pair workers 2 first integer.add@1.0.0
  case product = integer.multiply@1.0.0(left = $inputs.left, right = $inputs.right);
```

`map` takes a `records` argument named `items`; the target takes an
`item: object`, which the runtime binds for each record. Records need unique,
nonempty string IDs. The result keeps the input order, including an empty
result for empty input. To generate inputs instead of supplying them, see the
[bounded integer parameter grid](../examples/integer-series-grid). The [capacity planner](../examples/capacity-grid)
uses the same demand and window for every candidate. Set workers (1–128) and batch size (1–10,000)
explicitly. The optional
`rate` and `collect` clauses appear after `batch`, in that order. Rate, when provided, is
1–100,000 calls per second; omission leaves the per-MAP rate throttle off.
Without
`collect`, a failed row rejects the run; with it, eligible per-row failures
are included as error records by the existing JSON control implementation.

`parallel` runs one `first` target and 1–128 labeled cases.
All targets share the parenthesized named arguments and must declare
identical input and output types. The result is an object with `main`
for the first target and one entry for each case label. `main` cannot
be reused as a case label. Concurrency is capped by both the statement
and runtime policy.

```sh
# Native CLI target pair:
go run ./cmd/atomloom run-text examples/text-parallel/flow.loom --input examples/text-parallel/input.json
# MAP using a pure sample atom registered by the example runner:
go run ./examples --text bulk-check
```

The `sample.check` atom is an example of a Go host registering a target
that accepts `item: object`. It is not installed in the native CLI. To supply your own
pure composed target to the CLI, use a [pinned local pack](applications.md#run-a-formula-with-a-pinned-local-pack).
Other controls, including `retry`, remain available in
[the JSON formula format](formulas.md#control-blocks). This is not a shell
or a second execution engine.

The offline release check uses the actual built CLI to compare an IF
formula written independently in text and JSON. Both bind the same
versioned plan and return both signed int64 boundaries. The test also
rejects an unknown version or incompatible signature in an unselected
branch, malformed input types and arithmetic overflow in both forms.

### Apply a cooperative timeout to one step

```text
timeout checked within_ms 1000 then integer.add@1.0.0(
  left = $inputs.value, right = 0
);
```

The equivalent JSON step uses `"control":{"op":"timeout","timeout_ms":1000}`.
The duration must be a literal integer from 1 to 30,000 milliseconds.
The exact target must be pure. It is called at most once under a child
context that cannot outlive the enclosing context. An expired step
returns a structured cancellation, with no later outputs.

This depends on trusted Go code cooperating with its context; it does not
preempt arbitrary code, retry, wait for a durable event, or isolate an
operation from its process. The [timeout canonical-parity Go test](../textdsl/timeout_test.go) checks compiled identity and results. The [portable JSON fixture](../examples/text-step-timeout/flow.loom.json) remains available; its companion authored flow.loom is not present in this checkout.

### Bounded retry and a fallback operation

```text
retry normalized attempts 3 delay_ms 5 then integer.add@1.0.0(
  left = $inputs.n, right = 0
);
fallback checked first integer.add@1.0.0 else integer.multiply@1.0.0(
  left = $steps.normalized, right = 0
);
```

Both forms compile to the existing JSON controls; they do not add authority.
Retry takes 1–10 total attempts and an optional base delay of 0–60,000 ms.
Only a temporary failure permits another attempt, subject to the existing
retry, plan and deadline limits. Fallback invokes one alternate only after a
temporary primary failure. Both exact-version operations must have the same
named input kinds and output kind; an invalid input, canceled step or other
non-temporary failure is not swallowed. The stock text CLI remains pure.

The [recovery canonical-parity and temporary-error Go tests](../textdsl/recovery_test.go) compare compiled plans and exercise synthetic temporary-error behavior without contacting a service. The [portable JSON fixture](../examples/text-step-recovery/flow.loom.json) remains available; its companion authored flow.loom is not present in this checkout.

### Reuse a pure result within one execution

```text
cache saved then object.get_int64@1.0.0(object = $inputs.payload, field = "n");
```

This is the same as a JSON step with `"control":{"op":"cache"}`.
Use it only with a host-vetted deterministic atom whose result depends
solely on its declared inputs, not on an ambient clock, randomness,
context values or resources. The compiler accepts only direct exact
registered pure atoms; this is not a way to cache nested plans or effects.

The cache is private to one execution, limited to 256 entries and 1 MiB
of retained key/result bytes, and compares exact canonical input bytes
and the atom version. Results are independently copied, and failures are
never reused. Hits still observe cancellation and normal logical limits.
A full cache bypasses new entries, and simultaneous cold calls may both
run. Nothing is written to disk, restored from checkpoints or shared
between separate executions.

The [cache canonical-parity test](../textdsl/cache_test.go) checks two-format semantics. The [portable cache fixture](../examples/text-step-cache/flow.loom.json) remains available; its authored counterpart is not present in this checkout. [Native counter tests](../control_cache_test.go) check reuse; result parity by itself does not demonstrate faster execution.


## Accumulate a result across records with FOLD

```loom
fold total then local.accumulate@1.0.0(items = $inputs.rows, state = 0);
```

The target must consume an object `item` and a typed `state` and yield
a result of the same kind as `state`. The target is a trusted pure atom
or a local formula with exactly one output. FOLD processes no more than
4,096 records in supplied order; duplicate records and records without
IDs are allowed. An empty input returns the initial state. Failure or
cancellation returns no partial accumulator. At a durable prefix
checkpoint FOLD is one formula step, not a series of saved item states.

The [authored FOLD stocktake formula](../examples/pure-fold/stocktake.loom) has a [synthetic input](../examples/pure-fold/input.json) and [expected output](../examples/pure-fold/expected.json) with exact signed integer values; see also the [FOLD Go tests](../textdsl/fold_test.go).

## Keep each accumulator state with SCAN

```loom
scan running then local.accumulate@1.0.0(items = $inputs.rows, state = 0);
```

SCAN uses the same reducer contract and record order as FOLD, but returns
an array containing a separate snapshot after each item, without an
initial-state entry. Empty records return `[]`. It retains at most 512 KiB
of encoded states and processes at most 4,096 records under ordinary run
limits. Failure or cancellation returns no partial array. This is not
a streaming or durable per-item checkpoint interface. The [authored SCAN stocktake formula](../examples/pure-scan/stocktake.loom) includes [expected running states](../examples/pure-scan/expected.json); see the [SCAN Go tests](../textdsl/scan_test.go).

## Stop at the first matching record with FIND

```loom
find first_bad then local.is_bad@1.0.0(items = $inputs.rows);
```

FIND calls a trusted pure predicate in record order and stops at the
first true result. It returns `{found:true,index,item}` with a zero-based
integer index and the original record, or `{found:false,index:null,item:null}`
if there is no match. It accepts up to 4,096 records. Records after the
match are not passed to the predicate; any failure before the match
rejects the run. See the [authored FIND formula](../examples/pure-find/first-high.loom), [expected result](../examples/pure-find/expected.json), and [FIND Go tests](../textdsl/find_test.go).

## Transform rows in input order

```loom
transform ready then local.normalize_row@1.0.0(items=$steps.data,batch_label=$inputs.batch_label);
```

TRANSFORM calls one trusted pure target per record and returns the target
objects as `records` in input order. A native target has a typed
`item:object` port and returns an object; a local target declares exactly
one object output. The operator does not require IDs, deduplicate, merge
rows or silently omit rejected ones. Empty input calls nothing. At most
4,096 rows are accepted at execution, and the normalized output array
is capped at 1 MiB. A failure, cancellation or overflow yields no
partial array. Text and portable JSON preserve the same compiled
semantics. See the [synthetic CSV acceptance checker](../examples/pure-transform/check.py).

## One document with local formulas

A bundle beginning with `loom bundle 1;` contains a single `entry` and up
to 24 local versioned `def` blocks. A block is a complete `loom 1;`
formula enclosed in braces. Calls use their exact declared version,
including in the entry formula.

```loom
loom bundle 1;
def local.clean@1.0.0 {
  loom 1;
  formula clean;
  input text: string;
  let clean = text.trim@1.0.0(text = $inputs.text);
  output clean = $steps.clean;
}
entry {
  loom 1;
  formula example;
  let result = local.clean@1.0.0(text = " hello ");
  output result = $steps.result;
}
```

A definition call returns its named outputs as an object. These are
actual nested plans, not callbacks to scripts. Unknown operations,
cycles and shadowing stock atoms are rejected. A bundle does not grant
permissions. `run-text` uses the entry plan; `compile-text` emits the
canonical entry together with the definitions. In Studio, the block
editor can switch sections without replacing the shared source.


### Bounded iteration

```loom
iterate pages limit 4 then example.next_page@1.0.0(state = $inputs.cursor);
```

The target takes an object named `state` and returns exactly `state`
and `done`. Each call receives the previous output state, stopping on
`done: true` or the explicit limit (1 to 64). The result includes
`state`, `done`, and `iterations`; `done: false` means the plan reached
the limit, not that it saw the end of the source. Effects are limited to
pure and explicitly authorized read operations. Failures are not retried
inside the loop, and they do not return partial state as success.


`attempt result then local.read@1.0.0(...);` runs one pure or authorized
read target. The output is an object with `ok`, `value` and `code`, so a
coordinator may distinguish an unavailable source from a successful one.
Permission denials, cancellation and resource limit failures still stop
the execution; this is not a retry or a way to ignore authorization.

### Explicit ordering

A step may depend on another step without consuming its output. Write
`after step_a, step_b` between its arguments and the semicolon. This is
the text equivalent of JSON `depends_on`; ordinary references still add
their own dependencies. The Studio converter preserves both.

### Recover editable text from JSON

```sh
atomloom render-text mapper.loom.json > mapper.loom
```

`render-text` accepts an ordinary JSON formula or a portable bundle. Before
printing source it compiles both representations against the same catalog
and compares the exact plan identity. It does not call any formula steps.
A bundle contains its nested definitions; an ordinary formula that uses
installed operations still requires the same explicit pinned `--pack`
arguments when converting or running it. Generated text does not invent
comments or restore them from JSON.
