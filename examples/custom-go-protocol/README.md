# Independent Go host, installed Python SDK

This standalone Go module registers only a synthetic custom catalog and
exposes the pure JSON protocol v1 through `protocol.Adapter`. It neither
changes the stock catalog nor accepts other CLI commands.

Given a Python interpreter with the AtomLoom SDK installed and a separately
built stock AtomLoom executable:

```sh
sh examples/custom-go-protocol/run.sh /path/to/venv/bin/python /path/to/atomloom
```

The harness copies the example to a temporary directory, applies a local Go
module replacement to the checkout, builds offline and invokes the installed
SDK outside the source tree. Set `GO` if Go is not on PATH. The toolchain and
dependencies must already be available locally.

Version 1 of `custom.mirror` returns the input unchanged; version 2 returns
`-1 - n`, which reverses the signed int64 endpoints without overflow. The
verifier checks both exact endpoints, distinct plan hashes, an unavailable
version, refusal to advertise or execute the synthetic Read operation, and
stock catalog isolation. The Read fixture has no I/O implementation and must
not dispatch. This is an interoperability test, not a sandbox for custom Go
handlers.
