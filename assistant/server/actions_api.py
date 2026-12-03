"""API предпросмотра последствий (Dry Run) — фича 21/30, T1499.

POST /api/actions/preview            — построить ActionPlan (без изменений состояния)
POST /api/actions/{plan_id}/approve  — одобрить владельцем (агенту запрещено)
POST /api/actions/{plan_id}/apply    — исполнить утверждённый план
POST /api/actions/{plan_id}/cancel   — отменить план владельцем
GET  /api/actions                    — список планов
GET  /api/actions/{plan_id}          — состояние плана
GET  /api/actions/{plan_id}/audit    — журнал событий плана

Права: preview/apply — владелец либо агент с живой арендой (Policy Engine,
класс Modify — «не работай без аренды»); approve/cancel — только владелец
(security.require_owner_decision: агент не одобряет собственный план).
"""
from fastapi import APIRouter, HTTPException, Request

from server import actions, policy, security as security_mod

router = APIRouter(prefix="/api/actions", tags=["actions"])


def _actor(request: Request) -> tuple:
    """Актор по конвенции локального режима (ADR-0002): не-агентный loopback =
    владелец (web-UI); заголовок X-Assistant-Agent + живая аренда = агент —
    kind берётся из Policy Engine (context_for), поэтому заголовок без живой
    аренды НЕ даёт прав агента; не-локальный вызов — только с owner-токеном.
    Иначе unattributed (403)."""
    agent = (request.headers.get("x-assistant-agent") or "").strip()
    ctx = policy.context_for(
        request, agent=agent,
        task_id=(request.headers.get("x-assistant-task") or "").strip())
    if ctx.kind == "owner":
        return "owner", "owner", ctx
    if agent:
        # назвался агентом: живая аренда = агент, иначе unattributed
        # (как в policy.context_for: имя уйдёт в audit, прав не даст)
        return ctx.kind, ctx.agent or agent, ctx
    client = (request.client.host if request.client else "") or ""
    expected = security_mod.bridge_expected_token()
    owner_token = expected and security_mod.bridge_token(request) == expected
    if security_mod._is_local_client(client) or owner_token:
        return "owner", "owner", ctx
    return "unattributed", "", None


@router.post("/preview")
def action_preview(payload: dict, request: Request):
    """Построить предпросмотр: tool_id, actions (шаги), title?, ttl_s?,
    task_id? Состояние объектов не меняется — только расчёт diff и рисков."""
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "предпросмотр требует владельца или агента "
                                 "с живой арендой (X-Assistant-Agent)")
    try:
        plan = actions.preview(
            tool_id=str((payload or {}).get("tool_id") or ""),
            actions=(payload or {}).get("actions") or [],
            requester=actor,
            task_id=str((payload or {}).get("task_id") or ""),
            title=str((payload or {}).get("title") or ""),
            ttl_s=(payload or {}).get("ttl_s"),
            risk=str((payload or {}).get("risk") or ""))
    except actions.ActionError as e:
        status = 404 if e.code in ("unknown_target", "plan_not_found") else 400
        raise HTTPException(status, {"code": e.code, "message": e.message})
    return plan


@router.get("")
def actions_list(status: str = ""):
    """Список планов (новые сверху; read — всем локальным)."""
    out = actions.plans_list()
    if status:
        out = [p for p in out if p.get("status") == status]
    return {"plans": out}


@router.get("/{plan_id}")
def action_get(plan_id: str):
    st = actions.plan_state(plan_id)
    if not st:
        raise HTTPException(404, "план не найден")
    return actions._view(st)


@router.get("/{plan_id}/audit")
def action_audit(plan_id: str):
    st = actions.plan_state(plan_id)
    if not st:
        raise HTTPException(404, "план не найден")
    return {"plan_id": plan_id, "events": actions.audit_trail(plan_id)}


@router.post("/{plan_id}/approve")
def action_approve(plan_id: str, payload: dict, request: Request):
    """Одобрение владельца, привязанное к hash плана. Агент (атрибуция
    X-Assistant-Agent) не может одобрить собственный план."""
    security_mod.require_owner_decision(request, "actions.approve")
    try:
        return actions.approve(plan_id, comment=str((payload or {}).get("comment") or ""))
    except actions.ActionError as e:
        status = 404 if e.code == "plan_not_found" else \
            409 if e.code in ("plan_already_applied", "plan_already_approved",
                              "plan_stale") else 400
        raise HTTPException(status, {"code": e.code, "message": e.message})


@router.post("/{plan_id}/cancel")
def action_cancel(plan_id: str, payload: dict, request: Request):
    security_mod.require_owner_decision(request, "actions.cancel")
    try:
        return actions.cancel(plan_id, comment=str((payload or {}).get("comment") or ""))
    except actions.ActionError as e:
        status = 404 if e.code == "plan_not_found" else \
            409 if e.code == "plan_already_applied" else 400
        raise HTTPException(status, {"code": e.code, "message": e.message})


@router.post("/{plan_id}/apply")
def action_apply(plan_id: str, payload: dict, request: Request):
    """Исполнение утверждённого плана: idempotency_key обязателен; повторный
    вызов с тем же ключом возвращает прежний результат, не исполняя план."""
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "исполнение требует владельца или агента "
                                 "с живой арендой (X-Assistant-Agent)")
    try:
        return actions.apply(
            plan_id,
            idempotency_key=str((payload or {}).get("idempotency_key") or ""),
            actor=actor,
            task_id=str((payload or {}).get("task_id") or ""))
    except actions.ActionError as e:
        status = 404 if e.code == "plan_not_found" else \
            409 if e.code in ("plan_already_applied", "plan_stale", "plan_expired",
                              "plan_not_approved", "plan_cancelled",
                              "actor_mismatch") else 400
        raise HTTPException(status, {"code": e.code, "message": e.message})
