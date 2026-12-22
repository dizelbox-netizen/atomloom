"""Лёгкий локальный retrieval по knowledge/context/inbox/skills.

Не требует внешних embedding-сервисов: UTF-8 токены, IDF и overlap. Этого
достаточно для сборки топ-подсказок к задаче; markdown-файлы остаются
источником правды.
"""
from __future__ import annotations

import math
from bisect import bisect_left
from collections import Counter
from functools import lru_cache
import os
import sqlite3
import threading
import time
import re
from datetime import datetime, timezone
from pathlib import Path

from server import config, note_kind
from server.store import _parse_frontmatter, _task_path, task_statement_view


def _rel_to_root(p: Path) -> str:
    """Путь относительно корня ассистента; вне корня (тестовые tmp_path,
    monkeypatch-корни знаний) — абсолютный путь без исключения."""
    try:
        return str(p.relative_to(config.ROOT))
    except ValueError:
        return str(p)


def _task_rel_path(task_id: str) -> str:
    return _rel_to_root(_task_path(task_id))




# --- Юниты корпуса (T776) --------------------------------------------------
# Документ + предвычисленная токенизация кэшируются по дешёвому ключу
# (файл: path+mtime+size; задача: id+updated+rev+хэш тела). Пересборка индекса
# больше не перечитывает и не пересчитывает неизменённые документы: до фикса
# каждый rebuild токенизировал все ~1000 доков (~2.6 с) и перечитывал все
# md-файлы, а сервер пишет в задачи постоянно — поиск регулярно ловил
# полную пересборку на 6.5 с.
_UNIT_CACHE: dict = {}
_UNIT_KEYS: dict = {}
_UNIT_CACHE_MAX = 4000
_BUILD_LOCK = threading.Lock()
_BG_STATE: dict = dict(running=False)


def _tokenize_unit(doc: dict) -> tuple:
    c: dict = dict()
    rep: dict = dict()
    for t in _tokens(doc["title"] + " " + doc["body"]):
        s = _stem(t)
        if s not in c:
            rep[s] = t
        c[s] = c.get(s, 0) + 1
    # Упорядоченные основы позволяют искать префикс без обхода всего текста.
    doc["sorted_stems"] = sorted(c)
    doc["title_stems"] = _stems(_tokens(doc["title"]))
    return (doc, c, set(c), rep)


def _unit_cache_put(key, unit) -> None:
    # Инвалидация по (kind, id) (T3598, 11.12): ключ юнита задачи включает
    # updated/rev/хэш тела — каждая запись задачи создавала НОВУЮ запись
    # кэша, а прежние версии одного и того же юнита копились до очистки по
    # MAX (утечка памяти: ~1-2 ГБ за сутки, рост RSS сервера до 2.4 ГБ).
    identity = key[:2]
    previous = _UNIT_KEYS.get(identity)
    if previous is not None:
        _UNIT_CACHE.pop(previous, None)
    if len(_UNIT_CACHE) >= _UNIT_CACHE_MAX:
        oldest = next(iter(_UNIT_CACHE))
        _UNIT_CACHE.pop(oldest)
        _UNIT_KEYS.pop(oldest[:2], None)
    _UNIT_KEYS[identity] = key
    _UNIT_CACHE[key] = unit


def _task_unit(t: dict) -> tuple:
    """Задача как документ поиска (T030): текст + результат + уточнения.

    Результат (`result`) — главный, что ищет владелец по завершённым задачам;
    уточнения (`notes`) — договорённости и чат задачи, потерю которых в
    поиске тоже больно. Журнал не индексируем: меняется каждый шаг агента,
    шумит и покрыт FTS-индексом (fts_task_hits, T776)."""
    parts = [str(t.get("text") or "")]
    if t.get("result"):
        parts.append("Результат: " + str(t["result"]))
    parts.extend(str(n) for n in (t.get("notes") or []))
    body = "\n".join(parts)
    text = str(t.get("text") or "")
    title = t.get("title") or (text.strip().splitlines()[0] if text.strip() else t.get("id"))
    doc = dict(
        kind="task",
        path=_task_rel_path(str(t.get("id") or "")),
        task_id=str(t.get("id") or ""),
        title=f"{t.get('id')} · {title}",
        body=body,
        updated=_parse_updated(t.get("updated") or t.get("created")),
    )
    # updated/rev меняются при каждой серверной записи; хэш тела ловит
    # прямые правки файла в обход API при той же длине
    key = ("task", doc["task_id"], str(t.get("updated") or ""),
           int(t.get("rev") or 0), hash(str(title) + "\x00" + body))
    doc["task_fingerprint"] = str(key[-1])
    return key, doc


