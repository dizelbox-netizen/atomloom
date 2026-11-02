"""Вкл/выкл ИИ-агентов очереди (T365).

Владелец может выключить агента (например opencode): супервизор и autoscale
не запускают его циклы, API next/claim отказывает ему в аренде, а живой цикл
agent-loop.sh сам читает файл флагов и не берёт задачи — поэтому выключение
работает сразу, даже пока сервер ещё не перезапущен на новом коде.

Флаги живут в state/meta/agents.json: {"opencode": false, "claude": true}.
Неизвестный агент считается включённым (файла/записи нет — включён).
Текущая задача выключенного агента дорешается: блокируются только НОВЫЕ
захваты (claim/next), heartbeat/release работают как обычно.
"""
from __future__ import annotations

import json
import os

from server import config

# Агенты, известных очереди (совпадает с _AGENT_CAPS в orchestrator.py).
KNOWN_AGENTS = ("opencode", "claude", "codex")


def _path() -> "os.PathLike[str]":
    return config.META / "agents.json"


def _norm(name: str) -> str:
    """Базовое имя агента: 'opencode#1' -> 'opencode'."""
    return str(name or "").strip().lower().split("#", 1)[0]


def read_flags() -> dict[str, bool]:
    try:
        raw = json.loads(_path().read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    if not isinstance(raw, dict):
        return {}
    return {str(k).lower(): bool(v) for k, v in raw.items() if isinstance(v, bool)}


def is_enabled(agent: str) -> bool:
    """Включён ли агент (базовое имя; слот #N наследует флаг базы)."""
    return read_flags().get(_norm(agent), True)


def set_enabled(agent: str, enabled: bool) -> dict[str, bool]:
    """Включить/выключить агента; возвращает все флаги после записи."""
    name = _norm(agent)
    if name not in KNOWN_AGENTS:
        raise ValueError(f"неизвестный агент: {agent!r} "
                         f"(доступны: {', '.join(KNOWN_AGENTS)})")
    flags = read_flags()
    flags[name] = bool(enabled)
    config.META.mkdir(parents=True, exist_ok=True)
    tmp = _path().with_suffix(".json.tmp")
    tmp.write_text(json.dumps(flags, ensure_ascii=False, indent=1) + "\n",
                   encoding="utf-8")
    os.replace(tmp, _path())
    return flags
