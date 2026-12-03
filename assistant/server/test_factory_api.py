"""API фабрики тестов — фича 28/30, T1518.

POST /api/tasks/{task_id}/tests/suggest — TestPlan по диффу (сценарии,
дубли, сгенерированные артефакты; без изменения состояния задач).
POST /api/tasks/{task_id}/tests/run     — прогон артефакта в изолированном
state (ASSISTANT_STATE_DIR=tmp), синхронно с таймаутом (тесты быстрые).
POST /api/tasks/{task_id}/tests/accept  — решение reviewer'а (владельца):
добавить тест в постоянный набор или отклонить.
POST /api/tasks/{task_id}/tests/gate    — QualityGate-проверка на задачу
(изменения высокого риска).
GET  /api/tasks/{task_id}/tests/report  — сводка: планы, прогоны, quality.
GET  /api/test-factory                  — список всех планов.

Права — по конвенции локального режима (ADR-0002), как в server/actions_api:
suggest/run/gate — владелец либо агент с живой арендой (Policy Engine);
accept — только владелец (security.require_owner_decision).
"""
from fastapi import APIRouter, HTTPException, Request

from server import security as security_mod, test_factory
from server.actions_api import _actor

router = APIRouter(prefix="/api/tasks", tags=["test-factory"])
list_router = APIRouter(prefix="/api/test-factory", tags=["test-factory"])


def _err(e: test_factory.TestFactoryError):
    status = 404 if e.code in ("plan_not_found", "unknown_task",
                               "unknown_artifact",
                               "artifact_file_missing") else 400
    raise HTTPException(status, {"code": e.code, "message": e.message})


@router.post("/{task_id}/tests/suggest")
def tests_suggest(task_id: str, payload: dict, request: Request):
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "требуется владелец или агент с живой "
                                 "арендой (X-Assistant-Agent)")
    try:
        return test_factory.suggest(
            task_id=task_id,
            diff=str((payload or {}).get("diff") or ""),
            requirements=(payload or {}).get("requirements") or [],
            risk_class=str((payload or {}).get("risk_class") or "medium"),
            actor=actor)
    except test_factory.TestFactoryError as e:
        _err(e)


@router.post("/{task_id}/tests/run")
def tests_run(task_id: str, payload: dict, request: Request):
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "требуется владелец или агент с живой "
                                 "арендой (X-Assistant-Agent)")
    try:
        return test_factory.run(str((payload or {}).get("plan_id") or ""),
                                str((payload or {}).get("artifact_id") or ""),
                                actor=actor,
                                timeout_s=(payload or {}).get("timeout_s"))
    except test_factory.TestFactoryError as e:
        _err(e)


@router.post("/{task_id}/tests/accept")
def tests_accept(task_id: str, payload: dict, request: Request):
    """Только владелец: агент не принимает собственные тесты в набор."""
    security_mod.require_owner_decision(request, "test_factory.accept")
    try:
        return test_factory.accept(
            str((payload or {}).get("plan_id") or ""),
            str((payload or {}).get("artifact_id") or ""),
            str((payload or {}).get("decision") or ""), actor="owner")
    except test_factory.TestFactoryError as e:
        _err(e)


@router.post("/{task_id}/tests/gate")
def tests_gate(task_id: str, payload: dict, request: Request):
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "требуется владелец или агент с живой "
                                 "арендой (X-Assistant-Agent)")
    try:
        return test_factory.gate(task_id,
                                 str((payload or {}).get("plan_id") or ""),
                                 actor=actor)
    except test_factory.TestFactoryError as e:
        _err(e)


@router.get("/{task_id}/tests/report")
def tests_report(task_id: str):
    return test_factory.report(task_id)


@list_router.get("")
def factory_list():
    return {"plans": test_factory.plans_list()}