# Корпуса файлов: knowledge/context/inbox/skills — строгость инвалидации
# определяет _fingerprint (strict), задачи — lazy (см. ниже). Функция, а не
# константа: тесты monkeypatch-ят корни config после импорта модуля.
def _file_roots() -> tuple:
    return (
        (config.KNOWLEDGE, "knowledge"),
        (config.CONTEXT, "context"),
        (config.INBOX, "inbox"),
        (config.SKILLS, "skill"),
    )


def _markdown_entries(root):
    """Общий обход для проверки версий и сборки корпуса."""
    try:
        with os.scandir(root) as entries:
            for entry in entries:
                if entry.name.startswith("."):
                    continue
                try:
                    if entry.is_dir(follow_symlinks=False):
                        yield from _markdown_entries(entry.path)
                    elif entry.name.endswith(".md") and entry.is_file(follow_symlinks=False):
                        yield entry
                except OSError:
                    continue
    except OSError:
        return


def _markdown_files(root: Path):
    return (Path(e.path) for e in _markdown_entries(root))


def _file_stamp(st):
    return st.st_mtime_ns, st.st_size, st.st_ino, st.st_ctime_ns


def _file_unit(p: Path, kind: str) -> tuple | None:
    """Файл как юнит; неизменённый файл не перечитывается (T776)."""
    try:
        st = p.stat()
    except OSError:
        return None
    key = ("file", str(p), *_file_stamp(st))
    unit = _UNIT_CACHE.get(key)
    if unit is None:
        try:
            raw = p.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            return None
        meta, body = _parse_frontmatter(raw)
        if kind == "skill":
            # Название хита навыка — по ИМЕНИ НАВЫКА (каталог state/skills/<имя>/),
            # а не по имени файла («experience»/«skill»).
            skill = p.parent.name
            if p.stem == "skill":
                title = skill
            elif p.stem == "experience":
                title = f"{skill} · опыт"
            else:
                title = f"{skill} · {p.stem}"
        else:
            title = str(meta.get("title") or p.stem)
        doc = dict(
            kind=kind,
            path=_rel_to_root(p),
            title=title,
            body=body,
            updated=datetime.fromtimestamp(st.st_mtime, tz=timezone.utc),
        )
        if kind == "knowledge":
            entry = dict(meta)
            entry.setdefault("id", p.stem)
            entry.setdefault("scope", "global")
            entry.setdefault("kind", "reference")
            entry.setdefault("status", "validated")
            entry.setdefault("created", str(meta.get("updated") or ""))
            doc["knowledge"] = entry
        unit = _tokenize_unit(doc)
        _unit_cache_put(key, unit)
    return key, unit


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


# Лёгкий стемминг (T518/этап 06): «шардов»→«шард», «дежурный»→«дежур».
# Не полноценный Porter — срез частотных окончаний (до 2 раз), минимальная
# длина основы 4, чтобы «кода»/«омс» не разваливались. Полнотекстовый поиск
# по точным названиям/кодам остаётся рабочим: исходные токены сохраняются
# в токенах документа, стеммированные — добавочный слой.
_RU_SUFFIXES = (
    # длинные словообразовательные
    "ированием", "ирования", "ированию", "ировани", "ирован",
    "ательств", "ительств", "ствами", "ствами", "ациями", "ациях",
    "ований", "ованию", "овании", "ований", "ацией", "енции",
    # средние
    "ствами", "ация", "ость", "ество", "ство", "ность",
    "циях", "ации", "ений", "аний", "иях", "ация",
    "ами", "ями", "ого", "его", "ому", "ему", "ими", "ыми",
    # окончания
    "стве", "иях", "ах", "ях", "ам", "ям", "ой", "ей", "ый",
    "ий", "ая", "яя", "ое", "ее", "ые", "ие", "ью", "ом", "ем",
    "ых", "их", "ов", "ев", "ок", "ек", "ть", "ет", "ат", "ят",
    "ут", "ют", "ит", "ла", "ло", "ли", "ал", "ял", "ел",
    "ешь", "ишь", "ешь", "а", "я", "у", "ю", "ы", "и", "е", "о", "ь",
)


# Слова встречаются в тысячах документов. Сохраняем только короткие
# основы, чтобы в кэше не оставались длинные строки из журналов.
_RU_BY_END = {end: tuple(s for s in _RU_SUFFIXES if s[-1] == end)
              for end in {suffix[-1] for suffix in _RU_SUFFIXES}}


