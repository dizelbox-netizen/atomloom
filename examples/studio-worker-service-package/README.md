# Prepare a reviewed scheduled Worker package

Open the **Constructor → Editor tools → Подготовить расписание + Worker**
section in Studio. Save two editable Workspaces with their sample inputs;
inspect each separately and record its plan pin. Obtain each exact file's
SHA-256 with your local checksum tool. Supply both files and their pins,
plus the explicit initial/config JSON and bounded execution settings.
The sample inputs are type-checked only and are not included in the
package. No formula runs, no local directory is chosen by Studio and
no job is queued; the server independently checks both exact original
Workspace bytes and the pure plans. Data travels as strict canonical
Base64, with UTF-8 and paired Unicode escapes checked before decoding. It supports portable bundles as well
as standalone formulas. A prepared package is invalidated on changes,
file selection, navigation or cancellation.

The artifact is schema 1 canonical JSON with the exact schedule/Worker
plans, their original Workspace digests, execution settings and initial/
config values. It contains no launch paths. Keep its formula literals and
configured data private; do not include credentials or secrets. A slot’s
actual result object must satisfy the Worker input contract at execution;
compile-only preparation cannot establish its dynamic contents. A Workspace digest is a binding to reviewed
bytes at preparation, not a provenance signature; the original Workspace
files are not embedded. The package's exact bytes are pinned separately.

Download the private `atomloom-worker-service.json` and copy the displayed
SHA-256 into the inert check command. The CLI revalidates canonical package
bytes, both plans and the pure route contract. Only the second, explicitly
user-run command selects an owner-private dedicated state directory and
starts the bounded service.

```sh
atomloom watch-worker-service-check atomloom-worker-service.json --expect-package PACKAGE_SHA
atomloom watch-worker-service-package atomloom-worker-service.json --expect-package PACKAGE_SHA --state-dir ./private-service
```

The [foreground service contract](../../docs/scheduled-jobs.md#bounded-foreground-scheduled-worker-service)
still applies, including the absolute target and exact manual restart
arguments. Studio has no service start/stop control, live process status
or external authorization here.

The native checker starts an owned ephemeral loopback Studio, compiles
and inspects two fictional Workspaces without execution, downloads the
native generated package byte-for-byte, verifies refusals and checks two
actual local Worker results only through the explicit CLI package command.
It repeats that command and confirms no further commits. No website,
external API, deployed service, or production state is used.
The separate local JavaScript harness checks raw UTF-8 transport and
download/cancel/race behavior; it is not a full browser acceptance test.

```sh
python3 check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256
node ../../scripts/smoke-studio-worker-service.cjs ../../studio/assets/studio.js
```
