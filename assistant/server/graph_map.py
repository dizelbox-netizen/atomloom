"""Живая карта проектов (промпт 23/30, задача T1519).

Навигационная карта зависимостей между задачами, скилами, знаниями/
решениями, сервисами, code_ref и документами. Пользовательский сценарий:
изменился сервис — ассистент показывает затронутые задачи, решения,
документацию и работающие скилы; сам ничего не меняет.

Принципы:
- производные рёбра НЕ хранятся: пересобираются из frontmatter state/
  (задачи, знания, скилы) при запросе с TTL-кэшем — markdown остаётся
  источником истины, параллельного хранилища нет;
- извлекаются только ПРЯМЫЕ структурные связи (confirmed); упоминание
  известного сервиса в тегах — inferred (пониженная уверенность);
  ручные LLM/человеческие связи — proposed до подтверждения владельцем;
- ручные рёбра хранятся в state/graph/edges.json (schema_version, атомарно);
- фильтрация скоупов ДО любых выборок: personal- и acl-записи знаний не
  видны не-владельцу — вместе с рёбрами, ведущими к ним (даже id).
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
import time

from server import config, knowledge as knowledge_engine, store

SCHEMA_VERSION = "1.0"

KINDS = ("task", "skill", "knowledge", "decision", "service", "code_ref",
         "doc")
RELATIONS = ("attachment", "relates", "duplicate_of", "schedule_of",
             "runs_skill", "mentions_service", "decides", "sourced_from",
             "about_service", "touches_code", "depends_on", "supersedes",
             "refs", "linked")
EDGE_STATUSES = ("confirmed", "inferred", "proposed", "rejected")

DECISION_KINDS = ("decision", "rejected")

_TTL_S = 60.0
_MAX_NODES_HARD = 500
_MAX_DEPTH_HARD = 10

_LOCK = threading.RLock()
_CACHE: dict = {"edges": None, "ts": 0.0}


def _now() -> float:
    return time.monotonic()


def _edge_id(*parts) -> str:
    raw = "\x00".join(str(p) for p in parts)
    return "d" + hashlib.sha1(raw.encode("utf-8")).hexdigest()[:12]


def _ref(kind, id_, scope=""):
    return dict(kind=str(kind), id=str(id_), scope=str(scope or ""))


def _key(ref: dict) -> tuple:
    return (str(ref.get("kind")), str(ref.get("id")))


# --- доступ к сущностям ------------------------------------------------------

def _task_label(task_id):
    t = store.read_task(task_id)
    if not t:
        return None
    text = str(t.get("text") or "").strip().splitlines()
    title = text[0][:120] if text else ""
    return title or task_id


def _knowledge_entry(entry_id):
    for e in knowledge_engine.list_entries():
        if str(e.get("id")) == str(entry_id):
            return e
    return None


def _knowledge_visible(entry, viewer):
    """ACL-фильтр знаний/решений: personal-скоуп и acl[] — только владелец
    или перечисленный актор. Применяется ДО выборок графа."""
    if viewer == "owner":
        return True
    if knowledge_engine.is_personal_scope(entry.get("scope")):
        return False
    acl = entry.get("acl") or []
    if acl:
        return "owner" in [str(a) for a in acl] or str(viewer) in [str(a) for a in acl]
    return True


def entity_exists(kind, id_, viewer="owner"):
    """Существует ли сущность (для пометки stale-рёбер; исключение не бросает)."""
    kind, id_ = str(kind), str(id_)
    try:
        if kind == "task":
            return store.read_task(id_) is not None
        if kind == "skill":
            return (config.SKILLS / id_).is_dir()
        if kind in ("knowledge", "decision"):
            e = _knowledge_entry(id_)
            return e is not None and _knowledge_visible(e, viewer)
        if kind == "doc":
            rel = id_.lstrip("./")
            return any((base / rel).exists()
                       for base in (config.STATE, config.INBOX))
        # service/code_ref — производные узлы, существуют пока есть ребро
        return True
    except OSError:
        return False


def _entity_label(kind, id_):
    kind, id_ = str(kind), str(id_)
    if kind == "task":
        return _task_label(id_) or "(задача удалена)"
    if kind in ("knowledge", "decision"):
        e = _knowledge_entry(id_)
        if e is None:
            return "(запись удалена)"
        return str(e.get("title") or e.get("topic") or id_)[:120]
    if kind == "skill":
        return id_
    return id_


# --- извлечение производных связей -------------------------------------------

def _known_services() -> dict:
    """Известные сервисы: поле service записей знаний (имя → пример id)."""
    out: dict = {}
    for e in knowledge_engine.list_entries():
        svc = str(e.get("service") or "").strip()
        if svc:
            out.setdefault(svc, str(e.get("id") or ""))
    return out


def _strings(value) -> list:
    if value is None:
        return []
    if isinstance(value, (list, tuple)):
        return [str(v).strip() for v in value if str(v or "").strip()]
    return [str(value).strip()] if str(value).strip() else []


_TASK_ID_RE = re.compile(r"^\d{4}-\d{2}-\d{2}-T\d+$|^[A-Za-z]*\d+$")


def _derive_edges() -> list:
    """Прямые связи из frontmatter задач, знаний и скилов. Статус
    confirmed (структурное поле) либо inferred (упоминание сервиса в теге)."""
    edges = []
    seen = set()
    services = _known_services()

    def add(fk, fid, tk, tid, relation, source_ref, status="confirmed",
            confidence=1.0, fscope="", tscope=""):
        # дедуп по edge_id: повтор значения в одном frontmatter-поле
        # (например, дважды то же вложение) — одно ребро, а не два
        edge_id = _edge_id(fk, fid, tk, tid, relation, source_ref, status)
        if edge_id in seen:
            return
        seen.add(edge_id)
        edges.append(dict(
            edge_id=edge_id,
            from_=_ref(fk, fid, fscope), to=_ref(tk, tid, tscope),
            relation=relation, source_ref=str(source_ref)[:300],
            status=status, confidence=confidence,
            created_at=None, created_by="derived"))

    for t in store.list_tasks():
        tid = str(t.get("id"))
        for att in _strings(t.get("attachments")):
            add("task", tid, "doc", att, "attachment", "frontmatter:attachments")
        for link in _strings(t.get("context_links")):
            # ссылка, похожая на id задачи, остаётся task-ребром даже после
            # удаления цели — пропажа помечается target_missing, а не тихой
            # переквалификацией в doc
            if _TASK_ID_RE.match(link):
                add("task", tid, "task", link, "relates",
                    "frontmatter:context_links")
            else:
                add("task", tid, "doc", link, "relates",
                    "frontmatter:context_links")
        dup = str(t.get("duplicate_of") or "").strip()
        if dup:
            add("task", tid, "task", dup, "duplicate_of", "frontmatter:duplicate_of")
        parent = str(t.get("schedule_parent") or "").strip()
        if parent.startswith("skill:"):
            # повторяющийся экземпляр навыка: ссылка на шаблон навыка,
            # а не на задачу
            add("task", tid, "skill", parent[len("skill:"):], "schedule_of",
                "frontmatter:schedule_parent")
        elif parent:
            add("task", tid, "task", parent, "schedule_of",
                "frontmatter:schedule_parent")
        skill = str(t.get("skill") or "").strip()
        if skill:
            add("task", tid, "skill", skill, "runs_skill", "frontmatter:skill")
        for tag in _strings(t.get("tags")):
            if tag in services:
                add("task", tid, "service", tag, "mentions_service",
                    "frontmatter:tags", status="inferred", confidence=0.5)

    for e in knowledge_engine.list_entries():
        kid = str(e.get("id") or "")
        kkind = "decision" if str(e.get("kind")) in DECISION_KINDS else "knowledge"
        kscope = str(e.get("scope") or "global")
        for tid in _strings(e.get("related_tasks")):
            add(kkind, kid, "task", tid, "decides", "knowledge:related_tasks",
                fscope=kscope)
        for tid in _strings(e.get("source_task")):
            add(kkind, kid, "task", tid, "sourced_from", "knowledge:source_task",
                fscope=kscope)
        for svc in _strings(e.get("service")):
            add(kkind, kid, "service", svc, "about_service", "knowledge:service",
                fscope=kscope)
        for ref in _strings(e.get("code_ref")):
            add(kkind, kid, "code_ref", ref, "touches_code", "knowledge:code_ref",
                fscope=kscope)
        for dep in _strings(e.get("dependency_refs")):
            add(kkind, kid, "knowledge", dep, "depends_on",
                "knowledge:dependency_refs", fscope=kscope)
        sup = str(e.get("supersedes") or "").strip()
        if sup:
            add(kkind, kid, "knowledge", sup, "supersedes", "knowledge:supersedes",
                fscope=kscope)
        for ref in _strings(e.get("refs")):
            add(kkind, kid, "doc", ref, "refs", "knowledge:refs", fscope=kscope)
    return edges


def _derive_edges_cached() -> list:
    with _LOCK:
        now = _now()
        if _CACHE["edges"] is not None and now - _CACHE["ts"] < _TTL_S:
            return _CACHE["edges"]
        edges = _derive_edges()
        _CACHE["edges"] = edges
        _CACHE["ts"] = now
        return edges


def invalidate_cache():
    """Сбросить кэш производных рёбер (после изменения знаний/задач)."""
    with _LOCK:
        _CACHE["edges"] = None
        _CACHE["ts"] = 0.0


# --- ручные рёбра ------------------------------------------------------------

def _edges_path():
    p = config.STATE / "graph"
    p.mkdir(parents=True, exist_ok=True)
    return p / "edges.json"


def _read_manual() -> dict:
    p = _edges_path()
    if not p.exists():
        return dict(schema_version=SCHEMA_VERSION, edges=[])
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return dict(schema_version=SCHEMA_VERSION, edges=[])
    if not isinstance(data, dict) or not isinstance(data.get("edges"), list):
        return dict(schema_version=SCHEMA_VERSION, edges=[])
    data.setdefault("schema_version", SCHEMA_VERSION)
    return data


def _write_manual(data):
    store.atomic_write_text(
        _edges_path(), json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _parse_ref(value, field):
    if not isinstance(value, dict):
        raise ValueError("%s: ожидался объект {kind, id}" % field)
    kind = str(value.get("kind") or "").strip()
    id_ = str(value.get("id") or "").strip()
    if kind not in KINDS:
        raise ValueError("%s.kind — одно из %s" % (field, "|".join(KINDS)))
    if not id_:
        raise ValueError("%s.id обязателен" % field)
    return _ref(kind, id_, str(value.get("scope") or ""))


def propose_edge(from_ref, to_ref, relation, note="", by="agent",
                 source_ref="manual") -> dict:
    """Предложить ручное ребро. Независимо от автора оно создаётся со
    статусом proposed — подтверждает владелец (approve)."""
    if relation not in RELATIONS:
        raise ValueError("relation — одно из %s" % "|".join(RELATIONS))
    f, t = _parse_ref(from_ref, "from"), _parse_ref(to_ref, "to")
    with _LOCK:
        data = _read_manual()
        edges = data["edges"]
        for e in edges:
            if (_key(e["from_"]) == _key(f) and _key(e["to"]) == _key(t)
                    and e.get("relation") == relation
                    and e.get("status") in ("proposed", "confirmed")):
                return e  # дедуп: тот же факт — то же ребро
        edge = dict(
            edge_id="m%04d" % (len(edges) + 1),
            from_=f, to=t, relation=relation,
            source_ref=str(source_ref or "manual")[:300],
            status="proposed", confidence=0.0,
            note=str(note or "")[:500], created_by=str(by or "agent"),
            created_at=store.now_iso(), updated_at=store.now_iso())
        edges.append(edge)
        _write_manual(data)
        return edge


def _find_manual(data, edge_id):
    for e in data["edges"]:
        if e.get("edge_id") == edge_id:
            return e
    return None


def approve_edge(edge_id, by="owner", approve=True) -> dict:
    """Решение владельца по proposed-ребру: confirmed либо rejected."""
    with _LOCK:
        data = _read_manual()
        edge = _find_manual(data, edge_id)
        if edge is None:
            raise KeyError(edge_id)
        edge["status"] = "confirmed" if approve else "rejected"
        edge["updated_at"] = store.now_iso()
        edge["decided_by"] = str(by or "owner")
        _write_manual(data)
        return edge


# --- запросы графа -----------------------------------------------------------

def _visible_edge(edge, viewer):
    """Ребро видно, если видны ОБЕ сущности (ACL до выборок: скрытая
    сущность не раскрывается даже идентификатором)."""
    if viewer == "owner":
        return True
    for side in (edge["from_"], edge["to"]):
        kind, id_ = _key(side)
        if kind in ("knowledge", "decision"):
            e = _knowledge_entry(id_)
            if e is None or not _knowledge_visible(e, viewer):
                return False
    return True


def _edge_view(edge, viewer):
    view = dict(edge)
    view["from_label"] = _entity_label(*_key(edge["from_"]))
    view["to_label"] = _entity_label(*_key(edge["to"]))
    view["target_missing"] = not entity_exists(*_key(edge["to"]), viewer=viewer)
    view["source_missing"] = not entity_exists(*_key(edge["from_"]), viewer=viewer)
    view["to"] = dict(edge["to"])
    return view


def _all_edges(viewer):
    manual = [e for e in _read_manual()["edges"]
              if e.get("status") in ("confirmed", "proposed")]
    derived = _derive_edges_cached()
    return [e for e in list(derived) + list(manual) if _visible_edge(e, viewer)]


def neighbors(kind, id_, viewer="owner") -> dict:
    """Все рёбра сущности (исходящие и входящие) с ярлыками и пометкой
    удалённых/недоступных концов. Неизвестная сущность не ошибка:
    роут отдаёт 200 с exists=false и пустым списком рёбер."""
    ref = _ref(kind, id_)
    edges = [dict(_edge_view(e, viewer),
                  direction=("out" if _key(e["from_"]) == _key(ref) else "in"))
             for e in _all_edges(viewer)
             if _key(e["from_"]) == _key(ref) or _key(e["to"]) == _key(ref)]
    return dict(entity=ref, label=_entity_label(kind, id_),
                exists=entity_exists(kind, id_, viewer=viewer),
                edges=edges,
                counts=dict(total=len(edges),
                            confirmed=sum(1 for e in edges if e["status"] == "confirmed"),
                            proposed=sum(1 for e in edges if e["status"] == "proposed")))


def impact(kind, id_, depth=3, max_nodes=200, viewer="owner") -> dict:
    """Радиус влияния: обратная достижимость от сущности (кто ссылается на
    неё, транзитивно) с ограничением глубины и числа узлов. Циклы не
    приводят к зацикливанию (visited), удалённые узлы помечаются."""
    try:
        depth = min(max(int(depth), 1), _MAX_DEPTH_HARD)
        max_nodes = min(max(int(max_nodes), 1), _MAX_NODES_HARD)
    except (TypeError, ValueError):
        raise ValueError("depth и max_nodes — целые числа")
    root = _ref(kind, id_)
    edges = _all_edges(viewer)
    reverse: dict = {}
    for e in edges:
        reverse.setdefault(_key(e["to"]), []).append(e)
    visited = {_key(root)}
    affected = []
    frontier = [(_key(root), 0)]
    truncated = False
    while frontier:
        node_key, d = frontier.pop(0)
        if d >= depth:
            continue
        for e in reverse.get(node_key, []):
            src = _key(e["from_"])
            if src in visited:
                continue
            if len(visited) >= max_nodes:
                truncated = True
                break
            visited.add(src)
            affected.append(dict(
                kind=src[0], id=src[1],
                label=_entity_label(*src),
                depth=d + 1, relation=e["relation"],
                edge_id=e["edge_id"], status=e["status"],
                via=_entity_label(*(node_key[0], node_key[1])) if d else "",
                exists=entity_exists(src[0], src[1], viewer=viewer)))
            frontier.append((src, d + 1))
        if truncated:
            break
    affected.sort(key=lambda a: (a["depth"], a["kind"], a["id"]))
    return dict(entity=root, label=_entity_label(kind, id_),
                exists=entity_exists(kind, id_, viewer=viewer),
                affected=affected, truncated=truncated,
                counts=dict(nodes=len(visited) - 1, max_depth=depth,
                            max_nodes=max_nodes))