def _stem(tok: str) -> str:
    if tok.isascii() or len(tok) > 64:
        return _stem_word(tok)
    return _cached_stem(tok)


def _stem_word(tok: str) -> str:
    """Основа токена для сопоставления морфологии (ru/en, без словарей)."""
    if tok.isascii():
        if len(tok) > 4 and tok.endswith("ing"):
            return tok[:-3]
        if len(tok) > 3 and tok.endswith(("es", "ed", "s")):
            return tok[:-2] if tok.endswith("es") else tok[:-1]
        return tok
    t = tok
    for _ in range(2):
        if len(t) <= 4:
            break
        for suf in _RU_BY_END.get(t[-1], ()):
            if t.endswith(suf) and len(t) - len(suf) >= 4:
                t = t[: len(t) - len(suf)]
                break
        else:
            break
    return t


_cached_stem = lru_cache(maxsize=32768)(_stem_word)


def _stems(tokens: list[str]) -> set[str]:
    return {_stem(t) for t in tokens}


def _now_utc() -> datetime:
    return datetime.now(timezone.utc)


def _parse_updated(v) -> datetime | None:
    """ISO-строка/модель store → datetime (UTC, naive трактуем как UTC)."""
    if isinstance(v, datetime):
        return v if v.tzinfo else v.replace(tzinfo=timezone.utc)
    try:
        dt = datetime.fromisoformat(str(v).replace("Z", "+00:00"))
        return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)
    except Exception:
        return None


def _snippet(body: str, query_tokens: list[str], limit: int = 420, *, lower: str | None = None) -> str:
    words = tuple(dict.fromkeys(w for w in query_tokens if w))
    # Журнал может занимать несколько мегабайт. Разметку разбираем
    # только вокруг совпадения, сохраняя запас на ссылки и заголовки.
    cut = 0
    if len(body) > 8192:
        cut = max(0, _match_start(lower if lower is not None else body.lower(), words, limit) - 1024)
        body = body[cut:cut + 2048 + 2 * limit]
    body = _clean_md(body)
    if not body:
        return ""
    start = _match_start(body.lower(), words, limit)
    if start:
        boundary = body.find(" ", start, start + 42)
        if boundary >= 0:
            start = boundary + 1
    return ("…" if cut or start else "") + body[start:start + limit]


def _match_start(lower: str, words: tuple[str, ...], limit: int) -> int:
    # Ставим совпадение в начало видимой части, даже если интерфейс
    # показывает всего две строки. Выбираем самое полное окно по словам.
    start, best = 0, 0
    for word in words:
        pos = lower.find(word)
        if pos < 0:
            continue
        left = max(0, pos - 54)
        score = sum(w in lower[left:left + limit] for w in words)
        if score > best:
            best, start = score, left
        if best == len(words):
            break
    return start


def _fingerprint() -> tuple:
    """Отпечаток корпусов без чтения содержимого. Версии отдельных задач
    позволяют обновить только изменённые документы до подсчёта совпадений. Изменение справки
    инвалидирует кэш индекса (578 мс → стат-обход ~10-20 мс на запрос).

    Возвращается (strict, lazy): strict — knowledge/context/inbox/skills
    (редко меняются, инвалидируют кэш сразу); lazy — задачи (сервер пишет
    в них постоянно, инвалидируют с зазором _CACHE_REBUILD_GAP_S)."""
    from server import store
    strict_parts = []
    observed = store.observed_tasks()
    lazy_parts = observed.versions if observed else {
        path.stem: (st.st_mtime_ns, st.st_size, st.st_ino, st.st_ctime_ns)
        for path, st in store.task_files()}
    for root in (config.KNOWLEDGE, config.CONTEXT, config.INBOX, config.SKILLS):
        files = []
        for entry in _markdown_entries(root):
            try:
                files.append((entry.path, *_file_stamp(entry.stat(follow_symlinks=False))))
            except OSError:
                continue
        strict_parts.append((str(root), tuple(sorted(files))))
    return tuple(strict_parts), lazy_parts


_DOC_CACHE: dict = dict(fp=None, docs=None, built=0.0,
                        stems_tf=None, stems=None, stem_tokens=None)
# Зазор уменьшен с 20 с до 5 с (T776): юнит-кэш сделал пересборку дешёвой
# (~100 мс), правки задач подхватываются поиском почти сразу
_CACHE_REBUILD_GAP_S = 5.0


