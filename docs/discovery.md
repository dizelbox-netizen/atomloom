# Discovery and validation

Use the compiler that will execute the plan. Its snapshot includes operations
registered by your application and stays unchanged when other versions are
registered later. Construct a new snapshot to expose a new version.

```go
compiler := atomloom.Compiler{Atoms: std.Registry().Snapshot()}
catalog := compiler.Catalog()
fmt.Println(catalog.SchemaVersion, len(catalog.Atoms), len(catalog.Operators))
spec, ok := compiler.Atoms.Lookup("text.trim@1.0.0")
if ok {
    fmt.Println(spec.Inputs, spec.Output)
}
```

`Catalog` lists signatures, control operators, value kinds, registered nested
formula keys and the static effect ceiling. An atom may be registered even if
its effect is disabled. For a pure-only client, filter the atom list by
`spec.Effect == atomloom.Pure`. An application that offers a subset of the
registered operations to a planner must check every proposed target, including
alternate branches, before accepting the proposal.

`atomloom.Operators()` describes the fields of each `control` object. The
operator name goes in `control.op`. The `required` and `optional` lists cover
the remaining fields. Bind ports listed in `with` on the step itself. For
example, `if` requires `control.cases.else` and a boolean `with.when`.
`atomloom.Schema()` returns the embedded JSON Schema, including numeric bounds.
These methods return independent copies that callers may modify.

## Check before running

Use `compiler.ValidateJSON(raw)` when you need only an error. For a document
built in Go, use `compiler.Validate(formula)`. To inspect or run a document,
compile it once and keep the plan.

```go
func preflight(c atomloom.Compiler, raw []byte, in atomloom.Inputs) (*atomloom.Plan, error) {
    p, err := c.CompileJSON(raw)
    if err != nil {
        return nil, err
    }
    if err := p.ValidateInputs(in); err != nil {
        return nil, err
    }
    return p, nil
}
```

- `p.Inputs()` and `p.Explain().Outputs` describe the typed ports. `p.Name()`
  and `p.Hash()` identify the document and the compiled plan.
- `p.Capabilities()` returns the sorted union of capabilities across every
  branch and nested call. An empty list does not guarantee runtime success.
- If a dependency is missing, parse the original bytes with `atomloom.Parse`
  and call `c.Gaps(formula, permissions)` to list missing operations and
  capabilities. Supply permissions from the trusted host. An empty gap list
  does not check types, cycles or runtime policy.
- Use `errors.As(err, &detail)` with `var detail *atomloom.Error` for the
  error code, stage, node and explanation. For instance, `inputs.now`
  identifies an input and `select.control.cases.else` a branch target.

None of these checks invokes handlers. Input validation checks the JSON
boundary and declared kinds. Data-dependent checks such as unique record
IDs still occur during execution. Dynamic authorization remains mandatory
for effects. See [host responsibilities](host.md).

The CLI uses the same methods. `catalog`, `atoms`, `atom NAME@VERSION`,
`operators` and `schema` return JSON. `validate FILE --input INPUT_FILE` adds
an input check. Omitting `--input` checks the document alone. A failed check
returns a nonzero exit code and a diagnostic on standard error.

## Event inputs

For event-driven applications, the optional `event` package supports a
[CloudEvents 1.0 JSON](https://github.com/cloudevents/spec/blob/v1.0.2/cloudevents/formats/json-format.md)
profile with an absolute source URI, RFC 3339 time and object data.
Use `event.Envelope.Object()` to create a detached object input, or
`event.Parse(input)` in a handler that receives a decoded object.

```json
{"specversion":"1.0","id":"n-42","source":"urn:example:orders","type":"example.order.created.v1","time":"2026-01-01T00:00:00Z","data":{"order":"42"}}
```

Use the pair `(source, id)` for deduplication. Version the payload through
`type`. Keep permissions and trusted lookups separate from the message.
The envelope does not prove who submitted it. Omit sensitive fields from
stored task inputs and use a reference to retrieve them when authorized.
