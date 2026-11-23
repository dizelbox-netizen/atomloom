"""Реестр инструментов автоматического агента (runner'а и моста).

Инструмент — функция (args: dict, ctx: dict) -> Any. ctx: task_id, on_line.
dispatch ловит исключения и возвращает унифицированный результат.
"""
from __future__ import annotations

from dataclasses import dataclass
from typing import Any, Callable

from server import config


@dataclass
class Tool:
    name: str
    description: str
    parameters: dict
    required: list[str]
    fn: Callable[[dict, dict], Any]


TOOLS: dict[str, Tool] = {}


def register(name: str, description: str, parameters: dict,
             required: list[str]):
    def deco(fn: Callable[[dict, dict], Any]) -> Callable[[dict, dict], Any]:
        if name in TOOLS:
            raise ValueError(f"duplicate tool: {name}")
        TOOLS[name] = Tool(name, description, parameters, required, fn)
        return fn
    return deco


def list_tools() -> list[dict]:
    return [{"name": t.name, "description": t.description,
             "parameters": t.parameters, "required": t.required}
            for t in TOOLS.values()]


def _resolve(rel: str) -> Any:
    """Абсолютный путь внутри ROOT; вне ROOT — ValueError."""
    from pathlib import Path
    p = (config.ROOT / (rel or "")).resolve()
    if not p.is_relative_to(config.ROOT):
        raise ValueError("path вне assistant/ (ROOT)")
    return p


def dispatch(name: str, args: dict, *, ctx: dict) -> dict:
    t = TOOLS.get(name)
    if t is None:
        return {"ok": False, "result": None, "error": f"unknown tool: {name}"}
    # Схема и политика проверяются на ВСЕХ путях вызова (assistant-007, T742):
    # bridge/tools/call валидировал, прямой dispatch — нет.
    ok, error = validate_args(t, args)
    if not ok:
        return {"ok": False, "result": None, "error": error}
    try:
        result = t.fn(dict(args or {}), ctx)
        return {"ok": True, "result": result, "error": None}
    except Exception as e:
        result = {"ok": False, "result": None, "error": f"{type(e).__name__}: {e}"}
        if getattr(e, "code", None):
            result["error_code"] = e.code
        return result

# --- Политика инструментов (этап 01, T513): класс побочных эффектов ----------

def tool_class(name: str, args: dict) -> str:
    """Класс операции для Policy Engine: read | modify | external | high_risk.
    bash — High Risk (произвольное исполнение); write_file и db-запись —
    Modify; fetch_url/plugin_*/ask — External Action; остальное — Read."""
    if name == "bash":
        return "high_risk"
    if name == "write_file":
        return "modify"
    if name == "db_query":
        return "modify" if (args or {}).get("write") else "read"
    if name == "fetch_url" or name.startswith("plugin_") or name == "ask":
        return "external"
    return "read"


def validate_args(t: Tool, args: dict) -> tuple[bool, str]:
    """Проверка аргументов по схеме инструмента: обязательные присутствуют,
    типы соответствуют объявленным в parameters."""
    args = args or dict()
    missing = [k for k in t.required if k not in args]
    if missing:
        return False, "missing required args: " + ", ".join(missing)
    for key, spec in (t.parameters or dict()).items():
        if key not in args:
            continue
        want = str((spec or dict()).get("type") or "").lower()
        val = args[key]
        checks = dict(string=str, integer=int, number=(int, float),
                      boolean=bool, array=list, object=dict)
        if want == "integer" and isinstance(val, bool):
            return False, "arg " + key + " must be integer"
        if want in checks and not isinstance(val, checks[want]):
            return False, "arg " + key + " must be " + want
    return True, ""
