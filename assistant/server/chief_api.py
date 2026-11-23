"""HTTP endpoints for the Chief of Staff skill and owner console."""

from __future__ import annotations

from datetime import date
from functools import wraps
from typing import Literal

from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel, Field, ValidationError

from server import chief_day_plan, chief_of_staff as chief, email, leases, note_kind, policy, security, store

router = APIRouter(prefix="/api/chief-of-staff")
Area = Literal["work", "personal"]
PILOT_SOURCES = {"email", "chatzone", "jit"}


def api_errors(fn):
    @wraps(fn)
    def wrapped(*args, **kwargs):
        try:
            return fn(*args, **kwargs)
        except chief.Conflict as exc:
            raise HTTPException(409, str(exc)) from exc
        except (chief.Denied, policy.PolicyDenied) as exc:
            raise HTTPException(403, str(exc)) from exc
        except KeyError as exc:
            raise HTTPException(404, str(exc)) from exc
        except ValidationError as exc:
            raise HTTPException(422, exc.errors(include_context=False, include_input=False)) from exc
        except ValueError as exc:
            raise HTTPException(400, str(exc)) from exc
    return wrapped


def _own(request: Request, operation: str, *, token: bool = False):
    security.require_owner_decision(request, "chief." + operation)
    actor = policy.context_for(request)
    if token and actor.kind != "owner":
        raise chief.Denied("Для изменения полномочий и отправки нужен токен владельца")
    policy.check(policy.Context(kind="owner"), policy.CLASS_MODIFY, what="chief." + operation)
    return actor.kind == "owner"


def _agent(request: Request, area: str, *, write: bool = False,
           source: str = "", entry: chief.Entry | None = None, register: bool = True) -> dict:
    actor = (request.headers.get("X-Assistant-Agent") or "").strip()
    task_id = (request.headers.get("X-Assistant-Task") or "").strip()
    if not actor or not chief._ID_RE.fullmatch(task_id):
        raise chief.Denied("Нужна аренда экземпляра навыка")
    lease = leases.info(task_id) or {}
    if (lease.get("stale") or lease.get("agent") != actor or not lease.get("run_id")
            or lease["run_id"] != request.headers.get("X-Assistant-Run")):
        raise chief.Denied("Нужна актуальная аренда экземпляра навыка")
    task = store.read_task(task_id) or {}
    inputs = task.get("skill_inputs") or {}
    if (task.get("skill") != chief.SKILL or task.get("status") != "in_progress"
            or (register and inputs.get("register_suggestions") is not True)
            or inputs.get("allow_review") is not True or inputs.get("area") != area):
        raise chief.Denied("Запись предложений для этой области выключена у экземпляра навыка")
    if task.get("schedule_parent") == f"skill:{chief.SKILL}" and chief.get_policy()["paused"]:
        raise chief.Denied("Периодический разбор приостановлен")
    if source in PILOT_SOURCES and (area != "work" or inputs.get("use_pilot_sources") is not True):
        raise chief.Denied("Рабочий снимок не разрешён для этого запуска")
    expected = {}
    if inputs.get("ask_review"):
        expected["Чтение источников пилота"] = (
            "1. Читать рабочие источники для этого запуска? — Одобрить чтение")
    if entry:
        steps = [("triage", "Разбор"), ("task_proposal", "Предложения задач"),
                 ("email_draft", "Черновики писем")]
        needed = {"triage"}
        if entry.action == "internal_task":
            needed.add("task_proposal")
        if entry.draft:
            needed.add("email_draft")
        for key, title in steps:
            if key not in needed:
                continue
            if inputs.get(f"allow_{key}") is not True:
                raise chief.Denied(f"Этап «{title}» выключен")
            if inputs.get(f"ask_{key}"):
                expected[title] = "1. Выполнить этап для этого запуска? — Одобрить этот шаг"
    for title, line in expected.items():
        updates = (u["text"].strip().splitlines() for u in reversed(note_kind.owner_updates(task)))
        result = next((lines[1:] for lines in updates
                       if lines and lines[0] in {title, f"{title} (исправлено):"}), None)
        if result != [line]:
            raise chief.Denied(f"Нужно согласие владельца на этап «{title}»")
    action = policy.CLASS_MODIFY if write else policy.CLASS_READ
    policy.check(policy.context_for(request, agent=actor, task_id=task_id), action, what="chief.events")
    return {"actor": actor, "inputs": inputs}


def announce_task(task: dict | None) -> None:
    if task:
        from server.main import _event_loop, _post_event
        _post_event(_event_loop(), {"type": "task:created", "task": task})


