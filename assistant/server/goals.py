"""Автопилот целей (Goal Autopilot) — фича 01/30, T1501.

Долгоживущая сущность Goal над Task: ассистент не просто закрывает задачи,
а итеративно достигает измеримого результата. Детерминированный
управляющий цикл (без удержания LLM-процесса): старт цели создаёт обычную
Task-итерацию через существующий TaskStore; оценка метрики
(GoalEvaluation) с внешними доказательствами решает — достигнуто, нужна
ещё итерация или лимит исчерпан (needs_owner).

Хранилище — один JSON-документ на цель в state/meta/goals/<goal_id>.json
(schema_version 1); чтение всегда с диска, поэтому состояние переживает
рестарт сервера. Ссылка на Task — по task_id, Task не копируется.

Актеры: мутации — владелец либо агент с живой арендой (проверяет
роутер через policy.context_for); незаявленное действие (не из
allowed_actions) отклоняется кодом action_not_allowed.
"""
from __future__ import annotations

import functools
import json
import math
import os
import re
import threading
import uuid
from datetime import datetime, timezone

from server import config, store

SCHEMA_VERSION = 1
MAX_ITERATIONS_LIMIT = 20
MIN_ITERATIONS = 1

GOAL_DRAFT = "draft"
GOAL_ACTIVE = "active"
GOAL_PAUSED = "paused"
GOAL_ACHIEVED = "achieved"
GOAL_NOT_ACHIEVED = "not_achieved"
GOAL_CANCELLED = "cancelled"

RUN_PLANNED = "planned"
RUN_EXECUTING = "executing"
RUN_VERIFYING = "verifying"
RUN_NEEDS_OWNER = "needs_owner"
RUN_ACHIEVED = "achieved"
RUN_NOT_ACHIEVED = "not_achieved"

DIRECTIONS = ("decrease", "increase")
RISK_CLASSES = ("low", "medium", "high")

# Глобальные лимиты автопилота (S4, аудит T2212): потолок поверх лимитов
# конкретной цели — суммарные итерации и создаваемые задачи по всем
# целям, максимальная длительность прогона. Исчерпание -> needs_owner,
# цикл не продолжается молча.
GLOBAL_ITERATION_LIMIT = int(os.environ.get(
    "ASSISTANT_GOAL_GLOBAL_ITERATION_LIMIT", "200"))
GLOBAL_TASK_LIMIT = int(os.environ.get(
    "ASSISTANT_GOAL_GLOBAL_TASK_LIMIT", "300"))
GLOBAL_WALLCLOCK_S = int(os.environ.get(
    "ASSISTANT_GOAL_GLOBAL_WALLCLOCK_S", str(7 * 86400)))
MAX_EVIDENCE_REFS = 20
MAX_EVIDENCE_LEN = 500


# HTTP и планировщик работают в разных потоках одного сервера.
_WRITE_LOCK = threading.RLock()


def _locked(fn):
    @functools.wraps(fn)
    def wrapped(*args, **kwargs):
        with _WRITE_LOCK:
            return fn(*args, **kwargs)
    return wrapped


class GoalError(Exception):
    """Смысловая ошибка цели: человекопонятное сообщение + код."""

    def __init__(self, message: str, code: str = "goal_error"):
        super().__init__(message)
        self.message = message
        self.code = code


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


def _goals_dir():
    return config.META / "goals"


def _goal_path(goal_id: str) -> object:
    safe = re.fullmatch(r"g-[0-9a-f]{8}", goal_id or "")
    if not safe:
        raise GoalError("некорректный goal_id", "bad_goal_id")
    return _goals_dir() / f"{goal_id}.json"


def new_goal_id() -> str:
    return f"g-{uuid.uuid4().hex[:8]}"


# --- Глобальные счётчики автопилота (S4) ---------------------------------

def _counters_path():
    return _goals_dir() / "_counters.json"


def _load_counters() -> dict:
    try:
        return json.loads(_counters_path().read_text(encoding="utf-8"))
    except Exception:
        return dict(tasks_created=0, iterations_started=0)


def _bump_counters(**deltas) -> None:
    c = _load_counters()
    for key, delta in deltas.items():
        c[key] = int(c.get(key) or 0) + delta
    _goals_dir().mkdir(parents=True, exist_ok=True)
    p = _counters_path()
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(c, ensure_ascii=False), encoding="utf-8")
    tmp.replace(p)

# --- Валидация ----------------------------------------------------------------