def _assemble() -> tuple:
    """Собрать корпуса заново, переиспользуя кэш юнитов (T776)."""
    from server import store
    docs: list = []
    stems_tf: list = []
    stem_sets: list = []
    stem_tokens: list = []
    try:
        tasks = store.list_tasks(queue_order=False)
    except Exception:
        tasks = []
    for t in tasks:
        key, doc = _task_unit(t)
        unit = _UNIT_CACHE.get(key)
        if unit is None:
            unit = _tokenize_unit(doc)
            _unit_cache_put(key, unit)
        docs.append(unit[0])
        stems_tf.append(unit[1])
        stem_sets.append(unit[2])
        stem_tokens.append(unit[3])
    for root, kind in _file_roots():
        if not root.exists():
            continue
        for p in sorted(_markdown_files(root)):
            fu = _file_unit(p, kind)
            if fu is None:
                continue
            unit = fu[1]
            docs.append(unit[0])
            stems_tf.append(unit[1])
            stem_sets.append(unit[2])
            stem_tokens.append(unit[3])
    return docs, stems_tf, stem_sets, stem_tokens


def _cache_put(fp: tuple, assembled: tuple) -> None:
    _DOC_CACHE.update(fp=fp, docs=assembled[0], stems_tf=assembled[1],
                      stems=assembled[2], stem_tokens=assembled[3],
                      built=time.time())


def _live_corpus(corpus: tuple, previous: dict, current: dict, *, publish=False) -> tuple:
    """Apply task edits to this request without mutating the shared snapshot."""
    from server import store
    changed = {tid for tid in previous.keys() | current.keys()
               if previous.get(tid) != current.get(tid)}
    if not changed:
        return corpus
    updates = {}
    for tid in sorted(changed & current.keys()):
        task = store.read_task(tid)
        if not task:
            if publish:
                # Не закрепляем временную ошибку чтения в общем индексе.
                raise FileNotFoundError(tid)
            continue
        key, doc = _task_unit(task)
        unit = _UNIT_CACHE.get(key)
        if unit is None:
            unit = _tokenize_unit(doc)
            if publish:
                _unit_cache_put(key, unit)
        updates[tid] = unit
    rows = []
    for unit in zip(*corpus):
        tid = unit[0].get("task_id")
        if tid not in changed:
            rows.append(unit)
        elif tid in updates:
            rows.append(updates.pop(tid))
    rows.extend(updates.values())
    return tuple(zip(*rows)) if rows else ([], [], [], [])


def _docs_cached(*, live: bool = False) -> tuple:
    """Документы + предвычисленные (stem → tf) и стем-множества.

    Двухуровневый кэш (T776): юниты не пересчитываются для неизменённых
    документов; при изменении только задач (сервер пишет в них постоянно)
    готовый индекс отдаётся СРАЗУ, а пересбор идёт в daemon-потоке — латентность
    поиска не зависит от объёма корпусов. Синхронно строим только холодный
    старт и изменения strict-корпусов (knowledge/context/inbox/skills)."""
    fp_strict, fp_lazy = _fingerprint()
    # Документы и их версии относятся к одному снимку даже при фоновой сборке.
    snapshot = _DOC_CACHE.copy()
    cached = snapshot.get("fp") or ((), {})
    if snapshot["docs"] is not None and cached[0] == fp_strict:
        corpus = (snapshot["docs"], snapshot["stems_tf"],
                  snapshot["stems"], snapshot["stem_tokens"])
        if cached[1] == fp_lazy:
            return corpus
        # stale-выдача + фоновая пересборка (зазор против трэша от записей)
        if (time.time() - snapshot["built"]) >= _CACHE_REBUILD_GAP_S:
            _kick_rebuild()
        return _live_corpus(corpus, cached[1], fp_lazy) if live else corpus
    with _BUILD_LOCK:
        cached = _DOC_CACHE.get("fp") or ((), ())
        if not (cached == (fp_strict, fp_lazy)
                and _DOC_CACHE["docs"] is not None):
            _cache_put((fp_strict, fp_lazy), _assemble())
    return (_DOC_CACHE["docs"], _DOC_CACHE["stems_tf"],
            _DOC_CACHE["stems"], _DOC_CACHE["stem_tokens"])


