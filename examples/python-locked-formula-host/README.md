# Two locked formula methods in a downstream Python host

This Linux localhost check uses the installed AtomLoom Python SDK and an
independently pinned native CLI. It exports one reviewed app from the authored
three-CSV reconciliation and inventory join examples, starts a fresh Python
host twice, and verifies real HTTP replies with an independent synthetic
oracle. The host directory has no formula source or Workspace files. There is
no automatic formula run and no external service.

Use Python 3.12, Node.js (tested with 24.24.0), a trusted native binary, and
locally available pip/setuptools/wheel. From the source tree, build and install
the SDK in a disposable directory without downloading dependencies:

```sh
scratch=$(mktemp -d)
cp -R python "$scratch/package"
python3.12 -IB -m pip --isolated wheel --no-index --no-build-isolation --no-deps --no-cache-dir -w "$scratch/wheels" "$scratch/package"
python3.12 -IB -m pip --isolated install --no-index --no-deps --no-cache-dir --target "$scratch/sdk" "$scratch"/wheels/*.whl
python3.12 -IB examples/python-locked-formula-host/check.py /absolute/path/to/atomloom EXPECTED_SHA256 "$scratch/sdk" examples
```

Supply a lowercase SHA-256 from your trusted build receipt rather than
trusting an unverified downloaded file. A binary that changes the reviewed
plan hashes is refused. The example does not alter either formula's numeric
JSON output contract. Python preserves exact signed 64-bit integers; in
JavaScript, ordinary `JSON.parse` produces Number and rounds adjacent large
integer pairs. The included Node witness independently checks the narrow
fixture's raw numeric tokens using BigInt; it is not a general JSON parser.

This uses inferred output schemas, not guarded closed-output declarations.
The test host binds only to numeric loopback, is stopped after each run, and
is not production HTTP, authentication, or remote deployment code. The
example uses synthetic data only.
