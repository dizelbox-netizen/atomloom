#!/bin/sh
# Run the public AtomLoom release gates against offline synthetic fixtures only.
set -eu

stage() {
    name=$1
    shift
    printf '==> %s\n' "$name" >&2
    if "$@"; then
        return 0
    else
        status=$?
        printf 'FAIL: %s (exit %s)\n' "$name" "$status" >&2
        exit "$status"
    fi
}

resolve_tool() {
    binary=$(command -v "$1") || {
        printf 'FAIL: locate %s: %s\n' "$2" "$1" >&2
        return 1
    }
    case "$binary" in
        /*) printf '%s\n' "$binary" ;;
        */*) printf '%s/%s\n' "$(pwd -P)" "$binary" ;;
        *) printf 'FAIL: %s is not an executable path: %s\n' "$2" "$binary" >&2; return 1 ;;
    esac
}

GO=$(resolve_tool "${GO:-go}" Go)
PYTHON=$(resolve_tool "${PYTHON:-python3}" Python)
export GO PYTHON
export PATH="$(dirname "$GO"):$PATH"
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly
# An inherited GOPRIVATE/GONOPROXY must not permit direct module fetches.
export GOPRIVATE= GONOPROXY=none GONOSUMDB=none
export PIP_NO_INDEX=1 PIP_CONFIG_FILE=/dev/null PIP_DISABLE_PIP_VERSION_CHECK=1
unset PYTHONPATH PYTHONHOME

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-local-check.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
cd "$repo"

stage "Go race tests" "$GO" test -race -count=1 ./...
stage "Go vet" "$GO" vet ./...
mkdir "$scratch/bin"
stage "Go build" "$GO" build -o "$scratch/bin/" ./...
stage "Admit exact nested JSON requests to a locked local method" "$PYTHON" -I -B examples/app-request-object/check.py "$scratch/bin/atomloom"

# Browser-facing JS checks are standalone and require no browser, packages
# or network. Keep Node optional for consumers building only Go + Python.
if [ -n "${NODE:-}" ] || command -v node >/dev/null 2>&1; then
    NODE=$(resolve_tool "${NODE:-node}" Node)
    stage "Studio JS syntax" "$NODE" --check studio/assets/studio.js
    stage "Studio example link behavior" "$NODE" scripts/smoke-studio-example-link.cjs
    stage "Studio curated gallery defers exact fixtures and protects edits" "$NODE" scripts/smoke-studio-managed-gallery.cjs
    stage "Studio paged curated metadata and exact intentional fixture selection" "$NODE" scripts/smoke-studio-managed-pages.cjs
    stage "Keep absent legacy Gallery links local and passive" "$NODE" scripts/smoke-studio-legacy-gallery-links.cjs studio/assets/studio.js
    stage "Studio atom topics preserve explicit search and typed pagination" "$NODE" scripts/smoke-studio-atom-topics.cjs
    stage "Studio exact money sample inputs" "$NODE" scripts/smoke-studio-money-input.cjs
    stage "Studio exact formula and input transfer" "$NODE" scripts/smoke-studio-workspace.cjs
    stage "Studio dedicated PNG pair mask download and stale-result refusal" "$NODE" scripts/smoke-studio-png-pair-mask.cjs
    stage "Display one chosen records output without another request" "$NODE" scripts/smoke-studio-selected-table.cjs studio/assets/studio.js studio/assets/index.html
    stage "Carry one ordinary Preview output into a typed Studio input" "$NODE" scripts/smoke-studio-carry.cjs studio/assets/studio.js studio/assets/index.html
    stage "Stage four owned local inputs for one exact photo comparison" "$NODE" scripts/smoke-studio-same-photo-stage.cjs studio/assets/studio.js studio/assets/index.html examples/kirov-same-listing-photo-review/flow.loom examples/kirov-same-listing-photo-review/input.json
    stage "Studio exact JSON preview download" "$NODE" scripts/smoke-studio-preview-download.cjs
    stage "Studio locked response object with lossless schema detail" "$NODE" scripts/smoke-studio-locked-response-object.cjs
    stage "Studio locked request object with lossless schema detail" "$NODE" scripts/smoke-studio-locked-request-object.cjs studio/assets/studio.js examples/app-request-object/studio-contract.json
    stage "Studio checks local request JSON against the locked route without running it" "$NODE" scripts/smoke-studio-locked-request-admission.cjs studio/assets/studio.js
    stage "Studio optional preview modes and stale inspection guard" "$NODE" scripts/smoke-studio-preview-mode-notice.cjs
    stage "Studio exact local Kirov snapshot reader" "$NODE" scripts/smoke-studio-kirov-snapshot.cjs
    stage "Studio Kirov offline photo archive, exact digests and retained status" "$NODE" scripts/smoke-studio-kirov-offline-photos.cjs
    stage "Studio detached output draft with no sample, execution or editor write" "$NODE" scripts/smoke-studio-output-draft.cjs
    stage "Studio Lab materialization exact file proofs and stale-result refusal" "$NODE" scripts/smoke-studio-lab-materialization.cjs
    stage "Studio passive Hub regression and earlier review report profiles" "$NODE" scripts/smoke-studio-hub-regression.cjs studio/assets/studio.js examples/compare-hub-pack-operation/AtomLoom-Hub-Operation-Regression.json "$scratch/bin/atomloom" "$repo/examples"
else
    printf '%s\n' 'SKIP: Studio JavaScript checks (Node not available)' >&2
fi

scenario_run() {
    "$scratch/bin/examples" > "$scratch/scenarios.jsonl" || return "$?"
    "$PYTHON" -I - "$scratch/scenarios.jsonl" > "$scratch/scenario_count" <<'PY'
import json
from pathlib import Path
import sys

names = set()
for line in Path(sys.argv[1]).read_text(encoding="utf-8").splitlines():
    row = json.loads(line)
    if type(row) is not dict or set(row) != {"scenario", "result"}:
        raise SystemExit("invalid scenario report")
    name = row["scenario"]
    if not isinstance(name, str) or not name or name in names or type(row["result"]) is not dict:
        raise SystemExit("invalid or duplicate scenario result")
    names.add(name)
if not names:
    raise SystemExit("no scenarios ran")
print(len(names))
PY
}

stage "Synthetic executable scenarios" scenario_run
stage "Bounded iterative document readiness with alternative prerequisite rules" "$PYTHON" -I -B examples/alternate-document-readiness/check.py "$scratch/bin/atomloom"
stage "Bounded integer parameter grid and parallel map" "$PYTHON" -I examples/integer-series-grid/smoke.py "$scratch/bin/atomloom"
stage "Shared-demand capacity optimization on a bounded grid" "$PYTHON" -I examples/capacity-grid/smoke.py "$scratch/bin/atomloom"
mkdir "$scratch/reference-draft"
stage "Reference draft through the built CLI" "$PYTHON" -I scripts/smoke-reference-draft.py \
    "$scratch/bin/atomloom" examples/reference-draft "$scratch/reference-draft"
stage "Frozen reconciliation draft on independent positive and negative cases" "$PYTHON" -I -B examples/reference-reconcile-draft/verify_fresh.py "$scratch/bin/atomloom"
stage "Pinned draft selection across excluded fixture families" "$PYTHON" -I -B examples/draft-family-review/check.py "$scratch/bin/atomloom"
stage "Symbolic reference worklist through the built CLI" "$PYTHON" -I scripts/smoke-reference-worklist.py \
    "$scratch/bin/atomloom" examples/reference-worklist "$scratch"
stage "Frozen guarded pair and lazy holdout through the built CLI" "$PYTHON" -I examples/guarded-pair-synthesis/smoke.py "$scratch/bin/atomloom"
stage "Normalized statuses from two exports without guessing missing records" "$PYTHON" -I -B examples/normalized-source-reconcile/verify.py "$scratch/bin/atomloom"
stage "Structured inbox link and literal MR eligibility formula" "$PYTHON" -I examples/mr-inbox-formula/smoke.py "$scratch/bin/atomloom"
stage "Actual HTML domain formula over one JSON request and response" "$PYTHON" -I examples/listings-html-workflow/wire.py "$scratch/bin/atomloom"
stage "Compile-only local Arazzo import with explicit separate replay" "$PYTHON" -I -B examples/arazzo-pure-import/check.py "$scratch/bin/atomloom"
stage "Pinned Arazzo workspace exports without execution" "$PYTHON" -I -B examples/arazzo-pure-import/check_workspace.py "$scratch/bin/atomloom"
stage "Standalone JSON input and output contracts through the built CLI" "$PYTHON" -I scripts/smoke-formula-contract.py "$scratch/bin/atomloom"
stage "Maintenance readiness with separate data and schedule checks" "$PYTHON" -I examples/maintenance-window-readiness/smoke.py "$scratch/bin/atomloom"
stage "Two-source house registry observation and replay" "$PYTHON" -I examples/house-polygon-registry/smoke.py "$scratch/bin/atomloom"
kirov_saved_batch_check() {
    "$GO" build -o "$scratch/bin/kirov-saved-card-batch-emit" ./examples/kirov-saved-card-batch/emit &&
        "$scratch/bin/kirov-saved-card-batch-emit" > "$scratch/kirov-saved-card-batch.loom" &&
        "$PYTHON" -I -B examples/kirov-saved-card-batch/check.py "$scratch/bin/atomloom" "$scratch/kirov-saved-card-batch.loom"
}
stage "Bounded saved-card batch and exact partial carry-forward" kirov_saved_batch_check
stage "Exact price history across explicit offline saved-card handoffs" "$PYTHON" -I -B examples/kirov-saved-card-price-history/check.py "$scratch/bin/atomloom" examples/kirov-saved-card-batch/kirov-saved-card-batch.workspace.json
stage "One selected listing chart from actual carried local price state" "$PYTHON" -I -B examples/kirov-selected-price-chart/check.py "$scratch/bin/atomloom" examples/kirov-saved-card-price-history
if [ "$(uname -s)" = Darwin ]; then
    stage "Prepare two explicitly selected saved-card files without running the formula" "$PYTHON" -I -B examples/kirov-saved-card-handoff/check.py "$scratch/bin/atomloom" examples/kirov-saved-card-batch/kirov-saved-card-batch.workspace.json