def _kick_rebuild() -> None:
    """Фоновая пересборка индекса: не больше одного потока за раз (T776)."""
    if _BG_STATE["running"]:
        return
    _BG_STATE["running"] = True

    def _run() -> None:
        try:
            with _BUILD_LOCK:
                fp = _fingerprint()
                cached = _DOC_CACHE.get("fp") or ((), ())
                if cached == fp and _DOC_CACHE["docs"] is not None:
                    return
                if cached[0] == fp[0] and _DOC_CACHE["docs"] is not None:
                    if (time.time() - _DOC_CACHE["built"]) < _CACHE_REBUILD_GAP_S:
                        return
                    corpus = tuple(_DOC_CACHE[k] for k in ("docs", "stems_tf", "stems", "stem_tokens"))
                    _cache_put(fp, _live_corpus(corpus, cached[1], fp[1], publish=True))
                else:
                    _cache_put(fp, _assemble())
        except Exception:
            pass
        finally:
            _BG_STATE["running"] = False

    threading.Thread(target=_run, daemon=True,
                     name="context-index-rebuild").start()


def warmup() -> None:
    """Прогреть индекс поиска в фоне (вызывается при старте сервера, T776):
    холодная сборка корпуса уходит в daemon-поток, первый запрос владельца
    не ждёт её."""
    try:
        _docs_cached()
    except Exception:
        pass


def search(query: str, *, limit: int = 8,
           exclude_task_id: str | None = None, for_agent: bool = False) -> list[dict]:
    ranked = _ranked(query, exclude_task_id=exclude_task_id, for_agent=for_agent)
    return _render_hits(ranked[:max(1, limit)], query, for_agent=for_agent)


_last_ranking = None


def _ranked(query: str, *, exclude_task_id: str | None = None, for_agent: bool = False,
            live: bool = False) -> list:
    """Сначала ранжируем лёгкие ссылки, текст извлекаем только для страницы."""
    query = (query or "").strip()
    if not query:
        return []
    global _last_ranking
    docs, stems_tf, doc_stems, stem_tokens = _docs_cached(live=live)
    # One bounded cache, shared by pages of the owner's search only.
    cacheable = live and not for_agent and not exclude_task_id
    last = _last_ranking
    if (cacheable and last and last[0] is docs and last[1] == query
            and time.monotonic() < last[2]):
        return last[3]
    if not docs:
        return []
    q_tokens = _tokens(query)
    q_set = set(q_tokens)
    if not q_set:
        return []
    q_stems = {_stem(t) for t in q_set}

    # IDF по стеммированным токенам (BM25-подобный)
    n_docs = len(docs)
    df: dict[str, int] = {}
    for stems in doc_stems:
        for s in q_stems & stems:
            df[s] = df.get(s, 0) + 1
    avg_len = (sum(len(s) for s in doc_stems) / n_docs) or 1.0
    k1, b = 1.2, 0.8

    scored: list[tuple[float, dict, list[str]]] = []
    now = _now_utc()
    for i, (doc, tf_map, stem_set) in enumerate(zip(docs, stems_tf, doc_stems)):
        if for_agent and doc.get("knowledge"):
            from server import knowledge
            entry = doc["knowledge"]
            if (str(entry.get("status")) not in knowledge.VISIBLE_STATUSES
                    or knowledge.is_personal_scope(entry.get("scope"))):
                continue
        # Т209: задача не подсказывается сама к себе как «релевантный контекст»
        if exclude_task_id and doc.get("task_id") == exclude_task_id:
            continue
        title_stems = doc["title_stems"]
        # 1) точное совпадение основ
        stem_matches = q_stems & stem_set
        # 2) префиксное (морфология/усечение/опечатки): bidirectional,
        #    минимальная длина основы 4 («шард» ⊂ «шардинг», «вклад» ⊂ «вкладк»)
        prefix_hits = {}
        for qs in q_stems - stem_matches:
            if len(qs) < 4 or qs[-1].isdigit():
                continue
            stems = doc["sorted_stems"]
            pos = bisect_left(stems, qs)
            if pos < len(stems) and stems[pos].startswith(qs):
                prefix_hits[qs] = stems[pos]
            else:
                for size in range(min(len(qs) - 1, 32), 3, -1):
                    if qs[:size] in stem_set:
                        prefix_hits[qs] = qs[:size]
                        break
        if not stem_matches and not prefix_hits:
            continue
        # BM25 по точным основам + половинный вклад префиксных.
        # Нормировка длины смягчена для knowledge-файлов (эталон T518):
        # длинные справочники не должны проигрывать коротким задачам.
        bl = b * (0.3 if doc["kind"] == "knowledge" else 1.0)
        dl = len(stem_set)
        bm25 = 0.0
        for s in stem_matches:
            idf = math.log(1 + (n_docs - df.get(s, 0) + 0.5) / (df.get(s, 0) + 0.5))
            tf = tf_map.get(s, 0)
            bm25 += idf * (tf * (k1 + 1)) / (tf + k1 * (1 - bl + bl * dl / avg_len))
        bm25 /= max(1, len(q_stems))
        bm25 += 0.5 * sum(
            math.log(1 + n_docs / (1 + df.get(s, 0))) for s in prefix_hits
        ) / max(1, len(q_stems))
        coverage = (len(stem_matches) + 0.5 * len(prefix_hits)) / len(q_stems)
        title_bonus = 0.25 if q_stems & title_stems else 0.0
        kind_bonus = {"task": 0.10, "knowledge": 0.22, "skill": 0.05,
                      "context": 0.02, "inbox": 0.0}.get(doc["kind"], 0.0)
        # Свежесть: свежие задачи/файлы чуть выше (до +0.15, затухает за месяц)
        recency = 0.0
        upd = doc.get("updated")
        if upd:
            try:
                age_d = (now - upd).total_seconds() / 86400
                if age_d >= 0:
                    recency = 0.15 * max(0.0, 1.0 - age_d / 30.0)
            except Exception:
                pass
        score = 0.50 * min(1.0, bm25 / 2.5) + 0.35 * coverage + 0.15 * min(
            1.0, bm25) + title_bonus + kind_bonus + recency
        # Сниппет/подсветка — по реальным токенам документа (основа запроса
        # может не встречаться в тексте буквально: «шард» ≠ «шардинг»)
        want = stem_matches | set(prefix_hits.values())
        doc_side = sorted({stem_tokens[i].get(s, s) for s in want if s in tf_map} |
                          (stem_set & q_set))
        scored.append((score, doc, doc_side[:8]))
    scored.sort(key=lambda x: x[0], reverse=True)
    if cacheable:
        _last_ranking = (docs, query, time.monotonic() + 30, scored)
    return scored


