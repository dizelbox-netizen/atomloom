#!/bin/bash
# Build the research-only simulator. Keep the production trading binary untouched.
set -eu
cd "$(dirname "$0")/../.."
out="${1:-research/lab-work/formula-search/bin}"
mode="${2:-standard}"
case "$mode" in
    standard) ;;
    --fills|--protocol|--protocol-all|--engine-order)
        python3 -B - "$out" <<'PY'
from pathlib import Path
import sys
target = Path(sys.argv[1]).resolve()
state = Path("research/lab-work/formula-search")
for folder in (state / "bin", state / "comparison/bin"):
    if target == folder.resolve() or (folder.exists() and target.exists() and target.samefile(folder)):
        raise SystemExit("specify a separate directory for the audit build")
PY
        ;;
    *) echo "unknown build mode" >&2; exit 1 ;;
esac
mkdir -p "$out"
work=$(mktemp -d "${TMPDIR:-/tmp}/tt-formula.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
# This script also runs in standalone source copies without tools/clean_build.py.
unset GOCACHEPROG
if [[ -z "${TT_BUILD_DIR:-}" || "${GOCACHE:-}" != "$TT_BUILD_DIR/cache" ]]; then
    root=$(cd "$work" && pwd -P)
    export GOCACHE="$root/cache" GOTMPDIR="$root/go-tmp" TMPDIR="$root/tmp"
    mkdir "$GOCACHE" "$GOTMPDIR" "$TMPDIR"
    export TEMP="$TMPDIR" TMP="$TMPDIR"
fi
python3 -B research/2026-12-14-r758-entry-budget/overlay.py "$work"
python3 -B - "$work/replay.go" "$mode" <<'PY'
from pathlib import Path
import sys
path = Path(sys.argv[1])
source = path.read_text()
marker = "var structureInputs *formulamarket.MinuteStructureInputs"
if source.count(marker) != 1:
    raise ValueError("Unexpected replay source")
# The account simulator requires a watchlist, even with one active pair.
# Bind precisely the same price and corporate-action inputs for all candidates.
if source.count("func main() {") != 1:
    raise ValueError("Unexpected replay entry point")
source = source.replace("func main() {", "func runCLI() {")
# In batch mode the hashed selection is the only source of risk settings.
# The command-line comparison still supports its explicit counterfactual flags.
for old, new in (
    ("type options struct {", "type options struct {\n\tfrozenBudget bool"),
    ("MaxEntriesDay  int", "MaxEntriesDay int\n\t\tMaxDailyLoss *float64\n\t\tMinEntryIntervalSeconds *int"),
    ("calendar, inventory, scope, err := loadInputs(root, period)", """if opts.frozenBudget {
        t := frozen.Trading
        if t.MaxDailyLoss == nil || t.MinEntryIntervalSeconds == nil || *t.MaxDailyLoss <= 0 ||
            *t.MaxDailyLoss >= 1 || *t.MinEntryIntervalSeconds < 0 || *t.MinEntryIntervalSeconds > 3600 {
            return nil, fmt.Errorf("invalid frozen budget")
        }
        opts.budget = &formulamarket.ReplayEntryBudget{DailyLossFraction: *t.MaxDailyLoss, AttemptSeconds: *t.MinEntryIntervalSeconds}
    }
    calendar, inventory, scope, err := loadInputs(root, period)"""),
):
    if source.count(old) != 1:
        raise ValueError("unexpected risk settings in simulator")
    source = source.replace(old, new)
if sys.argv[2] in ("--fills", "--protocol", "--protocol-all", "--engine-order"):
    # Export the fills already emitted by the shared account. Do not change
    # the simulation, its selection or the calculation of receipt hashes.
    for old, new in (
        ("type runResult struct {", "type runResult struct {\n\tFills []formulamarket.MinutePortfolioFill"),
        ("request.TraceFill = func(fill formulamarket.MinutePortfolioFill) {",
         """var fills []formulamarket.MinutePortfolioFill
         request.TraceFill = func(fill formulamarket.MinutePortfolioFill) {
             if fill.Scenario == doubleCosts && fill.Arm == "formula" {
                 fills = append(fills, fill)
             }"""),
        ("return runResult{Period: period,", "return runResult{Fills: fills, Period: period,"),
    ):
        if source.count(old) != 1:
            raise ValueError("unexpected fill recorder")
        source = source.replace(old, new)
source += Path("tools/formula_search/batch.go.txt").read_text()
path.write_text(source.replace(marker, "portfolio.Tickers = frozen.Tickers\n\t" + marker))
PY
if [ "$mode" = "--protocol" ] || [ "$mode" = "--protocol-all" ] || [ "$mode" = "--engine-order" ]; then
    python3 -B tools/formula_search/protocol_overlay.py "$work"
    if [ "$mode" = "--engine-order" ]; then
        python3 -B tools/formula_search/order_overlay.py "$work"
    fi
    go test -count=1 -overlay="$work/overlay.json" -run '^(TestReplayWindow|TestReplayRevisionOrder|TestMinuteIntradaySelection)' ./internal/formulamarket
fi
go build -trimpath -overlay="$work/overlay.json" -o "$out/replay" research/2026-12-14-intraday-shared-account/replay.go
if [ "$mode" = "--protocol" ]; then
    exit 0
fi
if [ "$mode" != "--protocol-all" ] && [ "$mode" != "--engine-order" ]; then
    go build -trimpath -o "$out/formula" ./cmd/strategyformula
    go build -trimpath -o "$out/requirements" ./tools/formula_search/requirements
fi
# Simulate longer indicators on the same certified inputs, reserving additional
# sessions before scoring. Retain the standard executable for the full cohort.
python3 -B - "$work/replay.go" <<'PY'
from pathlib import Path
import sys
path = Path(sys.argv[1])
source = path.read_text()
for marker, change in (
    ("type frozenSelection struct {", "type frozenSelection struct {\n\tExtendedWarmup int"),
    ("policy := calendar.Execution", """policy := calendar.Execution
    extra := frozen.ExtendedWarmup - len(calendar.WarmupDays)
    if extra <= 0 || extra >= len(calendar.Days) || frozen.ExtendedWarmup > formulamarket.MaxMinuteHistorySessions {
        return nil, fmt.Errorf("invalid extended warmup: %d", frozen.ExtendedWarmup)
    }
    calendar.WarmupDays = append(slices.Clone(calendar.WarmupDays), calendar.Days[:extra]...)
    calendar.Days = calendar.Days[extra:]
    policy.HistorySessions = frozen.ExtendedWarmup"""),
):
    if source.count(marker) != 1:
        raise ValueError("unexpected simulation input")
    source = source.replace(marker, change)
path.write_text(source)
PY
go build -trimpath -overlay="$work/overlay.json" -o "$out/replay-long" research/2026-12-14-intraday-shared-account/replay.go
if [ "$mode" != "--protocol-all" ] && [ "$mode" != "--engine-order" ]; then
    go build -trimpath -o "$out/coverage" ./tools/formula_search/coverage
fi
python3 -B - "$work/replay.go" <<'PY'
from pathlib import Path
import sys
path = Path(sys.argv[1])
source = path.read_text()
for marker, change in (
    ("ExtendedWarmup int", "ExtendedWarmup int\n\tExtraCoverage string"),
    ("if extra <= 0", "if extra < 0"),
    ("if universe == \"liquid\" {", """if err := addVerifiedDays(root, frozen, calendar, inventory, structureInputs); err != nil {
        return nil, err
    }
    if universe == "liquid" {"""),
):
    if source.count(marker) != 1:
        raise ValueError("unexpected simulation input")
    source = source.replace(marker, change)
path.write_text(source + Path("tools/formula_search/extra.go.txt").read_text())
PY
go build -trimpath -overlay="$work/overlay.json" -o "$out/replay-extra" research/2026-12-14-intraday-shared-account/replay.go