fi
stage "Exact GeoJSON polygon interchange and local boundary filter" "$PYTHON" -I -B examples/geojson-polygon-filter/check.py "$scratch/bin/atomloom"
stage "Exact GeoJSON point collection and local selection roundtrip" "$PYTHON" -I -B examples/geojson-point-collection-filter/check.py "$scratch/bin/atomloom"
stage "Classify local points across overlapping areas with explicit exclusions" "$PYTHON" -I -B examples/local-search-areas/check.py "$scratch/bin/atomloom"
stage "Pinned listing layout and selected scope" "$PYTHON" -I examples/listing-html-profile/smoke.py "$scratch/bin/atomloom"
stage "Domain listing column mapping and explicit formula preview" "$PYTHON" -I examples/listing-recipe/smoke.py "$scratch/bin/atomloom"
stage "Controlled-language availability review and explicit replay" "$PYTHON" -I examples/availability-intent/smoke.py "$scratch/bin/atomloom"
stage "Require the frozen holdout score floor in each group" "$PYTHON" -I -B examples/scored-holdout-group-floor/check.py "$scratch/bin/atomloom" "$PWD/examples"
stage "Confirm a predeclared paired shortlist with a family correction" "$PYTHON" -I -B examples/paired-shortlist-confirmation/check.py "$scratch/bin/atomloom"
stage "Freeze and verify the exact Lab shortlist before opening case data" "$PYTHON" -I -B examples/frozen-draft-shortlist/check.py "$scratch/bin/atomloom"
stage "Draft two exact cache wrappers without executing a formula" "$PYTHON" -I -B examples/draft-cache-pair/check.py "$scratch/bin/atomloom"
if [ "${ATOMLOOM_TEST_CACHE_REPLAY:-0}" = "1" ]; then
    stage "Replay the pinned generated CACHE draft on independent synthetic cases" "$PYTHON" -I -B examples/draft-cache-pair-replay/check.py "$scratch/bin/atomloom"
fi
stage "Scoring formulas for independent hypothesis evaluation" "$PYTHON" -I examples/scored-maintenance-lab/smoke.py "$scratch/bin/atomloom"
stage "Authored hypotheses with a separate frozen holdout" "$PYTHON" -I examples/experiment-hypotheses/smoke.py "$scratch/bin/atomloom"
stage "Locked app wraps and invokes the exact two-source formula" "$PYTHON" -I -B examples/normalized-source-reconcile-app/check.py "$scratch/bin/atomloom"
stage "Locked regional listings dashboard" "$PYTHON" -I examples/regional-listings-board/verify.py "$scratch/bin/atomloom"
stage "Frozen backward typed expression" "$PYTHON" -I examples/backward-expression/smoke.py "$scratch/bin/atomloom"
stage "Frozen typed fanout with a shared step" "$PYTHON" -I examples/typed-fanout-synthesis/smoke.py "$scratch/bin/atomloom"
stage "Paired draft comparison through the built CLI" "$PYTHON" -I scripts/smoke-draft-comparison.py \
    "$scratch/bin/atomloom" examples/draft-comparison "$scratch"
