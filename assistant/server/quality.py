"""Quality Engine (Фаза 6, T384): проверки качества этапов.

Проверки хранятся в frontmatter задачи/этапа как список `quality[]`:
  {id, type: script|human|agent, title, script?, status, result?, evidence[],
   by, checked_at}
Типы:
- script — детерминированная проверка скриптом навыка (exit 0 = passed),
  исполняется тиком обслуживания (как tool/gate-этапы, без LLM);
- human — решение владельца (запись результата через API);
- agent — независимое AI-ревью (результат так же записывается через API,
  исполнение ревью — обязанность вызвавшей стороны/этапа-ревьюера).

Статусы проверки: pending | passed | failed | needs_rework | blocked |
inconclusive (мастер-промпт §19.1: отсутствие проверки — pending, а не успех).

Evidence (§19.2): [{kind: log|commit|diff|artifact|url|test_run|doc, ref}] —
ссылки на логи, коммиты, диффы, артефакты, прогоны тестов.

Rework (§19.3): failed/needs_rework возвращает этап в open (замечания — в
чат и лог, счётчик rework_count+1, проваленные проверки сбрасываются в
pending). Предел — max_rework (frontmatter, по умолчанию 3): после него
этап blocked с причиной — бесконечных циклов нет.

Флаг ASSISTANT_QUALITY_ENABLED (server/config.QUALITY_ENABLED): выключен —
запись проверок и автоматика дают 403/не запускаются, чтение работает.

Этап 03 (T515): прохождение автоматической проверки НЕ равно общей
правильности результата. Пройденные script-проверки подтверждают только
формальную/детерминированную корректность (L1-L2); правильность результата
подтверждают L4 (независимое ревью, server/results.request_independent_review)
и L5 (human-одобрение). Структурированные результаты и уровни —
server/results.py (verification()).
"""
from __future__ import annotations

import os
import subprocess
from pathlib import Path, PurePosixPath

from server import config, store
from server import events as events_mod

CHECK_TYPES = ("script", "human", "agent")
# waived (промпт 02/30, Proof of Work): гейт прощён владельцем — не блокирует
# завершение и не считается пройденным (уровень проверки не поднимает)
CHECK_STATUSES = ("pending", "passed", "failed", "needs_rework", "blocked",
                  "inconclusive", "waived")
# статус, который выставляет проверяющий (pending не выставляется руками)
RESULT_STATUSES = ("passed", "failed", "needs_rework", "blocked",
                   "inconclusive")
EVIDENCE_KINDS = ("log", "commit", "diff", "artifact", "url", "test_run",
                  "doc")
# провал -> доработка
REWORK_STATUSES = ("failed", "needs_rework")
DEFAULT_MAX_REWORK = 3


def enabled() -> bool:
    return bool(getattr(config, "QUALITY_ENABLED", True))


def checks(task: dict) -> list:
    """Список проверок задачи/этапа (копия, чтобы не мутировать карточку)."""
    out = task.get("quality") or []
    return [dict(c) for c in out if isinstance(c, dict)]


def blocking(task: dict) -> list:
    """Непройденные проверки (pending тоже блокирует: отсутствие проверки —
    не успех, §19.1). waived не блокирует: гейт явно прощён владельцем."""
    return [c for c in checks(task)
            if c.get("status") not in ("passed", "waived")]


def all_passed(task: dict) -> bool:
    cs = checks(task)
    return bool(cs) and all(c.get("status") == "passed" for c in cs)


def all_resolved(task: dict) -> bool:
    """Все проверки закрыты: passed или waived (промпт 02/30)."""
    cs = checks(task)
    return bool(cs) and all(c.get("status") in ("passed", "waived")
                            for c in cs)


def max_rework(task: dict) -> int:
    try:
        return max(1, int(task.get("max_rework") or DEFAULT_MAX_REWORK))
    except (TypeError, ValueError):
        return DEFAULT_MAX_REWORK


# --- валидация ---------------------------------------------------------------

