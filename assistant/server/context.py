"""Лёгкий локальный retrieval по knowledge/context/inbox/skills.

Не требует внешних embedding-сервисов: UTF-8 токены, IDF и overlap. Этого
достаточно для сборки топ-подсказок к задаче; markdown-файлы остаются
источником правды.
"""
from __future__ import annotations

import math
import re
from pathlib import Path

from server import config
from server.store import _parse_frontmatter, _task_path


def _rel_to_root(p: Path) -> str:
    """Путь относительно корня ассистента; вне корня (тестовые tmp_path,
    monkeypatch-корни знаний) — абсолютный путь без исключения."""
    try:
        return str(p.relative_to(config.ROOT))
    except ValueError:
        return str(p)


def _task_rel_path(task_id: str) -> str:
    return _rel_to_root(_task_path(task_id))


def _task_docs() -> list[dict]:
    """Задачи как документы поиска (T030): текст + результат + уточнения.

    Результат (`result`) — главный, что ищет владелец по завершённым задачам;
    уточнения (`notes`) — договорённости, потерю которых в поиске тоже больно.
    Журнал не индексируем: меняется каждый шаг агента и шумит.
    """
    from server import store
    out: list[dict] = []
    try:
        tasks = store.list_tasks()
    except Exception:
        return out
    for t in tasks:
        parts = [str(t.get("text") or "")]
        if t.get("result"):
            parts.append("Результат: " + str(t["result"]))
        parts.extend(str(n) for n in (t.get("notes") or []))
        title = str(t.get("text") or "").strip().splitlines()[0] if str(t.get("text") or "").strip() else t.get("id")
        out.append({
            "kind": "task",
            "path": _task_rel_path(str(t.get('id') or "")),
            "task_id": str(t.get("id") or ""),
            "title": f"{t.get('id')} · {title}",
            "body": "\n".join(parts),
        })
    return out


def _docs() -> list[dict]:
    out = _task_docs()
    roots = [
        (config.KNOWLEDGE, "knowledge"),
        (config.CONTEXT, "context"),
        (config.INBOX, "inbox"),
        (config.SKILLS, "skill"),
    ]
    for root, kind in roots:
        if not root.exists():
            continue
        for p in sorted(root.rglob("*.md")):
            try:
                raw = p.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            meta, body = _parse_frontmatter(raw)
            if kind == "skill":
                # Название хита навыка — по ИМЕНИ НАВЫКА (каталог state/skills/<имя>/),
                # а не по имени файла («experience»/«skill»). Так в поиске видно,
                # какой именно навык найден, а не «experience experience experience».
                skill = p.parent.name
                if p.stem == "skill":
                    title = skill
                elif p.stem == "experience":
                    title = f"{skill} · опыт"
                else:
                    title = f"{skill} · {p.stem}"
            else:
                title = str(meta.get("title") or p.stem)
            out.append({
                "kind": kind,
                "path": _rel_to_root(p),
                "title": title,
                "body": body,
            })
    return out


# Очистка markdown для сниппета: поиск показывает текст, а не разметку
# («##1.» / «**клиента**» в превью выглядели «криво»).
_MD_FENCE = re.compile(r"^```.*$", flags=re.M)
_MD_HEADING = re.compile(r"^#{1,6}\s*", flags=re.M)
_MD_QUOTE = re.compile(r"^>\s?", flags=re.M)
_MD_BULLET = re.compile(r"^[\s]*[-*+]\s+", flags=re.M)
_MD_CHECK = re.compile(r"^\[[ xX]\]\s*", flags=re.M)
_MD_CALLOUT = re.compile(r"^:::\w+\s*", flags=re.M)
_MD_LINK = re.compile(r"\[([^\]]*)]\([^)]*\)")


def _clean_md(s: str) -> str:
    s = _MD_FENCE.sub("", s)
    s = _MD_HEADING.sub("", s)
    s = _MD_QUOTE.sub("", s)
    s = _MD_BULLET.sub("", s)
    s = _MD_CHECK.sub("", s)
    s = _MD_CALLOUT.sub("", s)
    s = _MD_LINK.sub(r"\1", s)
    s = s.replace("**", "").replace("`", "").replace("$$", "")
    s = s.replace("~~", "").replace("*", "")
    s = re.sub(r"~\[[^\]]*\]~", "", s)
    s = re.sub(r"\s+", " ", s)
    return s.strip()


def _tokens(text: str) -> list[str]:
    return [t.lower() for t in re.findall(r"[\wа-яё]{2,}", text or "", flags=re.I)]


def _snippet(body: str, query_tokens: list[str], limit: int = 420) -> str:
    body = _clean_md(body)
    if not body:
        return ""
    lower = body.lower()
    best, best_score = 0, -1
    step = 120
    for i in range(0, max(1, len(body) - 1), step):
        chunk = lower[i:i + limit]
        score = sum(1 for tok in set(query_tokens) if tok in chunk)
        if score > best_score:
            best, best_score = i, score
    return body[best:best + limit]


def search(query: str, *, limit: int = 8,
           exclude_task_id: str | None = None) -> list[dict]:
    query = (query or "").strip()
    if not query:
        return []
    docs = _docs()
    if not docs:
        return []
    q_tokens = _tokens(query)
    q_set = set(q_tokens)
    if not q_set:
        return []
    doc_tokens = [_tokens(d["title"] + " " + d["body"]) for d in docs]
    n_docs = len(docs)
    df: dict[str, int] = {}
    for toks in doc_tokens:
        for tok in set(toks):
            if tok in q_set:
                df[tok] = df.get(tok, 0) + 1
    scored: list[tuple[float, dict, list[str]]] = []
    for doc, toks in zip(docs, doc_tokens):
        # Т209: задача не подсказывается сама к себе как «релевантный контекст»
        if exclude_task_id and doc.get("task_id") == exclude_task_id:
            continue
        title_tokens = set(_tokens(doc["title"]))
        matches = q_set & set(toks)
        if not matches:
            continue
        idf = sum(math.log(1 + n_docs / (1 + df.get(tok, 0)))
                  for tok in matches) / len(matches)
        coverage = len(matches) / len(q_set)
        title_bonus = 0.25 if q_set & title_tokens else 0.0
        kind_bonus = {"task": 0.10, "knowledge": 0.08, "skill": 0.05,
                      "context": 0.02, "inbox": 0.0}.get(doc["kind"], 0.0)
        score = 0.55 * coverage + 0.28 * idf + title_bonus + kind_bonus
        scored.append((score, doc, sorted(matches)))
    scored.sort(key=lambda x: x[0], reverse=True)
    out = []
    for score, doc, matched in scored[:max(1, limit)]:
        hit = {
            "kind": doc["kind"],
            "path": doc["path"],
            "title": doc["title"],
            "score": round(score, 4),
            "matched": matched,
            "snippet": _snippet(doc["body"], q_tokens),
        }
        if doc.get("task_id"):
            # T030: хит-задача содержит id — фронт откроет просмотр задачи
            hit["task_id"] = doc["task_id"]
        out.append(hit)
    return out


def relevant_for_task(task: dict, *, limit: int = 4) -> list[dict]:
    text = " ".join([str(task.get("text") or ""),
                     " ".join(task.get("tags") or [])])
    return search(text, limit=limit, exclude_task_id=str(task.get("id") or ""))