png_crop_smoke() {
    "$scratch/bin/atomloom" run-text examples/png-pixel-crop/flow.loom --input examples/png-pixel-crop/input.json > "$scratch/crop-loom.json" &&
    "$scratch/bin/atomloom" run examples/png-pixel-crop/flow.loom.json --input examples/png-pixel-crop/input.json > "$scratch/crop-portable.json" &&
    cmp "$scratch/crop-loom.json" "$scratch/crop-portable.json" &&
    "$PYTHON" -I -B examples/png-pixel-crop/verify_pixels.py "$scratch/crop-loom.json" examples/png-pixel-crop/expected-pixels.json
}
stage "Exact PNG crop without resampling in both native formats" png_crop_smoke
png_rotate_smoke() {
    "$scratch/bin/atomloom" run-text examples/png-pixel-rotation/flow.loom --input examples/png-pixel-rotation/input.json > "$scratch/rotate-loom.json" &&
    "$scratch/bin/atomloom" run examples/png-pixel-rotation/flow.loom.json --input examples/png-pixel-rotation/input.json > "$scratch/rotate-portable.json" &&
    cmp "$scratch/rotate-loom.json" "$scratch/rotate-portable.json" &&
    "$PYTHON" -I -B examples/png-pixel-rotation/verify_pixels.py "$scratch/rotate-loom.json" examples/png-pixel-rotation/expected-pixels.json
}
stage "Exact PNG rotation without resampling in both native formats" png_rotate_smoke
png_prepare_smoke() {
    dir=examples/png-preparation
    "$scratch/bin/atomloom" compile-text "$dir/flow.loom" > "$scratch/png-prepare.loom.json" &&
    cmp "$scratch/png-prepare.loom.json" "$dir/flow.loom.json" || return "$?"
    for test_pair in 'input.json:expected-pixels.json' 'input-no-upscale.json:expected-no-upscale-pixels.json'; do
        input_name=${test_pair%%:*}
        expected_name=${test_pair#*:}
        "$scratch/bin/atomloom" run-text "$dir/flow.loom" --input "$dir/$input_name" > "$scratch/prepare-loom.json" &&
        "$scratch/bin/atomloom" run "$dir/flow.loom.json" --input "$dir/$input_name" > "$scratch/prepare-portable.json" &&
        cmp "$scratch/prepare-loom.json" "$scratch/prepare-portable.json" &&
        "$PYTHON" -I -B "$dir/verify_pixels.py" "$scratch/prepare-loom.json" "$dir/$expected_name" || return "$?"
    done
    if "$scratch/bin/atomloom" run-text "$dir/flow.loom" --input "$dir/input-invalid-rectangle.json" > "$scratch/invalid-prepare.json" 2>"$scratch/invalid-prepare.err"; then
        return 1
    fi
    test ! -s "$scratch/invalid-prepare.json" && grep -q invalid_input "$scratch/invalid-prepare.err"
}
stage "Three-atom PNG rotate crop contain composition" png_prepare_smoke
png_tile_smoke() {
    "$scratch/bin/atomloom" run-text examples/png-contact-sheet/flow.loom --input examples/png-contact-sheet/input.json > "$scratch/tile-loom.json" &&
    "$scratch/bin/atomloom" run examples/png-contact-sheet/flow.loom.json --input examples/png-contact-sheet/input.json > "$scratch/tile-portable.json" &&
    cmp "$scratch/tile-loom.json" "$scratch/tile-portable.json" &&
    "$PYTHON" -I -B examples/png-contact-sheet/verify_pixels.py "$scratch/tile-loom.json" examples/png-contact-sheet/expected-pixels.json
}
stage "Exact PNG grid channels and transparent empty positions" png_tile_smoke
stage "Exact PCM16 WAV frame clip round-trip with an independent writer" "$PYTHON" -I -B examples/local-pcm16-excerpt/check.py "$scratch/bin/atomloom"
stage "Summarize exact signed mono PCM16 samples and endpoint counts" "$PYTHON" -I -B examples/mono-pcm16-summary/check.py "$scratch/bin/atomloom"
stage "Find and clip the first PCM16 window above a fixed peak threshold" "$PYTHON" -I -B examples/pcm16-level-clip/check.py "$scratch/bin/atomloom"
stage "Measure independent stereo PCM16 channels and cancellation across windows" "$PYTHON" -I -B examples/stereo-pcm16-balance/check.py "$scratch/bin/atomloom"
stage "Build a literal XLSX report with exact worksheet cells and fixed ZIP parts" "$PYTHON" -I -B examples/text-xlsx-report/check.py "$scratch/bin/atomloom"
stage "Convert a typed warehouse CSV to an exact text XLSX" "$PYTHON" -I -B examples/warehouse-csv-xlsx/check.py "$scratch/bin/atomloom"
stage "Bounded pure JSONL run over actual stdin and stdout" "$PYTHON" -I -B examples/pure-jsonl-stream/check.py "$scratch/bin/atomloom"
stage "Fold a bounded JSONL stream into one final state" "$PYTHON" -I -B examples/final-jsonl-fold/check.py "$scratch/bin/atomloom"
stage "Text and JSON versioned IF parity through the built CLI" "$PYTHON" -I scripts/smoke-text-parity.py "$scratch/bin/atomloom"
stage "Cooperative step timeout and JSON/text parity" "$PYTHON" -I examples/text-step-timeout/smoke.py "$scratch/bin/atomloom"
stage "Measured pure run counters" "$PYTHON" -I examples/text-step-cache/measure.py "$scratch/bin/atomloom"
stage "Bounded step cache and JSON/text parity" "$PYTHON" -I examples/text-step-cache/smoke.py "$scratch/bin/atomloom"
stage "Retry and fallback text/JSON parity" "$PYTHON" -I examples/text-step-recovery/smoke.py "$scratch/bin/atomloom"
stage "Plan a dependency graph with fixed execution slots against an independent oracle" "$PYTHON" -I -B examples/graph-slot-planning/check.py "$scratch/bin/atomloom"
stage "Audit a proposed task timetable against an independent oracle" "$PYTHON" -I -B examples/graph-schedule-audit/check.py "$scratch/bin/atomloom"
stage "Dependency cycle audit through the built CLI" "$PYTHON" -I examples/dependency-cycle-audit/smoke.py "$scratch/bin/atomloom"
stage "Inspect all operations of one pinned pack without installing it" "$PYTHON" -I -B examples/hub-pack-review/check.py "$scratch/bin/atomloom"
stage "Separate type and plan drift between two exact pinned Hub reviews" "$PYTHON" -I -B examples/compare-hub-pack-reviews/check.py "$scratch/bin/atomloom"
stage "Same-key Hub operation regression comparison in independent pinned closures" "$PYTHON" -I -B examples/compare-hub-pack-operation/check.py "$scratch/bin/atomloom" "$repo/examples"
stage "Pinned pack dependency planning through the built CLI" "$PYTHON" -I scripts/smoke-hub-plan.py \
    "$scratch/bin/atomloom" examples/pinned-map
stage "Run a resolved pinned Hub pack set through the built CLI" "$PYTHON" -I scripts/smoke-hub-resolved.py "$scratch/bin/atomloom" examples/pinned-map
check_operational_board() {
    "$scratch/bin/atomloom" check-app examples/operational-board/app.json > "$scratch/operational-board.json"
}
stage "Manifest-only operational board through the built CLI" check_operational_board
stage "Compiled bundle as a locked HTTP application" "$PYTHON" -I examples/bundle-http-capacity/smoke.py "$scratch/bin/atomloom"
stage "Invoice from Studio formula through locked app replay" "$PYTHON" -I examples/invoice-total/smoke_app.py "$scratch/bin/atomloom"
stage "Telemetry freshness JSON and HTML from one bundle" "$PYTHON" -I examples/freshness-board/smoke.py "$scratch/bin/atomloom"
stage "Measured tradeoffs across three drafts" "$PYTHON" -I examples/benchmarked-frontier/smoke.py "$scratch/bin/atomloom"
stage "Out-of-order registry revisions in Lab" "$PYTHON" -I examples/latest-record-revisions/lab/smoke.py "$scratch/bin/atomloom"
stage "Measured optimization against an exact holdout" "$PYTHON" -I examples/cache-candidate-replay/smoke.py "$scratch/bin/atomloom"
stage "Paired Lab replay on two nested freshness rules" "$PYTHON" -I examples/freshness-regression/smoke.py "$scratch/bin/atomloom"
stage "Replay one pinned pure formula against an exact local case file" "$PYTHON" -I -B examples/pinned-formula-replay/check.py "$scratch/bin/atomloom"
stage "Paired locked app replay with shared oracle" "$PYTHON" -I examples/paired-app-replay/smoke.py "$scratch/bin/atomloom"
stage "Pinned application replay through the built CLI" "$PYTHON" -I scripts/smoke-app-replay.py \
    "$scratch/bin/atomloom" examples/pinned-workbench examples/pinned-map "$scratch"
stage "Typed CSV planning through the built CLI" "$PYTHON" -I scripts/smoke-imported-workbench.py \
    "$scratch/bin/atomloom" examples/imported-workbench-plan "$scratch"
if [ "${ATOMLOOM_CHECK_CONTAINED_PILOT:-0}" = 1 ]; then
    pilot_sha=$("$PYTHON" -I -B -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$scratch/bin/atomloom")
    stage "Verify a self-contained unsigned native Mac development pilot" "$PYTHON" -I -B scripts/check-contained-pilot.py "$scratch/bin/atomloom" --binary-sha256 "$pilot_sha"
fi
stage "Planning formula reused in locked local app" "$PYTHON" -I examples/workbench-planning-app/smoke.py "$scratch/bin/atomloom"
stage "Locked capacity app replay through the built CLI" sh examples/workbench-capacity-app/verify.sh "$scratch/bin/atomloom"
stage "State audit in JSON and HTML through the built CLI" "$PYTHON" -I examples/state-audit-board/smoke.py "$scratch/bin/atomloom"
stage "Guarded JSON edits through the built CLI" "$PYTHON" -I scripts/smoke-guarded-json-edits.py \
    "$scratch/bin/atomloom" examples/guarded-json-edits "$scratch"
stage "Latency distribution in locked JSON and HTML routes" "$PYTHON" -I examples/latency-distribution/smoke.py "$scratch/bin/atomloom"
stage "Exact telemetry sequence audit through the built CLI" "$PYTHON" -I examples/telemetry-sequence-audit/smoke.py "$scratch/bin/atomloom"
stage "Russian workflow review with explicit ambiguity handling" "$PYTHON" -I -B examples/review-workflow-request/check.py "$scratch/bin/atomloom"
fold_smoke() {
    "$scratch/bin/atomloom" run-text examples/pure-fold/stocktake.loom --input examples/pure-fold/input.json > "$scratch/fold.json" || return "$?"
    cmp "$scratch/fold.json" examples/pure-fold/expected.json
}
stage "Ordered pure FOLD through the built CLI" fold_smoke
scan_smoke() {
    "$scratch/bin/atomloom" run-text examples/pure-scan/stocktake.loom --input examples/pure-scan/input.json > "$scratch/scan-text.json" &&
    "$scratch/bin/atomloom" compile-text examples/pure-scan/stocktake.loom > "$scratch/scan.loom.json" &&
    "$scratch/bin/atomloom" run "$scratch/scan.loom.json" --input examples/pure-scan/input.json > "$scratch/scan-portable.json" &&
    cmp "$scratch/scan-text.json" examples/pure-scan/expected.json &&
    cmp "$scratch/scan-portable.json" examples/pure-scan/expected.json
}
stage "Ordered SCAN snapshots in text and portable JSON" scan_smoke
find_smoke() {
    "$scratch/bin/atomloom" run-text examples/pure-find/first-high.loom --input examples/pure-find/input.json > "$scratch/find-text.json" &&
    "$scratch/bin/atomloom" compile-text examples/pure-find/first-high.loom > "$scratch/find.loom.json" &&
    "$scratch/bin/atomloom" run "$scratch/find.loom.json" --input examples/pure-find/input.json > "$scratch/find-portable.json" &&
    cmp "$scratch/find-text.json" examples/pure-find/expected.json &&
    cmp "$scratch/find-portable.json" examples/pure-find/expected.json
}
stage "Short-circuit FIND in text and portable JSON" find_smoke
stage "Transform ordered records without IDs in text and portable JSON" "$PYTHON" -I -B examples/pure-transform/check.py "$scratch/bin/atomloom"
stage "Pure user-defined FILTER preserves original records" "$PYTHON" -I examples/text-filter/smoke.py "$scratch/bin/atomloom"
stage "Retained asset reference reconciliation in text, portable JSON and Workspace" \
    "$PYTHON" -I -B examples/retained-asset-reconciliation/check.py "$scratch/bin/atomloom"
stage "Seeded repair is reviewed before an independent holdout" "$PYTHON" -I -B examples/seeded-local-repair/check.py "$scratch/bin/atomloom"
stage "Repair receipt binds an editable workspace without running it" "$PYTHON" -I -B examples/seeded-local-repair/check_workspace.py "$scratch/bin/atomloom"
stage "Pinned integer literal tuning with independent native replay" "$PYTHON" -I -B examples/tune-int-literal/check.py "$scratch/bin/atomloom"
stage "Tuning receipt rejects exact calibration input reuse" "$PYTHON" -I -B examples/tune-int-literal/check_receipt.py "$scratch/bin/atomloom"
stage "Reduce one reviewed validation disagreement without reporting values" "$PYTHON" -I -B examples/reduced-validation-witness/check.py "$scratch/bin/atomloom"
stage "Distinguish equally scored drafts by exact pinned validation behavior" "$PYTHON" -I -B examples/validation-behavior-audit/check.py "$scratch/bin/atomloom"
stage "Verify paired draft relations against independent frozen cases" "$PYTHON" -I -B examples/draft-relations-reconciliation/check.py "$scratch/bin/atomloom"
stage "Validate reviewed draft relation pins before opening blind inputs" "$PYTHON" -I -B examples/draft-relations-reconciliation/check-preflight.py "$scratch/bin/atomloom"
stage "Audit two pinned literal axes against an independent synthetic oracle" "$PYTHON" -I -B examples/audit-int-literal-grid/check.py "$scratch/bin/atomloom" examples/audit-int-literal-grid
stage "Reconstruct an explicitly selected grid tuple without evaluation" "$PYTHON" -I -B examples/audit-int-literal-grid/check-draft.py "$scratch/bin/atomloom" examples/audit-int-literal-grid
stage "Package a chosen grid draft and explicit sample without running the Workspace" "$PYTHON" -I -B examples/audit-int-literal-grid/check-workspace-draft.py "$scratch/bin/atomloom" examples/audit-int-literal-grid
stage "Compare fictional registry linkage thresholds on separate pinned holdout" "$PYTHON" -I -B examples/registry-grid-holdout/check.py "$scratch/bin/atomloom"
stage "Contrast cutoff-aware and hindsight decisions under fictional revised data" "$PYTHON" -I -B examples/vintage-lookahead/check.py "$scratch/bin/atomloom"
stage "Verify exact checked registry grid report bytes" sh -c '"$1" audit-int-literal-grid "$2/grid.json" "$2/incumbent.loom" --expect-request ff70b4e69ce59ba90e773fe6661fd914c51ccd5066682a69ebd647f891cc5fc6 --expect-file fe91ef9958d7474a6e0f7636604f29d6e8738b07cfd19c9f76d2943505255146 --expect-incumbent 19a37fe2f762a8018fe29f47219e5ff9239121f582a4471695e8b50645e75d0a > "$3" && cmp "$3" "$2/report.json"' sh "$scratch/bin/atomloom" examples/registry-grid-holdout "$scratch/registry-grid-holdout-report.json"
stage "Known regressions and fresh gains stay separate" "$PYTHON" -I examples/draft-comparison/smoke-split.py "$scratch/bin/atomloom"
stage "Compare exact calibration slopes on separate clean and perturbed suites" "$PYTHON" -I -B examples/calibration-slope-split/check.py "$scratch/bin/atomloom"
stage "Event identity separates replay and fresh windows" "$PYTHON" -I examples/event-window-disjointness/check.py "$scratch/bin/atomloom"
stage "Frozen fanout reused in a locked local app" "$PYTHON" -I examples/typed-fanout-app/smoke.py "$scratch/bin/atomloom"
stage "Declared API compared with compiled local app" "$PYTHON" -I examples/declared-api-lint/smoke.py "$scratch/bin/atomloom"
stage "CSV preflight compared with the built exporter" "$PYTHON" -I examples/csv-escape-preflight/smoke.py "$scratch/bin/atomloom"
stage "Native operation behavior ledgers" "$GO" test -count=1 -v ./cmd/atomloom -run '^Test[A-Za-z]+CatalogBehaviorLedger$'
stage "Literal mail metadata through the built CLI" "$PYTHON" -I examples/literal-mail-metadata/smoke.py "$scratch/bin/atomloom"
stage "Passive plain-body summary for independent local mail formats" "$PYTHON" -I -B examples/passive-mail-summary/check.py "$scratch/bin/atomloom"
stage "Write and read a local plain EML report without delivery headers" "$PYTHON" -I -B examples/local-eml-report/check.py "$scratch/bin/atomloom"
stage "Write a plain DOCX and independently compare its exact paragraphs" "$PYTHON" -I -B examples/plain-docx-report/check.py "$scratch/bin/atomloom"
stage "Literal INI exchange with independent standard-library writer and reader" "$PYTHON" -I -B examples/ini-literal-interchange/check.py "$scratch/bin/atomloom"
stage "Compare two INI snapshots without returning their values" "$PYTHON" -I -B examples/ini-snapshot-summary/check.py "$scratch/bin/atomloom"
stage "Review bounded candidate batches with exact IDs and stable ties" "$PYTHON" -I -B examples/batch-label-review/check.py "$scratch/bin/atomloom"
stage "Count overlaps with bounded exact witnesses" "$PYTHON" -I -B examples/interval-overlap-audit/check.py "$scratch/bin/atomloom"
stage "Report exact short internal gaps between occupied spans" "$PYTHON" -I -B examples/short-internal-gaps/check.py "$scratch/bin/atomloom"
stage "Summarize 512 caption cues without expanding all overlap pairs" "$PYTHON" -I -B examples/caption-timing-summary/check.py "$scratch/bin/atomloom"
stage "Audit caption overlaps and exact short gaps with independent endpoints" "$PYTHON" -I -B examples/caption-timing-audit/check.py "$scratch/bin/atomloom"
if [ -x /usr/bin/git ]; then
    stage "Review an isolated Git status transcript without writing its index" "$PYTHON" -I -B examples/git-status-review/check.py "$scratch/bin/atomloom"
fi
stage "Compare spelling differences with an independent text oracle" "$PYTHON" -I -B examples/review-label-distance/check.py "$scratch/bin/atomloom"
stage "Exact line audit through the built CLI" "$PYTHON" -I examples/line-change-audit/smoke.py "$scratch/bin/atomloom"
stage "Prepared SQLite plans, in-memory rollback and durable reopen" "$PYTHON" -I examples/sqlite-prepare-batch/smoke.py "$scratch/bin/atomloom"
stage "Detached inventory evidence through typed request data atoms" "$PYTHON" -I -B examples/local-inventory-evidence/check.py "$scratch/bin/atomloom"
stage "Review only release-aware revisions known at each simulated decision" "$PYTHON" -I -B examples/release-aware-monitoring/check.py "$scratch/bin/atomloom"
stage "Replay published BEA quarterly vintages without later revisions" "$PYTHON" -I -B examples/bea-release-vintages/check.py "$scratch/bin/atomloom"
stage "Audit historical archive changes at the publication boundary" "$PYTHON" -I -B examples/historical-archive-impact/check.py "$scratch/bin/atomloom"
stage "Run the locked BEA vintage method via direct invocation and isolated HTTP replay" "$PYTHON" -I -B examples/bea-vintages-app/check.py "$scratch/bin/atomloom"
stage "Inspect matching reviewed BEA nested input metadata without changing request validation" "$PYTHON" -I -B examples/bea-vintages-app/check.py "$scratch/bin/atomloom" --reviewed-openapi
stage "Enforce version 2 BEA request records before dispatch and match standard OpenAPI" "$PYTHON" -I -B examples/bea-vintages-app/check-v2.py "$scratch/bin/atomloom"
stage "Check a locked local API request without running its formula" "$PYTHON" -I -B examples/locked-request-preflight/check.py "$scratch/bin/atomloom"
stage "Synthetic UTF-8 multipart mail inventory without returning body data" "$PYTHON" -I -B examples/mail-multipart-inventory/check.py "$scratch/bin/atomloom"
stage "Read exact direct DOCX paragraphs and refuse unsupported structured content" "$PYTHON" -I -B examples/direct-docx-paragraphs/check.py "$scratch/bin/atomloom"
stage "Compare DOCX revisions at exact paragraph granularity" "$PYTHON" -I -B examples/docx-paragraph-revisions/check.py "$scratch/bin/atomloom"
stage "Read direct ODT paragraphs under explicit whitespace rules" "$PYTHON" -I -B examples/direct-odt-paragraphs/check.py "$scratch/bin/atomloom"
stage "Compare exact DOCX and ODT text by paragraph ordinal" "$PYTHON" -I -B examples/docx-odt-text-parity/check.py "$scratch/bin/atomloom"
stage "Invoke locked DOCX and ODT text comparison with typed JSON input" "$PYTHON" -I -B examples/docx-odt-text-app/check.py "$scratch/bin/atomloom"
stage "First cumulative drift signal on independently checked equipment series" "$PYTHON" -I -B examples/equipment-drift-signal/check.py "$scratch/bin/atomloom"
stage "Check confirmed hysteresis transitions without inventing a gap event" "$PYTHON" -I -B examples/equipment-hysteresis/check.py "$scratch/bin/atomloom"
stage "Decode saved Prometheus text without rounding finite samples" "$PYTHON" -I -B examples/saved-prometheus-samples/check.py "$scratch/bin/atomloom"
stage "Compare two saved Prometheus snapshots from an editable bundle" "$PYTHON" -I -B examples/prometheus-snapshot-diff/check.py "$scratch/bin/atomloom"
stage "Verify feasible maximum local assignments against all 3 by 3 graphs" "$PYTHON" -I -B examples/maintenance-slot-assignment/check.py "$scratch/bin/atomloom"
stage "Verify cardinality-first weighted assignments against all 2 by 3 weighted graphs" "$PYTHON" -I -B examples/maintenance-cost-assignment/check.py "$scratch/bin/atomloom"
stage "Expand finite all-day maintenance dates with holiday exclusions" "$PYTHON" -I -B examples/local-maintenance-recurrence/check.py "$scratch/bin/atomloom"
stage "Resolve absent and repeated wall minutes from explicit offset data" "$PYTHON" -I -B examples/wall-minute-preview/check.py "$scratch/bin/atomloom"
if [ -n "${ATOMLOOM_TEST_LORD_HOWE_TZIF:-}" ]; then
    stage "Compare the Lord Howe half-hour boundaries against an installed TZif oracle (explicit opt-in)" \
        "$PYTHON" -I -B examples/wall-minute-preview/check_lord_howe.py "$scratch/bin/atomloom" \
        examples/wall-minute-preview/flow.loom "$ATOMLOOM_TEST_LORD_HOWE_TZIF"
fi
stage "Review finite local recurrences with explicit gap and fold policies" "$PYTHON" -I -B examples/recurring-wall-minute-review/check.py "$scratch/bin/atomloom"
stage "Validate recurring work eligibility before holiday filtering" "$PYTHON" -I -B examples/recurring-maintenance-assignment/check.py "$scratch/bin/atomloom"
stage "Export finite maintenance dates as exact offline iCalendar bytes" "$PYTHON" -I -B examples/recurring-maintenance-ics/check.py "$scratch/bin/atomloom"
stage "Freeze a cumulative-drift Lab candidate before a later held-out check" "$PYTHON" -I -B examples/cumulative-drift-lab/check.py "$scratch/bin/atomloom"
stage "Rank literal local catalog tags against an exact independent ratio oracle" "$PYTHON" -I -B examples/catalog-tag-overlap/check.py "$scratch/bin/atomloom"
stage "Qualify reviewed Hub matches by exact ports and purity before tag ranking" "$scratch/bin/hub-qualified-tag-rank" examples/hub-qualified-tag-rank
stage "Compare exact named fields across two local record snapshots" "$PYTHON" -I -B examples/snapshot-field-audit/check.py "$scratch/bin/atomloom"
stage "Render exact signed inventory values as static local SVG" "$PYTHON" -I -B examples/static-stock-change-chart/check.py "$scratch/bin/atomloom"
stage "Compare captured SQLite metadata against an independent in-memory oracle" "$PYTHON" -I -B examples/sqlite-schema-projection/check.py "$scratch/bin/atomloom"
stage "Compare captured SQLite foreign-key metadata across renumbered declarations" "$PYTHON" -I -B examples/sqlite-foreign-key-audit/check.py "$scratch/bin/atomloom"
if [ "${ATOMLOOM_TEST_SQLITE_INDEX:-0}" = "1" ]; then
    stage "Compare actual SQLite index metadata using the system SQLite (explicit opt-in)" "$PYTHON" -I -B examples/sqlite-index-audit/check.py "$scratch/bin/atomloom"
fi
stage "Validate signed chart geometry and preserve the prior SVG bytes" "$PYTHON" -I -B examples/static-stock-change-chart/check-layout.py "$scratch/bin/atomloom"
stage "Orient a supported saved JPEG without resizing before an exact PNG crop" "$PYTHON" -I -B examples/saved-jpeg-oriented-crop/check.py "$scratch/bin/atomloom" examples/saved-jpeg-thumbnail/input.json
stage "Saved JPEG orientation, fresh PNG and exact provenance" "$PYTHON" -I -B examples/saved-jpeg-thumbnail/check.py "$scratch/bin/atomloom"
stage "Bind a saved JPEG to only one current source-qualified listing" "$PYTHON" -I -B examples/kirov-saved-jpeg-binding/check.py "$scratch/bin/atomloom" "$PWD/examples"
case "$(uname -s)" in
    Darwin|Linux)
        stage "Verify the locked same-listing photo API via CLI and isolated HTTP" "$PYTHON" -I -B examples/kirov-same-listing-photo-api/check.py "$scratch/bin/atomloom" "$PWD/examples" --loopback
        stage "Compare two saved captures of the same qualified listing" "$PYTHON" -I -B examples/kirov-same-listing-photo-review/check.py "$scratch/bin/atomloom" "$PWD/examples"
        stage "Compare two user-associated JPEGs from one supplied capture" "$PYTHON" -I -B examples/kirov-current-photo-pair/derive.py check examples/kirov-saved-jpeg-binding/flow.loom "$scratch/bin/atomloom"
        ;;
esac
stage "Render irregular observed integer ticks as static point SVG" "$PYTHON" -I -B examples/static-observed-price-points/check.py "$scratch/bin/atomloom"
stage "Read the declared EPUB spine and an inert member from the same owned ZIP" "$PYTHON" -I -B examples/epub-local-spine/check.py "$scratch/bin/atomloom"
stage "Check all JPEG orientations without decoding pixels" "$PYTHON" -I -B examples/jpeg-orientation-report/check.py "$scratch/bin/atomloom"
stage "Compare exact PNG samples and verify a true grayscale pixel mask" "$PYTHON" -I -B examples/png-pixel-regression/check.py "$scratch/bin/atomloom"
stage "Read strict exact saved GPX trackpoints" "$PYTHON" -I -B examples/saved-gpx-trackpoints/check.py "$scratch/bin/atomloom"
stage "Summarize GPX segments without crossing gaps" "$PYTHON" -I -B examples/saved-gpx-segment-summary/check.py "$scratch/bin/atomloom"
stage "Compare the original and shorter TRANSFORM GPX recipes against an independent oracle" "$PYTHON" -I -B examples/saved-gpx-segment-summary-transform/check.py "$scratch/bin/atomloom" examples/saved-gpx-segment-summary/flow.loom
stage "Prepare point-in-time cases and verify the frozen Lab selection" "$PYTHON" -I -B examples/point-in-time-lab/check.py "$scratch/bin/atomloom"
stage "Compare named GPX and GeoJSON axes against offline controls" "$PYTHON" -I -B examples/point-provenance-audit/check.py "$scratch/bin/atomloom"
stage "Compare independently keyed source observations without inventing agreement" "$PYTHON" -I -B examples/source-agreement-audit/check.py "$scratch/bin/atomloom"
stage "Compare only eligible reports from two saved source histories" "$PYTHON" -I -B examples/cutoff-source-agreement/check.py "$scratch/bin/atomloom"
if [ "${ATOMLOOM_TEST_SENSOR_DEPENDENCY:-0}" = "1" ]; then
    stage "Audit typed composite sensor keys with an independent in-memory SQLite oracle (explicit opt-in)" "$PYTHON" -I -B examples/sensor-metadata-audit/check.py "$scratch/bin/atomloom"
fi
if [ "${ATOMLOOM_TEST_ROLLING_STATION:-0}" = "1" ]; then
    stage "Cross-check rolling station totals using signed Python integers and local SQLite" "$PYTHON" -I -B examples/rolling-station-totals/check.py "$scratch/bin/atomloom"
fi
stage "Derive one named output through the CLI without dispatch" "$PYTHON" -I -B examples/caption-overlap-output-draft/check.py "$scratch/bin/atomloom" \
    examples/caption-timing-summary/flow.loom examples/caption-timing-summary/input.json
stage "Reproduce an independent Lab suite from one pinned local materializer" "$PYTHON" -I -B examples/case-materialization/check.py "$scratch/bin/atomloom"
stage "Merge two typed record edits or return only conflicts" "$PYTHON" -I -B examples/records-three-way-reconcile/check.py "$scratch/bin/atomloom"
stage "Reconcile three typed CSV snapshots without writing their files" "$PYTHON" -I -B examples/reconcile-three-csv/check.py "$scratch/bin/atomloom"
stage "Compare saved span timing across text, portable and Workspace" "$PYTHON" -I -B examples/saved-span-review/check.py "$scratch/bin/atomloom"
stage "Compare two explicitly mapped saved traces" "$PYTHON" -I -B examples/paired-span-review/check.py "$scratch/bin/atomloom"
stage "Present paired trace results as a bounded flat table" "$PYTHON" -I -B examples/paired-span-review/table/check.py "$scratch/bin/atomloom" examples/paired-span-review
stage "Compare two saved RSS captures without inferring deletion" "$PYTHON" -I -B examples/saved-rss-capture-compare/check.py "$scratch/bin/atomloom"
stage "Audit covered counter deltas without claiming total consumption" "$PYTHON" -I -B examples/counter-coverage/check.py "$scratch/bin/atomloom"
stage "Compare explicitly aligned integer time series without selecting a winner" "$PYTHON" -I -B examples/aligned-lag-comparison/check.py "$scratch/bin/atomloom"
stage "Coalesce group intervals with explicit touch policy and source IDs" "$PYTHON" -I -B examples/labeled-interval-coalescing/check.py "$scratch/bin/atomloom"
stage "Project only requested attributes from saved HTML" "$PYTHON" -I -B examples/saved-html-attributes/check.py "$scratch/bin/atomloom"
stage "Decode saved HTTP download labels without using files or URLs" "$PYTHON" -I -B examples/saved-content-disposition/check.py "$scratch/bin/atomloom"
stage "Compare saved HTTP ETag validators without inferring status or freshness" "$PYTHON" -I -B examples/saved-http-validators/check.py "$scratch/bin/atomloom"
stage "Audit saved binary prediction scores without selecting a threshold" "$PYTHON" -I -B examples/binary-score-diagnostics/check.py "$scratch/bin/atomloom"
stage "Create and read saved USTAR binary bytes without extraction" "$PYTHON" -I -B examples/binary-ustar/check.py "$scratch/bin/atomloom"
stage "Compose a binary tar.gz and inspect one saved member without extraction" "$PYTHON" -I -B examples/binary-tar-gzip/check.py "$scratch/bin/atomloom"
stage "Interpolate explicit covered samples and integrate exact linear fractions" "$PYTHON" -I -B examples/linear-rational-series/check.py "$scratch/bin/atomloom"
stage "Audit typed DSV cells with bounded redacted source coordinates" "$PYTHON" -I -B examples/typed-dsv-cell-audit/check.py "$scratch/bin/atomloom"
stage "Resolve explicit typed identifier alias chains without inferring matches" "$PYTHON" -I -B examples/identifier-alias-chains/check.py "$scratch/bin/atomloom"
stage "Compare paired observed integer rankings with explicit tie counts" "$PYTHON" -I -B examples/paired-order-agreement/check.py "$scratch/bin/atomloom"
stage "Inventory namespace-aware saved XML element paths without values" "$PYTHON" -I -B examples/xml-path-profile/check.py "$scratch/bin/atomloom"
stage "Inventory saved JSON paths and observed kinds without values" "$PYTHON" -I -B examples/json-path-profile/check.py "$scratch/bin/atomloom"
stage "Count exact paths and hop lengths in a bounded DAG" "$PYTHON" -I -B examples/dag-path-summary/check.py "$scratch/bin/atomloom"
stage "Reconcile opening and closing balances against saved movements" "$PYTHON" -I -B examples/stock-rollforward-audit/check.py "$scratch/bin/atomloom"
stage "Reconcile two saved event sequence captures without exposing payloads" "$PYTHON" -I -B examples/saved-sequence-reconciliation/check.py "$scratch/bin/atomloom"
stage "Review visible observation revision history at an explicit cutoff" "$PYTHON" -I -B examples/observation-revision-history/check.py "$scratch/bin/atomloom"
stage "Audit explicit release deadlines and earliest visible receipts" "$PYTHON" -I -B examples/saved-release-deadlines/check.py "$scratch/bin/atomloom"
stage "Measure distribution of fresh covered time without imputing missing ticks" "$PYTHON" -I -B examples/time-weighted-quantiles/check.py "$scratch/bin/atomloom"
stage "Find maximal fresh value band runs without bridging stale gaps" "$PYTHON" -I -B examples/fresh-value-band-runs/check.py "$scratch/bin/atomloom"
stage "Audit conditional presence and exact integer relations in saved records" "$PYTHON" -I -B examples/record-contract-audit/check.py "$scratch/bin/atomloom"
stage "List and read saved CPIO members without extracting files" "$PYTHON" -I -B examples/binary-cpio-newc/check.py "$scratch/bin/atomloom"
stage "Create deterministic CPIO bytes and read the exact in-memory members" "$PYTHON" -I -B examples/cpio-newc-roundtrip/check.py "$scratch/bin/atomloom"
stage "Audit saved portable path manifests without accessing files" "$PYTHON" -I -B examples/portable-path-audit/check.py "$scratch/bin/atomloom"
stage "Import a nested reviewed definition with full closure and no collisions" "$PYTHON" -I -B examples/nested-definition-import/check.py "$scratch/bin/atomloom"
stage "Locate alpha bounds and pad transparent PNG without resampling" "$PYTHON" -I -B examples/png-alpha-pad/check.py "$scratch/bin/atomloom"
stage "Import a separately reviewed flat definition without changing the entry plan" "$PYTHON" -I -B examples/definition-import/check.py "$scratch/bin/atomloom"
stage "Read and create binary ZIP files with exact selected CRC and legacy parity" "$PYTHON" -I -B examples/binary-zip/check.py "$scratch/bin/atomloom"
stage "Detach an independently pinned definition with both helper branches" "$PYTHON" -I -B examples/definition-draft/check.py "$scratch/bin/atomloom"
stage "Parse elapsed seconds and nanoseconds from typed CSV without calendar assumptions" "$PYTHON" -I -B examples/elapsed-duration-csv/check.py "$scratch/bin/atomloom"
stage "Decode explicit legacy Cyrillic bytes and typed CSV without guessing" "$PYTHON" -I -B examples/windows1251-csv/check.py "$scratch/bin/atomloom"
stage "Write typed XLSX cells without rounding or formulas" "$PYTHON" -I -B examples/typed-xlsx-report/check.py "$scratch/bin/atomloom"
stage "Interpret saved counter intervals without guessing across resets or gaps" "$PYTHON" -I -B examples/counter-intervals/check.py "$scratch/bin/atomloom"
stage "Distinguish a shortest route from all mandatory graph stages" "$PYTHON" -I -B examples/graph-dependency-audit/check.py "$scratch/bin/atomloom"
stage "Explain shortest unweighted graph paths with exact witnesses" "$PYTHON" -I -B examples/graph-shortest-path/check.py "$scratch/bin/atomloom"
stage "Split declared case footprints without clipping or guessing" "$PYTHON" -I -B examples/window-contained-split/check.py "$scratch/bin/atomloom"
stage "Regenerate and invoke an exact locked quantity API without network" "$PYTHON" -I -B examples/ordered-quantity-local-api/check.py "$scratch/bin/atomloom"
stage "Verify explicitly pinned app manifest and lock bytes without invocation" "$PYTHON" -I -B examples/ordered-quantity-local-api/check-pins.py "$scratch/bin/atomloom" examples/ordered-quantity-local-api
stage "Compare pure request admission across two locked app versions without dispatch" "$PYTHON" -I -B examples/paired-app-request-admission/check.py "$scratch/bin/atomloom"
stage "Match two supplied CSV tables without reserving stock" "$PYTHON" -I -B examples/ordered-quantity-csv/check.py "$scratch/bin/atomloom"
stage "Match ordered quantities with exact residual provenance" "$PYTHON" -I -B examples/ordered-quantity-match/check.py "$scratch/bin/atomloom"
stage "Audit paired outcome coverage against a declared roster" "$PYTHON" -I -B examples/sparse-paired-coverage/check.py "$scratch/bin/atomloom"
stage "Review effective version windows without expiry fallback" "$PYTHON" -I -B examples/effective-dated-versions/check.py "$scratch/bin/atomloom"
stage "Report interval contributions without claiming elapsed coverage" "$PYTHON" -I -B examples/interval-contributions-report/check.py "$scratch/bin/atomloom"
stage "Split supplied intervals into exact regular reporting buckets" "$PYTHON" -I -B examples/interval-grid-split/check.py "$scratch/bin/atomloom"
stage "Audit one-measurement sensitivity without changing calibration input" "$PYTHON" -I -B examples/calibration-leave-one-out/check.py "$scratch/bin/atomloom"
stage "Compare exact ordinary and robust slopes on saved calibration samples" "$PYTHON" -I -B examples/robust-calibration-slope/check.py "$scratch/bin/atomloom"
stage "Generated native catalog" "$PYTHON" -I scripts/update-catalog.py --check
stage "Export reviewed Hub workspace and run separately without its manifests" "$PYTHON" -I -B examples/hub-standalone-workspace/check.py "$scratch/bin/atomloom"
stage "Reuse one named operation in two detached Workspaces" "$PYTHON" -I -B examples/named-reuse-workspaces/check.py "$scratch/bin/atomloom" examples
stage "Pinned local Worker on exact portable job bytes" "$PYTHON" -I examples/pinned-worker-job/smoke.py "$scratch/bin/atomloom"
case "$(uname -s)" in
    Darwin|Linux)
        stage "Recover a pinned maintenance Worker result after discarding its reply" "$PYTHON" -I -B examples/recurring-maintenance-worker/check.py "$scratch/bin/atomloom"
        ;;