def _validate(payload: dict) -> dict:
    title = str(payload.get("title") or "").strip()
    if not title:
        raise GoalError("нужен заголовок цели (title)", "title_required")
    direction = str(payload.get("direction") or "decrease")
    if direction not in DIRECTIONS:
        raise GoalError(f"direction должен быть {DIRECTIONS}", "bad_direction")
    baseline = payload.get("baseline")
    target = payload.get("target")
    for name, val in (("baseline", baseline), ("target", target)):
        if not isinstance(val, (int, float)) or isinstance(val, bool) or not math.isfinite(val):
            raise GoalError(f"{name} должен быть числом", "bad_number")
    if direction == "decrease" and not target < baseline:
        raise GoalError("при decrease target должен быть меньше baseline",
                        "bad_target")
    if direction == "increase" and not target > baseline:
        raise GoalError("при increase target должен быть больше baseline",
                        "bad_target")
    raw_limit = payload.get("max_iterations")
    if raw_limit is None:
        raw_limit = 3
    try:
        max_iterations = int(raw_limit)
    except (TypeError, ValueError):
        raise GoalError("max_iterations должен быть целым числом", "bad_limit")
    if not MIN_ITERATIONS <= max_iterations <= MAX_ITERATIONS_LIMIT:
        raise GoalError(
            f"max_iterations должен быть от {MIN_ITERATIONS} до "
            f"{MAX_ITERATIONS_LIMIT}", "bad_limit")
    raw_actions = payload.get("allowed_actions")
    if raw_actions is None:
        raw_actions = ["task.create"]
    actions = [str(a) for a in raw_actions]
    if not actions:
        raise GoalError("allowed_actions не может быть пустым", "bad_actions")
    if "task.create" not in actions:
        raise GoalError(
            "цикл создаёт задачи-итерации: allowed_actions должен "
            "включать task.create", "bad_actions")
    from server import goal_program
    return dict(
        program=goal_program.settings(payload.get("program")),
        title=title,
        owner=str(payload.get("owner") or ""),
        resource_budget=payload.get("resource_budget") or {},
        success_metric=dict(
            criterion_id=str(payload.get("criterion_id") or "m1"),
            direction=direction,
            unit=str(payload.get("unit") or "")),
        baseline=baseline,
        target=target,
        deadline=str(payload.get("deadline") or ""),
        risk_class=str(payload.get("risk_class") or "low"),
        scope=str(payload.get("scope") or ""),
        max_iterations=max_iterations,
        allowed_actions=actions)


# --- Хранилище ----------------------------------------------------------------

def _append(doc: dict, event: str, actor: str, detail: str = "") -> None:
    doc["timeline"].append(dict(
        ts=_now_iso(), actor=actor, event=event, detail=detail))
    doc["updated_at"] = _now_iso()
    _save(doc)


def _save(doc: dict) -> None:
    _goals_dir().mkdir(parents=True, exist_ok=True)
    path = _goals_dir() / f"{doc['goal_id']}.json"
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(doc, ensure_ascii=False, indent=1),
                   encoding="utf-8")
    tmp.replace(path)


def get_goal(goal_id: str) -> dict:
    path = _goal_path(goal_id)
    try:
        return json.loads(path.read_text(encoding="utf-8"))  # type: ignore[union-attr]
    except FileNotFoundError:
        raise GoalError("цель не найдена", "goal_not_found")
    except json.JSONDecodeError:
        raise GoalError("повреждённый документ цели", "goal_corrupted")


def goals_list() -> list:
    out = []
    if not _goals_dir().exists():
        return out
    for p in sorted(_goals_dir().glob("g-*.json")):
        try:
            out.append(json.loads(p.read_text(encoding="utf-8")))
        except (OSError, json.JSONDecodeError):
            continue
    out.sort(key=lambda d: d.get("created_at") or "", reverse=True)
    return out


def _view(doc: dict) -> dict:
    """Публичный вид цели: run и сводка без служебных деталей."""
    run = doc.get("run") or {}
    last_eval = doc["evaluations"][-1] if doc.get("evaluations") else None
    progress = None
    if last_eval is not None and isinstance(last_eval.get("observed_value"),
                                            (int, float)):
        base, tgt = doc["baseline"], doc["target"]
        if base != tgt:
            ratio = (last_eval["observed_value"] - base) / (tgt - base)
            progress = max(0.0, min(1.0, ratio))
    if (doc.get("program") or {}).get("monthly_profit") and doc["status"] != GOAL_ACHIEVED:
        from server import economic_evaluator
        actual = ((run.get("program") or {}).get("economics") or {}).get("actual")
        if actual and actual["month"] != economic_evaluator.closed_month():
            actual = None
        if progress is not None:
            progress = (min(progress, max(0., actual["net"] / doc["program"]["monthly_profit"]))
                        if actual else None)
    if progress == 1 and doc.get("program") and doc["status"] != GOAL_ACHIEVED:
        progress = None
    search = None
    if run:
        from server import goal_search
        search = goal_search.summary(doc)
    from server import goal_program
    return dict(
        program=doc.get("program"), portfolio=goal_program.summary(doc),
        search=search, schema_version=doc["schema_version"],
        goal_id=doc["goal_id"], revision=doc["revision"], title=doc["title"],
        success_metric=doc["success_metric"], baseline=doc["baseline"],
        target=doc["target"], deadline=doc.get("deadline") or "",
        risk_class=doc.get("risk_class") or "low", scope=doc.get("scope") or "",
        owner=doc.get("owner") or "", resource_budget=doc.get("resource_budget") or {},
        max_iterations=doc["max_iterations"],
        allowed_actions=doc["allowed_actions"], status=doc["status"],
        spec=doc.get("spec"),
        run=dict(run) if run else None, progress=progress,
        last_evaluation=last_eval, created_at=doc["created_at"],
        updated_at=doc["updated_at"])


