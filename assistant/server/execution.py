"""Лимиты движка и наблюдаемая стоимость каждой попытки, без текстов запросов."""
from __future__ import annotations

import hashlib
import json
import math
import threading
import time
from pathlib import Path

from server import config, store

_LOCK = threading.RLock()
BUDGET_KEYS = ("max_llm_calls", "max_tool_calls", "max_tokens", "timeout_s",
               "max_repeated_calls")


class BudgetExceeded(RuntimeError):
    pass


def validate_budget(value: dict) -> dict:
    if not isinstance(value, dict):
        raise ValueError("execution_budget должен быть объектом")
    if set(value) - set(BUDGET_KEYS):
        raise ValueError("Неизвестные лимиты: " + ", ".join(sorted(set(value) - set(BUDGET_KEYS))))
    for key, limit in value.items():
        if isinstance(limit, bool) or not isinstance(limit, int) or limit < 1:
            raise ValueError(key + ": требуется целое число >= 1")
    return dict(value)


def _dir(task_id: str) -> Path:
    if not task_id or Path(task_id).name != task_id or task_id in (".", ".."):
        raise ValueError("invalid task_id")
    return config.META / "execution" / task_id


def _number(value):
    return value if isinstance(value, int) and not isinstance(value, bool) and value >= 0 else None


def _tokens(usage: dict | None) -> dict | None:
    if not isinstance(usage, dict):
        return None
    inp = _number(usage.get("prompt_tokens", usage.get("input_tokens")))
    out = _number(usage.get("completion_tokens", usage.get("output_tokens")))
    if inp is None or out is None:
        return None
    for key in ("prompt_tokens_details", "input_tokens_details"):
        if key in usage and usage[key] is not None and not isinstance(usage[key], dict):
            return None
    cached = usage.get("prompt_tokens_details") or usage.get("input_tokens_details") or {}
    read = _number(usage.get("cache_read_input_tokens", cached.get("cached_tokens", 0)))
    write = _number(usage.get("cache_creation_input_tokens", 0))
    if read is None or write is None:
        return None
    if "input_tokens" in usage and "prompt_tokens" not in usage:
        inp += read + write
    if read + write > inp:
        return None
    return {"input": inp, "output": out, "cache_read": read, "cache_write": write}


def _valid_run(row, task_id: str, run_id: str) -> bool:
    if not isinstance(row, dict) or row.get("task_id") != task_id or row.get("run_id") != run_id:
        return False
    required = ("started", "model_calls", "tool_calls", "input", "output", "unknown_model_calls")
    if any(key not in row for key in required):
        return False
    counts = ("model_calls", "tool_calls", "budgeted_tool_calls", "known_model_calls",
              "unknown_model_calls", "model_inflight", "model_errors", "tool_errors",
              "input", "output", "cache_read", "cache_write", "repeated_calls",
              "blocked_repeats", "consecutive")
    for key in counts:
        value = row.get(key, 0)
        if isinstance(value, bool) or not isinstance(value, int) or value < 0:
            return False
    for key in ("started", "elapsed_s", "model_s", "tool_s"):
        value = row.get(key, 0)
        try:
            valid = not isinstance(value, bool) and isinstance(value, (int, float)) and value >= 0 and math.isfinite(value)
        except OverflowError:
            valid = False
        if not valid:
            return False
    if sum(row.get(k, 0) for k in ("known_model_calls", "unknown_model_calls", "model_inflight")) > row["model_calls"]:
        return False
    if row.get("model_errors", 0) > row["model_calls"] or row.get("tool_errors", 0) > row["tool_calls"]:
        return False
    if row.get("budgeted_tool_calls", 0) > row["tool_calls"] or row.get("consecutive", 0) > row["tool_calls"]:
        return False
    if row.get("cache_read", 0) + row.get("cache_write", 0) > row["input"]:
        return False
    for key in ("last_signature", "last_result"):
        value = row.get(key, "")
        if not isinstance(value, str) or value and (len(value) != 64 or any(c not in "0123456789abcdef" for c in value)):
            return False
    try:
        validate_budget(row.get("limits", {}))
    except ValueError:
        return False
    return True


