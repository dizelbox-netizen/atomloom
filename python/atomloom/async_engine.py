"""Bounded async transport for AtomLoom local CLI calls."""

from __future__ import annotations

import asyncio
import json
import os
import re
import shutil
import tempfile
import uuid
from pathlib import Path
from typing import Any, Literal, Mapping, Sequence, TypedDict, TYPE_CHECKING, cast

from ._workspace_app_pair import WorkspaceAppMethod
from ._http_replay import HTTPActionReceipt, HTTPReplayInput, replay_files
from ._browser_replay import BrowserInput, browser_files
from ._action_sequence import sequence_files
from ._queue_control import (
    QueueCancellationReceipt, QueueCheckedJobIdentity, QueueJobIdentityMatch, QueueSubmissionIdentity,
)
from ._family_review import FamilyReviewCandidate, FamilyReviewReport
from ._output_draft import OutputDraft
from ._definition_draft import DefinitionDraft
from ._definition_contract import NamedDefinitionContract
from ._definition_import import ImportedDefinitionDraft
from ._cache_pair_draft import CachePairDraftReport
from ._case_materialization import CaseMaterializationReceipt
from ._scored_holdout_groups import ScoredHoldoutGroupsReport
from ._budgeted_scored_experiment import BudgetedExperimentCandidate, ExperimentCounters, BudgetedExperimentScore, BudgetedExperimentSelection, BudgetedExperimentEvaluation
from ._hub_review_compare import HubPackReviewComparison
from ._hub_operation_compare import HubPackOperationComparison, HubPackRevision
from ._formula_replay import FormulaReplayReport
from ._app_admission import AppAdmissionReport
from ._draft_split import DraftSplitReport
from ._app_check_request import AppRequestAdmission
from ._checkpoint_pinned_result import CheckpointPinnedResult
from ._checkpoint_task import CheckpointTaskResult, CheckpointTaskStatus
from ._queue_pinned_result import QueuePinnedResult
from ._watch_result import WatchResult
from ._watch_queued import WatchQueuedTick
from ._watch_worker_service import WatchWorkerServiceReport
from ._worker_service_snapshot import WorkerServiceSnapshot
from ._draft_relations import DraftRelationReport
from ._int_literal_grid import IntLiteralGridReport
from ._int_literal_grid_draft import IntLiteralGridDraft
from ._literal_candidates import LiteralCandidateReport
from ._validation_behavior import ValidationBehaviorCandidate, ValidationBehaviorReport
from ._inspection import FormulaInspection, inspection_payload, inspection_report, text_inspection_inputs, text_inspection_report
from . import (
    AppLockVerification, AppContract, _app_contract_args, _app_contract_report, _app_invoke_request, _app_invoke_outputs, _JSONValue, AtomSearchPage, CompiledTextFormula, Engine, EngineError, EventSignalStatus, EventStatus, HubFormulaPage, LocalFeatures, RenderedTextFormula, RunStats, _PinnedPacks, _SHA256,
    AppContractComparison, AppRouteContract, LockedAppRevision, _checked_app_reviewed_route,
    _app_contract_compare_args, _app_contract_compare_error, _app_contract_compare_report,
    _atom_search_query, _atom_search_report, _compiled_text_report, _contract_report, _decode_strict_json, _text_run_inputs, _event_arm_options, _local_run_plan_args, _local_run_args, _event_read_report, _event_result_report,
    CheckpointStatus, _checkpoint_start_args, _checkpoint_advance_args, _checkpoint_status_report, _checkpoint_result_report,
    PinnedWorkerJobReceipt, _pinned_worker_job_args, _pinned_worker_job_error, _pinned_worker_job_receipt,
    QueueJobStatus, TimedQueueStatus, _queue_job_status_args, _queue_job_status_error, _queue_job_status_report, _queue_status_at_args, _timed_queue_status_report,
    WatchRecord, WatchScheduleProjection, WatchTick, _watch_args, _watch_inspect_args,
    _watch_inspect_error, _watch_inspect_report, _watch_record, _watch_tick_report, _workspace_outputs, _workspace_pin_args, _workspace_run_args,
    _event_cancel_args, _event_cancel_error, _event_cancel_report, _strict_cli_error,
    _event_revision, _event_step_report, _hub_export_args, _hub_export_document, _hub_formula_report, _hub_formula_request, _local_features_report, _local_path, _measurement_report, _rendered_text_report, _text_source,
)

if TYPE_CHECKING:
    from ._prefix import PrefixCapabilities, PrefixReply, PrefixRun

_LIMIT = 4 << 20
_STDERR = 64 << 10
_Formula = str | os.PathLike[str] | Mapping[str, Any]
_TRACE_STEPS = 1024
_TRACE_ERROR_CODE = re.compile(r"[a-z][a-z0-9_]{0,63}")
_TRACE_STEP_ID = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_Kind = Literal["bool", "string", "int64", "object", "array", "records", "money", "null"]
_TRACE_KINDS = frozenset({"bool", "string", "int64", "object", "array", "records", "money", "null"})


class CompletedStep(TypedDict):
    id: str
    output_kind: _Kind
    state: Literal["completed"]


class ExecutionTrace(TypedDict):
    scope: Literal["top_level"]
    steps: list[CompletedStep]


class TracedRunReport(TypedDict):
    plan_hash: str
    outputs: dict[str, Any]
    trace: ExecutionTrace


class TracedRunError(EngineError):
    """An explicit traced invocation failed; only completed steps may be observed."""

    def __init__(self, code: str, *, trace: ExecutionTrace | None, stage: str = "", node: str = "") -> None:
        super().__init__(code, stage=stage, node=node)
        self.trace = trace


def _trace(value: Any) -> ExecutionTrace:
    if (
        not isinstance(value, dict)
        or value.keys() != {"scope", "steps"}
        or value["scope"] != "top_level"
        or not isinstance(value["steps"], list)
        or len(value["steps"]) > _TRACE_STEPS
    ):
        raise EngineError("invalid_engine_response")
    seen: set[str] = set()
    for row in value["steps"]:
        if (
            not isinstance(row, dict)
            or row.keys() != {"id", "output_kind", "state"}
            or not isinstance(row["id"], str)
            or not _TRACE_STEP_ID.fullmatch(row["id"])
            or row["id"] in seen
            or not isinstance(row["output_kind"], str)
            or row["output_kind"] not in _TRACE_KINDS
            or row["state"] != "completed"
        ):
            raise EngineError("invalid_engine_response")
        seen.add(row["id"])
    return cast(ExecutionTrace, value)


def _bounded_wire_string(value: Any, limit: int) -> bool:
    if not isinstance(value, str):
        return False
    try:
        return len(value.encode("utf-8")) <= limit
    except UnicodeError:
        return False


def _object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    data: dict[str, Any] = {}
    for key, value in pairs:
        if key in data:
            raise ValueError("duplicate JSON field")
        data[key] = value
    return data


def _invalid_constant(_: str) -> None:
    raise ValueError("non-JSON number")


def _trace_payload(
    formula: Mapping[str, Any], inputs: Mapping[str, Any], expect_plan: str | None,
) -> dict[str, Any]:
    if not isinstance(inputs, Mapping) or not isinstance(formula, Mapping):
        raise EngineError("invalid_input")
    payload = {"formula": dict(formula), "inputs": dict(inputs), "trace": "top_level"}
    if expect_plan is not None:
        if not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
            raise EngineError("invalid_input")
        payload["expect_plan"] = expect_plan
    return payload


def _trace_report(request_id: str, response: Any, expect_plan: str | None) -> TracedRunReport:
    if not isinstance(response, dict) or type(response.get("protocol")) is not int or response["protocol"] != 1:
        raise EngineError("invalid_protocol")
    if response.get("request_id") != request_id:
        raise EngineError("request_mismatch")
    envelope = {"protocol", "request_id", "state"}
    state = response.get("state")
    if state == "failed":
        expected = envelope | {"error"}
        if "trace" in response:
            expected.add("trace")
        if response.keys() != expected:
            raise EngineError("invalid_engine_response")
        error = response["error"]
        if (
            not isinstance(error, dict)
            or error.keys() not in ({"code", "message"}, {"code", "message", "stage", "node"})
            or not isinstance(error["code"], str)
            or not _TRACE_ERROR_CODE.fullmatch(error["code"])
            or not _bounded_wire_string(error["message"], 256)
            or not _bounded_wire_string(error.get("stage", ""), 64)
            or not _bounded_wire_string(error.get("node", ""), 128)
        ):
            raise EngineError("invalid_engine_response")
        trace = _trace(response["trace"]) if "trace" in response else None
        raise TracedRunError(error["code"], stage=error.get("stage", ""), node=error.get("node", ""), trace=trace)
    if (
        state != "completed"
        or response.keys() != envelope | {"plan_hash", "outputs", "trace"}
        or not isinstance(response["plan_hash"], str)
        or not _SHA256.fullmatch(response["plan_hash"])
        or (expect_plan is not None and response["plan_hash"] != expect_plan)
        or not isinstance(response["outputs"], dict)
    ):
        raise EngineError("invalid_engine_response")
    return {"plan_hash": response["plan_hash"], "outputs": response["outputs"], "trace": _trace(response["trace"])}