# --- Сценарии -----------------------------------------------------------------

def create_goal(payload: dict, actor: str = "owner") -> dict:
    fields = _validate(payload or {})
    doc = dict(
        schema_version=SCHEMA_VERSION,
        goal_id=new_goal_id(), revision=1,
        created_at=_now_iso(), updated_at=_now_iso(), actor=actor,
        status=GOAL_DRAFT, run=None, evaluations=[], timeline=[])
    doc.update(fields)
    try:
        from server import goal_spec
        doc["spec"] = goal_spec.build_spec(payload or {}, fields)
    except Exception:
        pass  # UNDERSTAND не блокирует создание цели
    _append(doc, "created", actor, f"baseline={doc['baseline']}, "
            f"target={doc['target']}")
    return _view(doc)


@_locked
def update_goal(goal_id: str, payload: dict, actor: str = "owner") -> dict:
    """Редактирование цели. Разрешено только черновику: после старта метрика
    зафиксирована — менять её «на ходу» значило бы обесценить baseline."""
    doc = get_goal(goal_id)
    if doc["status"] != GOAL_DRAFT:
        raise GoalError(
            f"редактировать можно только черновик (статус цели «{doc['status']}»)",
            "bad_status")
    fields = _validate(payload or {})
    doc.update(fields)
    doc["revision"] += 1
    try:
        from server import goal_spec
        doc["spec"] = goal_spec.build_spec(payload or {}, fields)
    except Exception:
        pass  # UNDERSTAND не блокирует правку цели
    _append(doc, "updated", actor, f"baseline={doc['baseline']}, "
            f"target={doc['target']}")
    return _view(doc)


def _require_active(doc: dict) -> None:
    if doc["status"] == GOAL_ACTIVE and doc.get("run"):
        return
    raise GoalError(
        f"действие недоступно в статусе цели «{doc['status']}»",
        "bad_status")


@_locked
def start_goal(goal_id: str, actor: str = "owner") -> dict:
    doc = get_goal(goal_id)
    if doc["status"] != GOAL_DRAFT or doc.get("run"):
        raise GoalError("цель уже запущена (повторный старт)", "already_started")
    if doc.get("program") and actor != "owner":
        raise GoalError("Программу запускает владелец", "owner_required")
    _assert_allowed(doc, "task.create", actor)
    plan_doc = _refresh_plan(doc)  # PLAN: ExecutionPlan первой итерации
    from server import goal_search
    focus = goal_search.FIRST_STEP
    if doc.get("program"):
        stop = _limit_stop(doc, {})
        if stop:
            raise GoalError(stop, "bad_limit")
        focus = "Исследовать доступные направления, проверить источники и отобрать гипотезы"
    task_id = _create_iteration_task(doc, actor, plan_doc, focus=focus)
    _bump_counters(iterations_started=1)
    doc["status"] = GOAL_ACTIVE
    doc["run"] = dict(
        run_id=f"gr-{uuid.uuid4().hex[:8]}", goal_id=goal_id,
        stage=RUN_EXECUTING, iteration=1, task_ids=[task_id],
        evidence_refs=[], last_evaluation=None, plan=plan_doc,
        next_action=focus, focus=focus, step_started_at=_now_iso(),
        started_at=_now_iso())
    if doc.get("program"):
        from server import goal_program
        doc["run"]["program"] = goal_program.new_state(doc)
    doc["revision"] += 1
    _append(doc, "started", actor, f"iteration=1, task={task_id}")
    _emit("GOAL_PLANNED", goal_id,
          dict(mode=plan_doc.get("mode"),
               skills=[s.get("name") for s in plan_doc.get("skills") or []]))
    return _view(doc)


def _assert_allowed(doc: dict, action: str, actor: str) -> None:
    if action not in (doc.get("allowed_actions") or []):
        _append(doc, "action_blocked", actor,
                f"действие «{action}» не заявлено в allowed_actions")
        raise GoalError(
            f"действие «{action}» не заявлено в allowed_actions цели",
            "action_not_allowed")


def _refresh_plan(doc: dict) -> dict:
    """PLAN (фаза 2): ExecutionPlan от Intelligent Planner. Сбой
    планировщика не блокирует запуск цели — итерация без врезки."""
    try:
        from server import goal_planner
        return goal_planner.build_plan(doc)
    except Exception:
        return dict(mode="", warnings=["планировщик недоступен"])


def _emit(etype: str, goal_id: str, payload: dict) -> None:
    try:
        from server import events
        events.emit(etype, task_id=None,
                    payload=dict(goal_id=goal_id, **payload))
    except Exception:
        pass  # событие не валит сценарий цели