class RunBudget:
    def __init__(self, task: dict, run_id: str):
        if not run_id or Path(run_id).name != run_id or run_id in (".", ".."):
            raise ValueError("run_id required")
        self.task_id = task["id"]
        self.run_id = run_id
        self.limits = validate_budget(task.get("execution_budget") or {})
        self.path = _dir(self.task_id) / (run_id + ".json")
        self.data = {"task_id": self.task_id, "run_id": run_id, "agent": "engine",
                     "started": time.time(), "model_calls": 0, "tool_calls": 0,
                     "budgeted_tool_calls": 0,
                     "model_errors": 0, "tool_errors": 0, "unknown_model_calls": 0,
                     "known_model_calls": 0, "model_inflight": 0,
                     "input": 0, "output": 0, "cache_read": 0, "cache_write": 0,
                     "model_s": 0.0, "tool_s": 0.0, "repeated_calls": 0,
                     "blocked_repeats": 0, "last_signature": "", "last_result": "", "consecutive": 0,
                     "status": "running", "limits": self.limits}
        from server import leases
        with leases._LOCK, _LOCK:
            try:
                leases.heartbeat(self.task_id, "engine", run_id=run_id)
            except leases.LeaseHeld as error:
                raise BudgetExceeded("Попытка потеряла аренду; учёт не изменён") from error
            latest = store.read_task(self.task_id) or task
            registered = latest.get("execution_run_ids") or []
            if not isinstance(registered, list) or not all(isinstance(value, str) for value in registered):
                raise BudgetExceeded("Индекс попыток повреждён; требуется восстановление учёта")
            try:
                previous = json.loads(self.path.read_text(encoding="utf-8"))
                if not _valid_run(previous, self.task_id, run_id):
                    raise BudgetExceeded("Учёт попытки повреждён; восстановите данные перед продолжением")
                self.data.update(previous)
                self.data["limits"] = self.limits
                self.data["status"] = "running"
                missing = max(0, self.data["model_calls"] - self.data["known_model_calls"]
                              - self.data["unknown_model_calls"])
                self.data["unknown_model_calls"] += missing
                self.data["model_inflight"] = 0
            except FileNotFoundError:
                if run_id in registered:
                    raise BudgetExceeded("Учёт попытки утрачен; лимиты нельзя обнулить автоматически")
            except (OSError, ValueError) as error:
                raise BudgetExceeded("Учёт попытки недоступен; восстановите данные перед продолжением") from error
            if run_id not in registered:
                store.update_task(self.task_id, execution_run_ids=[*registered, run_id])

    def save(self):
        self.data["elapsed_s"] = max(0.0, time.time() - self.data["started"])
        self.data["updated"] = store.now_iso()
        with _LOCK:
            self.path.parent.mkdir(parents=True, exist_ok=True)
            tmp = self.path.with_suffix(".tmp")
            tmp.write_text(json.dumps(self.data, ensure_ascii=False), encoding="utf-8")
            tmp.replace(self.path)

    def _check(self):
        limit = self.limits.get("timeout_s")
        if limit and time.time() - self.data["started"] >= limit:
            raise BudgetExceeded("Исчерпан лимит времени попытки")
        limit = self.limits.get("max_tokens")
        if limit:
            if self.data["unknown_model_calls"] or self.data["model_inflight"]:
                raise BudgetExceeded("Бюджет токенов нельзя проверить: провайдер не вернул usage")
            if self.data["input"] + self.data["output"] >= limit:
                raise BudgetExceeded("Исчерпан наблюдаемый бюджет токенов")

    def before_model(self):
        self._check()
        limit = self.limits.get("max_llm_calls")
        if limit and self.data["model_calls"] >= limit:
            raise BudgetExceeded("Исчерпан лимит обращений к модели")
        self.data["model_calls"] += 1
        self.data["model_inflight"] += 1
        self.save()

    def after_model(self, usage, elapsed: float, *, ok: bool):
        self.data["model_s"] += max(0.0, elapsed)
        self.data["model_errors"] += int(not ok)
        tokens = _tokens(usage)
        self.data["model_inflight"] = max(0, self.data["model_inflight"] - 1)
        if tokens is None:
            self.data["unknown_model_calls"] += 1
        else:
            self.data["known_model_calls"] += 1
            for key, value in tokens.items():
                self.data[key] += value
        self.save()

    def before_tool(self, name: str, args: dict):
        self._counted_tool = name not in ("finish", "log", "checkpoint", "resume")
        if name in ("finish", "log", "checkpoint", "resume"):
            self.data["tool_calls"] += 1
            return
        self._check()
        limit = self.limits.get("max_tool_calls")
        if limit and self.data["budgeted_tool_calls"] >= limit:
            raise BudgetExceeded("Исчерпан лимит вызовов инструментов")
        signature = hashlib.sha256(json.dumps([name, args], sort_keys=True,
                                               ensure_ascii=False).encode()).hexdigest()
        repeated = signature == self.data["last_signature"]
        count = self.data["consecutive"] + 1 if repeated else 1
        limit = self.limits.get("max_repeated_calls", 3)
        if count > limit:
            self.data["blocked_repeats"] += 1
            self.save()
            raise BudgetExceeded("Повторяется один и тот же вызов без смены аргументов")
        self.data["last_signature"] = signature
        self.data["consecutive"] = count
        self.data["repeated_calls"] += int(repeated)
        self.data["tool_calls"] += 1
        self.data["budgeted_tool_calls"] += 1
        self.save()

    def after_tool(self, elapsed: float, *, ok: bool, result=None):
        self.data["tool_s"] += max(0.0, elapsed)
        self.data["tool_errors"] += int(not ok)
        fingerprint = hashlib.sha256(json.dumps(result, ensure_ascii=False,
                                                  sort_keys=True, default=str).encode()).hexdigest()
        if self._counted_tool:
            if self.data["last_result"] and self.data["last_result"] != fingerprint:
                self.data["consecutive"] = 1
            self.data["last_result"] = fingerprint
        self.save()

    def finish(self, result: dict):
        self.data["status"] = result.get("status") or result.get("error") or (
            "done" if result.get("ok") else "blocked")
        self.save()