def validate_check(spec, scripts_dir=None) -> list:
    """Ошибки одной проверки (пустой список = корректна)."""
    if not isinstance(spec, dict):
        return ["проверка должна быть объектом"]
    errs: list = []
    ctype = str(spec.get("type") or "").strip().lower()
    if ctype not in CHECK_TYPES:
        errs.append("тип проверки — %s" % "|".join(CHECK_TYPES))
    if not str(spec.get("title") or "").strip():
        errs.append("требуется title")
    script = str(spec.get("script") or "").strip()
    if ctype == "script":
        pp = PurePosixPath(script)
        if not script or pp.is_absolute() or ".." in pp.parts:
            errs.append("script-проверка требует относительный путь скрипта "
                        "в scripts/ навыка")
        elif scripts_dir is not None and not (Path(scripts_dir) / script).exists():
            errs.append("скрипт не найден: %s" % script)
    elif script:
        errs.append("script допустим только для type=script")
    try:
        mr = spec.get("max_rework")
        if mr is not None and int(mr) < 1:
            errs.append("max_rework >= 1")
    except (TypeError, ValueError):
        errs.append("max_rework — целое >= 1")
    ev = spec.get("evidence")
    if ev is not None and not isinstance(ev, list):
        errs.append("evidence — список")
    reviewer = spec.get("reviewer")
    if reviewer is not None:
        if ctype != "agent":
            errs.append("reviewer допустим только для type=agent")
        elif not str(reviewer).strip():
            errs.append("reviewer — непустая строка")
    return errs


def _validate_evidence(items) -> list:
    """[{kind, ref}] корректных записей; ValueError при мусоре."""
    out = []
    for e in items or []:
        if not isinstance(e, dict):
            raise ValueError("evidence: элементы — объекты {kind, ref}")
        kind = str(e.get("kind") or "").strip().lower()
        ref = str(e.get("ref") or "").strip()
        if kind not in EVIDENCE_KINDS:
            raise ValueError("evidence.kind — %s" % "|".join(EVIDENCE_KINDS))
        if not ref:
            raise ValueError("evidence.ref обязателен")
        out.append({"kind": kind, "ref": ref})
    return out


# --- API движка --------------------------------------------------------------

def add_check(task_id: str, spec: dict, actor: str = "owner") -> dict:
    """Добавить проверку к задаче/этапу. Возвращает обновлённый список."""
    if not enabled():
        raise PermissionError("Quality Engine выключен "
                              "(ASSISTANT_QUALITY_ENABLED)")
    errs = validate_check(spec)
    if errs:
        raise ValueError("; ".join(errs))
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    cs = checks(t)
    ctype = str(spec["type"]).strip().lower()
    cs.append({
        "id": "q-%d" % (len(cs) + 1),
        "type": str(spec["type"]).strip().lower(),
        "title": str(spec["title"]).strip(),
        "script": str(spec.get("script") or "").strip() or None,
        "status": "pending",
        "by": str(actor or "owner"),
        "evidence": [],
    })
    if ctype == "agent" and str(spec.get("reviewer") or "").strip():
        cs[-1]["reviewer"] = str(spec["reviewer"]).strip()
    fields = {"quality": cs}
    if spec.get("max_rework") is not None:
        fields["max_rework"] = int(spec["max_rework"])
    store.update_task(task_id, **fields)
    store.append_log(task_id, "Добавлена проверка «%s» (%s)"
                     % (spec["title"], spec["type"]))
    return checks(store.read_task(task_id))