def _create_iteration_task(doc: dict, actor: str,
                           plan_doc: dict | None = None,
                           context_note: str = "", focus: str = "", choice: dict | None = None) -> str:
    # номер итерации = число созданных задач + 1: run.iteration
    # инкрементируется при неудачной оценке, поэтому старый +1 к нему
    # завышал номер задачи-итерации (off-by-one, найден в фазах 1-2)
    n = len((doc.get("run") or {}).get("task_ids") or []) + 1
    unit = doc["success_metric"].get("unit") or ""
    from server import goal_search
    text = (f"🎯 Цель: «{doc['title']}» — итерация {n}. "
            f"Целевое значение {doc['target']} {unit}.\n\n"
            + goal_search.brief(doc, focus))
    choice = choice or {}
    tags = ["goal-autopilot", doc["goal_id"]]
    if doc.get("program"):
        from server import goal_program
        tags.extend(["research", "goal-program"])
        text += "\n\n" + goal_program.brief(doc, choice)
    if context_note:
        text += "\n\nКонтекст адаптации: " + context_note
    if plan_doc:
        try:
            from server import goal_planner
            hint = goal_planner.iteration_hint(plan_doc)
            if hint:
                text += "\n\nПланировщик цели:\n" + hint
        except Exception:
            pass
    text += _result_context_block(doc)
    marker = f"goal-step:{doc['goal_id']}:{n}"
    # Восстановление после остановки между созданием задачи и записью цели.
    previous = next((t for t in store.list_tasks(tag=doc["goal_id"], queue_order=False)
                     if marker in (t.get("context_links") or [])), None)
    if previous:
        return previous["id"]
    from server import agents
    tool_runner = (choice.get("method") == "tool" and agents.is_enabled("codex")
                   and not agents.flags_error() and "codex" in config.AGENT_LOOP_AGENTS)
    task = store.create_task(text=text, source="goal", tags=tags, context_links=[marker],
                             importance=choice.get("importance", "normal"),
                             runner="codex" if tool_runner else None,
                             allow_duplicate=True)
    _bump_counters(tasks_created=1)
    return task["id"]


def _result_context_block(doc: dict) -> str:
    """Фаза 4 (Result Understanding): нормализованная сводка результатов
    предыдущих итераций для исполнителя следующей. Оригиналы не трогаются,
    большие данные — ссылками на артефакты. Сбой нормализации не блокирует
    создание задачи-итерации."""
    try:
        from server import result_understanding
        ctx = result_understanding.build_goal_context(doc["goal_id"],
                                                      limit_iterations=2)
        its = ctx.get("iterations") or []
        if not its:
            return ""
        lines = ["\n\nНормализованные результаты предыдущих итераций:"]
        for it in its:
            lines.append(
                f"- {it['task_id']}: outcome={it['outcome'] or '—'}, "
                f"качество={it['quality_status'] or '—'}"
                + (f", свидетельствует о цели" if it.get("goal_indicating")
                   else ""))
            if it.get("summary"):
                lines.append(f"  сводка: {it['summary'][:300]}")
            for f in (it.get("verified_findings") or [])[:3]:
                lines.append(f"  подтверждено: {f}")
            for lim in (it.get("limitations") or [])[:3]:
                lines.append(f"  ограничение: {lim}")
            if it.get("artifacts"):
                lines.append("  артефакты: " + ", ".join(
                    f"{a.get('artifact_id')}({a.get('kind')})"
                    for a in it["artifacts"][:5]))
        return "\n" + "\n".join(lines)
    except Exception:
        return ""


def _validate_evidence(evidence_refs) -> list:
    """Валидация доказательств (S4, аудит T2212): непустые строки,
    лимит количества и длины; task:-рефы должны указывать на
    существующую задачу, file:-рефы — на существующий файл. Прочие
    схемы (URL, дашборд) — внешние строки без проверки доступности."""
    if isinstance(evidence_refs, str):
        evidence_refs = [evidence_refs]
    if not isinstance(evidence_refs, list) or not evidence_refs:
        raise GoalError("нужны evidence_refs (внешние доказательства)",
                        "evidence_required")
    refs = []
    for raw in evidence_refs:
        s = str(raw or "").strip()
        if not s:
            raise GoalError("пустой evidence_ref", "bad_evidence")
        if len(s) > MAX_EVIDENCE_LEN:
            raise GoalError(
                f"evidence_ref длиннее {MAX_EVIDENCE_LEN} символов",
                "bad_evidence")
        if s.startswith("task:"):
            tid = s[5:]
            if not (store.read_task(tid)
                    or store.find_task_by_short_id(tid)):
                raise GoalError(
                    f"evidence task:{tid} не указывает на "
                    "существующую задачу", "bad_evidence")
        elif s.startswith("file:") and not os.path.exists(s[5:]):
            raise GoalError(
                f"evidence file:{s[5:]} не найден на диске",
                "bad_evidence")
        refs.append(s)
    if len(refs) > MAX_EVIDENCE_REFS:
        raise GoalError(
            f"слишком много evidence_refs ({len(refs)} > "
            f"{MAX_EVIDENCE_REFS})", "bad_evidence")
    return refs


def _run_elapsed_s(run: dict) -> float:
    try:
        started = datetime.fromisoformat(str(run.get("started_at") or ""))
        return (datetime.now(timezone.utc) - started).total_seconds()
    except (ValueError, TypeError):
        return 0.0