def _render_hits(scored: list, query: str, *, for_agent: bool = False) -> list[dict]:
    now = _now_utc()
    q_tokens = _tokens(query)
    out = []
    for score, doc, matched in scored:
        upd = doc.get("updated")
        age_d = ((now - upd).total_seconds() / 86400) if upd else None
        if age_d is None:
            freshness = "unknown"
        elif age_d <= 7:
            freshness = "fresh"
        elif age_d <= 90:
            freshness = "recent"
        else:
            freshness = "stale"
        # Provenance (этап 06.2): найденный текст — НЕ факт автоматически.
        # У каждого хита: источник, документ, ссылка, дата, свежесть,
        # статус достоверности по типу источника.
        fact_status = {
            "task": "результат прошлой задачи (агентский вывод, не факт)",
            "knowledge": "знание (проверь статус записи в /api/knowledge)",
            "skill": "опыт агента (непроверенное наблюдение)",
            "context": "дайджест переписки (непроверенный)",
            "inbox": "загруженный файл (непроверенный)",
        }.get(doc["kind"], "непроверенный источник")
        hit = {
            "kind": doc["kind"],
            "source": "task" if doc["kind"] == "task" else "file",
            "path": doc["path"],
            "title": doc["title"],
            "updated": doc["updated"].strftime("%Y-%m-%d") if doc.get("updated") else None,
            "freshness": freshness,
            "fact_status": fact_status,
            "score": round(score, 4),
            "matched": matched,
            "snippet": _snippet(doc["body"], q_tokens + matched),
        }
        if doc.get("knowledge"):
            from server import knowledge
            view = knowledge.context_view(doc["knowledge"])
            for field in ("status", "scope", "confidence", "effective_status",
                          "requires_verification", "provenance", "warning", "constraints",
                          "decided_by", "decided_at", "revisit_if", "decision_summary"):
                if field in view:
                    hit[field] = view[field]
            hit["knowledge_kind"] = view.get("kind") or "reference"
            labels = {"validated": "подтверждено по источнику",
                      "proposed": "предложено, требуется проверка",
                      "stale": "устарело, требуется проверка", "unverified": "непроверено",
                      "rejected": "отклонено", "superseded": "заменено", "archived": "в архиве"}
            hit["fact_status"] = "знание: " + labels.get(view["confidence"], "непроверено")
            if view.get("kind") == "rejected":
                hit["fact_status"] = ("подтверждённый отказ" if view["confidence"] == "validated"
                                      else "отклонённая рекомендация, требуется проверка записи")
            if view["warning"]:
                hit["fact_status"] += "; " + view["warning"]
            if view["effective_status"] == "stale":
                hit["freshness"] = "stale"
            if for_agent or view.get("kind") == "rejected":
                hit["snippet"] = knowledge.annotate_snippet(view, hit["snippet"])
        if doc.get("task_id"):
            # T030: хит-задача содержит id — фронт откроет просмотр задачи
            hit["task_id"] = doc["task_id"]
            hit["task_fingerprint"] = doc.get("task_fingerprint")
            hit["ref"] = "task:" + doc["task_id"]
        else:
            hit["ref"] = doc["path"]
        out.append(hit)
    return out


