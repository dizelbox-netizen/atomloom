"""Фабрика навыков (P1-06, промпт 06/30, задача T1514).

Находит повторяемые успешные процессы в истории выполненных задач и
предлагает черновики новых навыков — ничего не создавая и не публикуя
самовольно:

- кандидаты — done-задачи БЕЗ skill (экземпляры навыков и eval-запуски
  исключены); кластеризация детерминированная: Jaccard-похожесть ключевых
  слов + совпадение тегов (никаких LLM-оценок — стиль improve.py/evals.py);
- критерий повторяемости: минимум SKILL_FACTORY_MIN_CLUSTER похожих
  выполнений; при непустом result у большинства качество подтверждено,
  иначе предложение помечается гипотезой (verified_quality=false) и
  автопубликации не подлежит;
- параметры: даты/время/номера/идентификаторы из текста заменяются
  плейсхолдерами и переходят в schema inputs; секретоподобные значения
  в шаблон и примеры не попадают (фильтр секретов);
- дубликаты: если у кластера есть близкий существующий навык, предложение
  помечается kind=improvement и указывает на него — предлагается улучшение,
  а не второй навык с тем же назначением;
- черновик (GeneratedSkillDraft) создаётся ТОЛЬКО по явному действию
  владельца (POST draft), idempotency по cluster_id; публикация — вручную
  через существующий редактор навыков (create_skill), запуск/evals —
  существующими путями.

Хранилище — state/meta/skill_opportunities.json (SKILL_FACTORY_DB),
schema_version=1, атомарная запись (tmp+replace), RLock; решения владельца
(dismissed/drafted) при пересчёте предложений сохраняются.
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from datetime import datetime, timezone

from server import config, store

_LOCK = threading.RLock()
_SCHEMA_VERSION = 1
_STATUSES = ("proposed", "drafted", "dismissed")
KINDS = ("new", "improvement")

# Порог похожести: доля общих ключевых слов (Jaccard). Совпадение тега
# снижает порог — сгруппированные тегом задачи тематически близки.
JACCARD_MIN = 0.34
JACCARD_TAG_MIN = 0.22
MAX_KEYWORDS = 40
MIN_KEYWORDS = 4
# Кластеры больше этого размера — размытые (транзитивное замыкание сшило
# слабо похожие задачи): предложение из них не строится, сигнал не тот.
MAX_CLUSTER_SIZE = 10

_STOPWORDS = {
    "нужно", "нужен", "нужно", "сделать", "проверить", "проверка",
    "задача", "задачи", "только", "который", "которая", "чтобы",
    "после", "перед", "когда", "если", "также", "затем", "потом", "очень",
    "всех", "это", "эта", "эти", "для", "как", "так", "ещё",
    "еще", "было", "будет", "есть", "быть", "мне", "сейчас", "можно",
    "about", "after", "before", "there", "their", "which", "would", "should",
    "could", "please", "check", "need", "needs", "want", "make", "sure",
}

_DATE_RE = re.compile(r"\b\d{4}-\d{2}-\d{2}\b")
_TIME_RE = re.compile(r"\b\d{2}:\d{2}\b")
_ID_RE = re.compile(r"\b(?:T\d{3,6}|OMS-\d+|\d{4,6})\b")
_NUM_RE = re.compile(r"\b\d{2,6}\b")
_SECRET_RE = re.compile(
    r"(?i)(authorization|bearer\s+[a-z0-9._-]{16,}|api[_-]?key|secret"
    r"|password|token\s*[:=])")


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def enabled() -> bool:
    return bool(config.SKILL_FACTORY_ENABLED)


def min_cluster() -> int:
    n = int(config.SKILL_FACTORY_MIN_CLUSTER or 3)
    return max(2, n)


# --- текстовые утилиты --------------------------------------------------------

def _keywords(text: str) -> set:
    words = re.findall(r"[а-яёa-z0-9]+", str(text or "").lower())
    ks = {w for w in words if len(w) >= 5 and w not in _STOPWORDS}
    if len(ks) > MAX_KEYWORDS:
        # устойчивый порядок: слова по первому появлению в тексте
        seen = []
        for w in words:
            if w in ks and w not in seen:
                seen.append(w)
            if len(seen) >= MAX_KEYWORDS:
                break
        ks = set(seen)
    return ks


def _jaccard(a: set, b: set) -> float:
    if not a or not b:
        return 0.0
    inter = len(a & b)
    if not inter:
        return 0.0
    return inter / len(a | b)


def _secretish(text: str) -> bool:
    return bool(_SECRET_RE.search(str(text or "")))


# --- кандидаты и кластеризация -------------------------------------------------

def _candidate_tasks() -> list:
    tasks = store.list_tasks(status="done")
    out = []
    for t in tasks:
        if t.get("skill"):
            continue  # экземпляры навыков — уже типизированы
        tags = [str(x) for x in (t.get("tags") or [])]
        if "eval" in tags:
            continue
        out.append(t)
    return out


def _quality_confirmed(t: dict) -> bool:
    """Качество подтверждено: у задачи непустой result (не «молчаливый done»)."""
    return bool(str(t.get("result") or "").strip())


def _pair_similar(a: dict, ka: set, b: dict, kb: set) -> bool:
    if len(ka) < MIN_KEYWORDS or len(kb) < MIN_KEYWORDS:
        return False
    j = _jaccard(ka, kb)
    at = {str(x) for x in (a.get("tags") or [])}
    bt = {str(x) for x in (b.get("tags") or [])}
    shared_tag = bool(at & bt)
    return j >= (JACCARD_TAG_MIN if shared_tag else JACCARD_MIN)


def _cluster_tasks(tasks: list) -> list:
    """Кластеры похожих задач: union-find по парной похожести."""
    keys = [_keywords(t.get("text") or "") for t in tasks]
    parent = list(range(len(tasks)))

    def find(i):
        while parent[i] != i:
            parent[i] = parent[parent[i]]
            i = parent[i]
        return i

    for i in range(len(tasks)):
        for j in range(i + 1, len(tasks)):
            if _pair_similar(tasks[i], keys[i], tasks[j], keys[j]):
                ri, rj = find(i), find(j)
                if ri != rj:
                    parent[ri] = rj
    clusters = {}
    for i in range(len(tasks)):
        clusters.setdefault(find(i), []).append(tasks[i])
    return list(clusters.values())


# --- извлечение параметров (шаблон из кластера) ---------------------------------

def _base_text(texts: list) -> str:
    """Основа шаблона — самый короткий текст кластера (обычно обобщённый)."""
    candidates = [str(t or "").strip() for t in texts if str(t or "").strip()]
    return min(candidates, key=len) if candidates else ""


def _extract_params(text: str):
    """Заменяет даты/время/идентификаторы/числа плейсхолдерами.

    Возвращает (template, inputs, samples). Секретоподобные значения в
    samples не попадают — остаётся только плейсхолдер.
    """
    inputs: list = []
    samples: list = []

    def _add(kind: str, value: str, ttype: str) -> str:
        name = kind
        i = 2
        while any(inp.get("name") == name for inp in inputs):
            name = kind + "_" + str(i)
            i += 1
        if _secretish(value):
            # секрет не попадает в пример и описание
            desc = "значение-секрет скрыто (задайте параметр вручную)"
            samples.append({"name": name, "secret_filtered": True})
        else:
            desc = "пример из исходных задач: " + value
            samples.append({"name": name, "sample": value})
        inputs.append({"name": name, "type": ttype, "required": True,
                       "description": desc[:300]})
        return "{{" + name + "}}"

    t = _DATE_RE.sub(lambda m: _add("дата", m.group(0), "string"), text)
    t = _TIME_RE.sub(lambda m: _add("время", m.group(0), "string"), t)
    t = _ID_RE.sub(lambda m: _add("идентификатор", m.group(0), "string"), t)
    t = _NUM_RE.sub(lambda m: _add("число", m.group(0), "number"), t)
    return t, inputs, samples


# --- существующие навыки (детект дубликатов) ------------------------------------

def _similar_skills(keys: set, common_tags: list) -> list:
    """Существующие навыки с той же функцией: похожесть имени/текста или
    совпадение тегов. Возвращает [{name, title, similarity}]."""
    out = []
    tagset = set(str(x) for x in (common_tags or []))
    for sk in store.list_skills():
        name_keys = _keywords((sk.get("name") or "") + " "
                              + (sk.get("title") or ""))
        skeys = name_keys | _keywords(sk.get("text") or "")
        sim = _jaccard(keys, skeys)
        # пересечение ключевых слов с самим ИМЕНЕМ навыка — сильный сигнал:
        # «проверка-деплоя» против кластера проверок деплоя — тот же навык
        if len(keys & name_keys) >= 1:
            sim = max(sim, JACCARD_MIN)
        stags = {str(x) for x in (sk.get("tags") or [])}
        if tagset and stags and stags.issubset(tagset):
            sim = max(sim, JACCARD_TAG_MIN + 0.01)
        if sim >= JACCARD_TAG_MIN:
            out.append({"name": sk.get("name"), "title": sk.get("title"),
                        "similarity": round(sim, 2)})
    out.sort(key=lambda x: -x["similarity"])
    return out


# --- пересчёт предложений --------------------------------------------------------

def compute_opportunities(min_n: int | None = None) -> list:
    """Детерминированный пересчёт предложений по истории done-задач.

    min_n — минимум похожих выполнений (по умолчанию
    SKILL_FACTORY_MIN_CLUSTER). Меньше похожих выполнений или нет
    подтверждения качества — предложения нет (гипотеза не публикуется).
    """
    min_n = max(2, int(min_n or min_cluster()))
    tasks = _candidate_tasks()
    clusters = _cluster_tasks(tasks)
    out = []
    for cl in clusters:
        if len(cl) < min_n or len(cl) > MAX_CLUSTER_SIZE:
            continue
        ids = sorted(str(t.get("id")) for t in cl)
        keys = set()
        freq = {}
        for t in cl:
            tk = _keywords(t.get("text") or "")
            keys |= tk
            for w in tk:
                freq[w] = freq.get(w, 0) + 1
        tagsets = [set(str(x) for x in (t.get("tags") or [])) for t in cl]
        common_tags = sorted(set.intersection(*tagsets) or set())
        texts = [str(t.get("text") or "").strip() for t in cl]
        quality_n = sum(1 for t in cl if _quality_confirmed(t))
        verified = quality_n == len(cl)
        template, inputs, samples = _extract_params(_base_text(texts))
        sims = _similar_skills(keys, common_tags)
        # имя из самых частых слов кластера (не алфавитных первых)
        top_freq = sorted(freq.items(), key=lambda kv: (-kv[1], kv[0]))[:5]
        name_src = " ".join(w for w, _ in top_freq) or "повторяемая-задача"
        slug = re.sub(r"[^a-zа-яё0-9]+", "-",
                      name_src.lower()).strip("-")[:48] or "повторяемая-задача"
        score = round(min(1.0, 0.2 * len(cl) + 0.3 * (quality_n / len(cl))
                          + (0.2 if common_tags else 0.0)
                          + (0.3 if inputs else 0.15)), 2)
        out.append({
            "cluster_id": "c" + hashlib.sha1(
                ",".join(ids).encode()).hexdigest()[:12],
            "task_ids": ids,
            "size": len(cl),
            "common_keywords": sorted(
                [w for w, _ in sorted(freq.items(),
                                      key=lambda kv: (-kv[1], kv[0]))[:15]]),
            "common_tags": common_tags,
            "evidence": {
                "tasks": [
                    {"id": t.get("id"),
                     "status": t.get("status"),
                     "created": t.get("created"),
                     "quality_confirmed": _quality_confirmed(t)}
                    for t in cl
                ],
                "param_samples": samples,
            },
            "score": score,
            "verified_quality": verified,
            "kind": "improvement" if sims else "new",
            "similar_existing_skills": sims[:3],
            "suggested_name": slug,
            "suggested_title": texts[0][:60] if texts else slug,
            "template": template,
            "inputs": inputs,
            "success_criteria": [],
            "needs_review": (not verified) or (not inputs),
        })
    out.sort(key=lambda o: -o["score"])
    return out


# --- хранилище -------------------------------------------------------------------

def _db() -> dict:
    try:
        data = json.loads(config.SKILL_FACTORY_DB.read_text(encoding="utf-8"))
        if int(data.get("schema_version") or 0) != _SCHEMA_VERSION:
            return {"schema_version": _SCHEMA_VERSION, "opportunities": [],
                    "drafts": []}
        return data
    except (OSError, json.JSONDecodeError, TypeError, ValueError):
        return {"schema_version": _SCHEMA_VERSION, "opportunities": [],
                "drafts": []}


def _save(data: dict) -> None:
    p = config.SKILL_FACTORY_DB
    p.parent.mkdir(parents=True, exist_ok=True)
    data["schema_version"] = _SCHEMA_VERSION
    data["updated_at"] = _now()
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    tmp.replace(p)


def list_opportunities(min_n: int | None = None) -> dict:
    """Свежий пересчёт + сохранённые решения владельца (dismissed/drafted)."""
    with _LOCK:
        data = _db()
        saved = {o.get("cluster_id"): o for o in data["opportunities"]}
        fresh = compute_opportunities(min_n)
        out = []
        changed = False
        for o in fresh:
            prev = saved.get(o["cluster_id"])
            if prev:
                o["status"] = prev.get("status") or "proposed"
                o["draft_id"] = prev.get("draft_id")
            else:
                o["status"] = "proposed"
                # предложение впервые — фиксируем в хранилище, чтобы решения
                # владельца (dismiss/draft) работали без предварительного GET
                data["opportunities"].append(o)
                changed = True
            out.append(o)
        if changed:
            _save(data)
        return {"enabled": enabled(), "min_cluster": min_n,
                "opportunities": [o for o in out
                                  if o.get("status") != "dismissed"]}


def dismiss_opportunity(cluster_id: str, actor: str = "owner") -> dict | None:
    with _LOCK:
        data = _db()
        for o in data["opportunities"]:
            if o.get("cluster_id") == cluster_id:
                o["status"] = "dismissed"
                o["updated_at"] = _now()
                o["actor"] = actor
                _save(data)
                return o
        # неизвестный cluster_id (ни предложений, ни черновиков) — не решение,
        # а ошибка вызова: 404 на уровне API
        return None


def _find_saved(cluster_id: str) -> dict | None:
    data = _db()
    for o in data["opportunities"]:
        if o.get("cluster_id") == cluster_id:
            return o
    return None


# --- валидация и черновик ---------------------------------------------------------

def validate_draft(draft: dict) -> list:
    """Структурная проверка черновика (как preview): список ошибок."""
    errors = []
    if int(draft.get("schema_version") or 0) != _SCHEMA_VERSION:
        errors.append("schema_version не совпадает")
    if not str(draft.get("template") or "").strip():
        errors.append("шаблон пуст")
    ins = draft.get("inputs")
    if not isinstance(ins, list) or not all(
            isinstance(i, dict) and i.get("name") for i in ins):
        errors.append("inputs: список словарей с name")
    if not isinstance(draft.get("success_criteria"), list):
        errors.append("success_criteria: список")
    if not draft.get("source_tasks"):
        errors.append("нет исходных задач (source_tasks)")
    for field in ("template", "inputs", "success_criteria"):
        blob = json.dumps(draft.get(field) or "", ensure_ascii=False)
        if _secretish(blob):
            errors.append(field + ": секретоподобная строка")
    if _DATE_RE.search(str(draft.get("template") or "")):
        errors.append("в шаблоне осталась конкретная дата (нужен плейсхолдер)")
    return errors


def create_draft(cluster_id: str, *, actor: str = "owner",
                 min_n: int | None = None,
                 success_criteria: list | None = None) -> dict:
    """Черновик навыка из предложения (idempotency по cluster_id).
    Навык НЕ создаётся — публикация остаётся ручной."""
    with _LOCK:
        data = _db()
        for d in data["drafts"]:
            if d.get("cluster_id") == cluster_id:
                return {"draft": d, "duplicate": True}
        saved = _find_saved(cluster_id)
        if not saved:
            # предложения ещё нет в хранилище (пересчёт не сохраняет сам по
            # себе) — детерминированно восстановим и зафиксируем его
            match = [o for o in compute_opportunities(min_n)
                     if o.get("cluster_id") == cluster_id]
            if not match:
                raise KeyError(cluster_id)
            saved = match[0]
            saved["status"] = "proposed"
            data["opportunities"].append(saved)
        template = str(saved.get("template") or "").strip()
        body = "## Что нужно сделать\n\n" + template + "\n"
        crit = [str(c) for c in (success_criteria or
                                 saved.get("success_criteria") or [])]
        draft = {
            "schema_version": _SCHEMA_VERSION,
            "draft_id": "d" + cluster_id[1:],
            "cluster_id": cluster_id,
            "name": saved.get("suggested_name") or "новый-навык",
            "title": saved.get("suggested_title") or "Новый навык",
            "template": body,
            "inputs": saved.get("inputs") or [],
            "success_criteria": crit,
            "source_tasks": saved.get("task_ids") or [],
            "security_scope": {
                "kind": saved.get("kind"),
                "similar_existing_skills": saved.get(
                    "similar_existing_skills") or [],
            },
            "idempotency_key": cluster_id,
            "actor": actor,
            "created_at": _now(),
            "needs_review": saved.get("needs_review", True),
        }
        draft["validation_errors"] = validate_draft(draft)
        data["drafts"].append(draft)
        del data["drafts"][:-100]
        saved["status"] = "drafted"
        saved["draft_id"] = draft["draft_id"]
        saved["updated_at"] = _now()
        saved["actor"] = actor
        for o in data["opportunities"]:
            if o.get("cluster_id") == cluster_id:
                o.update(saved)
        _save(data)
        return {"draft": draft, "duplicate": False}


def list_drafts() -> list:
    with _LOCK:
        return list(_db()["drafts"])


def stats() -> dict:
    with _LOCK:
        data = _db()
        return {"enabled": enabled(),
                "schema_version": _SCHEMA_VERSION,
                "min_cluster": min_cluster(),
                "opportunities": len(data["opportunities"]),
                "drafts": len(data["drafts"])}