def set_result(task_id: str, check_id: str, status: str, result: str = "",
               evidence=None, by: str = "owner",
               _internal: bool = False) -> dict:
    """Записать результат проверки. failed/needs_rework запускают доработку
    (§19.3). Возвращает обновлённую карточку задачи."""
    if not enabled():
        raise PermissionError("Quality Engine выключен "
                              "(ASSISTANT_QUALITY_ENABLED)")
    status = str(status or "").strip().lower()
    if status not in RESULT_STATUSES:
        raise ValueError("status — %s" % "|".join(RESULT_STATUSES))
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    cs = checks(t)
    target = next((c for c in cs if c.get("id") == check_id), None)
    if not target:
        raise KeyError(check_id)
    if (target.get("type") == "script" and not _internal):
        raise ValueError("результат script-проверки выставляет исполнение "
                         "скрипта, не вручную")
    # Independent Reviewer (этап 03, T515): результат ревью записывает
    # назначенный reviewer, не автор результата
    if (target.get("type") == "agent" and not _internal
            and str(target.get("reviewer") or "").strip()
            and by != str(target["reviewer"]).strip()):
        raise ValueError("результат независимого ревью записывает "
                         "назначенный reviewer (%s), не %s"
                         % (target["reviewer"], by))
    try:
        ev = _validate_evidence(evidence)
    except ValueError as e:
        raise ValueError("evidence: %s" % e)
    target["status"] = status
    target["result"] = str(result or "")[:2000]
    target["evidence"] = ev
    target["checked_at"] = store.now_iso()
    target["by"] = str(by or "owner")
    store.update_task(task_id, quality=cs)
    store.append_log(task_id, "Проверка «%s»: %s%s"
                     % (target.get("title"), status,
                        (": " + result[:120]) if result else ""))
    # §30: типизированные события quality gate
    try:
        etype = ("QUALITY_GATE_PASSED" if status == "passed"
                 else "QUALITY_GATE_FAILED" if status in REWORK_STATUSES
                 else None)
        if etype:
            events_mod.emit(etype, task_id=task_id,
                            payload=dict(check_id=check_id,
                                         title=target.get("title"),
                                         status=status,
                                         result=str(result or "")[:300]))
    except Exception:
        pass
    if status in REWORK_STATUSES:
        trigger_rework(task_id, target, by=by)
    elif status == "passed" and t.get("stage_name"):
        # human/agent-проверка пройдена: если это была последняя непройденная —
        # этап возвращается из ожидания (blocked/approval) в done
        fresh = store.read_task(task_id) or {}
        if (all_resolved(fresh)
                and fresh.get("status") == "blocked"
                and fresh.get("approval_required")):
            store.update_task(task_id, status="done", approval_required=False)
            store.append_log(task_id, "Все проверки пройдены — этап завершён")
            from server import workflow
            workflow.on_step_done(task_id)
    return store.read_task(task_id)


def waive_check(task_id: str, check_id: str, reason: str,
                by: str = "owner") -> dict:
    """Промпт 02/30 (Proof of Work): явное прощение гейта владельцем.
    Требует reason; записывает аудит (by, checked_at, reason в журнал и
    событие QUALITY_GATE_WAIVED). Не-владелец получает отказ."""
    if not enabled():
        raise PermissionError("Quality Engine выключен "
                              "(ASSISTANT_QUALITY_ENABLED)")
    if str(by or "").strip().lower() != "owner":
        raise PermissionError("waive доступен только владельцу "
                              "(by=owner), получено: %r" % (by,))
    if not str(reason or "").strip():
        raise ValueError("waive требует причину (reason)")
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    cs = checks(t)
    target = next((c for c in cs if c.get("id") == check_id), None)
    if not target:
        raise KeyError(check_id)
    target["status"] = "waived"
    target["result"] = str(reason).strip()[:2000]
    target["by"] = "owner"
    target["checked_at"] = store.now_iso()
    store.update_task(task_id, quality=cs)
    store.append_log(task_id, "Проверка «%s»: waived (владельцем): %s"
                     % (target.get("title"), str(reason).strip()[:200]))
    try:
        events_mod.emit("QUALITY_GATE_WAIVED", task_id=task_id,
                        payload=dict(check_id=check_id,
                                     title=target.get("title"),
                                     reason=str(reason).strip()[:300],
                                     by="owner"))
    except Exception:
        pass
    return store.read_task(task_id)


