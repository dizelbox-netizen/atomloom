"""Четыре уровня памяти (этап 06.4, T518): Task / Skill / Project-Domain /
Personal.

Мастер-промпт §06.4. Память — НЕ один файл: каждый уровень имеет своё
хранилище, свои права записи и隔离 областей:

| Уровень    | Хранилище                                   | Запись            |
|------------|---------------------------------------------|-------------------|
| task       | state/tasks/<id>.md (тело, уточнения, план) | решатель задачи   |
| skill      | state/skills/<имя>/experience.md            | решатель экземпляра |
| project    | state/knowledge/entries (scope=project:*)   | знания, владелец подтверждает |
| personal   | state/knowledge/entries (scope=personal:*)  | только владелец (согласие) |

Ключевое правило: память НЕ распространяется между областями с разными
правами доступа. read(level, scope) отдаёт записи только своего scope
(и global для project-уровня); skill-опыт недоступен другим навыкам,
personal — недоступен агентам без явного разрешения владельца.

Уровень — надстройка над существующими хранилищами (не новая база):
state/tasks, skills и knowledge остаются источниками правды.
"""
from __future__ import annotations

import hashlib
import threading
from pathlib import Path

from server import config, knowledge as knowledge_engine
from server.store import atomic_write_text

LEVELS = ("task", "skill", "project", "personal")

# scopes знания, попадающие на соответствующий уровень памяти
_LEVEL_SCOPE_PREFIX = {"project": "project:", "personal": "personal:"}
_LOCK = threading.RLock()


class MemoryError(ValueError):
    pass


def _check_level(level: str) -> str:
    level = str(level or "").strip().lower()
    if level not in LEVELS:
        raise MemoryError("уровень памяти: разрешены %s" % ", ".join(LEVELS))
    return level


def _runtime_paths(level: str, scope: str) -> list[Path]:
    if not scope:
        raise MemoryError("scope обязателен")
    safe = "".join(c for c in scope if c.isalnum() or c in "-_.")[:60] or "scope"
    digest = hashlib.sha256(scope.encode("utf-8")).hexdigest()[:16]
    root = config.RUNTIME / "memory"
    current = root / ("%s-%s-%s.md" % (level, safe, digest))
    legacy_safe = "".join(c for c in scope if c.isalnum() or c in "-_.")[:80] or "default"
    return [current, root / ("%s-%s.md" % (level, legacy_safe))]


def _read_runtime(path: Path, level: str, scope: str) -> str:
    try:
        raw = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return ""
    return raw if raw.startswith("# %s memory · %s\n" % (level, scope)) else ""


def write(level: str, *, scope: str, key: str, text: str,
          actor: str = "agent", source: str = "", refs: list | None = None,
          constraints: list | None = None, valid_until: str = "") -> dict:
    """Записать фрагмент памяти на уровень.

    - project/personal → структурированная запись знаний (knowledge.py),
      статус по умолчанию proposed (персональные — только от владельца);
    - task/skill → файл в state/runtime/memory/<level>-<scope>-<hash>.md
      (рабочее состояние: агент и решатель пишут сами, источником правды
      для task остаётся файл задачи, здесь — рабочие заметки).
    """
    level = _check_level(level)
    scope = str(scope or "").strip()
    text = str(text or "").strip()
    if not scope or not text:
        raise MemoryError("scope и text обязательны")
    if level == "personal" and actor != "owner":
        raise MemoryError("personal-память пишет только владелец (согласие, §06.4)")
    if level in ("project", "personal"):
        entry = knowledge_engine.create({
            "scope": _LEVEL_SCOPE_PREFIX[level] + scope,
            "kind": "reference",
            "title": key or scope,
            "body": text,
            "source": source or "memory:%s" % actor,
            "refs": refs or [], "constraints": constraints or [],
            "valid_until": valid_until,
        })
        return {"level": level, "id": entry["id"], "storage": "knowledge",
                "status": entry.get("status")}
    d = config.RUNTIME / "memory"
    with _LOCK:
        d.mkdir(parents=True, exist_ok=True)
        p, legacy = _runtime_paths(level, scope)
        header = "# %s memory · %s\n\n" % (level, scope)
        if not p.exists():
            atomic_write_text(p, _read_runtime(legacy, level, scope) or header)
        with p.open("a", encoding="utf-8") as f:
            f.write("- %s (%s) [%s]: %s\n"
                    % (knowledge_engine._now(), actor, key or "-", text))
        try:
            rel = str(p.relative_to(config.ROOT))
        except ValueError:
            rel = str(p)
        return {"level": level, "path": rel, "appended": True}


def read(level: str, *, scope: str, actor: str = "agent") -> list[dict]:
    """Прочитать память уровня. Изоляция областей:
    - project: записи своего scope + global; чужие project:* не отдаются;
    - personal: агентам доступ запрещён без actor='owner' (согласие владельца);
    - task/skill: файл рабочего состояния своего scope (у другого scope — пусто).
    """
    level = _check_level(level)
    scope = str(scope or "").strip()
    if level == "personal" and actor != "owner":
        return []
    if level in ("project", "personal"):
        own_scope = _LEVEL_SCOPE_PREFIX[level] + scope
        own = knowledge_engine.list_entries(scope=own_scope)
        items = [dict(e) for e in own if e.get("scope") == own_scope]
        if level == "project":
            items += [dict(e) for e in
                      knowledge_engine.list_entries(scope="global") if e.get("scope") == "global"]
        # assistant-003: rejected/superseded/archived не выдаются как факты
        items = [e for e in items
                 if str(e.get("status")) in knowledge_engine.VISIBLE_STATUSES]
        return [{k: v for k, v in knowledge_engine.context_view(e).items() if k != "history"}
                for e in items]
    raw = ""
    for p in _runtime_paths(level, scope):
        raw = _read_runtime(p, level, scope)
        if raw:
            break
    return [{"line": ln} for ln in raw.splitlines()
            if ln.startswith("- ")]


def clear_runtime(level: str, *, scope: str) -> int:
    """Очистить файл рабочего состояния task/skill (task-память задачи
    заканчивается вместе с задачей). knowledge-уровни не трогает."""
    level = _check_level(level)
    if level in ("project", "personal"):
        raise MemoryError("knowledge-уровни очищаются решением владельца, "
                          "не clear_runtime")
    scope = str(scope or "").strip()
    removed = 0
    with _LOCK:
        for p in _runtime_paths(level, scope):
            if _read_runtime(p, level, scope):
                p.unlink(missing_ok=True)
                removed += 1
    return removed
