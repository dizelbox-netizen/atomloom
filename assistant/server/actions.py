"""Предпросмотр последствий (Dry Run) — фича 21/30, T1499.

Typed ActionPlan: перед ответственным действием (массовое изменение задач,
внешние публикации) ассистент строит план — затрагиваемые объекты, diff
«было → стало», риск, откат — и показывает его владельцу. Исполнение
(apply) возможно только после явного approve владельца, привязанного к
hash плана; apply повторно проверяет ACL, ревизии объектов (expected_rev),
срок действия и hash — изменённый план или устаревшие ревизии отклоняются.

Хранилище — append-only JSONL в META (по образцу грантов owner-grants.jsonl
в server/policy.py): каждая запись — событие плана (создание, approve,
apply, отмена); актуальное состояние — последнее событие по plan_id.

Актеры:
- preview — владелец (web-UI) или агент с живой арендой (создание плана);
- approve — только владелец (security.require_owner_decision на API-слое);
- apply — владелец либо актор, создавший план (ACL повторно проверяется).
"""
from __future__ import annotations

import hashlib
import json
import uuid
from datetime import datetime, timedelta, timezone

from server import config, store

SCHEMA_VERSION = 1
PLAN_FILE = "action-plans.jsonl"

# Жёсткий потолок затрагиваемых объектов одного плана: больше — план
# отклоняется, массовую правку надо дробить.
MAX_TARGETS = 100
# По умолчанию план живёт сутки с момента preview.
DEFAULT_TTL_S = 24 * 3600

STATUS_PREVIEW = "preview"
STATUS_APPROVED = "approved"
STATUS_APPLIED = "applied"
STATUS_PARTIAL = "partial"
STATUS_STALE = "stale"
STATUS_CANCELLED = "cancelled"
STATUS_EXPIRED = "expired"

# Реестр write/destructive инструментов (пункт 1 промпта): что умеет
# безопасно считать diff без изменения состояния, а что — нет.
TOOL_REGISTRY = {
    "task.update": dict(
        supported=True,
        description="массовое обновление полей задач (store.update_task, expected_rev)",
        risk="medium",
        rollback="повторное task.update с прежними значениями полей "
                 "(компенсация сохраняется в плане)",
    ),
    "task.create": dict(
        supported=True,
        description="создание задач (store.create_task)",
        risk="medium",
        rollback=None,  # созданные задачи отменяются вручную — UI предупреждает
    ),
    "bash": dict(supported=False,
                 description="произвольный shell — безопасный dry-run невозможен"),
    "db.write": dict(supported=False,
                     description="запись в БД — diff без изменения состояния не рассчитывается"),
    "mcp.call": dict(supported=False,
                     description="внешние MCP-действия — через Policy Engine (гранты), не здесь"),
    "notify.send": dict(supported=False,
                        description="письма/сообщения — получение и текст видит грант "
                                    "(assistant-007), исполнение здесь невозможно"),
}


class ActionError(Exception):
    """Смысловая ошибка плана: человекопонятное сообщение + код."""

    def __init__(self, message: str, code: str = "action_error"):
        super().__init__(message)
        self.message = message
        self.code = code


# --- Хранилище (append-only JSONL) -------------------------------------------

def _plans_path():
    return config.META / PLAN_FILE


def _read_events() -> list:
    try:
        lines = _plans_path().read_text(encoding="utf-8").splitlines()
    except OSError:
        return []
    out = []
    for line in lines:
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError:
            continue
    return out


def _append_event(row: dict) -> None:
    from server import audit
    config.META.mkdir(parents=True, exist_ok=True)
    with open(_plans_path(), "a", encoding="utf-8") as f:
        f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    audit.record("actions.plan", actor=str(row.get("requester") or row.get("actor") or "system"),
                 resource=str(row.get("plan_id") or ""),
                 result=str(row.get("event") or ""),
                 tool=row.get("tool_id"))


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


def _expiry_iso(ttl_s: int | None) -> str:
    ttl = int(ttl_s) if ttl_s else DEFAULT_TTL_S
    return (datetime.now(timezone.utc) + timedelta(seconds=ttl)).isoformat()


def _canonical(payload) -> str:
    return json.dumps(payload, sort_keys=True, ensure_ascii=False, default=str)


def plan_hash(tool_id: str, actions: list) -> str:
    """Стабильный hash содержимого плана: approve и apply привязаны к нему;
    изменение actions/tool_id даёт другой hash — прежний approve недействителен."""
    return hashlib.sha256(
        _canonical([str(tool_id), actions]).encode("utf-8")).hexdigest()[:16]


