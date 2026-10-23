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
    try:
        result = t.fn(dict(args or {}), ctx)
        return {"ok": True, "result": result, "error": None}
    except Exception as e:
        return {"ok": False, "result": None,
                "error": f"{type(e).__name__}: {e}"}
