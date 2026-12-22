# Contributing

Use Go 1.25 or newer. Keep application-specific identities, endpoints,
credentials and policy outside this module. Use neutral, synthetic fixtures.
Document any new dependency and its license. Keep the core usable without
network access once the module cache is populated.

Run the integrated offline acceptance gate before tagging. It checks the
Go packages with the race detector, vet and build; all golden scenarios;
catalog parity; and outside Go and installed Python SDK consumers.

```sh
sh scripts/check-local.sh
# Optional toolchain overrides:
GO=/path/to/go PYTHON=/path/to/python3.11 sh scripts/check-local.sh
```

Populate the Go cache and install the Python build tools separately when
needed; the gate doesn't fetch packages. See [SDK requirements](docs/sdk-smoke.md).

```sh
export GOWORK=off
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./...
go test -run '^$' -bench . -benchmem ./...
go test -run '^$' -fuzz '^FuzzParse$' -fuzztime=10s .
go run ./examples
```

Before tagging, run the [offline Go and Python SDK consumer smoke checks](docs/sdk-smoke.md).

Format changed Go files with `gofmt`. Add failure cases for malformed
inputs, cancellation, privilege changes and replay. Review `go mod tidy`
and generated catalog changes before submitting. Keep versioned operation
contracts immutable. Add a new version for behavior changes and include
migration guidance. Operator changes need matching parser, builder, schema,
execution and preview tests. Test new external adapters with a local
provider and an ambiguous response. Never use live side effects for tests.