esac
stage "Outside Go consumer" sh scripts/smoke-go-sdk.sh
stage "Outside Go consumer invokes a pinned app route without HTTP" sh scripts/smoke-go-apphost.sh
stage "Build fixed synthetic pending-decision Go host" "$GO" build -o "$scratch/bin/assistant-pending-decision" ./examples/assistant-pending-decision
stage "Python reads detached pending metadata without authorization" "$PYTHON" -I -B examples/assistant-pending-decision/check.py "$scratch/bin/assistant-pending-decision"
stage "Native typed XML and independent exact readback" "$PYTHON" -I -B examples/typed-xml-export/check.py "$scratch/bin/atomloom"
stage "Strict typed XML inverse and exact native roundtrip" "$PYTHON" -I -B examples/typed-xml-import/check.py "$scratch/bin/atomloom"
stage "Exact sparse typed cells from an independent ZIP" "$PYTHON" -I -B examples/sparse-worksheet/check.py "$scratch/bin/atomloom"
stage "Named worksheet selected by exact internal relationship" "$PYTHON" -I -B examples/named-worksheet-member/check.py "$scratch/bin/atomloom"
stage "Reconcile an independently captured LibreOffice workbook with a separately authored CSV" "$PYTHON" -I -B examples/xlsx-csv-reconcile/check-independent.py "$scratch/bin/atomloom" examples/xlsx-csv-reconcile/independent-libreoffice
stage "Exact reconciliation of a selected XLSX worksheet and typed CSV ledger" "$PYTHON" -I -B examples/xlsx-csv-reconcile/check.py "$scratch/bin/atomloom"
stage "Compare two local calendar snapshots without writing to a calendar" "$PYTHON" -I -B examples/calendar-snapshot-compare/check.py "$scratch/bin/atomloom"
stage "Deterministic calendar text with independent UTF-8 fold oracle" "$PYTHON" -I -B examples/calendar-export/check.py "$scratch/bin/atomloom"
stage "Compare real UTC interval pairs from two local calendar files" "$PYTHON" -I -B examples/calendar-utc-overlaps/check.py "$scratch/bin/atomloom"
stage "Private vCard snapshot summary without returned contact values" "$PYTHON" -I -B examples/vcard-summary/check.py "$scratch/bin/atomloom"
stage "Bounded vCard export with independent literal readback" "$PYTHON" -I -B examples/vcard-local-export/check.py "$scratch/bin/atomloom"
stage "Exact empirical threshold weights for two telemetry cohorts" "$PYTHON" -I -B examples/weighted-telemetry-thresholds/check.py "$scratch/bin/atomloom"
stage "Passive Syslog UTC window and message-free severity counts" "$PYTHON" -I -B examples/local-syslog-summary/check.py "$scratch/bin/atomloom"
stage "Saved SSE decode and event-type filter in text and portable JSON" "$PYTHON" -I -B examples/saved-event-stream/check.py "$scratch/bin/atomloom"
stage "Deterministic saved SSE export with exact replay" "$PYTHON" -I -B examples/saved-event-stream-roundtrip/check.py "$scratch/bin/atomloom"
stage "Saved traceparent log correlation with duplicates and unmatched groups" "$PYTHON" -I -B examples/saved-trace-log-correlation/check.py "$scratch/bin/atomloom"
stage "Saved JSON text sequence multiline replay and strict framing" "$PYTHON" -I -B examples/saved-json-sequence/check.py "$scratch/bin/atomloom"
stage "Saved Sitemap URL set and index with no traversal" "$PYTHON" -I -B examples/saved-sitemap-inventory/check.py "$scratch/bin/atomloom"
stage "Saved HTTP Retry-After diagnostics without scheduling" "$PYTHON" -I -B examples/saved-retry-after/check.py "$scratch/bin/atomloom"
stage "Saved HTTP Content-Range declarations" "$PYTHON" -I -B examples/saved-content-range/check.py "$scratch/bin/atomloom"
stage "Check saved fragment declared lengths, gaps and overlaps" "$PYTHON" -I -B examples/saved-fragment-audit/check.py "$scratch/bin/atomloom"
stage "Saved synthetic iCalendar busy window parsing" "$PYTHON" -I -B examples/saved-freebusy/check.py "$scratch/bin/atomloom"
stage "Compare two saved busy declarations with a visible tentative policy" "$PYTHON" -I -B examples/compare-saved-freebusy/check.py "$scratch/bin/atomloom"
stage "Saved LibreOffice Calc ODS sparse cell reading" "$PYTHON" -I -B examples/saved-ods-cells/check.py "$scratch/bin/atomloom"
stage "Saved SQLite right-censored equipment experiment" "$PYTHON" -I -B examples/saved-equipment-survival/check.py "$scratch/bin/atomloom"
stage "Saved SQLite nanosecond instant ordering" "$PYTHON" -I -B examples/saved-nanosecond-telemetry/check.py "$scratch/bin/atomloom"
stage "Saved FFmpeg PCM16 exact quiet frame runs" "$PYTHON" -I -B examples/saved-pcm16-quiet-runs/check.py "$scratch/bin/atomloom"
stage "Saved jq multiclass classification audit" "$PYTHON" -I -B examples/saved-classification-audit/check.py "$scratch/bin/atomloom"
stage "Saved Git numstat line and binary counts" "$PYTHON" -I -B examples/saved-git-numstat/check.py "$scratch/bin/atomloom"
stage "Read a saved Apple XML plist as an exact typed dictionary" "$PYTHON" -I -B examples/saved-plist/check.py "$scratch/bin/atomloom"
stage "Read one text manifest from a complete saved CPIO archive" "$PYTHON" -I -B examples/saved-cpio-manifest/check.py "$scratch/bin/atomloom"
if [ -n "${ATOMLOOM_TEST_NETPBM_FFMPEG:-}" ]; then
    stage "Saved Netpbm maps to exact grayscale or RGB PNG samples (explicit FFmpeg opt-in)" "$PYTHON" -I -B examples/saved-netpbm/check.py "$scratch/bin/atomloom" "$ATOMLOOM_TEST_NETPBM_FFMPEG"