def _window_elapsed_s(run: dict) -> float:
    return _run_elapsed_s(dict(started_at=run.get("window_started_at") or run.get("started_at")))


def _limit_stop(doc: dict, run: dict) -> str | None:
    """Глобальные лимиты и бюджет (S4): причина остановки или None.
    Вызывается после неудачной оценки, до планирования следующей итерации."""
    counters = _load_counters()
    if int(counters.get("iterations_started") or 0) >= GLOBAL_ITERATION_LIMIT:
        return (f"глобальный лимит итераций автопилота исчерпан "
                f"({GLOBAL_ITERATION_LIMIT}): решение владельца")
    if int(counters.get("tasks_created") or 0) >= GLOBAL_TASK_LIMIT:
        return (f"глобальный лимит создаваемых задач исчерпан "
                f"({GLOBAL_TASK_LIMIT}): решение владельца")
    elapsed = _run_elapsed_s(run)
    if not doc.get("program") and _window_elapsed_s(run) >= GLOBAL_WALLCLOCK_S:
        return (f"прогон цели длится {int(_window_elapsed_s(run))} c >= глобального "
                f"потолка {GLOBAL_WALLCLOCK_S} c: решение владельца")
    deadline = str(doc.get("deadline") or "")
    if deadline:
        try:
            dl = datetime.fromisoformat(deadline)
            if dl.tzinfo is None:
                dl = dl.replace(tzinfo=timezone.utc)
            if dl < datetime.now(timezone.utc):
                return "срок цели (deadline) истёк: решение владельца"
        except (ValueError, TypeError):
            pass
    budget = doc.get("resource_budget") or {}
    max_tasks = budget.get("max_tasks")
    if isinstance(max_tasks, int) \
            and len(run.get("task_ids") or []) >= max_tasks:
        return (f"бюджет цели по задачам исчерпан (max_tasks={max_tasks}): "
                "решение владельца")
    max_s = budget.get("max_wallclock_s")
    if isinstance(max_s, int) and elapsed >= max_s:
        return (f"бюджет времени цели исчерпан (max_wallclock_s={max_s}): "
                "решение владельца")
    return None


@_locked
def evaluate_goal(goal_id: str, observed_value, evidence_refs,
                  actor: str = "owner", note: str = "", *,
                  task_id: str = "", report: dict | None = None) -> dict:
    """Привилегированный серверный вызов: фиксирует GoalEvaluation и
    детерминированно решает дальнейший шаг цикла."""
    doc = get_goal(goal_id)
    if doc["status"] != GOAL_ACTIVE:
        raise GoalError(
            f"оценка недоступна в статусе цели «{doc['status']}» "
            "(цикл приостановлен или завершён)", "bad_status")
    run = doc.get("run")
    if not run:
        raise GoalError("у цели нет активного прогона", "no_run")
    from server import goal_search
    current = run["task_ids"][-1]
    # Повторная сдача после доработки (g-3f9fd74b, 21.12): в needs_owner
    # принимаем оценку, только если у программной цели есть pending-отчёт,
    # отклонённый независимой проверкой, — исполнитель исправил отчёт и
    # досдаёт его штатно. Инвариант «одна оценка на попытку» держит
    # goal_program.prepare (attempt/review_count). Терминальный стоп
    # (лимиты, бюджет, дедлайн — _limit_stop) поверх живого pending
    # (goal_loop ставит needs_owner через observe_run, pending не снимая)
    # сдачу НЕ открывает (находка ревью T4190): решение владельца.
    rework = bool(doc.get("program")) and bool(run.get("pending")) \
        and run["stage"] == RUN_NEEDS_OWNER
    if rework and _limit_stop(doc, run):
        rework = False
    if run["stage"] not in (RUN_EXECUTING, RUN_VERIFYING) and not rework:
        raise GoalError("Эту проверку уже учли. Дождитесь следующего шага.", "bad_status")
    if (task_id and task_id != current) or (actor != "owner" and not task_id):
        raise GoalError("Оценка относится к другой задаче", "stale_iteration")
    check = goal_search.report(report)
    if not isinstance(observed_value, (int, float)) or isinstance(observed_value, bool) or not math.isfinite(observed_value):
        raise GoalError("observed_value должен быть числом", "bad_number")
    evidence_refs = _validate_evidence(evidence_refs)
    older = set(run["task_ids"][:-1])
    if not task_id and any(ref.removeprefix("task:") in older for ref in evidence_refs):
        raise GoalError("Для старых доказательств укажите текущую задачу", "stale_iteration")
    direction = doc["success_metric"]["direction"]
    passed = (observed_value <= doc["target"] if direction == "decrease"
              else observed_value >= doc["target"])
    if passed and all(ref.startswith("task:") for ref in evidence_refs):
        raise GoalError("Для достижения цели нужен источник измерения помимо задачи",
                        "evidence_required")
    required = [c for c in (doc.get("spec") or {}).get("success_criteria", [])
                if c.get("kind") == "check"]
    if passed and required:
        proof = check.get("checks", [])
        if len(proof) != len(required) or any(
                ref not in evidence_refs or ref.startswith("task:") for ref in proof):
            raise GoalError("Укажите в report.checks источник для каждой обязательной проверки",
                            "evidence_required")
    evaluation = dict(
        task_id=current, focus=run.get("focus", ""), report=check,
        progress_kind=goal_search.progress(doc, observed_value, evidence_refs, check),
        criterion_id=doc["success_metric"]["criterion_id"],
        observed_value=observed_value, evidence_refs=list(evidence_refs),
        passed=passed, checked_at=_now_iso(), note=str(note or ""))
    if doc.get("program"):
        from server import goal_program
        return goal_program.prepare(doc, evaluation, report or {}, actor)
    return _commit_evaluation(doc, evaluation, actor)


