# Self-contained local development pilot

On macOS arm64, with an already built and explicitly trusted stock CLI and
existing Python 3.10+, run:

```sh
python3 -I scripts/check-contained-pilot.py /path/to/atomloom --binary-sha256 REVIEWED_BINARY_SHA256
```

The script checks that exact binary before assembling two byte-identical
unsigned ZIPs in memory. It reads one temporary archive through a separate
verification step using the assembly's SHA-256 as a detached byte-match.
The verifier checks the fixed member order/type/size, canonical manifest
bytes and exact reviewed scripts and fixtures before writing anything to the
consumer directory. Each ZIP member is read by its fixed name, never with
general ZIP extraction. The checked copy runs the native workbench and two
exact signed-int64 Worker jobs from a temporary Unicode-and-space directory
without needing the checkout, installed SDK, external services or credentials.
No archive survives, and the existing binary-only smoke is unchanged.

A publisher signature, independent rebuild, native Windows/Linux acceptance,
installer, and redistribution are **not** part of this check. Neither SHA-256
proves publisher identity or authorizes running an unknown executable. The
verified fixtures and checker hashes intentionally change only after review.

The local aggregate can opt in with `ATOMLOOM_CHECK_CONTAINED_PILOT=1` on
macOS arm64; that gate computes the pin of its own freshly built local
binary. The smoke subprocesses inherit the current environment, so the
pilot is not a hermetic sandbox.