class AsyncEngine:
    """One isolated Go subprocess per complete execution; no shell or local daemon."""

    def __init__(
        self, binary: str | os.PathLike[str] = "atomloom", *,
        parallelism: int = 4, timeout: float = 15, queue_timeout: float = 5,
    ) -> None:
        if type(parallelism) is not int or not 1 <= parallelism <= 32:
            raise ValueError("parallelism must be 1–32")
        if not 0 < timeout <= 300 or not 0 < queue_timeout <= 300:
            raise ValueError("timeouts must be positive and at most 300 seconds")
        self.binary = os.fspath(binary)
        self.timeout = timeout
        self.queue_timeout = queue_timeout
        self._slots = asyncio.Semaphore(parallelism)

    def _executable(self) -> str:
        name = self.binary
        if os.path.dirname(name):
            return os.path.abspath(name)
        binary = shutil.which(name)
        if not binary:
            raise EngineError("engine_unavailable")
        return os.path.abspath(binary)

    async def _invoke(self, op: str, payload: Mapping[str, Any]) -> tuple[str, bytes]:
        request_id = uuid.uuid4().hex
        try:
            body = json.dumps(
                {"protocol": 1, "request_id": request_id, "op": op, "payload": dict(payload)},
                allow_nan=False, ensure_ascii=False, separators=(",", ":"),
            ).encode("utf-8")
        except (TypeError, ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_input") from exc
        if len(body) > _LIMIT:
            raise EngineError("limit")
        await self._acquire()
        try:
            with tempfile.TemporaryDirectory(prefix="atomloom-invoke-") as work:
                code, stdout, _ = await self._exchange(["invoke"], work, body)
        finally:
            self._slots.release()
        if code:
            raise EngineError("transport_failed")
        return request_id, stdout

    async def _call(self, op: str, payload: Mapping[str, Any]) -> dict[str, Any]:
        request_id, stdout = await self._invoke(op, payload)
        response = self._decode(stdout)
        if not isinstance(response, dict) or type(response.get("protocol")) is not int or response.get("protocol") != 1:
            raise EngineError("invalid_protocol")
        if response.get("request_id") != request_id:
            raise EngineError("request_mismatch")
        state = response.get("state")
        if state == "failed":
            error = response.get("error")
            if not isinstance(error, dict) or not isinstance(error.get("code"), str):
                raise EngineError("invalid_engine_response")
            raise EngineError(error["code"], stage=error.get("stage", ""), node=error.get("node", ""))
        if state != "completed":
            raise EngineError("invalid_engine_response")
        if op == "run" and not isinstance(response.get("outputs"), dict):
            raise EngineError("invalid_engine_response")
        if op == "capabilities" and not isinstance(response.get("capabilities"), dict):
            raise EngineError("invalid_engine_response")
        if op == "validate" and response.get("valid") is not True:
            raise EngineError("invalid_engine_response")
        if op == "explain" and not isinstance(response.get("plan"), dict):
            raise EngineError("invalid_engine_response")
        return response

    async def _acquire(self) -> None:
        # Unlike wait_for on Python 3.10/3.11, wait preserves caller
        # cancellation when it races completion of the slot acquisition.
        acquiring = asyncio.create_task(self._slots.acquire())
        try:
            done, _ = await asyncio.wait((acquiring,), timeout=self.queue_timeout)
            if not done:
                raise EngineError("queue_deadline")
            acquiring.result()
        except BaseException:
            if acquiring.done():
                if not acquiring.cancelled() and acquiring.exception() is None:
                    self._slots.release()
            else:
                acquiring.cancel()
            raise

    @staticmethod
    def _decode(raw: bytes) -> Any:
        try:
            return json.loads(raw.decode("utf-8"), object_pairs_hook=_object, parse_constant=_invalid_constant)
        except (ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_engine_response") from exc

    async def _exchange(
        self, args: list[str], work: str | None, body: bytes = b"",
        *, stdout_limit: int = _LIMIT,
    ) -> tuple[int, bytes, bytes]:
        env = {"LANG": "C", "LC_ALL": "C", "TZ": "UTC"}
        if os.name == "nt" and "SystemRoot" in os.environ:
            env["SystemRoot"] = os.environ["SystemRoot"]
        try:
            proc = await asyncio.create_subprocess_exec(
                self._executable(), *args, stdin=asyncio.subprocess.PIPE,
                stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE,
                cwd=work, env=env, limit=16384,
            )
        except OSError as exc:
            raise EngineError("engine_unavailable") from exc
        assert proc.stdin is not None and proc.stdout is not None and proc.stderr is not None
        total = 0

        async def collect(stream: asyncio.StreamReader, limit: int) -> bytes:
            nonlocal total
            output = bytearray()
            while chunk := await stream.read(16384):
                total += len(chunk)
                if len(output) + len(chunk) > limit or total > _LIMIT + _STDERR:
                    raise EngineError("output_limit")
                output.extend(chunk)
            return bytes(output)

        async def send() -> None:
            try:
                proc.stdin.write(body)
                await proc.stdin.drain()
            except (BrokenPipeError, ConnectionResetError):
                pass
            finally:
                proc.stdin.close()

        tasks = [
            asyncio.create_task(send()),
            asyncio.create_task(collect(proc.stdout, stdout_limit)),
            asyncio.create_task(collect(proc.stderr, _STDERR)),
            asyncio.create_task(proc.wait()),
        ]
        try:
            done, pending = await asyncio.wait(
                tasks, timeout=self.timeout, return_when=asyncio.FIRST_EXCEPTION,
            )
            for task in done:
                task.result()
            if pending:
                raise EngineError("deadline")
        except BaseException:
            await self._reap(proc, tasks)
            raise
        return tasks[3].result(), tasks[1].result(), tasks[2].result()

    @staticmethod
    async def _reap(proc: asyncio.subprocess.Process, tasks: SequenceTasks) -> None:
        if proc.returncode is None:
            try:
                proc.kill()
            except ProcessLookupError:
                pass
        for task in tasks:
            if not task.done():
                task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

        async def drain(stream: asyncio.StreamReader) -> None:
            while await stream.read(16384):
                pass

        await asyncio.gather(drain(proc.stdout), drain(proc.stderr), proc.wait())

    async def compile_text(self, source: str) -> CompiledTextFormula:
        """Compile .loom source and return its contract without running it."""
        return _compiled_text_report(await self._call("compile_text", {"source": _text_source(source)}))

    async def contract_text(self, source: str) -> dict[str, Any]:
        """Inspect authored Loom text without running it or opening a path."""
        return (await self.compile_text(source))["contract"]

    async def run_text(
        self, source: str, inputs: Mapping[str, Any], *, expect_plan: str | None = None,
    ) -> dict[str, Any]:
        """Run authored Loom text as a pure plan, pinning the native compilation."""
        data = _text_run_inputs(inputs, expect_plan)
        compiled = await self.compile_text(source)
        pin = compiled["plan_hash"]
        if expect_plan is not None and expect_plan != pin:
            raise EngineError("invalid_version")
        # Deliver cancellation requested during compilation before the run phase.
        await asyncio.sleep(0)
        return await self.run_pinned(compiled["formula"], data, expect_plan=pin)

    async def render_text(self, formula: Mapping[str, Any]) -> RenderedTextFormula:
        """Restore editable .loom from JSON without evaluating the formula."""
        return _rendered_text_report(await self._call("render_text", self._payload(formula, None)))

    async def measure(self, formula: Mapping[str, Any], inputs: Mapping[str, Any]) -> RunStats:
        """Run a pure local formula and return only its counters."""
        if not isinstance(formula, Mapping) or not isinstance(inputs, Mapping):
            raise EngineError("invalid_input")
        return _measurement_report(await self._call("measure", self._payload(formula, inputs)))

    async def search_atoms(self, *, text: str = "", inputs: Mapping[str, str] | None = None,
                           output: str | None = None, after: str | None = None, limit: int = 32) -> AtomSearchPage:
        """List pure versioned atom contracts without running an atom."""
        query = _atom_search_query(text, inputs, output, after, limit)
        return _atom_search_report(await self._call("atom_search", query), query)

    async def search_formulas(self, pinned_packs: _PinnedPacks, *, text: str = "",
                              inputs: Mapping[str, str] | None = None, outputs: Mapping[str, str] | None = None,
                              after: str | None = None, limit: int = 32) -> HubFormulaPage:
        """Inspect pinned local formula interfaces without running a formula."""
        args, query = _hub_formula_request(pinned_packs, text, inputs, outputs, after, limit)
        return _hub_formula_report(await self._local_command(args), query)

    async def export_formula(self, operation: str, pinned_packs: _PinnedPacks, *, expect_plan: str) -> dict[str, Any]:
        """Export and verify the exact inspected pure operation without running it."""
        args = _hub_export_args(operation, pinned_packs, expect_plan)
        doc = _hub_export_document(await self._local_command(args))
        if (await self.contract(doc))["plan_hash"] != expect_plan:
            raise EngineError("conflict")
        return doc

    async def _local_command(self, args: list[str], *, body: bytes = b"", strict_json: bool = False) -> Any:
        await self._acquire()
        try:
            with tempfile.TemporaryDirectory(prefix="atomloom-inspect-") as work:
                code, stdout, stderr = await self._exchange(args, work, body) if body else await self._exchange(args, work)
        finally:
            self._slots.release()
        if code:
            if strict_json:
                raise _strict_cli_error(stderr)
            self._raise_cli_error(stderr)
        if strict_json:
            try:
                return _decode_strict_json(stdout)
            except (ValueError, UnicodeError, RecursionError):
                raise EngineError("invalid_engine_response") from None
        return self._decode(stdout)

    async def plan_action_sequence(self, spec: BrowserInput) -> dict[str, Any]:
        """Inspect the complete sequence without authorizing any stage."""
        with sequence_files(spec) as run:
            return run.plan(await self._local_command(run.args, strict_json=True))

    async def replay_action_sequence(
        self, spec: BrowserInput, *, replies: BrowserInput, expect_scope: str | None = None,
    ) -> dict[str, Any]:
        """Replay the verified prefix on local replies. No connections or drivers are used."""
        with sequence_files(spec, replies=replies, expect_scope=expect_scope, replay=True) as run:
            plan = run.plan(await self._local_command(run.args, strict_json=True))
            return run.receipt(plan, await self._local_command(run.replay_args(), strict_json=True))

    async def plan_browser(self, formula: BrowserInput, inputs: BrowserInput) -> dict[str, Any]:
        """Resolve browser targets from an immutable snapshot without starting a browser."""
        with browser_files(formula, inputs) as run:
            return run.plan(await self._local_command(run.args, strict_json=True))

    async def replay_browser(
        self, formula: BrowserInput, inputs: BrowserInput, *, replies: BrowserInput, expect_scope: str | None = None,
    ) -> dict[str, Any]:
        """Check a browser plan and replay only the supplied local observations."""
        with browser_files(formula, inputs, replies=replies, expect_scope=expect_scope, replay=True) as run:
            plan = run.plan(await self._local_command(run.args, strict_json=True))
            return run.receipt(plan, await self._local_command(run.replay_args(), strict_json=True))

    async def replay_http_sequence(
        self, formula: HTTPReplayInput, inputs: HTTPReplayInput, *, manifest: HTTPReplayInput, replies: HTTPReplayInput,
    ) -> dict[str, Any]:
        """Replay the permitted GETs using only local response fixtures."""
        with replay_files(formula, inputs, manifest, replies, action=False) as run:
            return run.outputs(await self._local_command(run.args, strict_json=True))

    async def replay_http_action(
        self, formula: HTTPReplayInput, inputs: HTTPReplayInput, *, manifest: HTTPReplayInput, replies: HTTPReplayInput,
        expect_plan: str | None = None,
    ) -> HTTPActionReceipt:
        """Replay a conditional POST offline and check the returned receipt."""
        with replay_files(formula, inputs, manifest, replies, action=True, expect_plan=expect_plan) as run:
            return run.receipt(await self._local_command(run.args, strict_json=True))

    async def check_workspace(self, path: str | os.PathLike[str], *, expect_workspace: str | None = None) -> dict[str, Any]:
        """Check the contract and inputs without running, optionally pinning the exact file bytes."""
        args = ["check-workspace", _local_path(path), *_workspace_pin_args(expect_workspace)]
        return _contract_report(await self._local_command(args))

    async def run_workspace(self, path: str | os.PathLike[str], *, expect_plan: str,
                            expect_workspace: str | None = None) -> dict[str, Any]:
        """Run a pinned pure plan and, if supplied, require the exact workspace bytes."""
        return _workspace_outputs(await self._local_command(_workspace_run_args(path, expect_plan, expect_workspace)))

    async def build_workspace_app_pair(
        self, name: str, first: WorkspaceAppMethod, second: WorkspaceAppMethod,
    ) -> bytes:
        """Export two pinned flat methods without saving, serving or invoking them."""
        from ._workspace_app import WORKSPACE_APP_REPLY_LIMIT
        from ._workspace_app_pair import workspace_app_pair_args
        from ._workspace_app_pair import workspace_app_pair_response
        from ._formula_replay import replay_formula_error

        args = workspace_app_pair_args(name, first, second)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=WORKSPACE_APP_REPLY_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return workspace_app_pair_response(*reply, name, first, second)

    async def build_workspace_app(
        self, path: str | os.PathLike[str], *, expect_workspace: str, expect_plan: str,
        output: str, bundle: bool = False,
    ) -> bytes:
        """Build exact one-route local API manifest bytes; do not save or deploy them."""
        from ._workspace_app import WORKSPACE_APP_REPLY_LIMIT, workspace_app_args
        from ._workspace_app import workspace_app_response
        from ._formula_replay import replay_formula_error

        args = workspace_app_args(path, expect_workspace, expect_plan, output, bundle)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=WORKSPACE_APP_REPLY_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return workspace_app_response(*reply, output, bundle)

    async def build_next_workspace(
        self, path: str | os.PathLike[str], *, result: str | os.PathLike[str],
        expect_workspace: str, expect_plan: str, expect_result: str, output: str, input: str,
    ) -> bytes:
        """Return exact private Workspace bytes; never save or run the formula."""
        from ._workspace_next import WORKSPACE_REPLY_LIMIT, workspace_next_args, workspace_next_response

        args = workspace_next_args(path, result, expect_workspace, expect_plan, expect_result, output, input)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=WORKSPACE_REPLY_LIMIT)
        except EngineError as exc:
            failure = EngineError(exc.code)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return workspace_next_response(*reply)

    async def run_pinned_worker_job(
        self,
        job: bytes,
        *,
        expected_job: str,
        expected_sha256: str,
        expect_plan: str,
    ) -> PinnedWorkerJobReceipt:
        """Run one owner-pinned pure job in a local transient worker, without retry."""
        args = _pinned_worker_job_args(job, expected_job, expected_sha256, expect_plan)
        try:
            report = await self._local_command(args, body=job, strict_json=True)
        except EngineError as exc:
            raise _pinned_worker_job_error(exc) from None
        return _pinned_worker_job_receipt(report, expected_job, expected_sha256, expect_plan)

    async def queue_check_job(self, job_file: str | os.PathLike[str]) -> QueueCheckedJobIdentity:
        """Check one local worker job and return only its two exact identities; do not submit."""
        from ._queue_control import queue_check_job_args, queue_checked_job_identity, queue_control_error

        args = queue_check_job_args(job_file)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_checked_job_identity(reply)

    async def queue_match_job(
        self, directory: str | os.PathLike[str], job: str, *, expect_plan: str, expect_task: str,
    ) -> QueueJobIdentityMatch:
        """Read status and attempt only if the existing job matches both supplied pins."""
        from ._queue_control import queue_control_error, queue_job_identity_match, queue_match_job_args

        args = queue_match_job_args(directory, job, expect_plan, expect_task)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_job_identity_match(reply)

    async def queue_submit_with_identity(
        self, directory: str | os.PathLike[str], job_file: str | os.PathLike[str],
    ) -> QueueSubmissionIdentity:
        """Submit once to the owner-local queue and return the detached identity."""
        from ._queue_control import queue_control_error, queue_submission_identity, queue_submit_identity_args

        args = queue_submit_identity_args(directory, job_file)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_submission_identity(reply)

    async def queue_cancel_before_claim(
        self, directory: str | os.PathLike[str], submission: QueueSubmissionIdentity, *, attempt: int,
    ) -> QueueCancellationReceipt:
        """Cancel only a queued/retrying exact task, never a running worker."""
        from ._queue_control import queue_cancel_before_claim_args, queue_cancellation_receipt, queue_control_error

        args = queue_cancel_before_claim_args(directory, submission, attempt)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_cancellation_receipt(reply, submission.job, attempt)

    async def queue_result_pinned(
        self, directory: str | os.PathLike[str], job: str, *, expect_plan: str, expect_task: str,
    ) -> QueuePinnedResult:
        """Read one matched committed result; never start, retry or modify a job."""
        from ._formula_replay import replay_formula_error
        from ._queue_pinned_result import queue_pinned_result, queue_pinned_result_args

        args = queue_pinned_result_args(directory, job, expect_plan, expect_task)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return queue_pinned_result(reply, job)

    async def queue_job_status(self, directory: str | os.PathLike[str], job: str,
                               *, as_of: str | None = None) -> QueueJobStatus:
        """Read payload-free progress for one known job; never claim or advance it."""
        args = _queue_job_status_args(directory, job, as_of)
        try:
            response = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise _queue_job_status_error(exc) from None
        return _queue_job_status_report(response, as_of)

    async def queue_status_at(self, directory: str | os.PathLike[str], *, at: str) -> TimedQueueStatus:
        """Classify current leases at an explicit RFC3339 instant without mutating the queue."""
        return _timed_queue_status_report(await self._local_command(_queue_status_at_args(directory, at)), at)

    async def import_arazzo(self, workflow, openapi, mapping, *, source_alias: str, workflow_id: str):
        """Compile the local Arazzo subset for review, without fetching or running."""
        from ._arazzo import import_args, import_report

        args = import_args(workflow, openapi, mapping, source_alias, workflow_id)
        return import_report(await self._local_command(args, strict_json=True), workflow_id)

    async def import_arazzo_workspace(
        self, workflow, openapi, mapping, *, source_alias: str, workflow_id: str, expect_plan: str, sample,
    ):
        """Return a checked editable workspace, without writing or executing it."""
        from ._arazzo import workspace_args, workspace_report

        args = workspace_args(workflow, openapi, mapping, source_alias, workflow_id, expect_plan, sample)
        return workspace_report(await self._local_command(args, strict_json=True), workflow_id)

    async def export_app_openapi(
        self, manifest: str | os.PathLike[str], lock: str | os.PathLike[str], *,
        expect_lock: str, operation_ids: bool = False, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Return exact OpenAPI JSON for an independently pinned local app lock."""
        from ._app_openapi import OPENAPI_REPLY_LIMIT, openapi_args, openapi_artifact

        args = openapi_args(manifest, lock, expect_lock, operation_ids, pinned_packs)
        raw = await self._pinned_app_lock_call(args, OPENAPI_REPLY_LIMIT)
        return openapi_artifact(raw, operation_ids)

    async def build_app_lock(
        self, manifest: str | os.PathLike[str], *, expect_manifest: str, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Compile a pre-pinned local manifest and return exact lock bytes without serving it."""
        from ._pinned_app_lock import APP_LOCK_LIMIT, app_lock_artifact, build_app_lock_args

        args, pins = build_app_lock_args(manifest, expect_manifest, pinned_packs)
        raw = await self._pinned_app_lock_call(args, APP_LOCK_LIMIT)
        return app_lock_artifact(raw, expect_manifest, pins)

    async def verify_pinned_app_lock(
        self, manifest: str | os.PathLike[str], lock: str | os.PathLike[str], *,
        expect_manifest: str, expect_lock: str, pinned_packs: _PinnedPacks = (),
    ) -> AppLockVerification:
        """Compare independently pinned local files without dispatching any route."""
        from ._pinned_app_lock import _COMPARISON_LIMIT, app_lock_comparison, verify_app_lock_args

        args = verify_app_lock_args(manifest, lock, expect_manifest, expect_lock, pinned_packs)
        raw = await self._pinned_app_lock_call(args, _COMPARISON_LIMIT)
        return app_lock_comparison(raw)

    async def _pinned_app_lock_call(self, args: list[str], limit: int) -> bytes:
        from ._formula_replay import replay_formula_error
        from ._pinned_app_lock import app_lock_stdout

        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=limit)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return app_lock_stdout(*reply)

    async def app_contract(self, manifest: str | os.PathLike[str], *, lock: str | os.PathLike[str] | None = None,
                           pinned_packs: _PinnedPacks = ()) -> AppContract:
        """Read a local compiled HTTP contract without serving or dispatching."""
        args = _app_contract_args(manifest, lock, pinned_packs)
        return _app_contract_report(await self._local_command(args, strict_json=True))

    async def compare_app_contracts(
        self, baseline: LockedAppRevision, candidate: LockedAppRevision,
    ) -> AppContractComparison:
        """Compare two independently locked pure apps without invoking their routes."""
        args = _app_contract_compare_args(baseline, candidate)
        try:
            report = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise _app_contract_compare_error(exc) from None
        return _app_contract_compare_report(report, args[4], args[8])

    async def export_app_route_workspace(
        self, manifest: str | os.PathLike[str], target: str, sample: bytes, *,
        lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Compile one reviewed JSON POST route into exact private Workspace bytes."""
        from ._app_route_workspace import DRAFT_WORKSPACE_LIMIT, route_workspace_args, route_workspace_artifact

        args = route_workspace_args(manifest, target, sample, lock, lock_sha256, expect_plan, pinned_packs)
        from ._formula_replay import replay_formula_error
        from ._pinned_app_lock import app_lock_stdout

        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, sample, stdout_limit=DRAFT_WORKSPACE_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return route_workspace_artifact(app_lock_stdout(*reply), sample)

    async def app_check_request(
        self, manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
        *, lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
    ) -> AppRequestAdmission:
        """Check input guards for an exact locked POST route without executing it."""
        from ._app_check_request import app_check_request_args, app_request_admission
        from ._formula_replay import replay_formula_error

        args, body = app_check_request_args(manifest, method, target, inputs, lock,
                                            lock_sha256, expect_plan, pinned_packs)
        failure = None
        try:
            reply = await self._local_command(args, body=body, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return app_request_admission(reply, target, expect_plan)

    async def app_invoke(
        self, manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
        *, lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
        reviewed_route: AppRouteContract | None = None,
    ) -> dict[str, _JSONValue]:
        """Invoke one pinned pure route; optionally recheck a reviewed closed-object body."""
        args, body = _app_invoke_request(manifest, method, target, inputs, lock, lock_sha256, expect_plan, pinned_packs)
        guard = _checked_app_reviewed_route(reviewed_route, method, target, expect_plan)
        result = await self._local_command(args, body=body, strict_json=True)
        return _app_invoke_outputs(result, guard)

    async def compare_hub_pack_operation(
        self, operation: str, cases: str | os.PathLike[str], *,
        expect_cases: str, baseline: HubPackRevision, candidate: HubPackRevision,
    ) -> HubPackOperationComparison:
        """Compare one exact operation on pinned local cases; never install either pack."""
        from ._formula_replay import replay_formula_error
        from ._hub_operation_compare import hub_operation_compare_args, hub_operation_comparison

        args, bindings = hub_operation_compare_args(operation, cases, expect_cases, baseline, candidate)
        failure = None
        try:
            row = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return hub_operation_comparison(row, bindings)

    async def compare_hub_pack_reviews(
        self, baseline_path: str | os.PathLike[str], candidate_path: str | os.PathLike[str],
        *, expect_baseline: str, expect_candidate: str,
    ) -> HubPackReviewComparison:
        """Compare exact pinned local Hub receipts without running or installing packs."""
        from ._formula_replay import replay_formula_error
        from ._hub_review_compare import hub_review_compare_args, hub_review_comparison

        args = hub_review_compare_args(baseline_path, candidate_path, expect_baseline, expect_candidate)
        failure = None
        try:
            row = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return hub_review_comparison(row, expect_baseline, expect_candidate)

    async def select_budgeted_scored_experiment(self, spec, validation, *, scorer, candidates, artifact) -> BudgetedExperimentSelection:
        """Select on validation only; retain the emitted artifact pin independently."""
        from ._budgeted_scored_experiment import _LIMIT, selection_args, selection_report, response_bytes
        args, pins = selection_args(spec, validation, scorer, candidates, artifact)
        await self._acquire()
        failure = None
        try:
            reply = await self._exchange(args, None, stdout_limit=_LIMIT)
        except EngineError as exc:
            failure = EngineError(exc.code)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return selection_report(response_bytes(*reply), pins)

    async def verify_budgeted_scored_experiment(self, artifact, holdout, *, expect_artifact: str) -> BudgetedExperimentEvaluation:
        """Verify the already frozen winner; never select a replacement."""
        from ._budgeted_scored_experiment import _LIMIT, evaluation_args, evaluation_report, response_bytes
        args = evaluation_args(artifact, holdout, expect_artifact)
        await self._acquire()
        failure = None
        try:
            reply = await self._exchange(args, None, stdout_limit=_LIMIT)
        except EngineError as exc:
            failure = EngineError(exc.code)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return evaluation_report(response_bytes(*reply), expect_artifact)

    async def verify_scored_holdout_groups(
        self, artifact: str | os.PathLike[str], holdout: str | os.PathLike[str], *, expect_artifact: str,
    ) -> ScoredHoldoutGroupsReport:
        """Verify only the exact artifact's frozen winner on its pinned holdout groups."""
        from ._formula_replay import replay_formula_error
        from ._scored_holdout_groups import scored_holdout_groups_args, scored_holdout_groups_report

        args = scored_holdout_groups_args(artifact, holdout, expect_artifact)
        failure = None
        try:
            row = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return scored_holdout_groups_report(row, expect_artifact)

    async def verify_case_materialization(
        self, materializer: str | os.PathLike[str], inputs: str | os.PathLike[str],
        cases: str | os.PathLike[str], *, expect_plan: str, expect_inputs: str, expect_cases: str,
    ) -> CaseMaterializationReceipt:
        """Reproduce a pinned local case suite in one pure run; return only its count."""
        from ._case_materialization import materialization_args, materialization_receipt
        from ._formula_replay import replay_formula_error

        args = materialization_args(materializer, inputs, cases, expect_plan, expect_inputs, expect_cases)
        failure = None
        try:
            row = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return materialization_receipt(row)

    async def replay_formula(
        self, contract: str | os.PathLike[str], formula: str | os.PathLike[str],
        cases: str | os.PathLike[str], *, expect_plan: str, expect_cases: str,
    ) -> FormulaReplayReport:
        """Replay one reviewed pure formula on pinned local cases; return redacted metadata."""
        from ._formula_replay import replay_formula_args, replay_formula_error, replay_formula_report

        args = replay_formula_args(contract, formula, cases, expect_plan, expect_cases)
        failure = None
        try:
            row = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        if failure is not None:
            raise failure
        return replay_formula_report(row, expect_plan, expect_cases)

    async def compare_app_request_admission(
        self, suite: str | os.PathLike[str], path: str, *,
        baseline_manifest: str | os.PathLike[str], baseline_lock: str | os.PathLike[str],
        candidate_manifest: str | os.PathLike[str], candidate_lock: str | os.PathLike[str],
        expect_baseline_lock: str, expect_candidate_lock: str, expect_baseline_plan: str,
        expect_candidate_plan: str, expect_suite: str,
    ) -> AppAdmissionReport:
        """Compare pinned request admission for one pure JSON POST route; never dispatch it."""
        from ._app_admission import REPLY_LIMIT, admission_args, admission_response

        pins = (expect_baseline_lock, expect_candidate_lock, expect_baseline_plan,
                expect_candidate_plan, expect_suite)
        args = admission_args((suite, baseline_manifest, baseline_lock, candidate_manifest,
                               candidate_lock), path, pins)
        await self._acquire()
        failure = None
        try:
            reply = await self._exchange(args, None, stdout_limit=REPLY_LIMIT)
        except EngineError as exc:
            failure = EngineError(exc.code)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return admission_response(*reply, path, pins)

    async def compare_drafts_split(
        self, contract: str | os.PathLike[str], incumbent: str | os.PathLike[str],
        candidate: str | os.PathLike[str], regression: str | os.PathLike[str],
        fresh: str | os.PathLike[str], *, expect_incumbent: str, expect_candidate: str,
        expect_contract: str, expect_regression: str, expect_fresh: str,
    ) -> DraftSplitReport:
        """Compare both pinned pure plans on separately pinned oracle suites."""
        from ._draft_split import SPLIT_REPLY_LIMIT, draft_split_args, draft_split_response

        args = draft_split_args((contract, incumbent, candidate, regression, fresh),
                                (expect_incumbent, expect_candidate, expect_contract, expect_regression, expect_fresh))
        await self._acquire()
        failure = None
        try:
            reply = await self._exchange(args, None, stdout_limit=SPLIT_REPLY_LIMIT)
        except EngineError as exc:
            failure = EngineError(exc.code)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return draft_split_response(*reply, expect_incumbent, expect_candidate)

    async def draft_workspace(
        self, formula: str | os.PathLike[str], inputs: str | os.PathLike[str], *,
        expect_file: str, expect_plan: str, expect_inputs: str,
    ) -> bytes:
        """Check a pinned pure formula and explicit sample, then return exact Workspace bytes."""
        from ._draft_workspace import DRAFT_WORKSPACE_LIMIT, draft_workspace_args, draft_workspace_response
        from ._formula_replay import replay_formula_error

        args = draft_workspace_args(formula, inputs, expect_file, expect_plan, expect_inputs)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=DRAFT_WORKSPACE_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return draft_workspace_response(*reply, expect_file, expect_inputs)

    async def reference_draft_workspace(
        self, artifact: str | os.PathLike[str], fresh: str | os.PathLike[str],
        sample: str | os.PathLike[str], *, expect_artifact: str, expect_fresh: str,
        expect_sample: str, expect_plan: str,
    ) -> bytes:
        """Verify pinned fresh pure cases, then return exact editable Workspace bytes."""
        from ._reference_draft_workspace import (
            DRAFT_WORKSPACE_LIMIT, reference_workspace_args, reference_workspace_response,
        )
        from ._formula_replay import replay_formula_error

        args = reference_workspace_args(artifact, fresh, sample, expect_artifact, expect_fresh,
                                        expect_sample, expect_plan)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=DRAFT_WORKSPACE_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return reference_workspace_response(*reply, expect_sample)

    async def literal_chain_candidates(
        self, goal: str | os.PathLike[str], *, expect_goal: str,
        expect_catalog: str | None = None,
    ) -> LiteralCandidateReport:
        """Compile a bounded unscored literal chain family, never execute it."""
        from ._literal_candidates import LITERAL_REPLY_LIMIT, literal_candidate_args, literal_candidate_response

        args, request = literal_candidate_args("chain", goal, expect_goal, expect_catalog)
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=LITERAL_REPLY_LIMIT)
        finally:
            self._slots.release()
        return literal_candidate_response(*reply, "chain", request, expect_goal, expect_catalog)

    async def literal_expression_candidates(
        self, goal: str | os.PathLike[str], *, expect_goal: str,
        expect_catalog: str | None = None,
    ) -> LiteralCandidateReport:
        """Compile a bounded unscored literal expression family, never execute it."""
        from ._literal_candidates import LITERAL_REPLY_LIMIT, literal_candidate_args, literal_candidate_response

        args, request = literal_candidate_args("expression", goal, expect_goal, expect_catalog)
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=LITERAL_REPLY_LIMIT)
        finally:
            self._slots.release()
        return literal_candidate_response(*reply, "expression", request, expect_goal, expect_catalog)

    async def draft_int_literal_grid(
        self, request: str | os.PathLike[str], incumbent: str | os.PathLike[str],
        report: str | os.PathLike[str], *, expect_request: str, expect_file: str,
        expect_report: str, expect_incumbent: str, first: int, second: int,
    ) -> IntLiteralGridDraft:
        """Compile one reviewed grid tuple; return exact detached JSON without running cases."""
        from ._formula_replay import replay_formula_error
        from ._int_literal_grid_draft import GRID_DRAFT_REPLY_LIMIT, grid_draft_args, grid_draft_response

        args = grid_draft_args(
            request, incumbent, report, expect_request, expect_file, expect_report, expect_incumbent,
            first, second,
        )
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=GRID_DRAFT_REPLY_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return grid_draft_response(*reply, expect_incumbent, (first, second))

    async def audit_int_literal_grid(
        self, request: str | os.PathLike[str], incumbent: str | os.PathLike[str], *,
        expect_request: str, expect_file: str, expect_incumbent: str,
    ) -> IntLiteralGridReport:
        """Evaluate a pinned pure calibration grid; return only scores and plan identities."""

        from ._int_literal_grid import GRID_REPLY_LIMIT, int_literal_grid_args, int_literal_grid_response

        args = int_literal_grid_args(request, incumbent, expect_request, expect_file, expect_incumbent)
        from ._formula_replay import replay_formula_error

        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=GRID_REPLY_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return int_literal_grid_response(*reply, expect_incumbent)

    async def audit_draft_relations(
        self, contract: str | os.PathLike[str], policy: str | os.PathLike[str],
        roster: str | os.PathLike[str], blind: str | os.PathLike[str], *,
        expect_policy: str, expect_roster: str, expect_blind: str,
    ) -> DraftRelationReport:
        """Run the fixed pure blind relation audit and return only ordinal metadata."""
        from ._draft_relations import DRAFT_RELATIONS_REPLY_LIMIT, draft_relation_args

        args = draft_relation_args(contract, policy, roster, blind, expect_policy, expect_roster, expect_blind)
        from ._draft_relations import draft_relation_response
        from ._formula_replay import replay_formula_error

        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=DRAFT_RELATIONS_REPLY_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return draft_relation_response(*reply)

    async def audit_validation_behavior(
        self, contract: str | os.PathLike[str], cases: str | os.PathLike[str],
        candidates: Sequence[ValidationBehaviorCandidate], *, expect_cases: str,
    ) -> ValidationBehaviorReport:
        """Compare a fixed pure shortlist on pinned validation cases; return metadata only."""
        from ._formula_replay import replay_formula_error
        from ._validation_behavior import validation_behavior_args, validation_behavior_report

        args, pins = validation_behavior_args(contract, cases, candidates, expect_cases)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        if failure is not None:
            raise failure
        return validation_behavior_report(reply, pins)

    async def review_draft_families(
        self,
        contract: str | os.PathLike[str],
        cases: str | os.PathLike[str],
        candidates: Sequence[FamilyReviewCandidate],
    ) -> FamilyReviewReport:
        """Review a fixed, independently pinned pure shortlist on local family folds."""
        from ._family_review import family_review_args, family_review_error, family_review_report

        args, pins = family_review_args(contract, cases, candidates)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise family_review_error(exc) from None
        return family_review_report(reply, pins)

    async def draft_cache_pair(
        self, source: str, *, source_sha256: str, plan_sha256: str, first: str, second: str,
    ) -> CachePairDraftReport:
        """Compile a review-only CACHE draft from exact portable JSON text."""
        from ._cache_pair_draft import (
            CACHE_PAIR_REPLY_LIMIT, cache_pair_args, cache_pair_error, cache_pair_report,
        )

        args, body = cache_pair_args(source, source_sha256, plan_sha256, first, second)
        failure = None
        await self._acquire()
        try:
            code, stdout, stderr = await self._exchange(args, None, body, stdout_limit=CACHE_PAIR_REPLY_LIMIT)
            if code:
                self._raise_cli_error(stderr)
            reply = _decode_strict_json(stdout)
        except EngineError as exc:
            failure = cache_pair_error(exc)
        except (ValueError, UnicodeError, RecursionError):
            failure = EngineError("invalid_engine_response")
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return cache_pair_report(reply, source_sha256, plan_sha256, first, second)

    async def import_definition_draft(
        self, bundle: str | os.PathLike[str], definition: str | os.PathLike[str], *,
        profile: Literal["v1", "v2"], expect_bundle: str, expect_entry_plan: str,
        expect_source: str, expect_definition_plan: str, operation: str,
    ) -> ImportedDefinitionDraft:
        """Prepare a pinned source-only definition import without installing it."""
        from ._definition_draft import DEFINITION_REPLY_LIMIT, definition_recheck_error
        from ._definition_import import (
            definition_import_args, definition_import_sources, imported_root_document,
            verify_definition_import_prefix,
        )

        pins = (expect_bundle, expect_entry_plan, expect_source, expect_definition_plan, operation)
        args = definition_import_args(bundle, definition, profile, *pins)
        from ._definition_import import definition_import_response

        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=DEFINITION_REPLY_LIMIT)
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        draft = definition_import_response(*reply, *pins)
        target, source = definition_import_sources(args)
        verify_definition_import_prefix(draft, profile, target, source)
        failure = None
        try:
            before = await self.compile_text(target)
            incoming = await self.compile_text(source)
            combined = await self.compile_text(draft.formula)
            named = imported_root_document(draft, profile, before, incoming, combined)
            named_contract = await self.contract(named)
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        if named_contract["plan_hash"] != expect_definition_plan:
            raise EngineError("invalid_engine_response")
        return draft

    async def definition_contract(
        self, bundle: str | os.PathLike[str], *, expect_bundle: str, expect_entry_plan: str, operation: str,
    ) -> NamedDefinitionContract:
        """Inspect one exact named definition without running or returning its source."""
        from ._definition_contract import DEFINITION_CONTRACT_LIMIT, definition_contract_args
        from ._definition_contract import definition_contract_response
        from ._formula_replay import replay_formula_error

        pins = (expect_bundle, expect_entry_plan, operation)
        args = definition_contract_args(bundle, *pins)
        failure = None
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=DEFINITION_CONTRACT_LIMIT)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        return definition_contract_response(*reply, *pins)

    async def derive_definition_draft(
        self, source: str | os.PathLike[str], *, expect_source: str, expect_entry_plan: str,
        operation: str, expect_definition_plan: str,
    ) -> DefinitionDraft:
        """Detach one named definition and recompile it without executing or saving."""
        from ._definition_draft import (
            DEFINITION_REPLY_LIMIT, definition_draft_args, definition_recheck_error, recheck_definition_plan,
        )
        from ._definition_draft import definition_draft_response

        binding = (expect_source, expect_entry_plan, operation, expect_definition_plan)
        args = definition_draft_args(source, *binding)
        await self._acquire()
        failure = None
        try:
            reply = await self._exchange(args, None, stdout_limit=DEFINITION_REPLY_LIMIT)
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        finally:
            self._slots.release()
        if failure is not None:
            raise failure
        draft = definition_draft_response(*reply, *binding)
        failure = None
        try:
            plan = (await self.compile_text(draft.formula))["plan_hash"]
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return recheck_definition_plan(draft, plan)

    async def derive_output_draft(
        self, source: str | os.PathLike[str], *, source_sha256: str, plan_sha256: str,
        output: str, name: str,
    ) -> OutputDraft:
        """Derive one reviewed editable output without running or writing it."""
        from ._output_draft import output_draft_args, output_draft_error, output_draft_report

        args = output_draft_args(source, source_sha256, plan_sha256, output, name)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = output_draft_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return output_draft_report(reply, source_sha256, plan_sha256, output, name)

    async def tune_int_literal(self, request, incumbent, *, incumbent_sha256: str, incumbent_plan_sha256: str):
        """Return a reviewed literal draft and exact receipt bytes without writing files."""
        from ._tuning import tuning_args, tuning_report

        args = tuning_args(request, incumbent, incumbent_sha256, incumbent_plan_sha256)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        return tuning_report(reply, incumbent_sha256, incumbent_plan_sha256)

    async def verify_int_literal_tuning(self, receipt, incumbent, candidate, regression, fresh, *, receipt_sha256: str):
        """Verify a pinned tuning receipt with distinct local suites; return aggregates only."""
        from ._tuning import verified_tuning_report, verify_tuning_args

        args = verify_tuning_args(receipt, incumbent, candidate, regression, fresh, receipt_sha256)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        return verified_tuning_report(reply)

    async def local_features(self) -> LocalFeatures:
        """Return the local binary's compiled-in feature report."""
        return _local_features_report(await self._local_command(["local-features"]))

    async def watch_status(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                   every_seconds: int, expect_plan: str, initial: str | os.PathLike[str] | None = None,
                   config: str | os.PathLike[str] | None = None) -> WatchRecord:
        """Read a pinned local schedule checkpoint without advancing it."""
        args = _watch_args("--status", store, formula, every_seconds, expect_plan, initial, config)
        return _watch_record(await self._local_command(args), every_seconds)

    async def watch_inspect(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                      every_seconds: int, expect_plan: str, as_of_unix: int,
                      initial: str | os.PathLike[str] | None = None,
                      config: str | os.PathLike[str] | None = None) -> WatchScheduleProjection:
        """Project the current committed snapshot without running or opening a writer."""
        args = _watch_inspect_args(store, formula, every_seconds, expect_plan, as_of_unix, initial, config)
        try:
            value = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise _watch_inspect_error(exc) from None
        return _watch_inspect_report(value, every_seconds, as_of_unix)

    async def watch_result(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                           every_seconds: int, expect_plan: str, expect_slot: int, expect_tick: int,
                           initial: str | os.PathLike[str] | None = None,
                           config: str | os.PathLike[str] | None = None) -> WatchResult:
        """Read only the current committed successful result for the exact slot and tick."""
        from ._watch_result import watch_result_args, watch_result_error, watch_result_report

        args = watch_result_args(store, formula, every_seconds, expect_plan, expect_slot, expect_tick,
                                 initial, config)
        failure = None
        try:
            value = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = watch_result_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return watch_result_report(value, expect_slot, expect_tick)

    async def watch_tick(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                   every_seconds: int, expect_plan: str, initial: str | os.PathLike[str] | None = None,
                   config: str | os.PathLike[str] | None = None) -> WatchTick:
        """Explicitly run at most one due slot of a pinned pure local schedule."""
        args = _watch_args("--once", store, formula, every_seconds, expect_plan, initial, config)
        return _watch_tick_report(await self._local_command(args), every_seconds)

    async def watch_tick_enqueue_worker(
        self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
        every_seconds: int, expect_plan: str, worker_document: str | os.PathLike[str],
        expect_worker_plan: str, worker_attempts: int,
        initial: str | os.PathLike[str] | None = None, config: str | os.PathLike[str] | None = None,
    ) -> WatchQueuedTick:
        """Explicitly commit at most one due pure slot and its local Worker admission."""
        from ._watch_queued import watch_queued_args, watch_queued_error, watch_queued_report

        args = watch_queued_args(store, formula, every_seconds, expect_plan, worker_document,
                                 expect_worker_plan, worker_attempts, initial, config)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise watch_queued_error(exc) from None
        return watch_queued_report(reply, every_seconds, expect_worker_plan)

    async def watch_worker_service_status(
        self, store: str | os.PathLike[str], package: str | os.PathLike[str], *,
        expect_package: str,
    ) -> WorkerServiceSnapshot:
        """Read one explicitly pinned committed local snapshot without starting or changing the service."""
        from ._worker_service_snapshot import REPLY_LIMIT, snapshot_args, snapshot_response

        args = snapshot_args(store, package, expect_package)
        await self._acquire()
        try:
            reply = await self._exchange(args, None, stdout_limit=REPLY_LIMIT)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        finally:
            self._slots.release()
        return snapshot_response(*reply, expect_package)

    async def watch_worker_service(
        self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
        every_seconds: int, initial: str | os.PathLike[str], config: str | os.PathLike[str],
        expect_plan: str, worker_document: str | os.PathLike[str], expect_worker_plan: str,
        worker_attempts: int, node: str, max_slots: int, wall_timeout_seconds: float,
    ) -> WatchWorkerServiceReport:
        """Run one explicit bounded native service; cancellation waits for cleanup."""
        from ._watch_worker_service import service_args, run_service_async

        args, timeout = service_args(store, formula, every_seconds, initial, config,
                                     expect_plan, worker_document, expect_worker_plan,
                                     worker_attempts, node, max_slots, wall_timeout_seconds)
        await self._acquire()
        try:
            return await run_service_async(self._executable(), args, timeout, max_slots)
        finally:
            self._slots.release()

    async def event_arm(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                        *, source: str, kind: str, not_before: str, deadline: str, expect_plan: str) -> EventStatus:
        """Stage one exact pure formula locally; no listener or background work."""
        args = _local_run_plan_args("event-arm", store, run_id, formula, expect_plan)
        args += _event_arm_options(source, kind, not_before, deadline)
        return _event_step_report(await self._local_command(args, strict_json=True), run_id, expect_plan)

    async def event_signal(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                           event: str | os.PathLike[str], *, revision: int, expect_plan: str) -> EventSignalStatus:
        """Submit a trusted envelope; producer authentication remains with the caller."""
        args = _local_run_plan_args("event-signal", store, run_id, formula, expect_plan)
        args += [*_event_revision(revision), "--event", _local_path(event)]
        result = _event_step_report(await self._local_command(args, strict_json=True), run_id, expect_plan, signal=True)
        return cast(EventSignalStatus, result)

    async def event_tick(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                         *, revision: int, expect_plan: str) -> EventStatus:
        """Explicitly advance a pinned local run by its current revision."""
        args = _local_run_plan_args("event-tick", store, run_id, formula, expect_plan)
        args += _event_revision(revision)
        return _event_step_report(await self._local_command(args, strict_json=True), run_id, expect_plan)

    async def event_cancel(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                           *, revision: int, expect_plan: str) -> EventStatus:
        """Cancel a waiting or queued pure run; use event_status if the reply is lost."""
        args = _event_cancel_args(store, run_id, formula, revision, expect_plan)
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise _event_cancel_error(exc) from None
        return _event_cancel_report(reply, run_id, expect_plan, revision)

    async def event_status(self, store: str | os.PathLike[str], run_id: str, *,
                           at: str | None = None) -> EventStatus:
        """Read state or a projected gate phase without signaling or ticking."""
        args = _local_run_args("event-status", store, run_id, at)
        return _event_read_report(await self._local_command(args, strict_json=True), run_id, at)

    async def event_result(self, store: str | os.PathLike[str], run_id: str) -> dict[str, Any]:
        """Read only an existing successful result."""
        args = _local_run_args("event-result", store, run_id)
        return _event_result_report(await self._local_command(args, strict_json=True))

    async def _checkpoint_call(self, args: list[str]) -> Any:
        try:
            return await self._local_command(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None

    async def checkpoint_start(
        self,
        store: str | os.PathLike[str],
        id: str,
        formula: str | os.PathLike[str],
        input_path: str | os.PathLike[str],
        *,
        expect_plan: str,
        steps: int,
        bytes: int,
        retries: int,
        timeout_ms: int,
        workers: int | None = None,
    ) -> CheckpointStatus:
        """Save typed input and fixed budgets. Omit workers for the CLI default of one."""
        args = _checkpoint_start_args(
            store, id, formula, input_path, expect_plan, steps, bytes, retries, timeout_ms, workers,
        )
        return _checkpoint_status_report(await self._checkpoint_call(args), id, expect_plan, 1)

    async def checkpoint_advance(
        self,
        store: str | os.PathLike[str],
        id: str,
        formula: str | os.PathLike[str],
        *,
        expect_plan: str,
        revision: int,
    ) -> CheckpointStatus:
        """Advance exactly one eligible top-level boundary under the persisted policy."""
        args = _checkpoint_advance_args(store, id, formula, expect_plan, revision)
        return _checkpoint_status_report(await self._checkpoint_call(args), id, expect_plan, revision + 1)

    async def prefix_capabilities(self) -> PrefixCapabilities:
        """Inspect the separate local pure-prefix profile without a store."""
        from . import _prefix

        _prefix.supported()
        try:
            reply = await self._local_command(["invoke-prefix", "--capabilities"], strict_json=True)
        except EngineError as exc:
            raise _prefix.error_reply(exc, capabilities=True) from None
        return _prefix.capability_report(reply)

    async def _prefix_call(self, store, id, formula, *, expect_plan, revision, op, inputs=None,
                           request_id=None) -> PrefixReply:
        from . import _prefix

        args, body, correlation = _prefix.request(store, id, expect_plan, revision, op, formula, inputs, request_id)
        try:
            reply = await self._local_command(args, body=body, strict_json=True)
        except EngineError as exc:
            raise _prefix.error_reply(exc) from None
        return _prefix.response(reply, id, expect_plan, revision, correlation)

    async def prefix_start(
        self, store: str | os.PathLike[str], id: str, formula: Mapping[str, Any], inputs: Mapping[str, Any],
        *, expect_plan: str, request_id: str | None = None,
    ) -> PrefixReply:
        """Freeze the supplied pure JSON plan and inputs without executing it."""
        return await self._prefix_call(store, id, formula, expect_plan=expect_plan, revision=0,
                                       op="start", inputs=inputs, request_id=request_id)

    async def prefix_resume(
        self, store: str | os.PathLike[str], id: str, formula: Mapping[str, Any],
        *, expect_plan: str, revision: int, request_id: str | None = None,
    ) -> PrefixReply:
        """Advance one committed boundary. After interruption, inspect status rather than retrying."""
        return await self._prefix_call(store, id, formula, expect_plan=expect_plan, revision=revision,
                                       op="resume", request_id=request_id)

    async def run_prefix(
        self, store: str | os.PathLike[str], id: str, formula: Mapping[str, Any],
        inputs: Mapping[str, Any] | None = None, *, expect_plan: str, revision: int,
        max_advances: int = 128, timeout: float = 30,
    ) -> PrefixRun:
        """Start at revision zero or continue an exact stored revision until done or paused.

        Supply inputs only at revision zero. The timeout covers the whole visit,
        including queueing. No failed or interrupted operation is retried.
        """
        from . import _prefix

        return await _prefix.run(self, store, id, formula, inputs, expect_plan, revision, max_advances, timeout)

    async def checkpoint_status(self, store: str | os.PathLike[str], id: str) -> CheckpointStatus:
        """Read an existing owner-local checkpoint without opening a writer."""
        args = _local_run_args("checkpoint-status", store, id)
        return _checkpoint_status_report(await self._checkpoint_call(args), id)

    async def checkpoint_result(self, store: str | os.PathLike[str], id: str) -> dict[str, _JSONValue]:
        """Read committed final outputs without executing the plan."""
        args = _local_run_args("checkpoint-result", store, id)
        return _checkpoint_result_report(await self._checkpoint_call(args))


    async def checkpoint_result_pinned(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_revision: int,
    ) -> CheckpointPinnedResult:
        """Read one final snapshot; the trusted store choice is not bound by these selectors."""
        from ._checkpoint_pinned_result import checkpoint_pinned_result, checkpoint_pinned_result_args
        from ._formula_replay import replay_formula_error

        args = checkpoint_pinned_result_args(store, id, expect_plan, expect_revision)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_pinned_result(reply, id, expect_plan, expect_revision)

    async def checkpoint_task_status(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_task: str,
    ) -> CheckpointTaskStatus:
        """Read only metadata for a matched task, not input or outcome values."""
        from ._checkpoint_task import checkpoint_task_args, checkpoint_task_status_report
        from ._formula_replay import replay_formula_error

        args = checkpoint_task_args(store, id, expect_plan, expect_task, result=False)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_task_status_report(reply, id, expect_plan, expect_task)

    async def checkpoint_task_result(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_task: str, expect_revision: int,
    ) -> CheckpointTaskResult:
        """Read one exact final task result, without advancing the trusted local store."""
        from ._checkpoint_task import checkpoint_task_args, checkpoint_task_result_report
        from ._formula_replay import replay_formula_error

        args = checkpoint_task_args(store, id, expect_plan, expect_task, result=True, revision=expect_revision)
        failure = None
        try:
            reply = await self._local_command(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_task_result_report(reply, id, expect_plan, expect_task, expect_revision)

    async def capabilities(self) -> dict[str, Any]:
        return (await self._call("capabilities", {}))["capabilities"]

    async def validate(
        self, formula: _Formula, inputs: Mapping[str, Any] | None = None,
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        args = Engine._pack_args(pinned_packs)
        if args:
            return await self._pinned("validate", formula, inputs, args)
        return await self._call("validate", self._payload(formula, inputs))

    async def explain(
        self, formula: _Formula, inputs: Mapping[str, Any] | None = None,
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        args = Engine._pack_args(pinned_packs)
        if args:
            if inputs is not None:
                raise EngineError("invalid_input")
            return await self._pinned("explain", formula, None, args)
        return (await self._call("explain", self._payload(formula, inputs)))["plan"]

    async def contract(
        self, formula: _Formula, *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        """Read the native contract without a run or data payload."""
        args = Engine._pack_args(pinned_packs)
        if args or not isinstance(formula, Mapping):
            return _contract_report(await self._pinned("contract", formula, None, args))
        response = await self._call("contract", self._payload(formula, None))
        if response.keys() != {"protocol", "request_id", "state", "plan_hash", "contract"}:
            raise EngineError("invalid_engine_response")
        report = _contract_report(response["contract"])
        if response["plan_hash"] != report["plan_hash"]:
            raise EngineError("invalid_engine_response")
        return report

    async def run(
        self, formula: _Formula, inputs: Mapping[str, Any],
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        args = Engine._pack_args(pinned_packs)
        if args:
            return await self._pinned("run", formula, inputs, args)
        return (await self._call("run", self._payload(formula, inputs)))["outputs"]

    async def run_pinned(
        self, formula: Mapping[str, Any], inputs: Mapping[str, Any], *, expect_plan: str,
    ) -> dict[str, Any]:
        """Run a pure JSON formula only if native compilation yields the expected plan."""
        if not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
            raise EngineError("invalid_input")
        if not isinstance(formula, Mapping) or not isinstance(inputs, Mapping):
            raise EngineError("invalid_input")
        response = await self._call("run", {**self._payload(formula, inputs), "expect_plan": expect_plan})
        if (response.keys() != {"protocol", "request_id", "state", "plan_hash", "outputs"}
                or response["plan_hash"] != expect_plan):
            raise EngineError("invalid_engine_response")
        return response["outputs"]

    async def inspect_formula(
        self, formula: Mapping[str, Any], inputs: Mapping[str, Any] | None = None,
    ) -> FormulaInspection:
        """Compile and report the entry graph, checking optional inputs without execution."""
        payload = inspection_payload(formula, inputs)
        return inspection_report(payload, await self._call("explain", payload))

    async def inspect_text(
        self, source: str, inputs: Mapping[str, Any] | None = None, *, expect_plan: str | None = None,
    ) -> FormulaInspection:
        """Compile Loom source and report its entry wiring; optionally validate inputs without a run."""
        frozen = text_inspection_inputs(inputs, expect_plan)
        compiled = await self.compile_text(source)
        pin = compiled["plan_hash"]
        if expect_plan is not None and expect_plan != pin:
            raise EngineError("invalid_version")
        # Honor cancellation between the compile-only and explain-only phases.
        await asyncio.sleep(0)
        report = await self.inspect_formula(compiled["formula"], frozen)
        return text_inspection_report(report, pin)

    async def run_traced(
        self, formula: Mapping[str, Any], inputs: Mapping[str, Any], *, expect_plan: str | None = None,
    ) -> TracedRunReport:
        """Run once with a completion trace and an optional native pre-dispatch plan check."""
        request_id, raw = await self._invoke("run", _trace_payload(formula, inputs, expect_plan))
        try:
            response = _decode_strict_json(raw)
        except (ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_engine_response") from exc
        return _trace_report(request_id, response, expect_plan)

    async def _pinned(
        self, op: str, formula: _Formula, inputs: Mapping[str, Any] | None,
        pack_args: list[str],
    ) -> dict[str, Any]:
        # Protocol 1 has no pack field. Use the same file commands as Engine
        # only when packs are supplied, retaining the same async resource limits.
        if isinstance(formula, Mapping):
            formula_data = self._encode_mapping(formula)
            formula_path = None
        else:
            formula_data = None
            try:
                formula_path = str(Path(formula).absolute())
                if "\x00" in formula_path:
                    raise ValueError("invalid path")
                os.fsencode(formula_path)
            except (TypeError, ValueError, OSError) as exc:
                raise EngineError("invalid_input") from exc
        inputs_data = self._encode_mapping(inputs) if inputs is not None else None

        await self._acquire()
        try:
            with tempfile.TemporaryDirectory(prefix="atomloom-pinned-") as work:
                root = Path(work)
                if formula_data is not None:
                    document = root / "formula.json"
                    document.write_bytes(formula_data)
                    formula_path = str(document)
                assert formula_path is not None
                args = [op, formula_path]
                if inputs_data is not None:
                    document = root / "inputs.json"
                    document.write_bytes(inputs_data)
                    args.extend(["--input", str(document)])
                code, stdout, stderr = await self._exchange([*args, *pack_args], work)
        finally:
            self._slots.release()
        if code:
            self._raise_cli_error(stderr)
        result = self._decode(stdout)
        if not isinstance(result, dict) or (op == "validate" and result.get("valid") is not True):
            raise EngineError("invalid_engine_response")
        return result

    def _raise_cli_error(self, stderr: bytes) -> None:
        try:
            error = self._decode(stderr)
        except EngineError:
            error = None
        if not isinstance(error, dict) or not isinstance(error.get("code"), str):
            raise EngineError("engine_failed")
        raise EngineError(error["code"], stage=error.get("stage", ""), node=error.get("node", ""))

    @staticmethod
    def _encode_mapping(value: Mapping[str, Any]) -> bytes:
        try:
            data = json.dumps(
                dict(value), allow_nan=False, ensure_ascii=False, separators=(",", ":"),
            ).encode("utf-8")
        except (TypeError, ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_input") from exc
        if len(data) > _LIMIT:
            raise EngineError("limit")
        return data

    @staticmethod
    def _payload(formula: _Formula, inputs: Mapping[str, Any] | None) -> dict[str, Any]:
        if not isinstance(formula, Mapping):
            raise EngineError("invalid_input")
        obj: dict[str, Any] = {"formula": dict(formula)}
        if inputs is not None:
            obj["inputs"] = dict(inputs)
        return obj


SequenceTasks = list[asyncio.Task[Any]]