fi
stage "Saved HTTP Link field parsing and relation selection" "$PYTHON" -I -B examples/saved-http-link-header/check.py "$scratch/bin/atomloom"
stage "Walk two saved Link capture graphs with explicit stop reasons" "$PYTHON" -I -B examples/dual-saved-pagination/check.py "$scratch/bin/atomloom"
stage "Compare two same-scope saved Sitemap captures without traversal" "$PYTHON" -I -B examples/saved-sitemap-compare/check.py "$scratch/bin/atomloom"
stage "JSON text sequence deterministic encoding and exact replay" "$PYTHON" -I -B examples/saved-json-sequence-roundtrip/check.py "$scratch/bin/atomloom"
stage "Saved tracestate order, literal value spaces and exact key selection" "$PYTHON" -I -B examples/saved-trace-state-review/check.py "$scratch/bin/atomloom"
stage "Locked app revision review: contract shape and finite replay" "$PYTHON" -I -B examples/locked-app-revision-review/check.py "$scratch/bin/atomloom"
stage "One locked pure tool over bounded local MCP stdio" "$PYTHON" -I -B examples/locked-mcp-tool/check.py "$scratch/bin/atomloom"
stage "Two explicitly selected pure locked tools on one local MCP stdio session" "$PYTHON" -I -B examples/locked-mcp-pair/check.py "$scratch/bin/atomloom"
stage "Same exact pinned formula in MCP and editable Studio workspace" "$PYTHON" -I -B examples/locked-mcp-studio/check.py "$scratch/bin/atomloom"
if [ -n "${NODE:-}" ]; then
    stage "Explicit Studio price state transfer with exact JSON lexemes" "$NODE" examples/kirov-saved-card-price-history/check-transfer.cjs
    stage "Show exact reviewed listing changes from ordinary Studio Preview" "$NODE" examples/kirov-saved-card-price-history/check-summary.cjs "$scratch/bin/atomloom"
    stage "Stage a local next capture without editing restored history" "$NODE" scripts/smoke-studio-history-capture.cjs studio/assets/studio.js studio/assets/index.html examples/kirov-saved-card-price-history/flow.loom examples/kirov-saved-card-price-history/AtomLoom-Kirov-Second-Capture-Price-History-Workspace.json examples/kirov-saved-card-price-history/AtomLoom-Synthetic-Kirov-Next-Capture.json
    stage "Reviewed Studio SVG download accepts only the stock point chart profile" "$NODE" scripts/smoke-studio-stock-svg.cjs "$scratch/bin/atomloom"
    stage "Pinned listing thumbnail draws only the exact selected observation" "$NODE" scripts/smoke-studio-listing-thumbnail.cjs studio/assets/studio.js "$scratch/bin/atomloom" examples/kirov-saved-jpeg-binding
    stage "Keep inventory XLSX and CSV files in the browser until explicit Preview" "$NODE" scripts/smoke-studio-inventory-local.cjs studio/assets/studio.js
    stage "Stage three CSV snapshots locally until explicit Studio Preview" "$NODE" scripts/smoke-studio-three-csv-local.cjs studio/assets/studio.js
    stage "Preserve exact raw sibling JSON when preparing custom one-shot text" "$NODE" scripts/smoke-studio-custom-string-lexemes.cjs studio/assets/studio.js
    stage "Use a custom local text file only in the next ordinary Preview" "$NODE" scripts/smoke-studio-custom-string-overlay.cjs studio/assets/studio.js
    stage "Stage JPEG locally and download PNG only after explicit Studio Preview" "$NODE" scripts/smoke-studio-oriented-jpeg-gallery.cjs studio/assets/studio.js examples/saved-jpeg-oriented-png/input.json
    stage "Stage a local JPEG for one explicit checked Studio Preview" "$NODE" scripts/smoke-studio-listing-jpeg.cjs studio/assets/studio.js "$scratch/bin/atomloom" examples/kirov-saved-jpeg-binding
    stage "Summarize stop reasons for two saved catalog sources" "$NODE" scripts/smoke-studio-dual-capture-summary.cjs studio/assets/studio.js studio/assets/index.html "$scratch/bin/atomloom" examples/dual-saved-pagination
    stage "Edit only a guarded ITERATE count from the visual editor" "$NODE" scripts/smoke-studio-iterate-limit.cjs studio/assets/studio.js
    stage "Show pooled and group outcomes separately in the passive Lab viewer" "$NODE" scripts/smoke-studio-scored-holdout-groups.cjs studio/assets/studio.js examples/scored-holdout-group-floor/studio-receipts
    stage "Generate native split Lab report for the passive viewer" sh -c '
        fixture=examples/calibration-slope-split
        "$1" compare-drafts-split "$fixture/contract.json" "$fixture/ordinary.loom" "$fixture/robust.loom"             "$fixture/regression.json" "$fixture/fresh.json" --expect-incumbent f2ee29bd6a82600f963b851512b22cc888b5b8b59cd8b9c33f9278c79273cf4a > "$2"
    ' sh "$scratch/bin/atomloom" "$scratch/slope-split-report.json"
    stage "Display two Lab suites without running formulas or exposing values" "$NODE" scripts/smoke-studio-lab-split-viewer.cjs studio/assets/studio.js "$scratch/slope-split-report.json"
    stage "Generate exact native report for the passive two-axis grid viewer" sh -c '"$1" audit-int-literal-grid "$2/request.json" "$2/incumbent.loom" --expect-request ab99e5fbcd34a09c53d057b1868c3cb4413e9f068282cc674048974a69bde959 --expect-file 32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be --expect-incumbent 8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946 > "$3"' sh "$scratch/bin/atomloom" examples/audit-int-literal-grid "$scratch/grid-audit-report.json"
    stage "Open a two-axis Lab calibration report without ranking or executing" "$NODE" scripts/smoke-studio-lab-grid-view.cjs studio/assets/studio.js "$scratch/grid-audit-report.json"
    stage "Show exact two-method API contracts without execution" "$NODE" scripts/smoke-studio-api-pair-contracts.cjs studio/assets/studio.js
    stage "Prepare exact scheduled Worker package and discard stale editor replies" "$NODE" scripts/smoke-studio-worker-service.cjs studio/assets/studio.js
    stage "Show exact Inspector consumer links without execution" "$NODE" scripts/smoke-studio-inspector-usage.cjs studio/assets/studio.js
    stage "Compile exact saved FreeBusy source for Inspector direct call tests" sh -c '"$1" compile-text "$2" > "$3"' sh "$scratch/bin/atomloom" examples/compare-saved-freebusy/flow.loom "$scratch/inspector-direct-call.json"
    stage "Open only declared calls from the Studio Inspector" "$NODE" scripts/smoke-studio-inspector-direct-call.cjs studio/assets/studio.js examples/compare-saved-freebusy/AtomLoom-Saved-FreeBusy-Compare-Workspace.json "$scratch/inspector-direct-call.json"
    stage "Discard stale Inspector and Back replies on route changes" "$NODE" scripts/smoke-studio-inspector-direct-call-races.cjs studio/assets/studio.js
    stage "Compile exact declared document readiness round for Studio Inspector tests" sh -c '"$1" compile-text "$2" > "$3"' sh "$scratch/bin/atomloom" examples/alternate-document-readiness/flow.loom "$scratch/inspector-iterate-round.json"
    stage "Open only a confirmed declared ITERATE round from the Studio Inspector" "$NODE" scripts/smoke-studio-inspector-iterate-round.cjs studio/assets/studio.js "$scratch/inspector-iterate-round.json"
    stage "Compile exact dual pagination source for Studio branch inspection" sh -c '"$1" compile-text "$2" > "$3"' sh "$scratch/bin/atomloom" examples/dual-saved-pagination/flow.loom "$scratch/inspector-parallel.json"
    stage "Open only verified declared PARALLEL branches from the Studio Inspector" "$NODE" scripts/smoke-studio-inspector-parallel-branches.cjs studio/assets/studio.js "$scratch/inspector-parallel.json"
    stage "Choose typed named atom bindings explicitly without executing" "$NODE" scripts/smoke-studio-named-atom-insert.cjs studio/assets/studio.js
    stage "Insert an explicitly reviewed typed local call without executing" "$NODE" scripts/smoke-studio-insert-local-call.cjs studio/assets/studio.js
    stage "Remove only an unused pinned local definition and allow exact Undo" "$NODE" scripts/smoke-studio-remove-unused-definition.cjs studio/assets/studio.js
    stage "Prepare and explicitly append a typed named identity definition" "$NODE" scripts/smoke-studio-create-named-definition.cjs studio/assets/studio.js
    stage "Add one typed output to an unused named definition without execution" "$NODE" scripts/smoke-studio-add-unused-output.cjs studio/assets/studio.js
    stage "Add a required typed input to an unused named definition without changing callers" "$NODE" scripts/smoke-studio-add-unused-input.cjs studio/assets/studio.js
    stage "Remove an unused typed input from an uncalled named definition" "$NODE" scripts/smoke-studio-remove-unused-input.cjs studio/assets/studio.js
    stage "Rename an input and its exact references inside an uncalled definition" "$NODE" scripts/smoke-studio-rename-uncalled-input.cjs studio/assets/studio.js
    stage "Remove only a nonfinal output of an uncalled named definition" "$NODE" scripts/smoke-studio-remove-uncalled-output.cjs studio/assets/studio.js
    stage "Rename a named definition output without changing its producer or type" "$NODE" scripts/smoke-studio-rename-uncalled-output.cjs studio/assets/studio.js
    stage "Rename a called definition input and exact supported caller bindings" "$NODE" scripts/smoke-studio-rename-called-input.cjs studio/assets/studio.js
    stage "Rename a selected named-definition step and its exact references" "$NODE" scripts/smoke-studio-rename-named-step.cjs studio/assets/studio.js
    stage "Inspect typed incoming step bindings and jump to their sources" "$NODE" scripts/smoke-studio-visual-step-origins.cjs studio/assets/studio.js
    stage "Inspect all typed ports and compiled steps in the selected section" "$NODE" scripts/smoke-studio-visual-section-overview.cjs studio/assets/studio.js
    stage "Disclose a bounded authoritative compiled local call graph" "$NODE" scripts/smoke-studio-visual-call-dag.cjs studio/assets/studio.js
    stage "Verify named output rewiring and candidate refresh before applying a visual edit" "$NODE" scripts/smoke-studio-named-output-rewire.cjs studio/assets/studio.js
    stage "Display selected step JSON without changing exact values" "$NODE" scripts/smoke-studio-step-json-view.cjs studio/assets/studio.js studio/assets/index.html
    stage "Show only one explicitly selected nested native step after one Preview" "$NODE" scripts/smoke-studio-nested-step-detail.cjs studio/assets/studio.js
    stage "Gate and undo exact named step deletion without executing" "$NODE" scripts/smoke-studio-named-step-remove.cjs studio/assets/studio.js
    stage "Show observed completion of direct dependencies in Studio" "$NODE" scripts/smoke-studio-completed-dependency-evidence.cjs studio/assets/studio.js
    stage "Preflight checkpoint admission in Studio without execution" "$NODE" scripts/smoke-studio-checkpoint-preflight.cjs studio/assets/studio.js
    stage "Export exact checked input and source to the manual task CLI without execution" "$NODE" scripts/smoke-studio-checkpoint-handoff.cjs studio/assets/studio.js studio/assets/index.html
    stage "Copy inspected plan fingerprint without auto-filling approval inputs" "$NODE" scripts/smoke-studio-inspected-pin.cjs studio/assets/studio.js studio/assets/index.html
    stage "Review and apply a flat Loom definition without changing sample or running" "$NODE" scripts/smoke-studio-flat-definition.mjs studio/assets/studio.js
    stage "Review and apply a nested Loom definition with its verified source closure" "$NODE" scripts/smoke-studio-nested-definition.cjs studio/assets/studio.js
    stage "Switch a selected local call to an explicit matching version" "$NODE" scripts/smoke-studio-local-version.cjs studio/assets/studio.js
    stage "Switch one call inside a pinned named section without executing" "$NODE" scripts/smoke-studio-named-version.cjs studio/assets/studio.js
    stage "Export selected typed ports only from a compiled named definition" "$NODE" scripts/smoke-studio-named-contract.cjs studio/assets/studio.js
    stage "Navigate exact compiled uses and sources in the selected Visual Blocks section" "$NODE" scripts/smoke-studio-visual-section-flow.cjs studio/assets/studio.js
    stage "Show selected output producer completion only from an explicit traced Preview" "$NODE" scripts/smoke-studio-output-producer-trace.cjs studio/assets/studio.js
    stage "Compare declared local IF and PARALLEL branch port contracts" "$NODE" scripts/smoke-studio-control-ports.cjs studio/assets/studio.js
    stage "Prepare exact private Worker job from inspected Workspace without queue or execution" "$NODE" scripts/smoke-studio-worker-job.mjs studio/assets/studio.js studio/assets/index.html
    stage "Detach a named formula in Studio without applying or dispatching it" "$NODE" scripts/smoke-studio-definition-draft.cjs studio/assets/studio.js
    stage "Download only a selected direct typed XLSX output from an explicit Preview" "$NODE" scripts/smoke-studio-selected-xlsx.mjs studio/assets/studio.js studio/assets/index.html
    stage "Read a detached Worker job status without contacting the queue" "$NODE" scripts/smoke-studio-worker-receipt.cjs studio/assets/studio.js
    stage "Atomically import a local formula and input JSON without dispatch" "$NODE" scripts/smoke-studio-pair-import.mjs studio/assets/studio.js studio/assets/index.html
    stage "Edit one mixed input int64 without rewriting any other JSON" "$NODE" scripts/smoke-studio-mixed-int64.cjs studio/assets/studio.js examples/equipment-hysteresis/flow.loom
    stage "Show paired shortlist evidence without running or ranking in Studio" "$NODE" scripts/smoke-studio-paired-confirmation.cjs studio/assets/studio.js examples/paired-shortlist-confirmation/studio-receipts
    stage "Open an exact reduced validation witness without values or execution" "$NODE" scripts/smoke-studio-validation-witness.cjs studio/assets/studio.js
    stage "Read a frozen shortlist report with two exact pins without execution" "$NODE" scripts/smoke-studio-frozen-shortlist.cjs studio/assets/studio.js examples/frozen-draft-shortlist/studio-receipts
    stage "Exact decimal string boundary through native and JavaScript clients" "$PYTHON" -I -B examples/decimal-capacity-wire/check.py "$scratch/bin/atomloom" --node "$NODE"
