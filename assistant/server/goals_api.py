"""API автопилота целей — фича 01/30, T1501.

POST /api/goals                      — создать цель (валидация критерия)
GET  /api/goals, /api/goals/{id}     — список/карточка цели
GET  /api/goals/{id}/timeline        — история событий
POST /api/goals/{id}/start|pause|resume|cancel — управление циклом
POST /api/goals/{id}/evaluate        — привилегированный вызов оценки
POST /api/goals/{id}/next-iteration  — следующая итерация (решение владельца)
POST /api/goals/{id}/close-not-achieved — закрыть как недостигнутую (владелец)
PUT  /api/goals/{id}                  — отредактировать цель (только черновик)

Права: мутации и evaluate — владелец либо агент с живой арендой
(policy.context_for); чтение — всем локальным.
"""
from fastapi import APIRouter, HTTPException, Request

from server import goals, policy

router = APIRouter(prefix="/api/goals", tags=["goals"])

_STATUS = {"goal_not_found": 404, "bad_goal_id": 404, "owner_required": 403}
_CONFLICT = {"already_started", "bad_status", "bad_stage", "stale_iteration"}


def _actor(request: Request) -> str:
    agent = (request.headers.get("x-assistant-agent") or "").strip()
    ctx = policy.context_for(
        request, agent=agent,
        task_id=(request.headers.get("x-assistant-task") or "").strip())
    if ctx.kind == "owner":
        return "owner"
    if agent and ctx.kind == "agent":
        return ctx.agent or agent
    client = (request.client.host if request.client else "") or ""
    if not agent and client in ("127.0.0.1", "::1", "testclient"):
        return "owner"
    raise HTTPException(403, "действие требует владельца или агента "
                             "с живой арендой (X-Assistant-Agent)")


def _err(e: goals.GoalError):
    status = _STATUS.get(e.code, 409 if e.code in _CONFLICT else 400)
    return HTTPException(status, {"code": e.code, "message": e.message})


@router.post("")
def goal_create(payload: dict, request: Request):
    _actor(request)
    try:
        return goals.create_goal(payload or {})
    except goals.GoalError as e:
        raise _err(e)


@router.get("")
def goals_list():
    return {"goals": [goals._view(g) for g in goals.goals_list()]}


@router.get("/{goal_id}")
def goal_get(goal_id: str):
    try:
        return goals._view(goals.get_goal(goal_id))
    except goals.GoalError as e:
        raise _err(e)


@router.get("/{goal_id}/timeline")
def goal_timeline(goal_id: str):
    try:
        return {"goal_id": goal_id, "timeline": goals.timeline(goal_id)}
    except goals.GoalError as e:
        raise _err(e)


@router.get("/{goal_id}/learning")
def goal_learning_snapshot(goal_id: str):
    from server import goal_learning
    try:
        return goal_learning.snapshot(goals.get_goal(goal_id))
    except goals.GoalError as e:
        raise _err(e)


@router.get("/{goal_id}/research")
def goal_research(goal_id: str, offset: int = 0, limit: int = 20):
    from server import goal_program
    try:
        doc = goals.get_goal(goal_id)
        ids = ((doc.get("run") or {}).get("program") or {}).get("reports", [])
        offset, limit = max(0, offset), min(50, max(1, limit))
        return dict(total=len(ids), items=goal_program.history(doc, ids[::-1][offset:offset + limit]))
    except goals.GoalError as e:
        raise _err(e)


@router.get("/{goal_id}/view")
def goal_view(goal_id: str):
    """Агрегированный вид цели: карточка + состояние текущей итерации
    (статус задачи, текущий шаг плана, исход верификации, блокеры)."""
    try:
        from server import goal_loop
        return goal_loop.goal_view(goal_id)
    except goals.GoalError as e:
        raise _err(e)


@router.put("/{goal_id}")
def goal_update(goal_id: str, payload: dict, request: Request):
    """Редактирование цели: разрешено только черновику (см. goals.update_goal)."""
    actor = _actor(request)
    try:
        return goals.update_goal(goal_id, payload or {}, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/start")
def goal_start(goal_id: str, request: Request):
    actor = _actor(request)
    try:
        return goals.start_goal(goal_id, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/pause")
def goal_pause(goal_id: str, request: Request):
    actor = _actor(request)
    try:
        return goals.pause_goal(goal_id, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/resume")
def goal_resume(goal_id: str, request: Request):
    actor = _actor(request)
    try:
        return goals.resume_goal(goal_id, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/cancel")
def goal_cancel(goal_id: str, request: Request):
    actor = _actor(request)
    try:
        return goals.cancel_goal(goal_id, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/evaluate")
def goal_evaluate(goal_id: str, payload: dict, request: Request):
    """Привилегированный серверный вызов: фиксирует оценку метрики с
    внешними доказательствами и решает дальнейший шаг цикла."""
    actor = _actor(request)
    body = payload or {}
    header = request.headers.get("x-assistant-task", "").strip()
    task_id = str(body.get("task_id") or header).strip()
    if header and header != task_id:
        raise HTTPException(409, "Номер задачи в отчёте не совпадает с заголовком")
    if actor != "owner" and not header:
        raise HTTPException(403, "Укажите задачу итерации в X-Assistant-Task")
    try:
        if not task_id and len((goals.get_goal(goal_id).get("run") or {}).get("task_ids", [])) > 1:
            raise goals.GoalError("Укажите task_id текущей проверки", "stale_iteration")
        return goals.evaluate_goal(
            goal_id, observed_value=body.get("observed_value"),
            evidence_refs=body.get("evidence_refs"), actor=actor,
            note=str(body.get("note") or ""), task_id=task_id, report=body.get("report"))
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/close-not-achieved")
def goal_close_not_achieved(goal_id: str, request: Request):
    """Решение владельца: закрыть цель как недостигнутую."""
    actor = _actor(request)
    try:
        return goals.close_not_achieved(goal_id, actor=actor)
    except goals.GoalError as e:
        raise _err(e)


@router.post("/{goal_id}/next-iteration")
def goal_next_iteration(goal_id: str, request: Request, payload: dict | None = None):
    actor = _actor(request)
    try:
        body = payload or {}
        note = body.get("answer", "")
        if actor != "owner":
            raise goals.GoalError("Следующий шаг выбирает планировщик или владелец", "owner_required")
        if not isinstance(note, str) or len(note) > 2000:
            raise goals.GoalError("Ответ должен быть текстом до 2000 символов", "bad_answer")
        return goals.next_iteration(
            goal_id, actor=actor, note=note, renew_window=body.get("renew_window") is True,
            max_iterations=body.get("max_iterations"), revision=body.get("revision"),
            enroll=body.get("program"))
    except goals.GoalError as e:
        raise _err(e)
