# From recorded native operations to a verified editable formula

This isolated fixture demonstrates one local procedural-learning handoff.
Five synthetic source paths invoke native Money atoms through the installed
Python SDK. A completed call is not automatically a successful task:
one path returns a well-typed wrong result and is omitted from the worklist.
One reversed path passes only because its two amount values are equal; the
explicit reference edges keep that trace distinct. Three separately named
source families support the independently selected plan.

The runner freezes the agreed symbolic plan along with its declared source
input fingerprints, checks separate calibration examples, and only then
opens separate fresh examples. The native `reference-draft-workspace`
command verifies that exact frozen artifact, its independently recorded plan,
fresh-file digest and editor-sample digest. A fresh oracle failure yields
no Workspace. The independently selected sample is type-checked but not
executed. The runner validates the resulting ordinary editable Studio
Workspace with `check-workspace`; it does not install or deploy it.

## Reproduce

Build the Go CLI from this revision; build and install the corresponding
Python SDK wheel in a separate virtual environment, using trusted local
toolchain and package files. Run from outside the Python source tree:

```sh
/path/to/venv/bin/python /path/to/atomloom/examples/runtime-procedural-replay/replay.py \
  /absolute/path/to/native/atomloom
```

The runner uses the synthetic files in this directory, plus an owned
temporary directory. It expects five completed native paths, four
business-successful results, three reviewed source families, two
calibration and two fresh cases. A changed fresh oracle is rejected. The
sample is an exact signed boundary Money value; its result is deliberately
not computed by the handoff. Temporary artifacts are cleaned by the runner.
For a persistent editable Workspace, use the documented native
`reference-draft-workspace` command with an explicitly new output path.

This is proof of the supplied local fixture, not a general agent-trace
authenticator, independent live data source, approved production skill,
or proof of correctness for arbitrary future inputs.

## Reuse without rechecking the same fresh examples

The separate [reference procedure capsule](../../docs/reference-procedure.md)
keeps the reviewed formula and source-bound evidence together. Explicitly
prepare, retain its exact digest, inspect or open it as an editable Workspace,
then deliberately run a separately pinned typed input. Nothing auto-adopts.
For the installed-wheel and native CLI acceptance, use

```sh
/path/to/venv/bin/python procedure-replay.py /absolute/path/to/native/atomloom <exact-binary-sha256>
```

This repeats the existing synthetic trace fixture and independently verifies
the new capsule handoff and exact signed-extreme unseen input. No actual
assistant data, provider or model is used.