def _last_event(plan_id: str, rows: list | None = None) -> dict:
    rows = rows if rows is not None else _read_events()
    cur: dict = dict()
    for r in rows:
        if str(r.get("plan_id") or "") != plan_id:
            continue
        if not cur:
            cur = dict(r)
            cur["base"] = dict(r)
        else:
            base = cur.get("base") or cur
            cur = dict(r)
            cur["base"] = base
    return cur


def _effective_status(row: dict) -> str:
    """Актуальный статус: событие поверх базы приоритетно; истёкший по
    времени план — expired."""
    st = str(row.get("status") or "")
    if st in (STATUS_STALE, STATUS_CANCELLED, STATUS_APPLIED, STATUS_PARTIAL):
        return st
    exp = str(row.get("expires_at") or "")
    if exp:
        try:
            if datetime.fromisoformat(exp) < datetime.now(timezone.utc):
                return STATUS_EXPIRED
        except ValueError:
            pass
    return st or "unknown"


def plan_state(plan_id: str) -> dict | None:
    """Актуальное состояние плана: последнее событие поверх базовой записи."""
    row = _last_event(plan_id)
    if not row:
        return None
    base = dict(row.get("base") or row)
    out = dict(base)
    for k in ("status", "approved_by", "approved_at", "result",
              "idempotency_key", "comment"):
        if row.get(k) is not None:
            out[k] = row[k]
    if row.get("event") == "approved":
        out["approved_by"] = row.get("approved_by")
        out["approved_at"] = row.get("at")
    out["created_at"] = base.get("at")
    out["status"] = _effective_status(row)
    # hash пересчитывается из базовой записи: расхождение означает подмену
    # или повреждение журнала — план неисполним
    out["hash_ok"] = plan_hash(base.get("tool_id") or "",
                               base.get("actions") or []) == base.get("hash")
    return out


def _brief(st: dict) -> dict:
    return dict(plan_id=st.get("plan_id"), status=st.get("status"),
                tool_id=st.get("tool_id"), title=st.get("title"),
                requester=st.get("requester"), task_id=st.get("task_id"),
                risk=st.get("risk"), created_at=st.get("created_at"),
                expires_at=st.get("expires_at"), hash=st.get("hash"),
                hash_ok=st.get("hash_ok"),
                targets_count=len(st.get("targets") or []))


def plans_list() -> list:
    rows = _read_events()
    ids: list = []
    for r in rows:
        pid = str(r.get("plan_id") or "")
        if pid and pid not in ids:
            ids.append(pid)
    out = []
    for pid in reversed(ids):  # новые сверху
        st = plan_state(pid)
        if st:
            out.append(_brief(st))
    return out


def audit_trail(plan_id: str) -> list:
    return [r for r in _read_events()
            if str(r.get("plan_id") or "") == plan_id]


# --- Preview (не меняет состояние объектов, только создаёт запись плана) -----

def _collect_update_targets(steps: list) -> tuple:
    """Собирает затрагиваемые задачи и diff «было → стало» по полям шагов.
    Неизвестная задача — ошибка unknown_target (пункт 10 промпта)."""
    targets: dict = dict()
    diffs: list = []
    warnings: list = []
    for step in steps:
        fields = step.get("fields") or dict()
        if not isinstance(fields, dict) or not fields:
            raise ActionError("каждый шаг task.update требует непустой словарь fields")
        for tid in step.get("task_ids") or []:
            tid = str(tid or "").strip()
            t = store.read_task(tid)
            if not t:
                raise ActionError(f"неизвестная задача-цель: {tid}", "unknown_target")
            if tid in targets:
                warnings.append(f"{tid}: задача встречается в нескольких шагах — "
                                "применяется последняя правка")
            targets[tid] = dict(task_id=tid, rev=int(t.get("rev") or 0),
                                title=t.get("title") or "",
                                fields=dict(fields))
            was = {k: t.get(k) for k in fields}
            diffs.append(dict(task_id=tid, fields=dict(fields), was=was,
                              will={k: fields[k] for k in fields}))
    return list(targets.values()), diffs, warnings