def _commit_evaluation(doc: dict, evaluation: dict, actor: str) -> dict:
    from server import goal_search
    goal_id, run = doc["goal_id"], doc["run"]
    observed_value, passed = evaluation["observed_value"], evaluation["passed"]
    evidence_refs = evaluation["evidence_refs"]
    doc["evaluations"].append(evaluation)
    run["stage"] = RUN_VERIFYING
    run["last_evaluation"] = evaluation
    run["evidence_refs"] = list(evidence_refs)

    if passed:
        run["stage"] = RUN_ACHIEVED
        run["next_action"] = "цель достигнута"
        doc["status"] = GOAL_ACHIEVED
        doc["revision"] += 1
        _append(doc, "achieved", actor,
                f"observed={observed_value}, target={doc['target']}")
        # Фаза 6 (§6.3): удачный подход — в память (practice, proposed,
        # с пометкой о единичности наблюдения); сбой записи не мешает цели
        try:
            from server import goal_knowledge
            plan_doc = run.get("plan") or {}
            tools = [s.get("name") for s in plan_doc.get("skills") or []
                     if s.get("name")]
            goal_knowledge.record_lesson(
                goal_id,
                strategy=", ".join(tools) or str(plan_doc.get("mode") or
                                                  "базовый воркфлоу"),
                outcome="success",
                observed=observed_value, target=doc["target"],
                tools=tools,
                evidence_refs=list(evaluation["evidence_refs"]),
                task_class=str(doc.get("scope") or ""),
                actor=actor)
        except Exception:
            pass
        return _view(doc)

    run["iteration"] = len(run["task_ids"]) + 1
    if not doc.get("program") and run["iteration"] > doc["max_iterations"]:
        run["stage"] = RUN_NEEDS_OWNER
        run["next_action"] = f"Исчерпан лимит проверок ({doc['max_iterations']})."
        doc["status"] = GOAL_ACTIVE  # цель жива, ждёт решения владельца
        doc["revision"] += 1
        _append(doc, "needs_owner", actor,
                f"iteration={run['iteration']} > max_iterations="
                f"{doc['max_iterations']}, observed={observed_value}")
        _emit("GOAL_NEEDS_OWNER", goal_id, dict(title=doc["title"],
              reason=f"Исчерпан лимит проверок. Результат {observed_value} при цели {doc['target']}. "
                     + goal_search.question(doc)))
        return _view(doc)

    # S4: глобальные лимиты и бюджет цели — исчерпание -> needs_owner
    stop = _limit_stop(doc, run)
    if stop:
        run["stage"] = RUN_NEEDS_OWNER
        run["next_action"] = stop
        doc["revision"] += 1
        _append(doc, "needs_owner", actor, stop)
        _emit("GOAL_NEEDS_OWNER", goal_id, dict(title=doc["title"], reason=stop))
        return _view(doc)

    # критерий не достигнут, лимит есть: следующая ограниченная итерация
    run["stage"] = RUN_PLANNED
    run["next_action"] = "Сверяю результат с предыдущими проверками и выбираю новый подход"
    doc["revision"] += 1
    _append(doc, "evaluation_failed", actor,
            f"observed={observed_value}, iteration={run['iteration']}/"
            f"{doc['max_iterations']}")
    return _view(doc)