def trigger_rework(task_id: str, check: dict, by: str = "quality") -> dict:
    """Возврат этапа на доработку: замечания — в чат и лог, проваленные
    проверки -> pending, rework_count+1. Предел (max_rework) — blocked."""
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    try:
        count = int(t.get("rework_count") or 0) + 1
    except (TypeError, ValueError):
        count = 1
    limit = max_rework(t)
    stage = t.get("stage_name") or task_id
    reason = str(check.get("result") or "")[:500]
    store.append_note(
        task_id, "[quality] Доработка %d/%d: проверка «%s» — %s"
        % (count, limit, check.get("title"),
           reason or "замечания не указаны"))
    if count >= limit:
        cs = checks(t)
        for c in cs:
            if c.get("id") == check.get("id"):
                c["status"] = "failed"
        store.update_task(task_id, quality=cs, rework_count=count,
                          status="blocked",
                          result="предел доработок (%d): проверка «%s» не "
                                 "пройдена" % (limit, check.get("title")))
        store.append_log(task_id,
                         "Этап «%s» заблокирован: предел доработок (%d)"
                         % (stage, limit))
        from server import queue_service
        try:
            queue_service.append_history(
                task_id, from_status=str(t.get("status") or "done"),
                to_status="blocked", actor=by,
                reason="rework limit %d" % limit)
        except (KeyError, OSError):
            pass
        return store.read_task(task_id)
    cs = checks(t)
    for c in cs:
        if c.get("status") in REWORK_STATUSES:
            c["status"] = "pending"
    store.update_task(task_id, quality=cs, rework_count=count,
                      status="open", approval_required=False)
    store.append_log(task_id,
                     "Этап «%s» возвращён на доработку (%d/%d): «%s»"
                     % (stage, count, limit, check.get("title")))
    from server import queue_service
    try:
        queue_service.append_history(
            task_id, from_status=str(t.get("status") or "done"),
            to_status="open", actor=by,
            reason="rework: %s" % (check.get("title") or ""))
    except (KeyError, OSError):
        pass
    return store.read_task(task_id)


# --- исполнение script-проверок ---------------------------------------------

def _script_path(task: dict, check: dict):
    """Путь к скрипту проверки (scripts/ навыка родителя для этапа)."""
    script_rel = str(check.get("script") or "").strip()
    if not script_rel:
        return None
    pp = PurePosixPath(script_rel)
    if pp.is_absolute() or ".." in pp.parts:
        return None
    parent_id = str(task.get("parent") or "")
    slug = ""
    if parent_id:
        slug = str((store.read_task(parent_id) or {}).get("skill") or "")
    if not slug:
        return None
    cand = store._skill_dir(store._safe_slug(slug)) / "scripts" / script_rel
    return cand if cand.exists() else None