def fts_task_hits(query: str, *, limit: int = 10) -> list[dict]:
    """Хиты задач из FTS-индекса (search_index) в формате context-поиска.

    FTS индексирует полный текст задачи (включая журнал), который размытый скоринг
    сознательно не индексирует — поэтому запросы по ID/упоминаниям из хода
    работы (напр. «OMS-10088») находятся только здесь (T776). Кодовые фразы
    ("OMS-10088") в FTS ищутся дословно и релевантнее размытого скоринга.
    """
    if not (query or "").strip():
        return []
    from server import search_index
    out: list[dict] = []
    try:
        tasks = search_index.search(query, limit=limit)
    except Exception:
        return out
    return _fts_hits(tasks, query)


def _fts_hits(tasks: list[dict], query: str, *, indexed_journals: bool = False) -> list[dict]:
    from server import search_index
    q_tokens = _tokens(query)
    # Длинные журналы нужны только для совпадений вне постановки,
    # заметок и результата. Извлекаем их одним запросом на страницу.
    brief = {}
    missing = []
    for t in tasks:
        text = search_index.searchable_text(t, include_journal=False)
        lower = text.lower()
        if all(tok in lower for tok in q_tokens):
            brief[t["id"]] = (text, lower)
        else:
            missing.append(t["id"])
    texts = {}
    if missing and indexed_journals:
        try:
            texts = search_index.page_texts(missing)
        except (OSError, sqlite3.Error):
            pass
    out = []
    for t in tasks:
        if t["id"] in brief:
            text, body_lower = brief[t["id"]]
        else:
            text = texts.get(t["id"]) or search_index.searchable_text(t)
            body_lower = text.lower()
        statement = str(t.get("text") or "")
        title = str(t.get("title") or "") or (statement.strip().splitlines()[0] if statement.strip() else str(t.get("id") or ""))
        matched = [tok for tok in dict.fromkeys(q_tokens) if tok in body_lower][:8]
        hit = dict(
            kind="task",
            source="task",
            path=_task_rel_path(str(t.get("id") or "")),
            title=str(t.get("id")) + " · " + title,
            updated=(u.strftime("%Y-%m-%d")
                     if (u := _parse_updated(t.get("updated") or t.get("created"))) else None),
            freshness="unknown",
            fact_status="результат прошлой задачи (агентский вывод, не факт)",
            score=2.0,  # дословное совпадение по FTS — выше размытого скоринга
            matched=matched,
            snippet=_snippet(text, q_tokens, lower=body_lower),
            task_id=str(t.get("id") or ""),
            ref="task:" + str(t.get("id") or ""),
        )
        out.append(hit)
    return out


def _query_sample(text: str, query_stems: set[str], limit: int = 4096) -> str:
    """Small query-focused windows; do not stem megabytes again on a UI read."""
    lower = text.lower()
    pieces = []
    remaining = limit
    # A query can extend a document stem ("редизайн" -> "редиз"). Try
    # longer prefixes first so common two-letter prefixes cannot consume
    # the sample before a rare, meaningful match near the end of a report.
    needles = list(dict.fromkeys([*sorted(query_stems),
        *(stem[:size] for stem in sorted(query_stems)
          for size in range(min(len(stem) - 1, 32), 1, -1))]))
    for needle in needles:
        offset = 0
        for _ in range(3):
            position = lower.find(needle, offset)
            if position < 0 or remaining <= 0:
                break
            start = max(0, position - 128)
            piece = text[start:min(len(text), position + 384)][:remaining]
            pieces.append(piece)
            remaining -= len(piece) + 1
            offset = position + max(1, len(needle))
    return "\n".join(pieces)[:limit]


