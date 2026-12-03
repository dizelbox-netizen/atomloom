"""API воспроизводителя ошибок — фича 27/30, T1517.

POST /api/bugs                    — создать BugCase (описание бага +
                                    тест-артефакт; base_ref = HEAD).
POST /api/bugs/reproduce          — прогон теста в изолированном
                                    git-worktree на base_ref (должен упасть).
GET  /api/bugs/{case_id}/repro    — кейс + прогоны + верификации.
POST /api/bugs/{case_id}/verify-fix — прогон с fix-патчем + регрессии;
                                    verified только при подтверждённом
                                    воспроизведении до фикса.
GET  /api/bug-reproducer          — список кейсов.

Права — по конвенции локального режима (ADR-0002), как в
server/actions_api и server/test_factory_api: create/reproduce/verify —
владелец либо агент с живой арендой (Policy Engine).
"""
from fastapi import APIRouter, HTTPException, Request

from server import bug_reproducer
from server.actions_api import _actor

router = APIRouter(prefix="/api/bugs", tags=["bug-reproducer"])
list_router = APIRouter(prefix="/api/bug-reproducer", tags=["bug-reproducer"])


def _err(e: bug_reproducer.BugReproducerError):
    status = 404 if e.code in ("case_not_found", "unknown_task",
                               "test_file_missing") else 400
    raise HTTPException(status, {"code": e.code, "message": e.message})


def _require_actor(request: Request):
    kind, actor, _ctx = _actor(request)
    if kind == "unattributed":
        raise HTTPException(403, "требуется владелец или агент с живой "
                                 "арендой (X-Assistant-Agent)")
    return actor


@router.post("")
def bugs_create(payload: dict, request: Request):
    actor = _require_actor(request)
    p = payload or {}
    try:
        return bug_reproducer.create_case(
            task_id=str(p.get("task_id") or ""),
            title=str(p.get("title") or ""),
            observed_behavior=str(p.get("observed_behavior") or ""),
            expected_behavior=str(p.get("expected_behavior") or ""),
            test=str(p.get("test") or ""),
            regression_glob=str(p.get("regression_glob") or ""),
            environment=str(p.get("environment") or "isolated"),
            affected_version=str(p.get("affected_version") or ""),
            code_refs=p.get("code_refs") or [],
            safety_constraints=p.get("safety_constraints") or [],
            actor=actor)
    except bug_reproducer.BugReproducerError as e:
        _err(e)


@router.post("/reproduce")
def bugs_reproduce(payload: dict, request: Request):
    actor = _require_actor(request)
    p = payload or {}
    try:
        return bug_reproducer.run_repro(
            str(p.get("case_id") or ""),
            actor=actor,
            attempts=p.get("attempts"),
            timeout_s=p.get("timeout_s"))
    except bug_reproducer.BugReproducerError as e:
        _err(e)


@router.get("/{case_id}/repro")
def bugs_repro_state(case_id: str):
    case = bug_reproducer.case_state(case_id)
    if not case:
        raise HTTPException(404, {"code": "case_not_found",
                                  "message": "кейс не найден: %s" % case_id})
    return case


@router.post("/{case_id}/verify-fix")
def bugs_verify_fix(case_id: str, payload: dict, request: Request):
    actor = _require_actor(request)
    p = payload or {}
    try:
        return bug_reproducer.run_verify(
            case_id,
            fix_diff=str(p.get("fix_diff") or ""),
            actor=actor,
            timeout_s=p.get("timeout_s"),
            force=bool(p.get("force")))
    except bug_reproducer.BugReproducerError as e:
        _err(e)


@list_router.get("")
def bugs_list():
    return {"cases": bug_reproducer.cases_list()}
