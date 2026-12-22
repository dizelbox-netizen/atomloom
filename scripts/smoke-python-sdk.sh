#!/bin/sh
# Build and exercise an installed AtomLoom SDK without a package index.
set -eu

cli=
case "$#" in
    0) ;;
    2)
        if [ "$1" != --cli ]; then
            printf 'Usage: %s [--cli /absolute/trusted/atomloom]\n' "${0##*/}" >&2
            exit 2
        fi
        case "$2" in
            /*) cli=$2 ;;
            *) printf 'CLI path must be absolute.\n' >&2; exit 2 ;;
        esac
        if [ ! -f "$cli" ] || [ ! -x "$cli" ] || [ -L "$cli" ]; then
            printf 'CLI must be a trusted regular executable, not a symlink.\n' >&2
            exit 2
        fi
        ;;
    *) printf 'Usage: %s [--cli /absolute/trusted/atomloom]\n' "${0##*/}" >&2; exit 2 ;;
esac

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
python=${PYTHON:-python3}
go=${GO:-go}
scratch=$(mktemp -d "/tmp/atomloom-python-smoke.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
unset PYTHONPATH
export PIP_CONFIG_FILE=/dev/null PIP_NO_INDEX=1 PIP_DISABLE_PIP_VERSION_CHECK=1

if [ -n "$cli" ]; then
    cp -p "$cli" "$scratch/atomloom"
    if [ ! -f "$scratch/atomloom" ] || [ ! -x "$scratch/atomloom" ]; then
        printf 'Copied CLI is not a regular executable.\n' >&2
        exit 1
    fi
else
    (
        cd "$repo"
        GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS= \
            "$go" build -o "$scratch/atomloom" ./cmd/atomloom
    )
fi
mkdir -p "$scratch/src" "$scratch/wheels" "$scratch/consumer"
cp "$repo/python/pyproject.toml" "$repo/python/README.md" "$repo/python/LICENSE" "$scratch/src/"
"$python" -I - "$repo/python/atomloom" "$scratch/src/atomloom" <<'PYTHON'
from pathlib import Path
import shutil
import sys

source, staged = map(Path, sys.argv[1:])
ignored = shutil.ignore_patterns("__pycache__", "*.pyc", "*.pyo", ".DS_Store")
for path in source.rglob("*"):
    if path.is_symlink():
        raise SystemExit(f"unexpected SDK symlink: {path.relative_to(source)}")
shutil.copytree(source, staged, ignore=ignored)
PYTHON
"$python" -I -m pip --isolated wheel --no-index --no-deps --no-build-isolation \
    --wheel-dir "$scratch/wheels" "$scratch/src"
"$python" -I -m venv "$scratch/venv"
"$scratch/venv/bin/python" -I -m pip --isolated install --no-index --no-deps --no-build-isolation \
    "$scratch"/wheels/atomloom-*.whl
mkdir -p "$scratch/consumer/pinned-map"
for fixture in flow.loom.json input.json expected.json lookup.pack.json mapper.pack.json; do
    cp "$repo/examples/pinned-map/$fixture" "$scratch/consumer/pinned-map/"
done
mkdir -p "$scratch/examples"
mkdir "$scratch/examples/draft-cache-pair"
cp "$repo/examples/draft-cache-pair/flow.loom.json" "$scratch/examples/draft-cache-pair/"
mkdir "$scratch/examples/scored-maintenance-lab"
for fixture in spec.json validation.json scorer.loom.json conservative.loom.json restrictive.loom.json; do
    cp "$repo/examples/scored-maintenance-lab/$fixture" "$scratch/examples/scored-maintenance-lab/"
done
cp -R "$scratch/consumer/pinned-map" "$scratch/examples/pinned-map"
mkdir "$scratch/examples/new-open-items" "$scratch/examples/local-dashboard"
for fixture in flow.loom.json input.json expected.json; do
    cp "$repo/examples/new-open-items/$fixture" "$scratch/examples/new-open-items/"
done
for fixture in app.json status.pack.json; do
    cp "$repo/examples/local-dashboard/$fixture" "$scratch/examples/local-dashboard/"
done
mkdir "$scratch/examples/queued-pure-flow"
cp "$repo/examples/queued-pure-flow/max-boundary.json" "$repo/examples/queued-pure-flow/min-boundary.json" "$scratch/examples/queued-pure-flow/"
mkdir "$scratch/examples/asgi-pinned-local-job"
cp "$repo/examples/asgi-pinned-local-job/bridge.py" "$repo/examples/asgi-pinned-local-job/check.py" "$scratch/examples/asgi-pinned-local-job/"
(
    cd "$scratch/consumer"
    "$scratch/venv/bin/python" -I -B "$scratch/examples/asgi-pinned-local-job/check.py" "$scratch/atomloom"
)
mkdir "$scratch/examples/pinned-workbench"
cp "$repo/examples/pinned-workbench/app.json" "$repo/examples/pinned-workbench/replay.json" "$scratch/examples/pinned-workbench/"
mkdir "$scratch/examples/evaluated-worker-handoff"
for fixture in goal.json oracle.json job.json native-review.json synthetic-approval.json; do
    cp "$repo/examples/evaluated-worker-handoff/$fixture" "$scratch/examples/evaluated-worker-handoff/"
done
mkdir "$scratch/examples/typed-fanout-synthesis"
for fixture in goal.json train.json validation.json holdout.json; do
    cp "$repo/examples/typed-fanout-synthesis/$fixture" "$scratch/examples/typed-fanout-synthesis/"
done
mkdir -p "$scratch/examples/backward-expression"
for fixture in goal.json per-unit-train.json per-unit-validation.json per-unit-holdout.json flat-train.json flat-validation.json flat-holdout.json; do
    cp "$repo/examples/backward-expression/$fixture" "$scratch/examples/backward-expression/"
done
mkdir "$scratch/examples/listings-html-workflow"
for fixture in flow.loom.json input.json expected.json; do
    cp "$repo/examples/listings-html-workflow/$fixture" "$scratch/examples/listings-html-workflow/"
done
mkdir "$scratch/examples/tune-int-literal"
for fixture in incumbent.json request.json regression.json fresh.json; do
    cp "$repo/examples/tune-int-literal/$fixture" "$scratch/examples/tune-int-literal/"
done
mkdir "$scratch/examples/arazzo-pure-import"
for fixture in workflow.json source.json mapping.json; do
    cp "$repo/examples/arazzo-pure-import/$fixture" "$scratch/examples/arazzo-pure-import/"
done
mkdir "$scratch/examples/pure-jsonl-stream"
for fixture in flow.loom.json input.jsonl; do
    cp "$repo/examples/pure-jsonl-stream/$fixture" "$scratch/examples/pure-jsonl-stream/"
done
mkdir "$scratch/examples/draft-family-review"
for fixture in contract.json cases.json p.loom q.loom; do
    cp "$repo/examples/draft-family-review/$fixture" "$scratch/examples/draft-family-review/"
done
mkdir "$scratch/examples/nested-parallel-restart"
for fixture in flow.loom input.json sdk.py; do
    cp "$repo/examples/nested-parallel-restart/$fixture" "$scratch/examples/nested-parallel-restart/"
done
mkdir "$scratch/examples/pinned-formula-replay"
for fixture in contract.json flow.loom flow.loom.json cases.json; do
    cp "$repo/examples/pinned-formula-replay/$fixture" "$scratch/examples/pinned-formula-replay/"
done
mkdir "$scratch/examples/browser-action"
for fixture in formula.json input.json replay.json api-formula.json api-input.json api-replay.json; do
    cp "$repo/examples/browser-action/$fixture" "$scratch/examples/browser-action/"
done
mkdir "$scratch/consumer/sdk-tests"
mkdir "$scratch/examples/caption-timing-summary"
cp "$repo/examples/caption-timing-summary/flow.loom" "$repo/examples/caption-timing-summary/input.json" "$scratch/examples/caption-timing-summary/"
cp "$repo/python/tests/test_output_draft.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/examples/action-sequence"
cp "$repo/examples/action-sequence/sequence.json" "$repo/examples/action-sequence/replies.json" "$scratch/examples/action-sequence/"
cp "$repo/python/tests/test_action_sequence.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_browser_replay.py" "$repo/python/tests/test_http_replay.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_formula_replay.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_nested_parallel_restart.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_family_review.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_atom_search_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_jsonl_stream.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_jsonl_fold_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_workspace_job_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_workspace_next_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_pinned_draft_split.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_draft_split_receipt.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/vintage-split-receipt-fixtures"
for fixture in contract.json known.loom hindsight.loom development.json holdout.json; do
    cp "$repo/examples/vintage-lookahead/$fixture" "$scratch/vintage-split-receipt-fixtures/"
done
cp "$repo/python/tests/test_definition_draft_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_definition_import_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_named_definition_contract_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_workspace_app_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_workspace_app_pair_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_draft_relations_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_int_literal_grid_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_int_literal_grid_draft_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_draft_workspace_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_pinned_app_lock_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_openapi_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_route_workspace_sdk.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_admission_compare_sdk.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/app-admission-fixture"
for fixture in check.py suite.json expected-outcomes.json; do
    cp "$repo/examples/paired-app-request-admission/$fixture" "$scratch/app-admission-fixture/"
done
mkdir "$scratch/pinned-app-lock-fixture"
cp "$repo/examples/ordered-quantity-local-api/app.json" "$repo/examples/ordered-quantity-local-api/app.lock.json" "$scratch/pinned-app-lock-fixture/"
cp "$repo/examples/ordered-quantity-local-api/openapi.json" "$scratch/pinned-app-lock-fixture/"
mkdir "$scratch/grid-sdk-fixtures"
cp "$repo/examples/audit-int-literal-grid/request.json" "$repo/examples/audit-int-literal-grid/incumbent.loom" "$scratch/grid-sdk-fixtures/"
mkdir "$scratch/draft-relations-fixtures"
for fixture in contract.json policy.json roster.json blind.json; do
    cp "$repo/examples/draft-relations-reconciliation/$fixture" "$scratch/draft-relations-fixtures/"
done
mkdir "$scratch/workspace-app-sdk-fixture"
cp "$repo/examples/workspace-bundle-local-api/flow.loom" "$scratch/workspace-app-sdk-fixture/"
for directory in definition-import nested-definition-import; do
    mkdir -p "$scratch/definition-import-fixtures/$directory"
    for fixture in target.loom definition.loom; do
        cp "$repo/examples/$directory/$fixture" "$scratch/definition-import-fixtures/$directory/"
    done
done
mkdir "$scratch/definition-draft-fixtures"
for fixture in bundle.loom reviewed-definition.loom; do
    cp "$repo/examples/definition-draft/$fixture" "$scratch/definition-draft-fixtures/"
done
mkdir "$scratch/pinned-split-fixtures"
for fixture in contract.json ordinary.loom robust.loom regression.json fresh.json; do
    cp "$repo/examples/calibration-slope-split/$fixture" "$scratch/pinned-split-fixtures/"
done
mkdir -p "$scratch/workspace-next-fixtures/oracle"
cp "$repo/examples/workspace-next/check.py" "$scratch/workspace-next-fixtures/"
cp "$repo/examples/workspace-next/oracle/fixtures.json" "$scratch/workspace-next-fixtures/oracle/"
cp "$repo/python/tests/test_arazzo.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_tuning.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_queue_job_status.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_queue_recovery.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_watch_inspect.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_watch_result.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_contract_records.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_contract_object.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_contract_request_object.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_validation_behavior.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_case_materialization.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_hub_pack_review_compare.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_hub_pack_operation_compare.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_cache_pair_draft.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_scored_holdout_groups.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/examples/hub-pack-review"
cp "$repo/examples/hub-pack-review/inspection.pack.json" "$scratch/examples/hub-pack-review/"
mkdir "$scratch/examples/case-materialization"
for fixture in materialize.loom equipment.json expected-cases.json; do
    cp "$repo/examples/case-materialization/$fixture" "$scratch/examples/case-materialization/"
done
cp "$repo/python/tests/test_queue_pinned_result.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_checkpoint_pinned_result.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/examples/checkpoint-fold-scan"
cp "$repo/examples/checkpoint-fold-scan/flow.loom" "$scratch/examples/checkpoint-fold-scan/"
cp "$repo/python/tests/test_checkpoint_task_read.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_prefix_bridge.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_check_request.py" "$scratch/consumer/sdk-tests/"
cp "$repo/python/tests/test_app_contract.py" "$repo/python/tests/test_app_invoke.py" "$repo/python/tests/test_intent_aliases.py" "$repo/python/tests/test_studio_workspace.py" "$repo/python/tests/test_watch.py" "$repo/python/tests/test_event_read.py" "$repo/python/tests/test_hub_typed.py" "$repo/python/tests/test_bundle_sdk.py" "$repo/python/tests/test_engine.py" "$repo/python/tests/test_async_engine.py" "$repo/python/tests/test_async_trace.py" "$repo/python/tests/test_queue_status.py" "$repo/python/tests/test_queue_result.py" "$repo/python/tests/test_app_replay.py" "$repo/python/tests/test_local_handoff.py" "$repo/python/tests/test_reviewed_catalog.py" "$repo/python/tests/test_fanout.py" "$repo/python/tests/test_fanout_receipt.py" "$repo/python/tests/test_checkpoint.py" "$repo/python/tests/test_expression.py" "$repo/python/tests/test_pinned_worker_job.py" "$scratch/consumer/sdk-tests/"
mkdir "$scratch/consumer/assistant-preview"
cp -R "$scratch/examples/backward-expression" "$scratch/consumer/"
for fixture in flow.loom.json input.json expected.json preview.py test_preview.py draft_route.py test_draft_route.py; do
    cp "$repo/examples/python-assistant-preview/$fixture" "$scratch/consumer/assistant-preview/"
done
cd "$scratch/consumer"
"$scratch/venv/bin/python" -I - "$scratch/atomloom" <<'PY'
import asyncio
import hashlib
import importlib.metadata
import json
from pathlib import Path
import sys

import atomloom
from atomloom import AsyncEngine, Engine, EngineError

module = Path(atomloom.__file__).resolve()
assert module.is_relative_to(Path(sys.prefix).resolve()) and "site-packages" in module.parts


def formula(op):
    return {
        "schema": 1, "name": "sdk-consumer", "inputs": {"n": "int64"},
        "steps": [{"id": "result", "use": op,
                   "with": {"left": {"ref": "inputs.n"}, "right": {"value": 0}}}],
        "outputs": {"n": {"ref": "steps.result"}},
    }


async def main():
    engine = AsyncEngine(sys.argv[1])
    assert {"validate", "run"} <= set((await engine.capabilities())["operations"])
    value = 9223372036854775807
    inputs = {"n": value}
    good = formula("integer.add@1.0.0")
    text = """loom 1;
formula sdk-consumer;
input n: int64;
let result = integer.add@1.0.0(left = $inputs.n, right = 0);
output n = $steps.result;
"""
    compiled = await engine.compile_text(text)
    assert compiled == Engine(sys.argv[1]).compile_text(text)
    assert compiled["formula"] == good and compiled["contract"] == await engine.contract(good)
    assert await engine.run(compiled["formula"], inputs) == inputs
    assert (await engine.validate(good, inputs))["inputs_checked"] is True
    result = await engine.run(good, inputs)
    assert type(result["n"]) is int and result == inputs
    rejected = []
    for op in ("not_an_atom.nope@1.0.0", "integer.add@999.0.0"):
        try:
            await engine.validate(formula(op), inputs)
        except EngineError as exc:
            assert exc.code == "invalid_version", exc.code
            rejected.append(exc.code)
        else:
            raise AssertionError("expected EngineError")
    print(json.dumps({"status": "passed", "installed_sdk": importlib.metadata.version("atomloom"),
                      "protocol": 1, "exact_int64": value, "rejected": rejected}))


def check_pinned_packs():
    # Checked-in synthetic manifests; fixed pins detect accidental byte changes.
    fixture = Path.cwd() / "pinned-map"
    pins = [
        (fixture / "lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"),
        (fixture / "mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"),
    ]
    for path, pin in pins:
        assert hashlib.sha256(path.read_bytes()).hexdigest() == pin, path.name
    formula_path = fixture / "flow.loom.json"
    inputs = json.loads((fixture / "input.json").read_text())
    expected = json.loads((fixture / "expected.json").read_text())
    engine = Engine(sys.argv[1])
    validation = engine.validate(formula_path, inputs, pinned_packs=pins)
    assert validation["valid"] is True and validation["inputs_checked"] is True
    assert len(validation["hash"]) == 64
    outputs = engine.run(formula_path, inputs, pinned_packs=pins)
    assert outputs == expected
    assert [row["id"] for row in outputs["checked"]] == ["zulu", "alpha"]
    assert type(outputs["checked"][0]["value"]["amount"]) is int
    assert outputs["checked"][0]["value"]["amount"] == 9223372036854775807
    rejected = {}
    for name, run, expected_code in (
        ("missing_dependency", lambda: engine.run(formula_path, inputs, pinned_packs=pins[1:]), "invalid_version"),
        ("bad_pin", lambda: engine.validate(formula_path, inputs, pinned_packs=[(pins[0][0], "0" * 64), pins[1]]), "conflict"),
    ):
        try:
            run()
        except EngineError as exc:
            assert exc.code == expected_code, exc.code
            rejected[name] = exc.code
        else:
            raise AssertionError("expected EngineError")
    async def check_async_pins():
        async_engine = AsyncEngine(sys.argv[1])
        assert await async_engine.validate(formula_path, inputs, pinned_packs=pins) == validation
        assert await async_engine.explain(formula_path, pinned_packs=pins) == engine.explain(
            formula_path, pinned_packs=pins)
        assert await async_engine.run(formula_path, inputs, pinned_packs=pins) == expected
        try:
            await async_engine.run(formula_path, inputs, pinned_packs=pins[::-1])
        except EngineError as exc:
            assert exc.code == "invalid_version", exc.code
        else:
            raise AssertionError("expected invalid_version for reversed packs")
    asyncio.run(check_async_pins())
    print(json.dumps({"status": "passed", "pinned_packs": 2, "async_parity": True, "plan_hash": validation["hash"],
                      "ordered_ids": [row["id"] for row in outputs["checked"]],
                      "exact_int64": outputs["checked"][0]["value"]["amount"], "rejected": rejected}))


asyncio.run(main())
check_pinned_packs()
PY
ATOMLOOM_TEST_BINARY="$scratch/atomloom" "$scratch/venv/bin/python" -I -B -m unittest discover -s "$scratch/consumer/assistant-preview" -v
mkdir -p "$scratch/workspace-job-fixtures/sqlite-index-audit" "$scratch/workspace-job-fixtures/two-revision-worker-replay"
cp "$repo/examples/sqlite-index-audit/AtomLoom-Saved-SQLite-Index-Audit-Workspace.json" "$scratch/workspace-job-fixtures/sqlite-index-audit/"
cp "$repo/examples/two-revision-worker-replay/AtomLoom-Historical-Replay-Workspace.json" "$scratch/workspace-job-fixtures/two-revision-worker-replay/"
# Reuse the example custom build while the scratch executable is still available.
ATOMLOOM_TEST_CLI="$scratch/atomloom" ATOMLOOM_MATERIALIZATION_FIXTURE="$scratch/examples/case-materialization" \
    ATOMLOOM_HUB_COMPARE_EXAMPLES="$scratch/examples" \
    ATOMLOOM_SCORED_EXAMPLE="$scratch/examples/scored-maintenance-lab" \
    ATOMLOOM_TEST_WORKSPACE_JOB_BINARY="$scratch/atomloom" ATOMLOOM_TEST_WORKSPACE_JOB_EXAMPLES="$scratch/workspace-job-fixtures" \
    ATOMLOOM_NEXT_TEST_BIN="$scratch/atomloom" ATOMLOOM_NEXT_TEST_FIXTURE="$scratch/workspace-next-fixtures" \
    ATOMLOOM_SPLIT_TEST_BIN="$scratch/atomloom" ATOMLOOM_SPLIT_TEST_FIXTURE="$scratch/pinned-split-fixtures" \
    ATOMLOOM_SPLIT_RECEIPT_TEST_BIN="$scratch/atomloom" ATOMLOOM_SPLIT_RECEIPT_TEST_FIXTURE="$scratch/vintage-split-receipt-fixtures" \
    ATOMLOOM_DEFINITION_TEST_BIN="$scratch/atomloom" ATOMLOOM_DEFINITION_TEST_FIXTURE="$scratch/definition-draft-fixtures" \
    ATOMLOOM_IMPORT_TEST_BIN="$scratch/atomloom" ATOMLOOM_IMPORT_TEST_EXAMPLES="$scratch/definition-import-fixtures" \
    ATOMLOOM_NAMED_CONTRACT_TEST_BIN="$scratch/atomloom" ATOMLOOM_NAMED_CONTRACT_TEST_FIXTURE="$scratch/definition-draft-fixtures" \
    ATOMLOOM_WORKSPACE_APP_TEST_BIN="$scratch/atomloom" ATOMLOOM_WORKSPACE_APP_TEST_BUNDLE="$scratch/workspace-app-sdk-fixture/flow.loom" \
    ATOMLOOM_WORKSPACE_PAIR_TEST_BIN="$scratch/atomloom" \
    ATOMLOOM_RELATIONS_TEST_BIN="$scratch/atomloom" ATOMLOOM_RELATIONS_TEST_FIXTURE="$scratch/draft-relations-fixtures" \
    ATOMLOOM_GRID_TEST_BIN="$scratch/atomloom" ATOMLOOM_GRID_TEST_FIXTURE="$scratch/grid-sdk-fixtures" \
    ATOMLOOM_GRID_DRAFT_TEST_BIN="$scratch/atomloom" ATOMLOOM_GRID_DRAFT_TEST_FIXTURE="$scratch/grid-sdk-fixtures" \
    ATOMLOOM_DRAFT_WORKSPACE_TEST_BIN="$scratch/atomloom" \
    ATOMLOOM_PINNED_APP_LOCK_TEST_BIN="$scratch/atomloom" ATOMLOOM_PINNED_APP_LOCK_TEST_FIXTURE="$scratch/pinned-app-lock-fixture" \
    ATOMLOOM_APP_OPENAPI_TEST_BIN="$scratch/atomloom" ATOMLOOM_APP_OPENAPI_TEST_FIXTURE="$scratch/pinned-app-lock-fixture" \
    ATOMLOOM_APP_ROUTE_WORKSPACE_TEST_BIN="$scratch/atomloom" \
    ATOMLOOM_APP_ADMISSION_CLI="$scratch/atomloom" ATOMLOOM_APP_ADMISSION_FIXTURE="$scratch/app-admission-fixture" \
    ATOMLOOM_CACHE_PAIR_EXAMPLE="$scratch/examples/draft-cache-pair" \
    GO="$go" sh "$repo/examples/custom-go-protocol/run.sh" "$scratch/venv/bin/python" "$scratch/atomloom" "$scratch/consumer/sdk-tests"
mkdir "$scratch/python-studio-route-roundtrip"
cp "$repo/examples/python-studio-route-roundtrip/check.py" "$repo/examples/python-studio-route-roundtrip/sample.json" "$scratch/python-studio-route-roundtrip/"
"$scratch/venv/bin/python" -I -B "$scratch/python-studio-route-roundtrip/check.py" "$scratch/atomloom" "$scratch/workspace-job-fixtures/sqlite-index-audit"
if [ "${ATOMLOOM_TEST_SQLITE_INDEX:-0}" = "1" ]; then
    mkdir "$scratch/examples/sqlite-index-audit"
    for fixture in checkpoint_replay.py check.py expected.json flow.loom input.json AtomLoom-Saved-SQLite-Index-Audit-Workspace.json; do
        cp "$repo/examples/sqlite-index-audit/$fixture" "$scratch/examples/sqlite-index-audit/"
    done
    "$scratch/venv/bin/python" -I -B "$scratch/examples/sqlite-index-audit/checkpoint_replay.py" "$scratch/atomloom" "$scratch/examples/sqlite-index-audit"
fi
if [ "${ATOMLOOM_TEST_PCM16_CHECKPOINT:-0}" = "1" ]; then
    mkdir "$scratch/examples/local-pcm16-excerpt"
    for fixture in checkpoint_replay.py check.py expected.json flow.loom input.json AtomLoom-Synthetic-PCM16-Clip-Workspace.json; do
        cp "$repo/examples/local-pcm16-excerpt/$fixture" "$scratch/examples/local-pcm16-excerpt/"
    done
    "$scratch/venv/bin/python" -I -B "$scratch/examples/local-pcm16-excerpt/checkpoint_replay.py" "$scratch/atomloom" "$scratch/examples/local-pcm16-excerpt"
fi
if [ "${ATOMLOOM_TEST_KIROV_CHECKPOINT:-0}" = "1" ]; then
    mkdir "$scratch/examples/kirov-saved-card-price-history"
    for fixture in checkpoint_replay.py AtomLoom-Synthetic-Kirov-T2-Ready-Workspace.json; do
        cp "$repo/examples/kirov-saved-card-price-history/$fixture" "$scratch/examples/kirov-saved-card-price-history/"
    done
    "$scratch/venv/bin/python" -I -B "$scratch/examples/kirov-saved-card-price-history/checkpoint_replay.py" "$scratch/atomloom" "$scratch/examples/kirov-saved-card-price-history"
fi
cp "$repo/examples/reviewed-assistant-handoff/preview.py" "$scratch/consumer/reviewed-handoff.py"
"$scratch/venv/bin/python" -I "$scratch/consumer/reviewed-handoff.py" "$scratch/atomloom" "$scratch/examples"
mkdir "$scratch/consumer/assistant-studio-bridge"
cp "$repo/examples/assistant-studio-bridge/demo.py" "$repo/examples/assistant-studio-bridge/smoke.py" "$scratch/consumer/assistant-studio-bridge/"
"$scratch/venv/bin/python" -I -B "$scratch/consumer/assistant-studio-bridge/smoke.py" "$scratch/atomloom" "$scratch/examples"
mkdir "$scratch/consumer/invoice-intent"
cp "$repo/examples/invoice-intent/demo.py" "$repo/examples/invoice-intent/smoke.py" "$scratch/consumer/invoice-intent/"
cp "$repo/examples/invoice-total/flow.loom.json" "$scratch/consumer/invoice-intent/invoice-plan.json"
"$scratch/venv/bin/python" -I -B "$scratch/consumer/invoice-intent/smoke.py" "$scratch/atomloom" "$scratch/consumer/invoice-intent/invoice-plan.json"
mkdir "$scratch/consumer/runtime-procedural-replay"
for fixture in replay.py review.json reviewed-formula.json source.json calibration.json fresh.json; do
    cp "$repo/examples/runtime-procedural-replay/$fixture" "$scratch/consumer/runtime-procedural-replay/"
done
"$scratch/venv/bin/python" -I -B "$scratch/consumer/runtime-procedural-replay/replay.py" "$scratch/atomloom"
mkdir "$scratch/examples/assistant-prefix-restart"
cp "$repo/examples/assistant-prefix-restart/check.py" "$scratch/examples/assistant-prefix-restart/"
"$scratch/venv/bin/python" -I -B "$scratch/examples/assistant-prefix-restart/check.py" "$scratch/atomloom"
mkdir "$scratch/examples/asgi-checkpoint-result"
cp "$repo/examples/asgi-checkpoint-result/check.py" "$scratch/examples/asgi-checkpoint-result/"
cp "$repo/examples/sqlite-index-audit/expected.json" "$scratch/workspace-job-fixtures/sqlite-index-audit/"
"$scratch/venv/bin/python" -I -B "$scratch/examples/asgi-checkpoint-result/check.py" "$scratch/atomloom" "$scratch/workspace-job-fixtures/sqlite-index-audit"
mkdir "$scratch/examples/workbench-capacity-app" "$scratch/examples/local-typed-tool"
cp "$repo/examples/workbench-capacity-app/app.json" "$repo/examples/workbench-capacity-app/app.lock.json" "$scratch/examples/workbench-capacity-app/"
cp "$repo/examples/local-typed-tool/check.py" "$scratch/examples/local-typed-tool/"
"$scratch/venv/bin/python" -I -B "$scratch/examples/local-typed-tool/check.py" "$scratch/atomloom"
mkdir "$scratch/examples/bea-vintages-app" "$scratch/examples/bea-release-vintages"
for fixture in check-sdk-v2.py check-v2.py check.py app.lock.json app-v2.lock.json vintages.loom; do
    cp "$repo/examples/bea-vintages-app/$fixture" "$scratch/examples/bea-vintages-app/"
done
for fixture in check.py input.json; do
    cp "$repo/examples/bea-release-vintages/$fixture" "$scratch/examples/bea-release-vintages/"
done
"$scratch/venv/bin/python" -I -B "$scratch/examples/bea-vintages-app/check-sdk-v2.py" "$scratch/atomloom"
case "$(uname -s)" in
    Darwin|Linux|FreeBSD)
        mkdir "$scratch/consumer/asgi-locked-request-check"
        cp "$repo/examples/asgi-locked-request-check/bridge.py" "$repo/examples/asgi-locked-request-check/check.py" "$scratch/consumer/asgi-locked-request-check/"
        (cd "$scratch/consumer/asgi-locked-request-check" && "$scratch/venv/bin/python" -E -s -B ./check.py "$scratch/atomloom")
        "$scratch/venv/bin/python" -I -B "$repo/examples/kirov-same-listing-photo-api/check.py" \
            "$scratch/atomloom" "$repo/examples" --installed-sdk
        mkdir "$scratch/examples/python-assistant-fallback"
        cp "$repo/examples/python-assistant-fallback/route.py" "$repo/examples/python-assistant-fallback/check.py" "$scratch/examples/python-assistant-fallback/"
        "$scratch/venv/bin/python" -I -B "$scratch/examples/python-assistant-fallback/check.py" "$scratch/atomloom"
        mkdir "$scratch/examples/python-trigger-skill" "$scratch/examples/event-to-worker-audit"
        cp "$repo/examples/python-trigger-skill/check.py" "$scratch/examples/python-trigger-skill/"
        for input in event.loom worker.loom input.json expected-event.json expected-worker.json; do
            cp "$repo/examples/event-to-worker-audit/$input" "$scratch/examples/event-to-worker-audit/"
        done
        "$scratch/venv/bin/python" -I -B "$scratch/examples/python-trigger-skill/check.py" "$scratch/atomloom" "$scratch/examples/event-to-worker-audit"
        mkdir "$scratch/examples/normalized-source-reconcile" "$scratch/examples/installed-jsonl-batch"
        for fixture in flow.loom.json input.json expected.json; do
            cp "$repo/examples/normalized-source-reconcile/$fixture" "$scratch/examples/normalized-source-reconcile/"
        done
        cp "$repo/examples/installed-jsonl-batch/check.py" "$scratch/examples/installed-jsonl-batch/"
        "$scratch/venv/bin/python" -I -B "$scratch/examples/installed-jsonl-batch/check.py" "$scratch/atomloom"
        ;;
esac
