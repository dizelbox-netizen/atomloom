"""Strict offline HTTP replay shared by the two local CLI transports."""

from __future__ import annotations

import json
import os
import tempfile
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Iterator, Literal, Mapping, TypedDict, cast

from . import EngineError, _LOCAL_CLI_ERROR_CODES, _PORT_NAME, _SHA256, _contract_exact, _decode_strict_json, _local_path

HTTPReplayInput = str | os.PathLike[str] | Mapping[str, Any]


class HTTPActionReceipt(TypedDict):
    delivery: Literal["simulated", "skipped"]
    plan_sha256: str
    steps: list[str]
    outputs: dict[str, Any]


def _snapshot(source: HTTPReplayInput, target: Path, limit: int, *, formula: bool = False) -> dict[str, Any] | None:
    # Validate the same immutable bytes the child will receive, even when an
    # async invocation has to wait for a slot. Text formulas stay opaque.
    if isinstance(source, Mapping):
        original = dict(source)
        raw = json.dumps(original, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode()
    else:
        path = Path(_local_path(source))
        if not path.is_file():
            raise EngineError("source_unavailable")
        with path.open("rb") as stream:
            raw = stream.read(limit + 1)
    if len(raw) > limit:
        raise EngineError("limit")
    if formula and not raw.lstrip().startswith(b"{"):
        target.write_bytes(raw)
        return None
    value = _decode_strict_json(raw)
    if not isinstance(value, dict) or isinstance(source, Mapping) and not _contract_exact(original, value):
        raise EngineError("invalid_input")
    target.write_bytes(raw)
    return value


def _id(value: Any) -> bool:
    return isinstance(value, str) and bool(_PORT_NAME.fullmatch(value))


def _json_document(doc: dict[str, Any]) -> None:
    """Validate the structure the receipt checker reads. The CLI compiles the plan."""
    steps = doc.get("steps")
    if not isinstance(doc.get("outputs"), dict) or not isinstance(steps, list):
        raise EngineError("invalid_input")
    seen: set[str] = set()
    for step in steps:
        if not isinstance(step, dict) or not _id(step.get("id")) or step["id"] in seen:
            raise EngineError("invalid_input")
        seen.add(step["id"])
        waits, ports = step.get("depends_on", []), step.get("with", {})
        if not isinstance(waits, list) or not all(_id(dep) for dep in waits) or not isinstance(ports, dict):
            raise EngineError("invalid_input")
        for link in ports.values():
            if (not isinstance(link, dict) or link.keys() not in ({"ref"}, {"value"})
                    or "ref" in link and not isinstance(link["ref"], str)):
                raise EngineError("invalid_input")


def _http_order(manifest: Any, replies: Any, action: bool) -> list[str]:
    keys = {"schema", "gets", "post"} if action else {"schema", "gets"}
    if (manifest.keys() != keys or replies.keys() != {"schema", "replies"}
            or any(type(o["schema"]) is not int or o["schema"] != 1 for o in (manifest, replies))):
        raise EngineError("invalid_input")
    gets, rows = manifest["gets"], replies["replies"]
    if (not isinstance(gets, list) or not isinstance(rows, list) or len(gets) != len(rows)
            or len(gets) < (2 if action else 1)):
        raise EngineError("invalid_input")
    if len(gets) > 8:
        raise EngineError("limit")
    order = []
    for get, row in zip(gets, rows):
        if (not isinstance(get, dict) or get.keys() != {"step", "url"} or not _id(get["step"])
                or not isinstance(get["url"], str) or not isinstance(row, dict)
                or row.keys() != {"step", "body"} or row["step"] != get["step"] or not isinstance(row["body"], str)):
            raise EngineError("invalid_input")
        order.append(get["step"])
    if action:
        post = manifest["post"]
        if (not isinstance(post, dict) or post.keys() != {"step", "url", "body"} or not _id(post["step"])
                or not isinstance(post["url"], str) or not isinstance(post["body"], dict)):
            raise EngineError("invalid_input")
        order.insert(-1, post["step"])
    if len(set(order)) != len(order):
        raise EngineError("invalid_input")
    return order


@dataclass
class _Replay:
    args: list[str]
    order: list[str]
    formula: dict[str, Any] | None
    pin: str | None

    def outputs(self, result: Any) -> dict[str, Any]:
        if (not isinstance(result, dict) or not all(_id(k) for k in result)
                or self.formula is not None and result.keys() != self.formula["outputs"].keys()):
            raise EngineError("invalid_engine_response")
        return result

    def receipt(self, result: Any) -> HTTPActionReceipt:
        if (not isinstance(result, dict) or result.keys() != {"delivery", "plan_sha256", "steps", "outputs"}
                or result["delivery"] not in ("simulated", "skipped")
                or not isinstance(result["plan_sha256"], str) or not _SHA256.fullmatch(result["plan_sha256"])
                or type(self.outputs(result["outputs"]).get("verified")) is not bool):
            raise EngineError("invalid_engine_response")
        steps = result["steps"]
        if (not isinstance(steps, list) or len(steps) > 1024 or not all(_id(step) for step in steps)
                or len(set(steps)) != len(steps) or [step for step in steps if step in self.order] != self.order
                or self.formula is not None and set(steps) != {s["id"] for s in self.formula["steps"]}):
            raise EngineError("invalid_engine_response")
        if self.formula is not None:
            # Independent computations can move. Explicit waits and the
            # steps that supply values must still finish before their users.
            position = {name: i for i, name in enumerate(steps)}
            for step in self.formula["steps"]:
                needs = list(step.get("depends_on", []))
                for binding in step.get("with", {}).values():
                    ref = binding.get("ref", "")
                    if ref.startswith("steps."):
                        needs.append(ref[6:])
                if any(position.get(dep, len(steps)) >= position[step["id"]] for dep in needs):
                    raise EngineError("invalid_engine_response")
        if self.pin is not None and self.pin != result["plan_sha256"]:
            raise EngineError("conflict")
        return cast(HTTPActionReceipt, result)


@contextmanager
def replay_files(formula: HTTPReplayInput, inputs: HTTPReplayInput, manifest: HTTPReplayInput,
                 replies: HTTPReplayInput, *, action: bool, expect_plan: str | None = None) -> Iterator[_Replay]:
    if expect_plan is not None and (not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan)):
        raise EngineError("invalid_input")
    try:
        with tempfile.TemporaryDirectory(prefix="atomloom-http-replay-") as folder:
            root = Path(folder)
            source, data, allow, replay = (root / name for name in ("formula", "input.json", "manifest.json", "replies.json"))
            doc = _snapshot(formula, source, 1 << 20, formula=True)
            if doc is not None:
                _json_document(doc)
            _snapshot(inputs, data, 4 << 20)
            order = _http_order(_snapshot(manifest, allow, 128 << 10), _snapshot(replies, replay, 4 << 20), action)
            cmd, flag = ("run-http-action", "--allow-action") if action else ("run-http-sequence", "--allow-gets")
            args = [cmd, str(source), "--input", str(data), flag, str(allow), "--replay", str(replay)]
            yield _Replay(args, order, doc, expect_plan)
    except EngineError as exc:
        # Do not expose diagnostic text, stage, node, paths, or a chained subprocess exception.
        code = exc.code
        raise EngineError(code if isinstance(code, str) and code in _LOCAL_CLI_ERROR_CODES else "engine_failed") from None
    except (TypeError, ValueError, UnicodeError, RecursionError, OverflowError):
        raise EngineError("invalid_input") from None
    except OSError:
        raise EngineError("source_unavailable") from None
