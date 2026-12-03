"""§30 (T409): типизированная событийная модель + outbox поверх WS.

Каждое событие сервера получает конверт: id (Event ID), тип из канонического
реестра, ts, correlation_id (= корень цепочки задач, §34) и payload. Конверт
СНАЧАЛА пишется в durable outbox (state/meta/events.outbox.jsonl), только
потом рассылается подписчикам (WS/notify) — outbox-паттерн: сбой рассылки не
теряет событие, файл можно доиграть/replay.
"""
import json
import threading
import uuid
from datetime import datetime, timezone
from pathlib import Path

from server import config, observability, store

# Канонический реестр типов: <домен>_<ДЕЙСТВИЕ>
EVENT_TYPES = {
    # исполнение этапов (workflow/агенты)
    "STEP_STARTED", "STEP_FINISHED", "STEP_FAILED", "STEP_RETRIED",
    "STEP_TOOL_EXECUTED", "STEP_GATE_PASSED", "STEP_GATE_FAILED",
    "STEP_APPROVAL_REQUESTED", "STEP_APPROVAL_GRANTED",
    # знания
    "KNOWLEDGE_CREATED", "KNOWLEDGE_UPDATED", "KNOWLEDGE_APPLIED",
    # качество
    "QUALITY_GATE_REQUESTED", "QUALITY_GATE_PASSED", "QUALITY_GATE_FAILED",
    # цели (Goal Autopilot, управляющий тик goal_loop)
    "GOAL_STAGE_CHANGED", "GOAL_ACHIEVED", "GOAL_NEEDS_OWNER",
    "GOAL_WAITING_EVALUATION", "GOAL_ITERATION_BLOCKED",
    "GOAL_ITERATION_REWORK", "GOAL_PLANNED", "GOAL_ADAPTED",
    # задачи и навыки (канонические имена legacy WS-типов)
    "TASK_CREATED", "TASK_UPDATED", "TASK_STATUS_CHANGED",
    "SKILL_UPDATED", "AGENT_STEP", "AGENT_DONE",
}

# Маппинг существующих WS-типов ("task:status") на канонические
_LEGACY_MAP = {
    "task:created": "TASK_CREATED",
    "task:updated": "TASK_UPDATED",
    "task:status": "TASK_STATUS_CHANGED",
    "skill:updated": "SKILL_UPDATED",
    "agent:step": "AGENT_STEP",
    "agent:done": "AGENT_DONE",
}

OUTBOX = config.META / "events.outbox.jsonl"
OUTBOX_MAX_LINES = 5000
# Ротация по размеру (assistant-014, аудит 12.11): append дописывает событие
# O(1), файл перезаписывается только при ротации. ~OUTBOX_MAX_LINES строк
# при обычном размере конверта (~300 байт).
OUTBOX_MAX_BYTES = 1_500_000

_LOCK = threading.Lock()
_HANDLERS: list = []


def on_event(handler) -> None:
    """Подписка на конверты (WS-рассылка регистрируется в main)."""
    _HANDLERS.append(handler)


def canonical_type(legacy: str) -> str:
    t = str(legacy or "")
    if t in _LEGACY_MAP:
        return _LEGACY_MAP[t]
    return t.upper().replace(":", "_")


def envelope(etype: str, task_id: str | None = None,
             payload: dict | None = None,
             correlation_id: str | None = None) -> dict:
    """Конверт события: Event ID + тип + ts + Correlation ID (корень цепочки
    задач) + payload. Неизвестный тип не запрещён (совместимость), но
    помечается typed=False."""
    etype = canonical_type(etype)
    try:
        corr = correlation_id or (store.root_task_id(task_id)
                                  if task_id else None)
    except Exception:
        corr = correlation_id or task_id
    return {
        "id": uuid.uuid4().hex,
        "schema": 1,
        "type": etype,
        "typed": etype in EVENT_TYPES,
        "ts": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "task_id": task_id,
        "correlation_id": corr,
        "payload": payload or {},
    }


def outbox_append(event: dict) -> None:
    """Durable-запись конверта (outbox-паттерн, шаг 1). Append O(1): прежняя
    версия на каждый append читала и перезаписывала весь файл. Ротация по
    размеру (OUTBOX_MAX_BYTES) оставляет последнюю половину строк; семантика
    replay прежняя — битые/обрезанные при сбое записи строки tail()
    пропускает (T408)."""
    OUTBOX.parent.mkdir(parents=True, exist_ok=True)
    line = json.dumps(event, ensure_ascii=False)
    with _LOCK:
        try:
            if OUTBOX.exists() and OUTBOX.stat().st_size >= OUTBOX_MAX_BYTES:
                lines = _read_lines()
                keep = lines[len(lines) // 2:]
                tmp = OUTBOX.with_name(OUTBOX.name + ".tmp")
                tmp.write_text("\n".join(keep) + "\n", encoding="utf-8")
                tmp.replace(OUTBOX)
        except OSError:
            pass  # неудавшаяся ротация не теряет текущее событие
        try:
            with OUTBOX.open("a", encoding="utf-8") as f:
                f.write(line + "\n")
        except OSError:
            pass


def emit(etype: str, task_id: str | None = None, payload: dict | None = None,
         correlation_id: str | None = None) -> dict:
    """Создать конверт, записать в outbox, разослать подписчикам."""
    ev = envelope(etype, task_id, payload, correlation_id)
    # T520: каждое событие цепочки — спан трассировки (trace_id = корень)
    ev_span = observability.start_span(
        ev["type"], level="event", trace_id=ev.get("correlation_id"),
        task_id=task_id, attrs=dict(typed=ev.get("typed")))
    outbox_append(ev)
    observability.finish_span(ev_span, result=ev["id"])
    for h in list(_HANDLERS):
        try:
            h(ev)
        except Exception:
            pass
    return ev


def _read_lines() -> list[str]:
    """Строки outbox без падения на битых байтах (T408: обрезанная запись
    при каскаде 03.11 делала read_text(strict) 500-м для /api/events/recent
    навсегда — файл лежит на диске, чинить его руками нельзя требовать).
    Битые байты заменяются, а необрабатываемые строки tail() пропустит."""
    try:
        return OUTBOX.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return []


def tail(limit: int = 50) -> list:
    """Последние события outbox (для GET /api/events/recent). Чтение с конца
    (observability.tail_lines) — не весь файл: outbox может быть большим."""
    want = max(1, min(int(limit or 50), 500))
    out = []
    for line in observability.tail_lines(OUTBOX, want * 2):
        try:
            out.append(json.loads(line))
        except ValueError:
            continue
    return out[-want:]