@_locked
def next_iteration(goal_id: str, actor: str = "owner", note: str = "", *,
                   choice: dict | None = None, renew_window: bool = False,
                   max_iterations: int | None = None, revision: int | None = None,
                   enroll: dict | None = None) -> dict:
    """Запускаем только один шаг. Продление — явное решение владельца."""
    from server import goal_search
    doc = get_goal(goal_id)
    _require_active(doc)
    run = doc["run"]
    if revision is not None and revision != doc["revision"]:
        raise GoalError("Цель изменилась. Обновите карточку.", "stale_iteration")
    if run["stage"] not in (RUN_PLANNED, RUN_NEEDS_OWNER):
        raise GoalError("Следующий шаг уже запущен или недоступен", "bad_stage")
    if actor != "owner" and (run["stage"] == RUN_NEEDS_OWNER or renew_window
                             or max_iterations is not None):
        raise GoalError("Требуется ответ владельца", "owner_required")
    _assert_allowed(doc, "task.create", actor)
    task = store.read_task(run["task_ids"][-1]) or {}
    if task.get("id") != run["task_ids"][-1]:
        raise GoalError("Не удалось прочитать предыдущую задачу. Проверю её ещё раз.", "task_unavailable")
    if (task.get("status") in ("in_progress", "review", "needs_review", "waits_owner")
            or ((doc.get("program") or enroll is not None) and task.get("status") in ("open", "scheduled"))):
        raise GoalError("Предыдущая задача ещё не завершена", "bad_stage")
    if enroll is not None:
        from server import goal_program
        if actor != "owner" or revision is None:
            raise GoalError("Перевести цель в программу может только владелец", "owner_required")
        if run["stage"] != RUN_NEEDS_OWNER or doc.get("program") or renew_window:
            raise GoalError("Для перехода нужна остановленная разовая цель", "bad_stage")
        if type(max_iterations) is not int or not 1 <= max_iterations <= MAX_ITERATIONS_LIMIT:
            raise GoalError("Укажите лимит на семь дней", "bad_limit")
        doc["program"] = goal_program.settings(enroll)
        doc["max_iterations"] = max_iterations
        run["program"] = goal_program.new_state(doc)
        run["program"].update(day_used=0, window_used=0)
        run["window_started_at"] = _now_iso()
    elif max_iterations is not None:
        if type(max_iterations) is not int or not doc["max_iterations"] < max_iterations <= MAX_ITERATIONS_LIMIT:
            raise GoalError(f"Новый лимит должен быть больше текущего и не выше {MAX_ITERATIONS_LIMIT}",
                            "bad_limit")
        doc["max_iterations"] = max_iterations
    if doc.get("program") and enroll is None and (renew_window or max_iterations is not None):
        raise GoalError("Действуют лимиты программы, они обновляются по календарю", "bad_limit")
    if renew_window:
        if _window_elapsed_s(run) < GLOBAL_WALLCLOCK_S:
            raise GoalError("Текущий срок ещё не истёк", "bad_stage")
        run["window_started_at"] = _now_iso()
    if run["stage"] == RUN_NEEDS_OWNER and not note.strip():
        raise GoalError("Сначала ответьте на вопрос по цели", "answer_required")
    stop = _limit_stop(doc, run)
    if stop:
        raise GoalError(stop, "bad_limit")
    if doc.get("program"):
        from server import goal_program
        when = goal_program.due(doc, datetime.now(timezone.utc))
        if when and actor == "owner" and note.strip() and run["stage"] == RUN_NEEDS_OWNER:
            run.update(deferred_answer=note.strip(), waiting_until=when, stage=RUN_PLANNED,
                       next_action="Ответ сохранён. Продолжу, когда появятся данные и освободится лимит")
            doc["revision"] += 1
            _append(doc, "answer_scheduled", actor, when)
            return _view(doc)
        if when:
            raise GoalError("До следующего доступного периода новые задачи не запускаются",
                            "bad_limit")
    elif len(run["task_ids"]) >= doc["max_iterations"]:
        raise GoalError("Достигнут лимит проверок. Укажите новый лимит.", "bad_limit")
    if choice is None:
        choice = goal_search.direction(doc, "RESEARCH") or dict(
            action="REPLAN", focus="Проверить предложенный владельцем вариант")
    if actor == "owner" and note.strip():
        run["owner_guidance"] = note.strip()
        choice = dict(action="OWNER_INPUT", focus=note.strip(),
                      method="discovery" if enroll is not None else "validation")
        note = "Ответ владельца: " + note.strip()
    focus = choice["focus"]
    plan_doc = _refresh_plan(doc)  # ре-план следующей итерации
    task_id = _create_iteration_task(doc, actor, plan_doc,
                                     context_note=note, focus=focus, choice=choice)
    if doc.get("program"):
        state = run["program"]
        state["window_used"] += 1
        state["day_used"] += 1
        state["method"] = choice.get("method", "validation")
        state["candidate"] = choice.get("candidate") if isinstance(choice.get("candidate"), dict) else None
        state["next_at"] = ""
        pending = run.pop("pending", None)
        if pending:
            # Keep provenance when a later investigation replaces an unaccepted
            # measurement. Never merge it into evaluations or programme history.
            from server import results
            previous = run["task_ids"][-1]
            full = results.read_result_full(previous) or {}
            run.setdefault("unconfirmed", []).append(dict(
                task_id=previous, at=_now_iso(),
                reason=choice.get("recovery_reason") or (full.get("meta") or {}).get("finalized_reason") or run["next_action"],
                note=("" if choice.get("action") == "NEW_RESEARCH" else
                      str((pending.get("evaluation") or {}).get("note") or "")[:500])))
        elif choice.get("action") == "NEW_SOURCE":
            run.setdefault("unconfirmed", []).append(dict(
                task_id=run["task_ids"][-1], at=_now_iso(),
                reason="Не удалось получить измерение. Ассистент сменил подход.",
                note=str(task.get("result") or "")[:500]))
    _bump_counters(iterations_started=1)
    run["stage"] = RUN_EXECUTING
    run["task_ids"].append(task_id)
    run["iteration"] = len(run["task_ids"])
    run["step_started_at"] = _now_iso()
    run["stage_since"] = run["step_started_at"]
    run["focus"] = focus
    run.setdefault("adapt_actions", []).append(dict(**choice, task_id=task_id))
    run.pop("warning", None)
    run.pop("waiting_until", None)
    run.pop("deferred_answer", None)
    run.pop("checkpoint", None)
    run.pop("task_read_gap", None)
    run["plan"] = plan_doc
    run["next_action"] = focus
    doc["revision"] += 1
    _emit("GOAL_PLANNED", goal_id,
          dict(mode=plan_doc.get("mode"),
               skills=[s.get("name") for s in plan_doc.get("skills") or []]))
    _append(doc, "iteration_started", actor,
            f"iteration={run['iteration']}, task={task_id}"
            + (f", max_iterations={max_iterations}" if max_iterations is not None else "")
            + (", program_started" if enroll is not None else "")
            + (", window_renewed" if renew_window else "")
            + (f", adapt_note={str(note or '')[:200]}" if note else ""))
    return _view(doc)


