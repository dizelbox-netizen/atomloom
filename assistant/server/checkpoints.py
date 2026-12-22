"""Контрольные точки длинных задач (assistant-006, волна 1).

Значимое действие (внешний вызов, публикация, изменение кода) окружается
записями «до» и «после»: намерение, ключ повторяемости (idempotency key),
фактический ответ внешней системы и проверенное постусловие. Записи связаны
с run_id попытки: устаревший или пропущенный идентификатор отклоняется тем
же fencing-правилом, что и переходы аренды (server/leases.py).

Хранилище — JSONL в state/meta/checkpoints/<task_id>.jsonl: переживает
потерю аренды и возврат задачи в очередь, поэтому новый исполнитель
продолжает с последней подтверждённой точки, а не с нуля (T694). При
неопределённом результате значимого действия решатель обязан сначала
сверить состояние внешней системы и записать постусловие, а не повторять
действие вслепую.

Формат записи (все поля необязательны, кроме action):
  run_id           идентификатор попытки
  agent            кто записал
  phase            before | after | verify
  action           что делаем (напр. "send email", "git push")
  intention        ожидаемый эффект действия (запись «до»)
  idempotency_key  ключ повторяемости (повтор не должен дублировать эффект)
  response         фактический ответ внешней системы (запись «после»)
  postcondition    проверенное постусловие
  verified         постусловие подтверждено (bool)
"""
from __future__ import annotations

import json
import threading
from pathlib import Path

from server import config, store

_LOCK = threading.RLock()

_MAX_RECORDS = 200  # хвост истории контрольных точки на задачу

CHECKPOINT_DIRNAME = "checkpoints"


def _path(task_id: str) -> Path:
    if not task_id or Path(task_id).name != task_id or task_id in (".", ".."):
        raise ValueError("invalid task_id")
    return config.META / CHECKPOINT_DIRNAME / (task_id + ".jsonl")


class CheckpointConflict(ValueError):
    def __init__(self, code: str, message: str):
        self.code = code
        super().__init__(message)


def _valid_record(row) -> bool:
    if not isinstance(row, dict) or not isinstance(row.get("action"), str) or not row["action"].strip():
        return False
    phase = row.get("phase")
    verified = row.get("verified")
    if phase not in ("before", "after", "verify") or verified is not None and not isinstance(verified, bool):
        return False
    outcome = row.get("outcome") or ("applied" if verified else "unknown")
    if outcome not in ("applied", "not_applied", "unknown"):
        return False
    if verified and (phase == "before" or not isinstance(row.get("postcondition"), str)
                     or not row["postcondition"].strip() or outcome != "applied"):
        return False
    if outcome == "applied" and verified is not True:
        return False
    if outcome == "not_applied" and (phase != "verify" or verified
            or not isinstance(row.get("postcondition"), str) or not row["postcondition"].strip()):
        return False
    return phase != "before" or outcome == "unknown"


def _value(value, limit: int):
    if isinstance(value, (dict, list)):
        if len(json.dumps(value, ensure_ascii=False)) > limit:
            raise ValueError("checkpoint value is too large")
        return value
    return str(value or "")[:limit]


def _states(task_id: str) -> dict:
    path = _path(task_id).with_suffix(".state.json")
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(data, dict) and all(_valid_record(row)
                and row.get("idempotency_key", key) == key for key, row in data.items()):
            return data
        raise CheckpointConflict("checkpoint_state_corrupt", "Некорректное состояние действий; требуется сверка")
    except FileNotFoundError:
        if _path(task_id).exists():
            raise CheckpointConflict("checkpoint_state_missing", "Индекс действий утрачен; восстановите его и сверьте внешнее состояние")
    except (OSError, ValueError) as error:
        if isinstance(error, CheckpointConflict):
            raise
        raise CheckpointConflict("checkpoint_state_corrupt", "Состояние действий недоступно; требуется сверка") from error
    states = {}
    for row in list_records(task_id):
        if not _valid_record(row):
            raise CheckpointConflict("checkpoint_state_corrupt", "История действий повреждена; требуется сверка")
        key = row.get("idempotency_key")
        if key:
            previous = states.get(str(key), {})
            states[str(key)] = {**previous, **row,
                                "intention": row.get("intention") or previous.get("intention", "")}
    return states