else
    stage "Exact decimal string boundary through native clients" "$PYTHON" -I -B examples/decimal-capacity-wire/check.py "$scratch/bin/atomloom"
fi
if [ -n "${ATOMLOOM_TEST_MCP_SDK:-}" ]; then
    mcp_node=$(resolve_tool "${NODE:-node}" Node)
    stage "Official installed MCP client against the single stock locked stdio route (explicit opt-in)" "$mcp_node" examples/locked-mcp-official-client/check.mjs "$scratch/bin/atomloom" "$ATOMLOOM_TEST_MCP_SDK"
    stage "Exact structured decimal strings through the official MCP client (explicit opt-in)" "$mcp_node" examples/locked-mcp-decimal-client/check.mjs "$scratch/bin/atomloom" "$ATOMLOOM_TEST_MCP_SDK"
fi
if [ -n "${ATOMLOOM_TEST_SOFFICE:-}" ]; then
    stage "Actual independent LibreOffice worksheet export (explicit opt-in)" "$PYTHON" -I -B examples/libreoffice-worksheet/check.py "$scratch/bin/atomloom" --soffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Read the generated literal XLSX report in isolated LibreOffice (explicit opt-in)" "$PYTHON" -I -B examples/text-xlsx-report/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Read the warehouse CSV report in isolated LibreOffice (explicit opt-in)" "$PYTHON" -I -B examples/warehouse-csv-xlsx/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Actual independent LibreOffice plain DOCX export (explicit opt-in)" "$PYTHON" -I -B examples/direct-docx-paragraphs/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Reopen and re-export generated DOCX in isolated LibreOffice (explicit opt-in)" "$PYTHON" -I -B examples/plain-docx-report/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Actual independent LibreOffice plain ODT export (explicit opt-in)" "$PYTHON" -I -B examples/direct-odt-paragraphs/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
    stage "Actual cross-format LibreOffice plain DOCX and ODT comparison (explicit opt-in)" "$PYTHON" -I -B examples/docx-odt-text-parity/check.py "$scratch/bin/atomloom" --libreoffice "$ATOMLOOM_TEST_SOFFICE"
