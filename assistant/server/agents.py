from __future__ import annotations

import json
import logging
import os

from server import config

log = logging.getLogger(__name__)

# Ошибка последнего чтения agents.json (повреждённый файл — T3447):
# непустая строка означает, что флаги владельца недостоверны.
_flags_error: str | None = None

# Агенты, известных очереди (совпадает с _AGENT_CAPS в orchestrator.py).
DOT_AGENT = "dot"
KNOWN_AGENTS = ("opencode", "claude", "codex", DOT_AGENT)


def _path() -> "os.PathLike[str]":
    return config.META / "agents.json"


def _norm(name: str) -> str:
    """Базовое имя агента: 'opencode#1' -> 'opencode'."""
    return str(name or "").strip().lower().split("#", 1)[0]


def read_flags() -> dict[str, bool]:
    global _flags_error
    try:
        raw = json.loads(_path().read_text(encoding="utf-8"))
    except FileNotFoundError:
        return {}
    except (OSError, ValueError) as exc:
        global _flags_error
        _flags_error = f"{type(exc).__name__}: {exc}"
        log.warning("state/meta/agents.json не читается (%s) — флаги владельца "
                    "недоступны, все агенты считаются включёнными; исправьте файл "
                    "или переключите агента через UI (Диагностика)", _flags_error)
        return {}
    _flags_error = None  # файл снова читается — флаги достоверны
    if not isinstance(raw, dict):
        return {}
    return {str(k).lower(): bool(v) for k, v in raw.items() if isinstance(v, bool)}


def is_enabled(agent: str) -> bool:
    """Включён ли агент (базовое имя; слот #N наследует флаг базы)."""
    name = _norm(agent)
    flags = read_flags()
    if name == DOT_AGENT:
        # Dot is an interactive API worker, not a Codex CLI slot.
        return agent == DOT_AGENT and flags.get(DOT_AGENT, False)
    return flags.get(name, True)


def flags_error() -> str | None:
    """Непустая строка — agents.json повреждён, флаги недостоверны (T3447)."""
    return _flags_error


def set_enabled(agent: str, enabled: bool) -> dict[str, bool]:
    """Включить/выключить агента; возвращает все флаги после записи."""
    name = _norm(agent)
    if name not in KNOWN_AGENTS:
        raise ValueError(f"неизвестный агент: {agent!r} "
                         f"(доступны: {', '.join(KNOWN_AGENTS)})")
    flags = read_flags()
    if _flags_error is not None:
        # Дефект 3 (T3447): на повреждённом файле read_flags() вернёт {} —
        # запись затёрла бы флаги остальных агентов единственным ключом.
        # Проверка ПОСЛЕ read_flags(): починенный файл перечитается и
        # сбросит _flags_error, отказ снимается без рестарта.
        raise RuntimeError(
            f"state/meta/agents.json повреждён ({_flags_error}) — переключение "
            f"отклонено, чтобы не потерять флаги остальных агентов; "
            f"исправьте файл вручную и повторите")
    flags[name] = bool(enabled)
    config.META.mkdir(parents=True, exist_ok=True)
    tmp = _path().with_suffix(".json.tmp")
    tmp.write_text(json.dumps(flags, ensure_ascii=False, indent=1) + "\n",
                   encoding="utf-8")
    os.replace(tmp, _path())
    return flags