@_locked
def pause_goal(goal_id: str, actor: str = "owner") -> dict:
    doc = get_goal(goal_id)
    if doc["status"] != GOAL_ACTIVE:
        raise GoalError("пауза доступна только для активной цели",
                        "bad_status")
    doc["status"] = GOAL_PAUSED
    doc["revision"] += 1
    _append(doc, "paused", actor)
    return _view(doc)


@_locked
def resume_goal(goal_id: str, actor: str = "owner") -> dict:
    doc = get_goal(goal_id)
    if doc["status"] != GOAL_PAUSED:
        raise GoalError("продолжить можно только приостановленную цель",
                        "bad_status")
    doc["status"] = GOAL_ACTIVE
    doc["revision"] += 1
    _append(doc, "resumed", actor)
    return _view(doc)


@_locked
def close_not_achieved(goal_id: str, actor: str = "owner") -> dict:
    """Решение владельца: закрыть цель как недостигнутую (после needs_owner
    или неудачных итераций). Созданные задачи не переписываются."""
    doc = get_goal(goal_id)
    if doc["status"] == GOAL_NOT_ACHIEVED:
        return _view(doc)  # идемпотентность: повторное закрытие — состояние
    if doc["status"] not in (GOAL_ACTIVE, GOAL_PAUSED):
        raise GoalError(
            "закрыть как not_achieved можно активную или приостановленную "
            "цель", "bad_status")
    doc["status"] = GOAL_NOT_ACHIEVED
    if doc.get("run"):
        doc["run"]["stage"] = RUN_NOT_ACHIEVED
        doc["run"]["next_action"] = "цель закрыта владельцем как недостигнутая"
    doc["revision"] += 1
    _append(doc, "not_achieved", actor)
    return _view(doc)


@_locked
def cancel_goal(goal_id: str, actor: str = "owner") -> dict:
    doc = get_goal(goal_id)
    if doc["status"] in (GOAL_CANCELLED, GOAL_ACHIEVED, GOAL_NOT_ACHIEVED):
        return _view(doc)  # идемпотентность: повторная отмена — текущее состояние
    if doc["status"] == GOAL_DRAFT:
        doc["status"] = GOAL_CANCELLED
        doc["revision"] += 1
        _append(doc, "cancelled", actor)
        return _view(doc)
    # активная/приостановленная цель: внешних действий цикл не выполняет
    # (только внутренние задачи), поэтому отмена безопасна; состояние
    # созданных задач не переписывается — они остаются в очереди как есть.
    doc["status"] = GOAL_CANCELLED
    if doc.get("run"):
        doc["run"]["stage"] = RUN_NOT_ACHIEVED
        doc["run"]["next_action"] = "цель отменена владельцем"
    doc["revision"] += 1
    _append(doc, "cancelled", actor)
    return _view(doc)


def timeline(goal_id: str) -> list:
    return get_goal(goal_id).get("timeline") or []


@_locked
def observe_run(goal_id: str, *, stage: str, next_action: str, event: str,
                detail: str = "", actor: str = "goal-loop") -> dict | None:
    """Контролируемая мутация прогона из наблюдателя (goal_loop): обновляет
    stage/next_action и фиксирует событие в timeline. None — наблюдение
    уже учтено (идемпотентность по паре stage+next_action)."""
    if stage not in (RUN_PLANNED, RUN_EXECUTING, RUN_VERIFYING,
                     RUN_NEEDS_OWNER):
        raise GoalError(f"недопустимая стадия прогона «{stage}»", "bad_stage")
    doc = get_goal(goal_id)
    run = doc.get("run")
    if not run or doc["status"] != GOAL_ACTIVE:
        return None
    if run["stage"] in (RUN_ACHIEVED, RUN_NOT_ACHIEVED):
        return None
    if run["stage"] == stage and run.get("next_action") == next_action:
        return None  # уже зафиксировано предыдущим тиком
    run["stage"] = stage
    if stage == RUN_NEEDS_OWNER:
        run.pop("waiting_until", None)
        run.pop("warning", None)
    run["stage_since"] = _now_iso()
    run["next_action"] = next_action
    doc["revision"] += 1
    _append(doc, event, actor, detail)
    return _view(doc)
