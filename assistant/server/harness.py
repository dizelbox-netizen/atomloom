"""Harness Gateway (Фаза 4, T384): единый реестр исполнителей с ЧЕСТНЫМИ
возможностями (мастер-промпт §15-16).

Адаптеры НЕ считаются функционально одинаковыми: отсутствующие возможности
помечены явно в supports — фиктивной совместимости нет.

- claude / codex / opencode — агенты очереди: захват через аренды (claim),
  события — runtime-лог задачи, результат — release, отмена — release
  open/dropped. Возможности берутся из orchestrator.caps_for().
- engine — встроенный движок сервера: решает ТОЛЬКО подзадачи
  распараллеленных больших задач (планировщик -> параллельные исполнители);
  очередь задач не обслуживает, MCP — через bridge.
- fastpath — исполнение скриптов tool/gate этапов workflow (без LLM,
  таймаут killpg, stdout в result). Events нет — есть только итог.

resolve(task) отвечает, какой адаптер реально возьмёт задачу, с причиной.
"""
from __future__ import annotations

from server import orchestrator

_QUEUE_AGENTS = ("claude", "codex", "opencode")


def _adapter(name: str) -> dict:
    caps = orchestrator.caps_for(name)
    base = dict(
        name=name,
        kind="queue-agent" if name in _QUEUE_AGENTS else "builtin",
        caps=sorted(caps),
        supports=dict(
            launch=name in _QUEUE_AGENTS,      # сам забирает из очереди
            events=name in _QUEUE_AGENTS,      # стрим логов задачи
            result=name in _QUEUE_AGENTS,      # release с результатом
            cancel=name in _QUEUE_AGENTS,      # release open/dropped
            artifacts=name in _QUEUE_AGENTS,   # файлы в state/
            subtasks_only=name == "engine",    # только подзадачи распараллеленных
            llm=name != "fastpath",
            mcp="mcp" in caps,
        ),
    )
    if name == "engine":
        base["notes"] = ("встроенный движок: только подзадачи больших задач "
                         "(планировщик разбиения); очередь не трогает")
    elif name == "fastpath":
        base["notes"] = ("исполнение скриптов tool/gate этапов workflow "
                         "(без LLM, таймаут, exit-код = статус)")
    else:
        base["notes"] = ("агент очереди: claim/heartbeat/release через "
                         "agent-loop, caps и enabled владельца")
    return base


def list_adapters() -> list:
    out = []
    for name in _QUEUE_AGENTS:
        out.append(_adapter(name))
    out.append(_adapter("engine"))
    out.append(_adapter("fastpath"))
    return out


def resolve(task: dict) -> dict:
    """Какой адаптер реально исполнит задачу (для UI/API, без мутаций)."""
    task = task or dict()
    stype = str(task.get("stage_type") or "").strip().lower()
    runner = orchestrator.base_agent(str(task.get("runner") or ""))
    if stype in ("tool", "gate"):
        return dict(adapter="fastpath",
                    reason="этап типа %s исполняется скриптом без LLM" % stype)
    if stype == "approval":
        return dict(adapter="human",
                    reason="этап ждёт решения владельца (HUMAN_APPROVAL)")
    if runner in _QUEUE_AGENTS:
        return dict(adapter=runner,
                    reason="runner закреплён владельцем/навыком")
    return dict(adapter="queue",
                reason="общая очередь: любой совместимый агент по скорингу")