def run_script_check(task_id: str, check_id: str, sync: bool = False) -> bool:
    """Исполнение script-проверки завершённого этапа: exit 0 -> passed,
    иначе -> failed + rework. Возвращает True, если проверка обработана."""
    t = store.read_task(task_id) or {}
    target = next((c for c in checks(t) if c.get("id") == check_id), None)
    if not target or target.get("type") != "script":
        return False
    if target.get("status") not in (None, "pending"):
        return False
    script = _script_path(t, target)
    if script is None:
        set_result(task_id, check_id, "blocked",
                   result="скрипт проверки не найден: %s"
                          % target.get("script"), by="quality",
                   _internal=True)
        return True
    # Workspace Policy (этап 01, T513): скрипт проверки исполняется только
    # из рабочего каталога ассистента — symlinks/чужие пути наружу запрещены
    try:
        # T513: только рабочий каталог ассистента; скрипты проверок живут
        # в scripts/ навыка (config.SKILLS — в тестах monkeypatch на tmp_path)
        rs = script.resolve()
        if not (rs.is_relative_to(Path(config.ROOT).resolve())
                or rs.is_relative_to(Path(config.SKILLS).resolve())):
            set_result(task_id, check_id, "blocked",
                       result="скрипт проверки вне рабочего каталога: %s"
                              % script, by="quality", _internal=True)
            return True
    except OSError:
        pass

    def _run():
        timeout_s = 300
        try:
            timeout_s = max(5, int(t.get("timeout_s") or 300))
        except (TypeError, ValueError):
            pass
        cwd = "."
        try:
            cwd = str(script.parents[4])
        except IndexError:
            pass
        proc = subprocess.Popen(["bash", str(script)],
                                stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, text=True, cwd=cwd,
                                start_new_session=True)
        timed_out = False
        try:
            out, err = proc.communicate(timeout=timeout_s)
        except subprocess.TimeoutExpired:
            timed_out = True
            try:
                os.killpg(proc.pid, 9)
            except (OSError, ValueError):
                pass
            try:
                out, err = proc.communicate(timeout=10)
            except (OSError, ValueError):
                out, err = "", ""
        code = proc.poll()
        if timed_out:
            set_result(task_id, check_id, "failed",
                       result="таймаут %d с" % timeout_s, by="script",
                       _internal=True)
        elif code != 0:
            set_result(task_id, check_id, "failed",
                       result="exit %s; stderr: %s"
                              % (code, (err or "").strip()[-300:]),
                       by="script", _internal=True)
        else:
            set_result(task_id, check_id, "passed",
                       result=(out or "").strip()[:500] or "ok",
                       by="script", _internal=True)

    if sync:
        _run()
    else:
        import threading
        threading.Thread(target=_run, daemon=True).start()
    return True


def handle_stage_done(task_id: str) -> dict:
    """Хук после завершения этапа (release done, не skipped): human-проверки
    переводят этап в ожидание владельца, script-проверки отдаются тику.
    Возвращает сводку."""
    t = store.read_task(task_id) or {}
    if t.get("status") != "done" or t.get("stage_skipped"):
        return {"awaiting": False, "pending_scripts": 0}
    pending_scripts = 0
    human = False
    for c in checks(t):
        if c.get("status") != "pending":
            continue
        if c.get("type") == "human":
            human = True
        elif c.get("type") == "script":
            pending_scripts += 1
    if human:
        if t.get("status") == "done":
            store.update_task(task_id, status="blocked",
                              approval_required=True)
            store.append_log(task_id,
                             "Этап ожидает human-проверку «%s»"
                             % next(c["title"] for c in checks(t)
                                    if c.get("type") == "human"
                                    and c.get("status") == "pending"))
        return {"awaiting": True, "pending_scripts": pending_scripts}
    return {"awaiting": False, "pending_scripts": pending_scripts}


def maintenance_tick(sync: bool = False) -> dict:
    """Тик качества (вызывается из workflow.maintenance_tick): запуск
    pending script-проверок у завершённых этапов."""
    ran: list = []
    for t in store.list_tasks():
        if t.get("status") != "done" or t.get("stage_skipped"):
            continue
        for c in checks(t):
            if c.get("status") == "pending" and c.get("type") == "script":
                if run_script_check(t["id"], c["id"], sync=sync):
                    ran.append((t["id"], c["id"]))
    return {"ran": ran}


def overview(task_id: str) -> dict:
    """Сводка для UI/API: проверки + счётчик доработок + блокирующие."""
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    cs = checks(t)
    out = {
        "task_id": task_id,
        "checks": cs,
        "rework_count": int(t.get("rework_count") or 0),
        "max_rework": max_rework(t),
        "all_passed": bool(cs) and all(c.get("status") == "passed"
                                       for c in cs),
        "blocking": [c["id"] for c in cs if c.get("status") != "passed"],
    }
    # этап 03 (T515): структурированный результат и уровни L1-L5
    try:
        from server import results as results_engine
        if results_engine.read_result(task_id) is not None:
            out["result_verification"] = results_engine.verification(task_id)
    except (OSError, ValueError, KeyError):
        pass
    return out