def announce_entry(entry: dict) -> None:
    """Событие реестра дел в WebSocket (редизайн реестра, апрув 20.11):
    фронт обновляет карточки мгновенно, бейдж и звук — по переходу в
    «⏳ готово к вашему решению»."""
    if entry.get("status") in {"ARCHIVED", "CANCELLED"}:
        return
    from server.main import _event_loop, _post_event
    _post_event(_event_loop(), {"type": "chief:updated", "entry": entry})


@router.get("")
@api_errors
def board(request: Request, area: Area = "work"):
    _own(request, "read")
    return chief.view(area)


class DayPlanDraft(BaseModel):
    revision: int = Field(ge=0)
    text: str = Field(max_length=32000)


class DayPlanControl(BaseModel):
    revision: int = Field(ge=0)
    action: Literal["start", "pause", "resume"]


@router.get("/day-plans/{day}")
@api_errors
def day_plan(day: date, request: Request, area: Area = "work"):
    _own(request, "day_plan")
    return chief_day_plan.get_plan(area, day)


@router.put("/day-plans/{day}")
@api_errors
def save_day_plan(day: date, data: DayPlanDraft, request: Request, area: Area = "work"):
    _own(request, "day_plan_edit")
    return chief_day_plan.save_plan(area, day, data.revision, data.text)


@router.post("/day-plans/{day}")
@api_errors
def control_day_plan(day: date, data: DayPlanControl, request: Request, area: Area = "work"):
    _own(request, "day_plan_control")
    plan = chief_day_plan.control(area, day, data.revision, data.action)
    if plan["state"] == "running":
        announce_task(chief_day_plan.advance(area, day))
        return chief_day_plan.get_plan(area, day)
    return plan


@router.get("/history")
@api_errors
def history(request: Request, area: Area = "work"):
    _own(request, "history")
    return chief.history(area)


@router.get("/metrics")
@api_errors
def metrics(request: Request, area: Area = "work"):
    _own(request, "metrics")
    return chief.metrics(area)


@router.get("/unlinked-tasks")
@api_errors
def unlinked_tasks(request: Request, area: Area = "work"):
    _own(request, "read_tasks")
    return chief.unlinked_tasks(area=area)


@router.get("/context")
@api_errors
def analysis_context(request: Request, area: Area = "work"):
    run = _agent(request, area)
    allowed_sources = {"note", "task", "skill", "document", "calendar"}
    if area == "work" and run["inputs"].get("use_pilot_sources") is True:
        allowed_sources.update(PILOT_SOURCES)
    return chief.analysis_context(area, allowed_sources)


@router.get("/pilot/access")
@api_errors
def check_pilot_access(request: Request):
    _agent(request, "work", source="email", register=False)
    return {"ok": True}


@router.get("/entries/{entry_id}")
@api_errors
def details(entry_id: str, request: Request):
    _own(request, "history")
    return chief.details(entry_id)


@router.post("/events")
@api_errors
def ingest(entry: chief.Entry, request: Request):
    if request.headers.get("X-Assistant-Agent"):
        run = _agent(request, entry.area, write=True, source=entry.source, entry=entry)
        if entry.source in {"owner", "telegram"}:
            raise chief.Denied("Этот источник недоступен для записи данным запуском")
        if entry.action == "email_send":
            raise chief.Denied("Агент может предложить черновик, канал отправки указывает владелец")
        result = chief.ingest(entry, run["actor"])
    else:
        _own(request, "capture")
        result = chief.ingest(entry, "owner", owner=True)
    if result["entry"]["action"] == "internal_task" and result["entry"]["status"] == "IN_PROGRESS":
        result["entry"], task = chief.execute_internal(result["entry"]["id"])
        announce_task(task)
    if not result.get("duplicate"):
        announce_entry(result["entry"])
    return result


@router.get("/attention")
@api_errors
def attention(request: Request):
    _own(request, "read")
    return chief.attention()


class Product(BaseModel):
    plan: str = Field(default="", max_length=8000)
    answer: str = Field(default="", max_length=8000)
    review: dict | None = None


@router.post("/entries/{entry_id}/product")
@api_errors
def product(entry_id: str, data: Product, request: Request):
    area = chief.details(entry_id)["entry"]["area"]
    run = _agent(request, area, write=True)
    result = chief.submit_product(entry_id, plan=data.plan, answer=data.answer,
                                  review=data.review, actor=run["actor"])
    announce_entry(result)
    return result


class Rework(BaseModel):
    revision: int
    reason: str = Field(min_length=1, max_length=1500)


@router.post("/entries/{entry_id}/rework")
@api_errors
def rework(entry_id: str, data: Rework, request: Request):
    _own(request, "rework")
    result = chief.request_rework(entry_id, data.revision, data.reason)
    announce_entry(result)
    return result