def preview(*, tool_id: str, actions: list, requester: str = "",
            task_id: str = "", title: str = "", ttl_s: int | None = None,
            risk: str = "") -> dict:
    """Строит ActionPlan и считает последствия, НЕ меняя состояние:
    читает цели, считает diff, риск, rollback и предупреждения."""
    tool_id = str(tool_id or "").strip()
    if not isinstance(actions, list) or not actions:
        raise ActionError("actions: непустой список шагов")
    spec = TOOL_REGISTRY.get(tool_id)
    if spec is None:
        raise ActionError(f"неизвестный инструмент: {tool_id}", "unknown_tool")
    supported = bool(spec.get("supported"))
    targets: list = []
    diff: list = []
    warnings: list = []
    if supported and tool_id == "task.update":
        targets, diff, warnings = _collect_update_targets(actions)
        if len(targets) > MAX_TARGETS:
            raise ActionError(
                f"слишком много затрагиваемых объектов: {len(targets)} > {MAX_TARGETS}",
                "too_many_targets")
    elif supported and tool_id == "task.create":
        for step in actions:
            text = str(step.get("text") or "").strip()
            if not text:
                raise ActionError("каждый шаг task.create требует text")
            fields = {k: v for k, v in (step.get("fields") or {}).items()
                      if k not in ("text", "id", "created", "priority")}
            diff.append(dict(create=True, text=text[:200], fields=fields))
    else:
        warnings.append("инструмент не поддерживает безопасный dry-run: "
                        "исполнение через этот план невозможно")
    if len(diff) > MAX_TARGETS:
        raise ActionError(
            f"слишком много шагов: {len(diff)} > {MAX_TARGETS}", "too_many_targets")

    rb = spec.get("rollback")
    if rb is None:
        warnings.append("механизм отката отсутствует: автоматический возврат "
                        "изменений невозможен — проверьте план внимательнее")

    plan = dict(
        plan_id=uuid.uuid4().hex[:12], schema_version=SCHEMA_VERSION,
        at=_now_iso(), event="created", status=STATUS_PREVIEW,
        tool_id=tool_id, title=str(title or "")[:300],
        requester=str(requester or "")[:80], task_id=str(task_id or "")[:80],
        actions=actions, hash=plan_hash(tool_id, actions),
        targets=targets, diff=diff, warnings=warnings,
        risk=str(risk or spec.get("risk") or "medium"), rollback=rb,
        expires_at=_expiry_iso(ttl_s), supported=supported,
    )
    _append_event(plan)
    return _view(plan_state(plan["plan_id"]))


def _view(st: dict) -> dict:
    """План для API/UI: состояние + резюме последствий."""
    targets = st.get("targets") or []
    return dict(
        plan_id=st.get("plan_id"), schema_version=st.get("schema_version"),
        status=st.get("status"), tool_id=st.get("tool_id"),
        title=st.get("title"), requester=st.get("requester"),
        task_id=st.get("task_id"), hash=st.get("hash"), hash_ok=st.get("hash_ok"),
        targets=targets, targets_count=len(targets),
        diff=st.get("diff") or [], warnings=st.get("warnings") or [],
        risk=st.get("risk"), rollback=st.get("rollback"),
        supported=st.get("supported", False),
        created_at=st.get("created_at"), expires_at=st.get("expires_at"),
        approved_by=st.get("approved_by"), approved_at=st.get("approved_at"),
        result=st.get("result"), idempotency_key=st.get("idempotency_key"),
    )


# --- Approve (только владелец; API-слой проверяет require_owner_decision) ----

def approve(plan_id: str, *, by: str = "owner", comment: str = "") -> dict:
    """Одобрение владельца, привязанное к hash плана: исполним только
    план с этим содержимым; изменение содержимого = новый hash = новый
    предпросмотр и новое одобрение."""
    st = plan_state(plan_id)
    if not st:
        raise ActionError("план не найден", "plan_not_found")
    if not st.get("hash_ok"):
        raise ActionError("журнал плана повреждён: hash не совпадает", "hash_mismatch")
    if not st.get("supported"):
        raise ActionError("инструмент не поддерживает dry-run/apply", "unsupported_tool")
    status = st.get("status")
    if status in (STATUS_APPLIED, STATUS_PARTIAL):
        raise ActionError("план уже исполнен", "plan_already_applied")
    if status == STATUS_CANCELLED:
        raise ActionError("план отменён", "plan_cancelled")
    if status == STATUS_STALE:
        raise ActionError("план устарел: постройте новый предпросмотр", "plan_stale")
    if status == STATUS_EXPIRED:
        raise ActionError("срок действия плана истёк: постройте новый предпросмотр",
                          "plan_expired")
    if status == STATUS_APPROVED:
        raise ActionError("план уже одобрен владельцем", "plan_already_approved")
    _append_event(dict(plan_id=plan_id, at=_now_iso(), event="approved",
                       status=STATUS_APPROVED, approved_by=str(by or "owner"),
                       comment=str(comment or "")[:300]))
    return _view(plan_state(plan_id))


def cancel(plan_id: str, *, by: str = "owner", comment: str = "") -> dict:
    st = plan_state(plan_id)
    if not st:
        raise ActionError("план не найден", "plan_not_found")
    if st.get("status") in (STATUS_APPLIED, STATUS_PARTIAL):
        raise ActionError("план уже исполнен — отменять нечего", "plan_already_applied")
    _append_event(dict(plan_id=plan_id, at=_now_iso(), event="cancelled",
                       status=STATUS_CANCELLED, comment=str(comment or "")[:300]))
    return _view(plan_state(plan_id))