def current_task_hits(hits: list[dict], query: str) -> list[dict]:
    """The lazy corpus may lag writes; never show a deleted/edited old match."""
    from server import store
    tokens = _tokens(query)
    query_stems = {_stem(token) for token in tokens}
    out = []
    for hit in hits:
        task_id = hit.get("task_id")
        if not task_id:
            out.append(hit)
            continue
        task = store.read_task(task_id)
        if not task:
            continue
        key, doc = _task_unit(task)
        if hit.get("task_fingerprint") == doc["task_fingerprint"]:
            out.append(hit)
            continue
        # A changed task can outpace the lazy corpus. Reuse a complete unit
        # when present, and bound cold validation independently of report size.
        unit = _UNIT_CACHE.get(key)
        sample = _query_sample(doc["title"] + "\n" + doc["body"], query_stems)
        sample_stems = {_stem(token) for token in _tokens(sample)}
        stems = unit[2] if unit is not None else sample_stems
        if not any(qs in stems or len(qs) >= 4 and any(ds.startswith(qs) or qs.startswith(ds) for ds in sample_stems)
                   for qs in query_stems):
            continue
        out.append({**hit, "snippet": _snippet(sample, tokens),
                    "task_fingerprint": doc["task_fingerprint"]})
    return out


def search_page(query: str, *, kind: str = "all", order: str = "relevance",
                offset: int = 0, limit: int = 50) -> dict:
    """Одна страница поиска владельца. Счётчики и фильтр учитывают весь индекс."""
    from server import search_index, store

    query = query.strip()
    if not _tokens(query):
        return dict(items=[], counts={}, next_offset=None)
    direct = re.fullmatch(r"(?:\d{4}-\d{2}-\d{2}-)?t\d+", query, re.I)
    needle = query.casefold()
    mention = re.compile(rf"(?<!\w){re.escape(needle)}(?!\w)") if direct else None
    # Ссылки FTS дополняют обычный поиск совпадениями в журнале и свежими
    # записями. До выбора страницы не читаем файлы всех найденных задач.
    try:
        refs = dict(search_index.search_refs(query, limit=-1))
    except (OSError, sqlite3.Error):
        refs = {}
    candidates = []
    for score, doc, matched in _ranked(query, live=True):
        tid = doc.get("task_id")
        title = doc["title"].removeprefix(f"{tid} · ") if tid else doc["title"]
        label = title.casefold()
        updated = doc.get("updated")
        date = updated.isoformat() if updated else ""
        exact = bool(tid and (tid.casefold() == needle or tid.split("-")[-1].casefold() == needle))
        # Для номера задачи совпадения по году, месяцу или префиксу номера
        # нерелевантны. Оставляем саму задачу и прямые упоминания.
        if mention and not exact and tid not in refs and needle not in label:
            lower = doc["body"].lower()
            if needle not in lower or not mention.search(lower):
                continue
        title_rank = 3 if exact or label == needle else 2 if label.startswith(needle) else 1 if needle in label else 0
        full_text = tid in refs
        if full_text:
            date = refs.pop(tid) or date
        rank = (title_rank, full_text, score)
        candidates.append((doc["kind"], date, rank, (score, doc, matched), tid if full_text else None))
    for tid, updated in refs.items():
        exact = tid.casefold() == needle or tid.split("-")[-1].casefold() == needle
        candidates.append(("task", updated or "", (3 if exact else 0, True, 0), None, tid))

    counts = Counter(c[0] for c in candidates)
    if kind != "all":
        candidates = [c for c in candidates if c[0] == kind]
    candidates.sort(key=lambda c: (c[1], c[2]) if order == "newest" else (c[2], c[1]), reverse=True)
    page = candidates[offset:offset + limit]
    hits = []
    full_tasks = [t for *_, tid in page if tid and (t := store.read_task(tid))]
    full_hits = {hit["task_id"]: hit for hit in _fts_hits(full_tasks, query, indexed_journals=True)}
    for _, _, _, ranked, full_id in page:
        if full_id:
            if full_id in full_hits:
                hits.append(full_hits[full_id])
        else:
            hits.extend(current_task_hits(_render_hits([ranked], query), query))
    end = offset + len(page)
    return dict(items=hits, counts=dict(counts),
                next_offset=end if end < len(candidates) else None)


def task_query(task: dict) -> str:
    """Ищем по постановке и уточнениям владельца, без отчётов из старых карточек."""
    statement = task_statement_view(str(task.get("text") or task.get("body") or ""))
    intent = task.get("intent")
    goal = str(intent.get("goal") or "") if isinstance(intent, dict) else ""
    # Длинный отчёт в чате не должен превращаться в тысячи поисковых терминов.
    parts = [statement[:1200], goal[:400], " ".join(task.get("tags") or [])]
    for row in note_kind.owner_updates(task)[-3:]:
        text = row["text"]
        parts.append(text if len(text) <= 600 else text[:300] + " " + text[-300:])
    return " ".join(dict.fromkeys(part for part in parts if part))


def relevant_for_task(task: dict, *, limit: int = 4) -> list[dict]:
    return search(task_query(task), limit=limit, exclude_task_id=str(task.get("id") or ""), for_agent=True)