def _write_json(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
    tmp.replace(path)


def _fencing_check(task_id: str, run_id: str | None) -> dict:
    """Привязка контрольной точки к живой попытке: run_id обязателен и
    должен совпадать с арендой. Возвращает owner.json (для имени агента)."""
    from server import leases
    owner = leases.info(task_id)
    if not owner or owner.get("stale"):
        raise leases.LeaseHeld(
            f"{task_id}: живой аренды нет — контрольная точка отклонена, "
            f"сделайте claim заново")
    expected = str(owner.get("run_id") or "")
    if expected:
        if not run_id:
            raise leases.LeaseHeld(
                f"{task_id}: требуется run_id попытки — контрольные точки "
                f"без идентификатора отклоняются")
        if run_id != expected:
            raise leases.LeaseHeld(
                f"{task_id}: попытка {run_id} устарела — аренда у новой "
                f"попытки {expected}")
    return owner


def record(task_id: str, run_id: str | None, action: str, *,
           phase: str = "after", agent: str = "", intention: str = "",
           idempotency_key: str = "", response: str = "",
           postcondition: str = "", verified: bool | None = None,
           note: str = "", outcome: str = "") -> dict:
    """Записать контрольную точку попытки. Бросает LeaseHeld, если аренда
    чужая/протухла или run_id не предъявлен/устарел."""
    action = str(action or "").strip()
    if not action:
        raise ValueError("action required")
    if phase not in ("before", "after", "verify"):
        raise ValueError("phase: before|after|verify")
    if verified is not None and not isinstance(verified, bool):
        raise ValueError("verified must be boolean")
    outcome = outcome or ("applied" if verified else "unknown")
    if outcome not in ("applied", "not_applied", "unknown"):
        raise ValueError("outcome: applied|not_applied|unknown")
    if verified and (not isinstance(postcondition, str) or not postcondition.strip()):
        raise ValueError("verified checkpoint requires postcondition")
    if phase == "before" and (verified or outcome != "unknown"):
        raise ValueError("before cannot confirm an outcome")
    if outcome == "applied" and verified is not True:
        raise ValueError("applied requires verified=true")
    if outcome == "not_applied" and (phase != "verify" or verified
            or not isinstance(postcondition, str) or not postcondition.strip()):
        raise ValueError("not_applied requires a negative verification with postcondition")
    from server import leases
    with leases._LOCK, _LOCK:
        owner = _fencing_check(task_id, run_id)
        if agent and agent != owner.get("agent"):
            raise leases.LeaseHeld("checkpoint agent does not own the lease")
        states = _states(task_id)
        key = str(idempotency_key or "")
        if len(key) > 500:
            raise ValueError("idempotency_key is too long")
        if not key and phase in ("after", "verify"):
            matching = [k for k, row in states.items() if row.get("action") == action
                        and row.get("run_id") == run_id and row.get("verified") is not True]
            if len(matching) == 1:
                key = matching[0]
        previous = states.get(key) or {}
        if key and previous:
            if previous.get("action") != action:
                raise CheckpointConflict("idempotency_conflict", "Ключ уже относится к другому действию")
            if phase == "before":
                if previous.get("verified") is True:
                    raise CheckpointConflict("already_verified", "Действие уже подтверждено; повтор не требуется")
                if intention and previous.get("intention") and intention != previous["intention"]:
                    raise CheckpointConflict("idempotency_conflict", "Для другого намерения нужен другой ключ")
                if (previous.get("phase") == "before" and previous.get("run_id") == run_id
                        and previous.get("intention") == intention):
                    return previous
                if previous.get("outcome") != "not_applied":
                    raise CheckpointConflict("verification_required", "Сначала сверьте исход прежнего действия")
            elif previous.get("verified") is True and verified is not True:
                raise CheckpointConflict("already_verified", "Подтверждённый результат нельзя отменить неподтверждённой записью")
        rec = {
            "ts": store.now_iso(),
            "run_id": str(run_id or ""),
            "agent": str(owner.get("agent") or ""),
            "phase": phase,
            "action": action,
            "intention": _value(intention, 2000),
            "idempotency_key": key,
            "response": _value(response, 4000),
            "postcondition": str(postcondition or "")[:2000],
            "verified": bool(verified) if verified is not None else None,
            "outcome": outcome,
            "note": str(note or "")[:2000],
        }
        p = _path(task_id)
        p.parent.mkdir(parents=True, exist_ok=True)
        rows = list_records(task_id)
        rows.append(rec)
        rows = rows[-_MAX_RECORDS:]
        if key:
            states[key] = {**previous, **rec,
                           "intention": rec["intention"] or previous.get("intention", "")}
        _write_json(p.with_suffix(".state.json"), states)
        tmp = p.with_suffix(".tmp")
        tmp.write_text(
            "\n".join(json.dumps(r, ensure_ascii=False) for r in rows) + "\n",
            encoding="utf-8")
        tmp.replace(p)
        return rec


def list_records(task_id: str) -> list[dict]:
    p = _path(task_id)
    try:
        raw = p.read_text(encoding="utf-8")
    except OSError:
        try:
            raw = (config.RUNTIME / CHECKPOINT_DIRNAME / (task_id + ".jsonl")).read_text(
                encoding="utf-8")
        except OSError:
            return []
    out = []
    for line in raw.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if isinstance(row, dict):
            out.append(row)
    return out


def last(task_id: str) -> dict | None:
    rows = list_records(task_id)
    return rows[-1] if rows else None


def summary(task_id: str) -> dict:
    with _LOCK:
        states = _states(task_id)
        for row in list_records(task_id):
            if not _valid_record(row):
                raise CheckpointConflict("checkpoint_state_corrupt", "История действий повреждена; требуется сверка")
            if not row.get("idempotency_key"):
                states[str(row.get("run_id")) + ":" + str(row.get("action"))] = row
        actions = []
        for key, row in states.items():
            state = "verified" if row.get("verified") is True else (
                "not_applied" if row.get("outcome") == "not_applied" else "needs_verification")
            actions.append({**row, "key": key, "state": state,
                            "safe_to_execute": state == "not_applied"})
        actions.sort(key=lambda a: str(a.get("ts") or ""))
        pending = [a for a in actions if a["state"] == "needs_verification"]
        verified = [a for a in actions if a["state"] == "verified"]
        return {"pending": pending, "verified": verified,
                "retryable": [a for a in actions if a["state"] == "not_applied"],
                "pending_count": len(pending), "verified_count": len(verified)}


def assert_complete(task_id: str):
    pending = summary(task_id)["pending"]
    if pending:
        raise CheckpointConflict("verification_required",
                                 "Перед завершением сверьте исход действия: " + str(pending[0]["action"]))


def clean_handoff(handoff: dict, task: dict) -> dict:
    out = {}
    if ("goal-program" in (task.get("tags") or [])
            and handoff.get("research_blocker") in ("missing_data", "missing_tool")):
        out["research_blocker"] = handoff["research_blocker"]
    for key in ("goal", "done", "evidence", "unfinished", "decisions", "next_step"):
        value = handoff.get(key)
        if isinstance(value, list):
            out[key] = [str(v)[:1000] for v in value[:30]]
        elif value:
            out[key] = str(value)[:2000]
    constraints = (task.get("intent") or {}).get("constraints") or []
    if isinstance(constraints, str):
        constraints = [constraints]
    inherited = (task.get("handoff") or {}).get("constraints") or []
    if isinstance(inherited, str):
        inherited = [inherited]
    out["constraints"] = list(dict.fromkeys(str(v) for v in [*constraints, *inherited]))
    return out


def claimed_context(task_id: str) -> dict:
    """Claim уже выдал аренду: ошибка сводки не должна скрыть её от клиента."""
    try:
        return resume_context(task_id)
    except CheckpointConflict as error:
        task = store.read_task(task_id) or {}
        return {"task_id": task_id, "run_id": task.get("run_id"),
                "error": {"code": error.code, "message": str(error)},
                "next_step": "Сверить повреждённое состояние и сохранить передачу со статусом blocked"}


def resume_context(task_id: str) -> dict:
    from server import execution, note_kind
    task = store.read_task(task_id)
    if not task:
        raise KeyError(task_id)
    intent = task.get("intent") or {}
    handoff = task.get("handoff") or {}
    checkpoints = summary(task_id)
    pending = checkpoints["pending"]
    remaining = []
    def walk(items):
        for item in items:
            if not item.get("done"):
                if item.get("children"):
                    walk(item["children"])
                else:
                    remaining.append(str(item.get("text") or "")[:500])
    walk(task.get("plan") or [])
    constraints = clean_handoff({}, task)["constraints"]
    next_step = ("Сверить исход действия: " + str(pending[0]["action"]) if pending
                 else remaining[0] if remaining else handoff.get("next_step") or "Проверить результат")
    notes = note_kind.owner_updates(task)
    return {"task_id": task_id, "run_id": task.get("run_id"),
            "goal": intent.get("goal") or str(task.get("text") or "")[:1200],
            "constraints": constraints, "handoff": handoff,
            "owner_updates": notes[-10:], "owner_updates_count": len(notes),
            "owner_updates_version": note_kind.updates_version(notes),
            "remaining_plan": remaining[:20], "remaining_plan_count": len(remaining),
            "actions": {**checkpoints, "pending": pending[-20:],
                        "first_pending": pending[0] if pending else None,
                        "retryable_count": len(checkpoints["retryable"]),
                        "verified": checkpoints["verified"][-20:]},
            "next_step": next_step, "execution": execution.status(task_id)}