# --- Apply (повторная проверка: hash, approve, ревизии, лимиты, idempotency) -

def apply(plan_id: str, *, idempotency_key: str, actor: str = "",
          task_id: str = "") -> dict:
    """Исполняет утверждённый план. Повторный вызов с тем же
    idempotency_key возвращает прежний результат без исполнения; второй
    apply с новым ключом отклоняется (план одноразовый). Ревизии целей
    сверяются с preview: задача изменилась после просмотра — план
    помечается stale, применённое фиксируется честно (partial)."""
    if not str(idempotency_key or "").strip():
        raise ActionError("требуется idempotency_key", "idempotency_required")
    st = plan_state(plan_id)
    if not st:
        raise ActionError("план не найден", "plan_not_found")
    base = dict(st.get("base") or st)
    # ACL: исполняет владелец либо актор, создавший план (проверка на слое
    # API + здесь по записи плана)
    req = str(base.get("requester") or "")
    if req and str(actor or "") and str(actor) != "owner" and str(actor) != req:
        raise ActionError("план создавал другой актор", "actor_mismatch")

    # idempotency ДО статусных проверок: тот же ключ — прежний результат,
    # исполнение не повторяется (в т.ч. на уже исполненном плане)
    for r in audit_trail(plan_id):
        if r.get("event") == "applied" and \
                str(r.get("idempotency_key") or "") == str(idempotency_key):
            return dict(already_applied=True, result=r.get("result"),
                        status=r.get("status"), plan=_view(plan_state(plan_id)))

    status = st.get("status")
    if status in (STATUS_APPLIED, STATUS_PARTIAL):
        raise ActionError("план уже исполнен; повторное исполнение невозможно",
                          "plan_already_applied")
    if status == STATUS_CANCELLED:
        raise ActionError("план отменён владельцем", "plan_cancelled")
    if status == STATUS_EXPIRED:
        raise ActionError("срок действия плана истёк", "plan_expired")
    if status == STATUS_STALE:
        raise ActionError("план устарел: объекты изменились, нужен новый предпросмотр",
                          "plan_stale")
    if status != STATUS_APPROVED:
        raise ActionError("план не одобрен владельцем (нужен approve)",
                          "plan_not_approved")
    if not st.get("hash_ok"):
        raise ActionError("hash плана не совпадает с журналом", "hash_mismatch")

    tool_id = str(base.get("tool_id") or "")
    actions = base.get("actions") or []
    applied, failed, conflicts = [], [], []
    if tool_id == "task.update":
        for target in base.get("targets") or []:
            tid = target.get("task_id")
            try:
                t = store.read_task(tid)
                if not t:
                    raise store.RevisionConflict(f"{tid}: задача исчезла")
                if int(t.get("rev") or 0) != int(target.get("rev") or 0):
                    raise store.RevisionConflict(
                        f"{tid}: ревизия уже {t.get('rev')}, "
                        f"ожидалась {target.get('rev')}")
                # поля последнего шага, затрагивающего эту задачу
                fields: dict = dict(target.get("fields") or {})
                for step in actions:
                    if tid in (step.get("task_ids") or []):
                        fields = dict(step.get("fields") or {})
                upd = store.update_task(tid, expected_rev=target.get("rev"), **fields)
                applied.append(dict(task_id=tid, rev=upd.get("rev")))
            except store.RevisionConflict as e:
                conflicts.append(dict(task_id=tid, reason=str(e)[:200]))
            except (KeyError, ValueError) as e:
                failed.append(dict(task_id=tid, reason=str(e)[:200]))
    elif tool_id == "task.create":
        for step in actions:
            try:
                fields = {k: v for k, v in (step.get("fields") or {}).items()
                          if k not in ("text", "id", "created", "priority")}
                t = store.create_task(text=str(step.get("text") or ""), **fields)
                applied.append(dict(task_id=t.get("id")))
            except (ValueError, TypeError) as e:
                failed.append(dict(task_id=None, reason=str(e)[:200]))
    else:
        raise ActionError("инструмент не поддерживает исполнение", "unsupported_tool")

    if conflicts or failed:
        new_status = STATUS_PARTIAL if applied else STATUS_STALE
    else:
        new_status = STATUS_APPLIED
    result = dict(applied=applied, failed=failed, conflicts=conflicts,
                  applied_count=len(applied),
                  failed_count=len(failed) + len(conflicts))
    _append_event(dict(plan_id=plan_id, at=_now_iso(), event="applied",
                       status=new_status, idempotency_key=str(idempotency_key)[:120],
                       actor=str(actor or "")[:80], task_id=str(task_id or "")[:80],
                       result=result))
    return dict(already_applied=False, result=result, status=new_status,
                plan=_view(plan_state(plan_id)))