fi
stage "Sparse worksheet and telemetry pivots without invented fields" "$PYTHON" -I -B examples/sparse-worksheet-pivot/check.py "$scratch/bin/atomloom"
stage "CSV readiness Lab freezes training and validation separately" "$PYTHON" -I -B examples/typed-csv-readiness-lab/check_training.py "$scratch/bin/atomloom"
stage "Independent CSV readiness holdout checks the frozen candidate only" "$PYTHON" -I -B examples/typed-csv-readiness-lab/check_holdout.py "$scratch/bin/atomloom"
stage "Checked pack export and independent Go consumer" sh examples/checked-pack-export/smoke.sh "$scratch/bin/atomloom"
stage "Checked pack export with pinned local dependencies" sh examples/checked-pack-export/dependencies.sh "$scratch/bin/atomloom"
case "$(uname -s)" in
    Darwin|Linux|FreeBSD)
        stage "Same bundle counters through Studio, CLI, and protocol" "$PYTHON" -I scripts/smoke-bundle-measure.py "$scratch/bin/atomloom"
        stage "Announce owned local API port and replay a locked BEA TCP request" "$PYTHON" -I -B examples/bea-vintages-app/check.py "$scratch/bin/atomloom" --loopback
        stage "Check the enforced BEA v2 contract on owned stock TCP" "$PYTHON" -I -B examples/bea-vintages-app/check-v2.py "$scratch/bin/atomloom" --loopback
        stage "Verify the locked document comparison API on owned stock TCP" "$PYTHON" -I -B examples/docx-odt-text-app/check.py "$scratch/bin/atomloom" --loopback
        stage "Read only the exact committed Worker projection on an owned local API" "$PYTHON" -I -B examples/committed-worker-report/check.py "$scratch/bin/atomloom" "$scratch/bin/committed-worker-report"
        stage "Download the exact warehouse XLSX through a pinned local API" "$PYTHON" -I -B examples/warehouse-xlsx-download/check.py "$scratch/bin/atomloom" "$scratch/bin/warehouse-xlsx-download"
        stage "Verify one locked three-CSV formula through CLI and owned loopback TCP" "$PYTHON" -I -B examples/three-csv-local-api/check.py "$scratch/bin/atomloom" examples/reconcile-three-csv --loopback
        stage "Return exact typed allocation on owned local HTTP" "$PYTHON" -I -B examples/ordered-quantity-local-api/check-loopback.py "$scratch/bin/atomloom"
        stage "Export a reviewed Studio workspace as one exact local JSON API" "$PYTHON" -I -B examples/workspace-local-api/check.py "$scratch/bin/atomloom"
        stage "Export a pure workspace bundle as a chosen locked local JSON method" "$PYTHON" -I -B examples/workspace-bundle-local-api/check.py "$scratch/bin/atomloom"
        stage "Export two reviewed workspace methods and exercise exact local JSON routes" "$PYTHON" -I -B examples/two-method-workspace-api/check.py "$scratch/bin/atomloom"
        stage "Build a two-method API through Studio without dispatch" "$PYTHON" -I -B examples/two-method-workspace-api/check-studio.py "$scratch/bin/atomloom"
        stage "Reopen a reviewed locked API route as an exact editable Studio workspace" "$PYTHON" -I -B examples/locked-route-workspace/check.py "$scratch/bin/atomloom"
        stage "Enforce a closed selected JSON response through direct invoke and owned TCP" "$PYTHON" -I -B examples/locked-response-records/check.py "$scratch/bin/atomloom"
        stage "Build locked comparison app loopback harness" "$GO" build -o "$scratch/bin/source-app-loopback" ./examples/normalized-source-reconcile-app
        stage "Exact JSON and escaped HTML from the locked loopback app" "$PYTHON" -I -B examples/normalized-source-reconcile-app/check.py "$scratch/bin/atomloom" "$scratch/bin/source-app-loopback"
        stage "Studio authorized Avito and Cian form preflight without listing data" "$PYTHON" -I examples/avito-cian-registry/studio_preflight.py "$scratch/bin/atomloom"
        stage "Pinned authored HTML capture commits without unverified sales" "$PYTHON" -I examples/listing-html-profile/commit.py "$scratch/bin/atomloom"
        stage "Pinned authored listing formula commits atomically" "$PYTHON" -I examples/listing-csv-workflow/commit.py "$scratch/bin/atomloom"
        stage "Durable regional listing registry across processes" "$PYTHON" -I examples/regional-listing-history/smoke.py "$scratch/bin/atomloom"
        stage "Pinned local PNG photo view on an isolated loopback" "$PYTHON" -I examples/property-photo-preview/smoke.py "$scratch/bin/atomloom"
        stage "Read-only live snapshot page on an isolated loopback" "$PYTHON" -I examples/regional-listing-history/serve.py "$scratch/bin/atomloom"
        stage "Committed listings registry projected through the locked local dashboard" "$PYTHON" -I examples/regional-listing-history/report.py "$scratch/bin/atomloom"
        stage "Pinned schedule across text and JSON CLI processes" "$PYTHON" -I examples/scheduled-counter/pinned.py "$scratch/bin/atomloom"
        stage "Read a pinned WATCH result while the writer owns the lock" "$PYTHON" -I -B examples/watch-result/check.py "$scratch/bin/atomloom"
        if [ "${ATOMLOOM_TEST_WATCH_BACKFILL:-0}" = 1 ]; then
            stage "Explicit offline backfill of coalesced synthetic WATCH slots (wall-clock opt-in)" "$PYTHON" -I -B examples/watch-offline-backfill/check.py "$scratch/bin/atomloom"
        fi
        stage "Open a redacted WATCH report through the built CLI" env ATOMLOOM_TEST_STOCK_WATCH_CLI="$scratch/bin/atomloom" "$GO" test ./cmd/atomloom -run "^TestWatchInspectReportCurrentSlot$" -count=1
        stage "JSONL new-file publication refuses overwrite or partial output" "$PYTHON" -I -B examples/pure-jsonl-stream/check_file.py "$scratch/bin/atomloom"
        stage "Two local exports publish one new exact reconciliation report" "$PYTHON" -I -B examples/local-reconcile-files/check.py "$scratch/bin/atomloom"
        stage "Two typed CSV files publish an exact redacted reconciliation summary" "$PYTHON" -I -B examples/local-csv-reconciliation/check.py "$scratch/bin/atomloom"
        stage "Pinned local archive compares formula revisions against a reviewed oracle" "$PYTHON" -I -B examples/archived-export-benchmark/check.py "$scratch/bin/atomloom"
        stage "Durable one-shot local observation event and exact replay" "$PYTHON" -I -B examples/observation-event-audit/check.py "$scratch/bin/atomloom"
        stage "FOLD and SCAN checkpoint only complete steps" "$PYTHON" -I -B examples/checkpoint-fold-scan/smoke.py "$scratch/bin/atomloom"
        stage "Pure checkpoint lifecycle through independent CLI processes" "$PYTHON" -I examples/checkpoint-restart/smoke.py "$scratch/bin/atomloom"
        stage "Recover a pinned checkpoint result from one read-only snapshot" "$PYTHON" -I -B examples/pinned-checkpoint-result/check.py "$scratch/bin/atomloom"
        stage "Freeze, resume and read an exact task-bound checkpoint" "$PYTHON" -I -B examples/checkpoint-task-profile/check.py "$scratch/bin/atomloom"
        if [ "${ATOMLOOM_TEST_CHECKPOINT_REPLY_CRASH:-0}" = "1" ]; then
            stage "Recover a committed checkpoint after its own CLI child exits by signal (explicit opt-in)" "$PYTHON" -I -B examples/checkpoint-task-commit-reply-crash/check.py "$scratch/bin/atomloom"
        fi
        stage "Queued self-worker lifecycle through the built CLI" "$PYTHON" -I scripts/smoke-queue-lifecycle.py \
            "$scratch/bin/atomloom" examples/queued-pure-flow "$scratch"
        stage "Explicit local event-to-Worker audit and replay" "$PYTHON" -I -B examples/event-to-worker-audit/check.py "$scratch/bin/atomloom"
        stage "Export a saved Studio Workspace and separately run its reviewed local Worker job" "$PYTHON" -I -B examples/workspace-worker-job/check.py "$scratch/bin/atomloom" examples
        stage "Two historical revisions through separately pinned Worker jobs" "$PYTHON" -I -B examples/two-revision-worker-replay/check.py "$scratch/bin/atomloom"
        stage "Stock Worker retry to exhausted terminal rejection" "$PYTHON" -I -B examples/queued-archive-retry/check.py "$scratch/bin/atomloom"
        stage "Evaluated draft to local Worker through the built CLI" "$PYTHON" -I examples/evaluated-worker-handoff/verify.py "$scratch/bin/atomloom"
        stage "External worker queue consumer and built diagnostic CLI" env ATOMLOOM_WORKER_TEST_BINARY="$scratch/bin/atomloom" sh scripts/smoke-worker-queue.sh
        if [ "${ATOMLOOM_TEST_WORKER_REPLY_CRASH:-0}" = "1" ]; then
            stage "Recover a committed Worker result with its reply pipe blocked (explicit opt-in)" "$PYTHON" -I -B examples/worker-commit-reply-crash/check.py "$scratch/bin/atomloom"
        fi
        ;;
esac
stage "Carry one typed result across two inspected Workspaces without execution" "$PYTHON" -I -B examples/workspace-next/check.py "$scratch/bin/atomloom" examples/workspace-next/oracle
stage "Installed Python SDK consumer" sh scripts/smoke-python-sdk.sh --cli "$scratch/bin/atomloom"
printf 'AtomLoom local checks passed: race tests, vet, build, %s scenarios, draft verification and comparison, catalog, Go SDK, installed Python SDK.\n' "$(cat "$scratch/scenario_count")"