class Sync(BaseModel):
    area: Area
    reports: dict[str, str]


@router.post("/sync")
@api_errors
def sync(data: Sync, request: Request):
    if data.area != "work":
        raise chief.Denied("Текущий пилот охватывает рабочие источники")
    _agent(request, data.area, source="email", write=True)
    return chief.record_sync(data.area, data.reports)


class Edits(BaseModel):
    revision: int
    fields: dict


@router.patch("/entries/{entry_id}")
@api_errors
def edit(entry_id: str, edits: Edits, request: Request):
    _own(request, "edit")
    result = chief.change(entry_id, edits.revision, edits.fields)
    announce_entry(result)
    return result


class Decision(BaseModel):
    revision: int
    decision: Literal["approve", "reject", "defer", "clarify"]
    reason: str = Field(default="", max_length=1500)


@router.post("/entries/{entry_id}/decision")
@api_errors
def decide(entry_id: str, data: Decision, request: Request):
    token = _own(request, "decision")
    entry = chief.details(entry_id)["entry"]
    if data.decision == "approve" and entry["action"] == "email_send":
        _own(request, "send_email", token=True)
        if entry["area"] != "work":
            raise chief.Denied("Отправка доступна для рабочего SMTP-аккаунта")
        account = email.chief_smtp_account(entry["draft"]["account"])
        policy.check(policy.context_for(request), policy.CLASS_EXTERNAL, what="chief.email_send")
    result = chief.decide(entry_id, data.revision, data.decision, data.reason, allow_external=token)
    if result["status"] != "IN_PROGRESS":
        announce_entry(result)
        return result
    if result["action"] == "internal_task":
        result, task = chief.execute_internal(entry_id)
        announce_task(task)
    elif result["action"] == "email_send":
        def send(draft):
            email._smtp_send(account, draft["to"], draft["subject"], draft["body"])
            return True
        result = chief.execute_email(entry_id, send)
    announce_entry(result)
    return result


class EmailEvidence(BaseModel):
    revision: int
    accepted: bool
    evidence: str = Field(min_length=1, max_length=1500)


@router.post("/entries/{entry_id}/email-evidence")
@api_errors
def email_evidence(entry_id: str, data: EmailEvidence, request: Request):
    _own(request, "verify_email", token=True)
    result = chief.reconcile_email(entry_id, data.revision, data.accepted, data.evidence)
    announce_entry(result)
    return result


class Feedback(BaseModel):
    revision: int
    outcome: str
    reason: str = Field(default="", max_length=1500)
    corrected: str = Field(default="", max_length=4000)
    repeatable: bool = False


@router.post("/entries/{entry_id}/feedback")
@api_errors
def feedback(entry_id: str, data: Feedback, request: Request):
    _own(request, "feedback")
    return chief.record_feedback(entry_id, **data.model_dump())


class PolicySettings(BaseModel):
    paused: bool
    levels: dict[str, int]
    revision: int


@router.put("/policy")
@api_errors
def set_policy(data: PolicySettings, request: Request):
    # The owner can stop automation from the local UI even if the token is unavailable.
    current = chief.get_policy()
    stop_only = data.paused and all(current["levels"].get(k) == v for k, v in data.levels.items())
    _own(request, "policy", token=not stop_only)
    return chief.set_policy(**data.model_dump())


@router.get("/rules")
@api_errors
def rules(request: Request, area: Area = "work", category: str = ""):
    if request.headers.get("X-Assistant-Agent"):
        _agent(request, area)
        if category not in chief.CATEGORIES:
            raise ValueError("Укажите категорию правила")
        return chief.applicable_rules(area, category)
    _own(request, "read_rules")
    return {"history": chief.rules(area, category), **chief.applicable_rules(area, category)}


class Rule(BaseModel):
    id: str | None = None
    version: int | None = None
    title: str = Field(min_length=1, max_length=250)
    body: str = Field(min_length=1, max_length=4000)
    source: str = Field(min_length=1, max_length=500)
    retire: bool = False
    category: str
    area: Area


@router.post("/rules")
@api_errors
def save_rule(data: Rule, request: Request):
    _own(request, "rules")
    return chief.save_rule(data.area, data.category, data.model_dump())


class Schedule(BaseModel):
    times: dict[str, str]
    zone: str
    telegram: bool = False
    pilot_minutes: int = 0


@router.put("/schedule")
@api_errors
def set_schedule(data: Schedule, request: Request):
    _own(request, "schedule", token=data.telegram or bool(data.pilot_minutes))
    return chief.set_schedule(**data.model_dump())
