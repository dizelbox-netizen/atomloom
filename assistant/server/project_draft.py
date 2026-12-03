"""Проект из результата одним действием (промпт 30/30, T1516).

Превращает структурированный результат завершённой задачи (Result Registry,
server/results.py) в проект: родительская Task + этапы-подзадачи
(server/workflow.create_stages). Отдельная сущность «проект» не создаётся —
проект это обычная родительская задача с этапами (ТЗ промпта: «не создавать
параллельный Project Store без необходимости»).

Правила отбора рекомендаций (ТЗ, п.3):
- verification_status confirmed/evidence_ok — одобренные: автоматически
  становятся задачами-этапами;
- refuted — исключаются (в предпросмотре видны с decision=excluded);
- unverified/evidence_failed — proposed: в проект попадают ТОЛЬКО по явному
  решению владельца (правка черновика в предпросмотре).

Происхождение (provenance, ТЗ п.8): каждая задача-этап в тексте несёт
«Источник: находка <id> отчёта <task>, попытка <attempt>, версия <v>» —
связь с исходным отчётом доступна из каждой новой задачи без доп. сущностей.

Идемпотентность (ТЗ п.7): ConversionRun с ключом to-project:<task>:<hash8>
регистрируется в state/meta/project_conversions/; повторный confirm с тем же
ключом возвращает существующий проект, а не создаёт второй. Дубликаты
(ТЗ п.6): build_draft сверяется с реестром конвертаций и готовыми проектами
по цели; confirm отклоняет дубль без явного confirm_duplicate.

Частичный сбой (ТЗ п.7): сбой create_stages компенсируется
workflow.cancel_workflow (этапы -> dropped, родитель -> dropped) и
фиксируется run со status=failed и ошибкой — частично созданный проект не
остаётся без ясного статуса.
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from pathlib import Path

from server import config, store, workflow
from server import events as events_mod
from server import results as results_mod

SCHEMA_VERSION = "1.0"
# одобренные рекомендации: подтверждены независимо или доказательства целы
APPROVED_STATUSES = ("confirmed", "evidence_ok")
# refuted не превращается в задачу даже руками (ТЗ, тест «отклонённая
# рекомендация не добавляется как одобренная задача»)
BLOCKED_STATUSES = ("refuted",)
NODE_DECISIONS = ("approved", "proposed", "excluded")
DRAFT_STATUSES = ("draft", "confirmed", "failed", "stale")
_LOCK = threading.RLock()


def _locked(func):
    import functools
    @functools.wraps(func)
    def wrapped(*args, **kwargs):
        with _LOCK:
            return func(*args, **kwargs)
    return wrapped


def _drafts_dir() -> Path:
    d = config.META / "project_drafts"
    d.mkdir(parents=True, exist_ok=True)
    return d


def _runs_dir() -> Path:
    d = config.META / "project_conversions"
    d.mkdir(parents=True, exist_ok=True)
    return d


def _result_hash(res: dict) -> str:
    return hashlib.sha256(
        json.dumps(res, ensure_ascii=False, sort_keys=True).encode("utf-8")
    ).hexdigest()


def _idem_key(task_id: str, res_hash: str) -> str:
    return "to-project:%s:%s" % (task_id, res_hash[:8])


def _draft_path(draft_id: str) -> Path:
    if not re.fullmatch(r"[-A-Za-z0-9_.]+", str(draft_id or "")):
        raise ValueError("некорректный draft_id: %r" % (draft_id,))
    return _drafts_dir() / (str(draft_id) + ".json")


def get_draft(draft_id: str):
    p = _draft_path(draft_id)
    if not p.exists():
        return None
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def _save_draft(draft: dict) -> dict:
    draft["updated_at"] = store.now_iso()
    store.atomic_write_text(
        _draft_path(draft["draft_id"]),
        json.dumps(draft, ensure_ascii=False, indent=2) + "\n")
    return draft


def _node_key(prefix: str, n: int, title: str) -> str:
    """Имя этапа (уникально в графе родителя): латиница/цифры/._- —
    _bad_stage_id кириллицу отклоняет, поэтому slug только латинский."""
    slug = re.sub(r"[^a-z0-9]+", "-", str(title or "").lower()).strip("-")
    return "%s-%d-%s" % (prefix, n, slug[:24])


def _finding_node(f: dict, n: int, src: dict) -> dict:
    vstat = str(f.get("verification_status") or "unverified")
    if vstat in APPROVED_STATUSES:
        decision = "approved"
    elif vstat in BLOCKED_STATUSES:
        decision = "excluded"
    else:
        decision = "proposed"
    title = str(f.get("title") or "").strip()[:300]
    details = str(f.get("details") or "").strip()[:2000]
    return dict(
        key=_node_key("rec", n, title or vstat),
        title=title or "Рекомендация %s" % f.get("id"),
        text=details or title,
        decision=decision,
        severity=f.get("severity") or "info",
        verification_status=vstat,
        origin="finding",
        provenance=dict(
            finding_id=str(f.get("id") or ""),
            source_task=src["source_task"],
            source_attempt=src["source_attempt"],
            source_result_version=src["source_result_version"],
            source_result_hash=src["source_result_hash"],
        ),
    )


def _action_node(text: str, n: int, src: dict) -> dict:
    title = str(text or "").strip()[:300]
    return dict(
        key=_node_key("shag", n, title or "step"),
        title=title or "Шаг %d" % n,
        text=title,
        decision="proposed",  # следующие шаги предлагаются, не утверждаются
        severity="info",
        verification_status="unverified",
        origin="next_action",
        provenance=dict(
            finding_id="",
            source_task=src["source_task"],
            source_attempt=src["source_attempt"],
            source_result_version=src["source_result_version"],
            source_result_hash=src["source_result_hash"],
        ),
    )


def _provenance_line(node: dict) -> str:
    p = node.get("provenance") or dict()
    bits = ["отчёт %s" % p.get("source_task")]
    if p.get("source_attempt"):
        bits.append("попытка %s" % p["source_attempt"])
    if p.get("source_result_version"):
        bits.append("версия результата %s" % p["source_result_version"])
    if node.get("origin") == "finding" and p.get("finding_id"):
        bits.insert(0, "находка %s" % p["finding_id"])
    return "Источник: %s." % ", ".join(str(b) for b in bits)


def _project_duplicates(goal: str, source_task: str) -> list:
    """Дедупликация (ТЗ п.6): проекты (родители с тегом project), у которых
    совпадает нормализованная цель, плюс существующие конвертации источника.
    Смысловая близость — по совпадению нормализованного текста цели; для
    более умного сопоставления нужен LLM — вне MVP (честное ограничение)."""
    norm = re.sub(r"\s+", " ", str(goal or "").strip().lower())[:200]
    out = []
    for t in store.list_tasks():
        tags = t.get("tags") or []
        if "project" in tags and t.get("status") not in ("dropped",):
            pnorm = re.sub(r"\s+", " ", str(t.get("text") or "").lower())[:200]
            if norm and norm in pnorm:
                out.append(dict(task_id=t["id"], match="goal"))
    for run in list_runs(source_task=source_task):
        if run.get("status") == "confirmed":
            out.append(dict(task_id=run.get("parent_id"),
                            match="source",
                            idempotency_key=run.get("idempotency_key")))
    return out


def list_runs(source_task: str = "", status: str = "") -> list:
    out = []
    for p in sorted(_runs_dir().glob("*.json")):
        try:
            run = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        if source_task and run.get("source_task") != source_task:
            continue
        if status and run.get("status") != status:
            continue
        out.append(run)
    return out


def find_run(idempotency_key: str):
    if not str(idempotency_key or "").strip():
        return None
    for run in list_runs():
        if run.get("idempotency_key") == str(idempotency_key).strip():
            return run
    return None


@_locked
def build_draft(task_id: str, actor: str = "owner") -> dict:
    """Извлечь черновик проекта из результата завершённой задачи (preview).
    Черновик НЕ создаёт задачи — только предложение для редактирования
    владельцем. Повторный preview того же результата возвращает тот же
    черновик (детерминированный draft_id от источника и хэша результата)."""
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    full = results_mod.read_result_full(task_id)
    if not full:
        raise ValueError(
            "структурированный результат не сохранён — превращать в проект "
            "нечего; сначала завершите задачу с контрактом результата")
    res = dict(full.get("result") or {})
    meta = dict(full.get("meta") or {})
    res_hash = _result_hash(res)
    src = dict(source_task=task_id, source_attempt=res.get("attempt_id") or "",
               source_result_version=meta.get("version"),
               source_result_hash=res_hash)
    nodes = []
    for i, f in enumerate(res.get("findings") or [], start=1):
        if not isinstance(f, dict) or not str(f.get("title") or "").strip():
            continue
        nodes.append(_finding_node(f, i, src))
    for i, a in enumerate(res.get("next_actions") or [], start=1):
        if not str(a or "").strip():
            continue
        nodes.append(_action_node(a, i, src))
    if not nodes:
        raise ValueError(
            "в результате нет находок и следующих шагов — проекта не "
            "предлагается (нужны findings или next_actions в контракте)")
    title = str(t.get("title_custom") or t.get("title") or "").strip() \
        or (t.get("text") or "").strip().splitlines()[0][:120]
    goal = str(res.get("summary") or "").strip().splitlines()[0][:400] \
        if (res.get("summary") or "").strip() else title
    draft_id = "draft-%s-%s" % (task_id, res_hash[:8])
    risks = [str(x) for x in (res.get("limitations") or []) if str(x).strip()]
    risks += [f["title"] for f in nodes
              if f.get("origin") == "finding"
              and f.get("severity") in ("high", "critical")
              and f.get("decision") != "excluded"]
    old = get_draft(draft_id) or dict()
    draft = dict(
        schema_version=SCHEMA_VERSION,
        draft_id=draft_id,
        status="draft" if old.get("status") in (None, "stale", "failed") else old["status"],
        source_task=task_id,
        source_attempt=src["source_attempt"],
        source_result_hash=res_hash,
        source_result_version=src["source_result_version"],
        idempotency_key=_idem_key(task_id, res_hash),
        title=str(old.get("title") or title),
        goal=str(old.get("goal") or goal),
        criteria=results_mod.success_criteria(task_id),
        scope=str(t.get("tags") or []),
        milestones=[n["key"] for n in nodes if n["decision"] == "approved"],
        risks=risks[:20],
        dependencies=[],
        task_nodes=nodes,
        relations=[],
        candidate_skills=[],
        budget=None,
        permissions=[],
        actor=str(actor or "owner"),
        created_at=old.get("created_at") or store.now_iso(),
    )
    draft["duplicates"] = _project_duplicates(draft["goal"], task_id)
    return _save_draft(draft)


def apply_edits(draft: dict, payload: dict) -> list:
    """Правки владельца (ТЗ п.5): решение по каждому узлу (approved/proposed/
    excluded), правка title/goal, исключение лишних пунктов. refuted не
    поднимается в approved никогда. Возвращает итоговый список узлов."""
    nodes = [dict(n) for n in draft.get("task_nodes") or []]
    by_key = dict((n["key"], n) for n in nodes)
    for e in (payload.get("nodes") or []):
        if not isinstance(e, dict) or not str(e.get("key") or "").strip():
            raise ValueError("правки узлов: нужен key")
        node = by_key.get(str(e["key"]).strip())
        if node is None:
            raise ValueError("неизвестный узел черновика: %s" % e["key"])
        if e.get("decision") is not None:
            d = str(e["decision"]).strip()
            if d not in NODE_DECISIONS:
                raise ValueError("decision — %s" % "|".join(NODE_DECISIONS))
            if (d == "approved" and node.get("origin") == "finding"
                    and node.get("verification_status") in BLOCKED_STATUSES):
                raise ValueError(
                    "отклонённая рекомендация %s не может быть одобрена"
                    % node.get("provenance", dict()).get("finding_id"))
            node["decision"] = d
        if str(e.get("title") or "").strip():
            node["title"] = str(e["title"]).strip()[:300]
        if str(e.get("text") or "").strip():
            node["text"] = str(e["text"]).strip()[:2000]
    return nodes


def _stage_spec(node: dict) -> dict:
    """Spec этапа для workflow.create_stages: текст с provenance (ТЗ п.8) —
    связь с исходным отчётом видна из самой задачи-этапа."""
    parts = [node["title"]]
    if node.get("text") and node["text"] != node["title"]:
        parts.append(node["text"])
    parts.append(_provenance_line(node))
    return dict(name=node["key"], text="\n\n".join(parts))


def _save_run(run: dict) -> dict:
    run_id = "conv-%s-%s" % (run["source_task"],
                             hashlib.sha256(
                                 str(run.get("idempotency_key")).encode("utf-8")
                             ).hexdigest()[:8])
    run["run_id"] = run_id
    run.setdefault("at", store.now_iso())
    store.atomic_write_text(
        _runs_dir() / (run_id + ".json"),
        json.dumps(run, ensure_ascii=False, indent=2) + "\n")
    return run


@_locked
def confirm_draft(task_id: str, payload: dict, actor: str = "owner") -> dict:
    """Создать проект из подтверждённого черновика (confirm). Идемпотентно:
    повторный вызов с тем же idempotency_key возвращает существующий
    ConversionRun, второй проект не создаётся (ТЗ, тест 1). Частичный сбой
    компенсируется отменой (ТЗ, тест 3)."""
    payload = dict(payload or {})
    draft_id = str(payload.get("draft_id") or "").strip()
    draft = get_draft(draft_id) if draft_id else None
    if not draft:
        raise ValueError("черновик не найден — сначала вызовите preview")
    if str(draft.get("source_task") or "") != str(task_id):
        raise ValueError("черновик %s от другого источника" % draft_id)
    full = results_mod.read_result_full(task_id)
    if full and _result_hash(dict(full.get("result") or {})) \
            != draft.get("source_result_hash"):
        raise ValueError("результат источника изменился после preview — "
                         "перезапустите preview и подтвердите заново")
    key = str(payload.get("idempotency_key") or "").strip() \
        or str(draft.get("idempotency_key") or "")
    existing = find_run(key)
    # идемпотентность только для подтверждённой конвертации: сбойная
    # попытка восстановлению не мешает (ретрай создаёт проект заново)
    if existing and existing.get("status") == "confirmed":
        # ТЗ п.7: повторное подтверждение не создаёт второй проект
        return dict(reused=True, run=existing,
                    parent_id=existing.get("parent_id"))
    dups = _project_duplicates(str(payload.get("goal") or draft.get("goal")
                                   or ""), task_id)
    if dups and not payload.get("confirm_duplicate"):
        raise ValueError("похожий проект уже существует: %s — предложите "
                         "добавить этапы в него или подтвердите дубль "
                         "(confirm_duplicate=true)" %
                         ", ".join(str(d.get("task_id")) for d in dups))
    nodes = apply_edits(draft, payload)
    approved = [n for n in nodes if n.get("decision") == "approved"]
    if not approved:
        raise ValueError("нет одобренных задач: подтвердите хотя бы один "
                         "узел черновика")
    title = str(payload.get("title") or draft.get("title") or "").strip()[:300]
    goal = str(payload.get("goal") or draft.get("goal") or "").strip()[:2000]
    parent = store.create_task(
        text="Проект: %s\n\nЦель: %s\n\nИсточник: результат задачи %s "
             "(попытка %s, версия результата %s).\n\nЭтапы созданы из "
             "подтверждённых рекомендаций отчёта; каждая задача-этап несёт "
             "ссылку на свою находку." % (title or task_id, goal or title,
                                          task_id,
                                          draft.get("source_attempt") or "-",
                                          draft.get("source_result_version")
                                          or "-"),
        tags=["project"],
        importance=t_importance(task_id),
        allow_duplicate=True,
    )
    try:
        stage_ids = workflow.create_stages(
            parent["id"], [_stage_spec(n) for n in approved])
    except Exception as e:
        # компенсация (ТЗ п.7): частично созданный проект не остаётся без
        # ясного статуса — этапы и родитель закрываются, сбой фиксируется
        try:
            workflow.cancel_workflow(parent["id"], actor="project-draft")
        except (KeyError, ValueError):
            store.update_task(parent["id"], status="dropped",
                              result="создание проекта не удалось")
        run = _save_run(dict(
            draft_id=draft_id, source_task=task_id,
            source_attempt=draft.get("source_attempt") or "",
            source_result_hash=draft.get("source_result_hash") or "",
            idempotency_key=key, created_task_ids=[], parent_id=parent["id"],
            actor=str(actor or "owner"), status="failed",
            error=str(e)[:500]))
        raise RuntimeError(
            "создание проекта не удалось, частичный результат отменён: %s"
            % e) from e
    provenance = dict(
        (n["key"], dict(finding_id=(n.get("provenance") or dict())
                        .get("finding_id"),
                        source_task=task_id,
                        source_attempt=draft.get("source_attempt") or "",
                        source_result_hash=draft.get("source_result_hash")))
        for n in approved)
    run = _save_run(dict(
        draft_id=draft_id, source_task=task_id,
        source_attempt=draft.get("source_attempt") or "",
        source_result_hash=draft.get("source_result_hash") or "",
        idempotency_key=key, created_task_ids=list(stage_ids),
        parent_id=parent["id"], actor=str(actor or "owner"),
        status="confirmed", provenance=provenance))
    draft["status"] = "confirmed"
    _save_draft(draft)
    store.append_note(
        task_id, "[агент] [проект] Результат превращён в проект %s: этапов "
        "%d (%s). Источник отчёта доступен из каждой задачи-этапа."
        % (parent["id"], len(stage_ids),
           ", ".join(n["key"] for n in approved)))
    try:
        events_mod.emit("PROJECT_CREATED", task_id=task_id,
                        payload=dict(parent_id=parent["id"],
                                     stages=len(stage_ids),
                                     draft_id=draft_id))
    except Exception:
        pass
    return dict(reused=False, run=run, parent=parent, stages=stage_ids)


def t_importance(task_id: str) -> str:
    """Важность проекта наследуется от задачи-источника."""
    t = store.read_task(task_id) or dict()
    return str(t.get("importance") or "normal")