def status(task_id: str, *, run_limit: int | None = 30) -> dict:
    runs = []
    errors = []
    seen = set()
    for path in _dir(task_id).glob("*.json"):
        seen.add(path.stem)
        try:
            row = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            errors.append({"run_id": path.stem, "error": "usage_unavailable"})
            continue
        if _valid_run(row, task_id, path.stem):
            unaccounted = row["model_calls"] - sum(row.get(k, 0) for k in (
                "known_model_calls", "unknown_model_calls", "model_inflight"))
            row["unknown_model_calls"] += unaccounted
            runs.append({k: v for k, v in row.items()
                         if k not in ("last_signature", "last_result", "consecutive")})
        else:
            errors.append({"run_id": path.stem, "error": "invalid_usage"})
    for run_id in (store.read_task(task_id) or {}).get("execution_run_ids") or []:
        if run_id not in seen:
            errors.append({"run_id": run_id, "error": "usage_missing"})
    runs.sort(key=lambda r: r.get("started") or 0)
    keys = ("model_calls", "tool_calls", "budgeted_tool_calls", "model_errors", "tool_errors", "unknown_model_calls", "model_inflight",
            "input", "output", "cache_read", "cache_write", "model_s", "tool_s",
            "repeated_calls", "blocked_repeats")
    totals = {key: sum(r.get(key) or 0 for r in runs) for key in keys}
    return {"source": "engine", "runs": runs[-run_limit:] if run_limit else runs,
            "run_count": len(runs), "totals": totals,
            "usage_known": bool(runs) and not (totals["unknown_model_calls"] or totals["model_inflight"] or errors),
            "cli_usage_complete": False, "errors": errors}
