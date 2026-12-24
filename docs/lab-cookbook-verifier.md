# Lab Cookbook verifier / Проверка лабораторий

The [machine-readable index](../examples/lab-cookbook-index.json) contains
the thirteen documented laboratories and their 41 synthetic Studio presets.
For each formula it records the exact source and portable JSON SHA-256, the
compiled plan SHA-256, and each Workspace and expected-output file SHA-256.
It is a fixed, reviewed source catalog; it does not discover external packs
or load a user's private workspaces.

The dependency-free Python tool
[`scripts/check-lab-cookbook.py`](../scripts/check-lab-cookbook.py) has three
separate modes, so listing or inspecting is not an instruction to execute:

- `list`: metadata only; no native executable, no formula execution.
- `inspect`: verify local source/portable/Workspace/expected content pins
  and native pure Workspace contract with the reviewed plan; no formula run.
  Returns typed input/output schemas for each selected preset.
- `run`: explicitly run the selected **synthetic** pure Workspace presets
  and compare all structured outputs exactly with the reviewed independent
  expected files. A plan or Workspace mismatch is a refusal, not a preview.

From the repository root, use the same Python 3.10+ standard library as the SDK:

```sh
python3 -B scripts/check-lab-cookbook.py list
python3 -B scripts/check-lab-cookbook.py list --lab fleet-route-capacity-lab
```

The reviewed index SHA-256 for this edition is:

```
b5580f7632244ad4640ad688550bddc3f3f1850cb44ecbee07762c70ffcc5fca
```

For an inspection or run, provide that reviewed index pin and the trusted
content SHA-256 of your **own compatible local stock CLI executable**. The
native binary hash differs across platforms and builds; use a trusted local
review/build receipt rather than treating a digest calculated after an
unreviewed modification as approval.

```sh
CLI=/absolute/path/to/atomloom
CLI_SHA=REVIEWED_LOCAL_CLI_SHA256
INDEX_SHA=b5580f7632244ad4640ad688550bddc3f3f1850cb44ecbee07762c70ffcc5fca

# Check one scenario without executing its formula:
python3 -B scripts/check-lab-cookbook.py inspect \
  --cli "$CLI" --expected-cli-sha256 "$CLI_SHA" \
  --expected-index-sha256 "$INDEX_SHA" \
  --lab project-capacity-investment-lab --variant base

# Explicitly run a reviewed synthetic scenario:
python3 -B scripts/check-lab-cookbook.py run \
  --cli "$CLI" --expected-cli-sha256 "$CLI_SHA" \
  --expected-index-sha256 "$INDEX_SHA" \
  --lab project-capacity-investment-lab --variant no-option
```

Omit `--lab` to select the whole synthetic Cookbook; repeat it to select
several labs. `--variant` requires exactly one `--lab`. Output is one JSON
report; successful inspection says `checked_contract_no_run`, and exact
run says `exact_fixture_match`. A mismatched input pin, missing path,
duplicate JSON member, symlink or wrong expected file refuses rather than
silently skipping. The tool never starts a server, browser, Worker or Go
compiler and makes no network requests.

По-русски: сначала откройте каталог командой `list`; затем `inspect`
проверит типы и точные версии без запуска. Лишь отдельная команда `run`
исполняет выбранные чистые учебные Workspace и сверяет результат.
Для визуального редактирования импортируйте тот же Workspace в Studio
по [инструкции](composable-labs-studio.md). Если изменили формулу или
входы, старые хеши не должны проходить: это уже новый эксперимент.
Проверяйте и сохраняйте его отдельно, не подменяя исходные эталоны.

Standalone trust-boundary tests:

```sh
python3 -B scripts/test-lab-cookbook-checker.py
```

An exact synthetic match is not live data collection, an operational
authorization or a guarantee of production quality, safety or returns.
