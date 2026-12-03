"""Диспетчер обязательств (промпт 07/30, волна P1, задача T1506).

Реестр обязательств владельца и других участников: кто, что и до какого
срока обещал, из какого первоисточника, что уже произошло. Сценарий
постановки: коллега обещал прислать спецификацию до четверга — ассистент
сохраняет предложение обязательства, владелец подтверждает, запись ждёт
входящего ответа, черновик напоминания готовится, но не отправляется
без разрешения.

Хранилище — markdown+frontmatter в state/commitments/ (state/ — источник
истины, паттерн contacts.py: файл — правды носитель, атомарная запись,
история событий в frontmatter). Своего Task Store нет: обязательство
только ссылается на задачи (related_task_ids), дублирование задач
не создаётся.

Ключевые правила:
- Стабильный commitment_id = хэш (subject + other_party): повторное
  предложение того же обязательства не создаёт дубль, а мержится
  (новый source_ref, перенос срока — событием с причиной).
- Извлечение — детерминированная эвристика (лексика contacts.COMMITMENT_WORDS
  + распознавание сроков). Неоднозначная фраза («когда-нибудь посмотрю»)
  не превращается в факт: confidence=low, без due_at, статус proposed.
- Напоминание — только черновик (reminder_draft): API отправки нет,
  внешняя отправка требует отдельной политики и решения владельца.
- Сопоставление ответа (match-reply) при сомнении НЕ закрывает
  обязательство автоматически — ставит reply_detected, решение за владельцем.
- Действия confirm/resolve/cancel/snooze — только владелец
  (PermissionError → 403 на уровне API).
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config
from server.contacts import COMMITMENT_WORDS
from server.store import _parse_frontmatter, atomic_write_text

SCHEMA_VERSION = 1

# Лексика обязательств своя + контактовая (contacts.COMMITMENT_WORDS):
# «пришлю/вышлю/скину» в contacts нет, а обязательства так формулируют.
COMMITMENT_LEXICON = COMMITMENT_WORDS + (
    "пришлю", "вышлю", "перешлю", "скину", "доставлю", "подготовлю",
)


def _has_lexicon(low: str) -> bool:
    """Слово-триггер по границе слова: подстрока «к » из контактовой
    лексики иначе ловится внутри «как», «строка» и т.п."""
    for w in COMMITMENT_LEXICON:
        if re.search(r"(?<![a-zа-яё])%s" % re.escape(w), low):
            return True
    return False

STATUSES = ("proposed", "waiting", "reply_detected", "resolved", "cancelled")
CONFIDENCE = ("high", "medium", "low")

_LOCK = threading.RLock()

_MAX_TEXT = 2000
_MAX_REFS = 20

Weekday = {"пн": 0, "понедельник": 0, "вт": 1, "вторник": 1, "ср": 2,
           "среду": 2, "среда": 2, "чт": 3, "четверг": 3, "пт": 4,
           "пятницу": 4, "пятница": 4, "сб": 5, "субботу": 5, "вс": 6,
           "воскресенье": 6}


def enabled() -> bool:
    return bool(getattr(config, "COMMITMENTS_ENABLED", True))


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")


def _parse_ts(value) -> datetime | None:
    try:
        dt = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return None
    return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)


def _dir() -> Path:
    p = Path(config.STATE) / "commitments"
    p.mkdir(parents=True, exist_ok=True)
    return p


# --- frontmatter-хранилище (паттерн contacts.py) ------------------------------

_COMMITMENT_FIELDS = ("subject", "owner", "other_party", "due_at", "time_zone",
                      "scope", "status", "next_check", "snooze_until",
                      "source_refs", "related_task_ids", "confidence",
                      "reviewed", "reminder_draft")


def _encode(value):
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, (list, tuple, dict)):
        return json.dumps(value, ensure_ascii=False)
    if isinstance(value, int):
        return str(value)
    return json.dumps(str(value), ensure_ascii=False)


def _dump(entry: dict) -> None:
    order = ["commitment_id", "schema_version"] + list(_COMMITMENT_FIELDS) + [
        "created", "updated", "version", "history"]
    lines = ["---"]
    for key in order:
        if key in entry and entry[key] is not None:
            lines.append("%s: %s" % (key, _encode(entry[key])))
    lines.append("---")
    atomic_write_text(
        _dir() / (str(entry["commitment_id"]) + ".md"),
        "\n".join(lines) + "\n\n" + str(entry.get("body") or "") + "\n")


def _read(p: Path) -> dict | None:
    try:
        raw = p.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    meta, body = _parse_frontmatter(raw)
    if not meta.get("commitment_id"):
        return None
    entry = dict(meta)
    entry["body"] = body.strip()
    try:
        entry["version"] = int(meta.get("version") or 1)
    except (TypeError, ValueError):
        entry["version"] = 1
    return entry


def _bump(entry: dict, action: str, actor: str, extra: dict | None = None) -> None:
    """Событие CommitmentEvent в истории + ревизия (для expected_revision)."""
    entry["updated"] = _now()
    entry["version"] = int(entry.get("version") or 1) + 1
    rec = dict(at=entry["updated"], action=action, by=str(actor or "agent"))
    if extra:
        rec.update(extra)
    entry.setdefault("history", []).append(rec)


def _list_all() -> list:
    out = []
    for p in sorted(_dir().glob("*.md")):
        entry = _read(p)
        if entry is not None:
            out.append(entry)
    return out


def get(commitment_id: str) -> dict | None:
    p = _dir() / (str(commitment_id) + ".md")
    if not p.exists():
        return None
    return _read(p)


def _commitment_id(subject: str, other_party: str) -> str:
    raw = (str(subject or "").strip().lower() + "\x00"
           + str(other_party or "").strip().lower())
    return "cm-" + hashlib.sha256(raw.encode("utf-8")).hexdigest()[:10]


# --- валидация ----------------------------------------------------------------

def _normalize_refs(source_refs) -> list:
    out = []
    for ref in source_refs or []:
        if isinstance(ref, dict):
            out.append(dict(
                kind=str(ref.get("kind") or "message"),
                ref=str(ref.get("ref") or "").strip(),
                at=str(ref.get("at") or _now())))
        elif str(ref or "").strip():
            out.append(dict(kind="message", ref=str(ref).strip(), at=_now()))
    return [r for r in out if r["ref"]][:10]


def validate(payload: dict) -> list:
    errors = []
    if not str(payload.get("subject") or "").strip():
        errors.append("subject не может быть пустым")
    if not str(payload.get("other_party") or "").strip():
        errors.append("other_party не может быть пустым (кто обещал)")
    refs = _normalize_refs(payload.get("source_refs"))
    if not refs:
        errors.append("source_refs обязателен: обязательство хранится "
                      "только с первоисточником")
    if payload.get("due_at") and _parse_ts(payload["due_at"]) is None:
        errors.append("due_at: дата ISO 8601")
    status = str(payload.get("status") or "")
    if status and status not in STATUSES:
        errors.append("status: разрешены %s" % ", ".join(STATUSES))
    conf = str(payload.get("confidence") or "")
    if conf and conf not in CONFIDENCE:
        errors.append("confidence: разрешены %s" % ", ".join(CONFIDENCE))
    return errors


# --- извлечение (предложение, не факт) -----------------------------------------

_DATE_DMY = re.compile(r"\b(\d{1,2})[.\-/](\d{1,2})(?:[.\-/](\d{2,4}))?\b")
_DATE_ISO = re.compile(r"\b(\d{4})-(\d{2})-(\d{2})\b")
_TIME_HM = re.compile(r"\b([01]?\d|2[0-3]):([0-5]\d)\b")
_DUE_BEFORE = re.compile(r"до\s+([^,.;!?\n]+)", re.IGNORECASE)


def _deadline_from_text(text: str, now: datetime) -> tuple[str | None, str | None]:
    """Срок из текста: (due_at ISO, time_zone | None). Только явные сроки;
    «когда-нибудь», «вчера» сроком не считаются."""
    low = str(text or "").lower()
    if "когда-нибудь" in low or "как-нибудь" in low:
        return None, None
    m = _DATE_ISO.search(text)
    if m:
        try:
            dt = datetime(*map(int, m.groups()), tzinfo=now.tzinfo)
        except ValueError:
            dt = None
        if dt is not None:
            return dt.isoformat(), "UTC"
    m = _DUE_BEFORE.search(text)
    tail = (m.group(1).strip() if m else low)
    wm = _DATE_DMY.search(tail or "")
    if wm:
        d, mo = int(wm.group(1)), int(wm.group(2))
        year = int(wm.group(3)) if wm.group(3) else now.year
        if year < 100:
            year += 2000
        try:
            dt = datetime(year, mo, d, tzinfo=now.tzinfo)
        except ValueError:
            dt = None
        if dt is not None:
            return dt.isoformat(), "UTC"
    for word, wd in Weekday.items():
        if re.search(r"\b%s\w*\b" % word, tail or ""):
            delta = (wd - now.weekday()) % 7 or 7
            dt = (now + timedelta(days=delta)).replace(
                hour=18, minute=0, second=0, microsecond=0)
            return dt.isoformat(), "UTC"
    tm = _TIME_HM.search(tail or "")
    if tm and ("сегодня" in tail or "завтра" in tail):
        base = now + (timedelta(days=1) if "завтра" in tail else timedelta(0))
        dt = base.replace(hour=int(tm.group(1)), minute=int(tm.group(2)),
                          second=0, microsecond=0)
        return dt.isoformat(), "UTC"
    if "завтра" in tail:
        dt = (now + timedelta(days=1)).replace(hour=18, minute=0,
                                               second=0, microsecond=0)
        return dt.isoformat(), "UTC"
    if "сегодня" in tail:
        dt = now.replace(hour=18, minute=0, second=0, microsecond=0)
        return dt.isoformat(), "UTC"
    return None, None


def extract_proposal(text: str, *, other_party: str = "",
                     source_ref: str = "", now: datetime | None = None) -> dict:
    """Предложение обязательства из сообщения (п. 3 промпта). Определяет
    действие (subject), участника, срок и уверенность. НЕоднозначные фразы
    не превращают предложение в факт: confidence=low, due_at нет, статус
    proposed, reviewed=false. LLM не привлекается — эвристика проверяемая."""
    now = now or datetime.now(timezone.utc)
    text = str(text or "").strip()
    low = text.lower()
    if not _has_lexicon(low):
        raise ValueError("в сообщении нет лексики обязательства — "
                         "предложение не создано")
    due_at, time_zone = _deadline_from_text(text, now)
    subject = text[:160]
    confidence = "high" if (due_at and other_party) else (
        "medium" if due_at else "low")
    refs = [dict(kind="message", ref=source_ref or "inline", at=_now())]
    return dict(
        subject=subject, other_party=str(other_party or "").strip(),
        due_at=due_at, time_zone=time_zone, source_refs=refs,
        confidence=confidence, status="proposed", reviewed=False,
        scope="global", body="Исходное сообщение:\n> "
        + "\n> ".join(text.splitlines())[:_MAX_TEXT])


# --- CRUD и действия ------------------------------------------------------------

def propose(payload: dict, actor: str = "agent") -> dict:
    """Сохранить предложение обязательства (idempotent): то же subject +
    other_party — существующая запись пополняется source_ref'ом; перенос
    срока — событие rescheduled с причиной, история не теряется (п. 4)."""
    errs = validate(payload)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        cid = _commitment_id(payload["subject"], payload["other_party"])
        existing = get(cid)
        new_refs = _normalize_refs(payload.get("source_refs"))
        if existing is not None:
            if str(existing.get("status")) in ("resolved", "cancelled"):
                return dict(commitment=existing, repeated=True, merged=False)
            have = {(r.get("kind"), r.get("ref")) for r in (existing.get("source_refs") or [])}
            added = [r for r in new_refs if (r.get("kind"), r.get("ref")) not in have]
            if added:
                existing["source_refs"] = list(existing.get("source_refs") or []) + added
                _bump(existing, "dedup_merge", actor,
                      {"added_refs": [r["ref"] for r in added]})
            old_due = str(existing.get("due_at") or "")
            new_due = str(payload.get("due_at") or "")
            if new_due and new_due != old_due:
                _bump(existing, "rescheduled", actor,
                      {"was": old_due or "-", "became": new_due,
                       "reason": str(payload.get("reschedule_reason")
                                     or "перенос срока из нового сообщения")[:300]})
                existing["due_at"] = new_due
            _dump(existing)
            return dict(commitment=existing, repeated=not added, merged=True)
        entry = dict(commitment_id=cid, schema_version=SCHEMA_VERSION)
        for f in _COMMITMENT_FIELDS:
            v = payload.get(f)
            if v is not None:
                entry[f] = v
        entry["source_refs"] = new_refs
        entry["related_task_ids"] = [
            str(t).strip() for t in (payload.get("related_task_ids") or [])
            if str(t).strip()][:10]
        entry.setdefault("subject", "")
        entry.setdefault("status", "proposed")
        entry.setdefault("confidence", "medium")
        entry.setdefault("reviewed", False)
        entry["created"] = _now()
        entry["updated"] = entry["created"]
        entry["version"] = 1
        entry["history"] = [dict(at=entry["created"], action="proposed",
                                 by=str(actor or "agent"))]
        entry["body"] = str(payload.get("body") or "")[:_MAX_TEXT]
        _dump(entry)
        return dict(commitment=entry, repeated=False, merged=False)


def _require(entry: dict, statuses: tuple) -> None:
    if str(entry.get("status")) not in statuses:
        raise ValueError("действие допустимо в статусах %s, текущий %s"
                         % ("/".join(statuses), entry.get("status")))


def _owner_action(entry: dict, action: str, actor: str, extra=None) -> dict:
    if str(actor or "") != "owner":
        raise PermissionError("действие «%s» доступно только владельцу"
                              % action)
    _bump(entry, action, actor, extra)
    _dump(entry)
    return entry


def confirm(commitment_id: str, actor: str = "owner") -> dict:
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        _require(entry, ("proposed", "waiting", "reply_detected"))
        entry["status"] = "waiting"
        entry["reviewed"] = True
        entry.setdefault("next_check", str(entry.get("due_at") or ""))
        return _owner_action(entry, "confirmed", actor)


def resolve(commitment_id: str, actor: str = "owner", note: str = "") -> dict:
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        _require(entry, ("proposed", "waiting", "reply_detected"))
        entry["status"] = "resolved"
        return _owner_action(entry, "resolved", actor,
                             {"note": str(note or "")[:300]})


def cancel(commitment_id: str, actor: str = "owner", note: str = "") -> dict:
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        _require(entry, ("proposed", "waiting", "reply_detected"))
        entry["status"] = "cancelled"
        return _owner_action(entry, "cancelled", actor,
                             {"note": str(note or "")[:300]})


def snooze(commitment_id: str, until_s: int, actor: str = "owner") -> dict:
    if int(until_s) <= 0:
        raise ValueError("until_s должен быть положительным")
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        until = (datetime.now(timezone.utc)
                 + timedelta(seconds=int(until_s))).isoformat()
        entry["snooze_until"] = until
        entry["next_check"] = until
        return _owner_action(entry, "snoozed", actor, {"until": until})


def patch(commitment_id: str, fields: dict, actor: str = "owner",
          expected_revision: int | None = None) -> dict:
    """Правка полей с оптимистичной блокировкой (п. 5 промпта): чужая
    ревизия — RevisionConflict, повтор патча тех же значений — no-op."""
    from server.store import RevisionConflict
    allowed = ("subject", "owner", "other_party", "due_at", "time_zone",
               "scope", "next_check", "related_task_ids", "confidence")
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        if expected_revision is not None \
                and int(expected_revision) != int(entry.get("version") or 1):
            raise RevisionConflict(
                "ревизия обязательства уже %s, ожидалась %s — перечитайте "
                "GET /api/commitments/%s и повторите"
                % (entry.get("version"), expected_revision, commitment_id))
        changed = {}
        for f in allowed:
            if f in fields and fields[f] is not None:
                val = fields[f]
                if f == "due_at" and val and _parse_ts(val) is None:
                    raise ValueError("due_at: дата ISO 8601")
                if f == "confidence" and str(val) not in CONFIDENCE:
                    raise ValueError("confidence: разрешены %s"
                                     % ", ".join(CONFIDENCE))
                if f == "related_task_ids":
                    val = [str(t).strip() for t in (val or []) if str(t).strip()]
                if str(entry.get(f) or "") != str(val or ""):
                    changed[f] = val
        if not changed:
            return dict(commitment=entry, repeated=True)
        entry.update(changed)
        return dict(commitment=_owner_action(entry, "patched", actor,
                                             {"fields": sorted(changed)}),
                    repeated=False)


def propose_reminder(commitment_id: str, actor: str = "owner") -> dict:
    """Черновик напоминания (п. 7 промпта): адресат, контекст и основание
    видны целиком. ОТПРАВКИ НЕТ: внешний канал и политика отправки — вне
    MVP, черновик ждёт решения владельца. Повторный вызов — тот же черновик
    (идемпотентно)."""
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        _require(entry, ("proposed", "waiting", "reply_detected"))
        draft = dict(
            to=str(entry.get("other_party") or ""),
            text="Напоминание: %s — ожидаем до %s (обязательство из "
                 "переписки, источник: %s)"
                 % (entry.get("subject"),
                    str(entry.get("due_at") or "срок не указан"),
                    ", ".join(str(r.get("ref"))
                              for r in (entry.get("source_refs") or [])) or "-"),
            reason="просрочено" if _is_overdue(entry) else "плановый контроль",
            created_at=_now())
        if entry.get("reminder_draft") == draft:
            return dict(commitment=entry, repeated=True)
        entry["reminder_draft"] = draft
        return dict(commitment=_owner_action(entry, "reminder_drafted", actor),
                    repeated=False)


# --- ожидание ответов и контроль сроков -----------------------------------------

_REPLY_SKIP = re.compile(r"^(re|fwd|fw)\s*:", re.IGNORECASE)


def _reply_score(entry: dict, *, subject: str, sender: str, text: str) -> int:
    """Эвристика релевантности ответа (0..4): участие стороны, пересечение
    слов темы, отсутствие признаков нерелевантного fwd. При низком score
    сопоставление не выполняется — сомнение не закрывает обязательство."""
    score = 0
    other = str(entry.get("other_party") or "").strip().lower()
    sender_l = str(sender or "").strip().lower()
    if other and other in sender_l:
        score += 2
    subj = str(subject or "").lower()
    tokens = {w for w in re.findall(r"[a-zа-яё0-9]{4,}",
                                    str(entry.get("subject") or "").lower())}
    if tokens and sum(1 for w in tokens if w in subj) >= max(1, len(tokens) // 3):
        score += 2
    if tokens and any(w in str(text or "").lower() for w in tokens):
        score += 1
    if _REPLY_SKIP.search(str(subject or "")):
        score = 0
    return score


def match_reply(commitment_id: str, *, subject: str = "", sender: str = "",
                text: str = "", source_ref: str = "", actor: str = "agent",
                min_score: int = 3) -> dict:
    """Сопоставить входящее сообщение с обязательством (п. 5 промпта).
    score >= min_score → статус reply_detected (НЕ resolved: подтверждение
    за владельцем); ниже порога — статус не меняется, пометка в событии."""
    with _LOCK:
        entry = get(commitment_id)
        if entry is None:
            raise LookupError(commitment_id)
        _require(entry, ("waiting", "reply_detected", "proposed"))
        score = _reply_score(entry, subject=subject, sender=sender, text=text)
        if score < min_score:
            _bump(entry, "reply_unmatched", actor,
                  {"score": score, "sender": str(sender or "")[:120],
                   "subject": str(subject or "")[:160]})
            entry["reply_detected"] = False
            _dump(entry)
            return dict(commitment=entry, matched=False, score=score)
        entry["status"] = "reply_detected"
        entry["reply_detected"] = True
        if source_ref:
            refs = list(entry.get("source_refs") or [])
            refs.append(dict(kind="reply", ref=str(source_ref)[:200],
                             at=_now()))
            entry["source_refs"] = refs[:11]
        _bump(entry, "reply_matched", actor,
              {"score": score, "sender": str(sender or "")[:120],
               "subject": str(subject or "")[:160]})
        _dump(entry)
        return dict(commitment=entry, matched=True, score=score)


def _is_overdue(entry: dict, now: datetime | None = None) -> bool:
    if str(entry.get("status")) not in ("waiting", "reply_detected"):
        return False
    until = _parse_ts(entry.get("snooze_until"))
    if until and (now or datetime.now(timezone.utc)) < until:
        return False
    due = _parse_ts(entry.get("due_at"))
    return due is not None and due < (now or datetime.now(timezone.utc))


def _due_for_check(entry: dict, now: datetime) -> bool:
    if str(entry.get("status")) not in ("waiting", "reply_detected"):
        return False
    until = _parse_ts(entry.get("snooze_until"))
    if until and now < until:
        return False
    check = _parse_ts(entry.get("next_check"))
    return check is not None and check <= now


def list_commitments(filter: str = "all", *, now: datetime | None = None) -> dict:
    """Список обязательств: all | proposed | waiting (все живые) |
    overdue (просроченные waiting/reply_detected). Сортировка: сначала
    просроченные, затем по ближайшему сроку; записи без срока — в конце."""
    if filter not in ("all", "proposed", "waiting", "overdue"):
        raise ValueError("filter — all|proposed|waiting|overdue")
    now = now or datetime.now(timezone.utc)
    entries = _list_all()
    if filter == "proposed":
        entries = [e for e in entries if e.get("status") == "proposed"]
    elif filter in ("waiting", "overdue"):
        entries = [e for e in entries
                   if e.get("status") in ("waiting", "reply_detected")]
    if filter == "overdue":
        entries = [e for e in entries if _is_overdue(e, now)]

    def _key(e: dict):
        due = _parse_ts(e.get("due_at"))
        return (0 if _is_overdue(e, now) else 1,
                due.timestamp() if due else float("inf"))

    entries.sort(key=_key)
    overdue = [e for e in _list_all() if _is_overdue(e, now)]
    waiting = [e for e in _list_all()
               if e.get("status") in ("waiting", "reply_detected")]
    return dict(schema_version=SCHEMA_VERSION, filter=filter,
                items=entries, count=len(entries),
                summary=dict(
                    total=len(_list_all()),
                    waiting=len(waiting),
                    overdue=len(overdue),
                    proposed=sum(1 for e in _list_all()
                                 if e.get("status") == "proposed")))


def count() -> dict:
    now = datetime.now(timezone.utc)
    entries = _list_all()
    return dict(
        total=len(entries),
        waiting=sum(1 for e in entries
                    if e.get("status") in ("waiting", "reply_detected")),
        overdue=sum(1 for e in entries if _is_overdue(e, now)),
        proposed=sum(1 for e in entries if e.get("status") == "proposed"))


def due_sweep(now: datetime | None = None) -> list:
    """Плановый контроль сроков (п. 6 промпта): записи, у которых наступил
    next_check или срок истёк и snooze истёк. Возвращает срез для эскалации
    владельцу; эскалация — черновик-напоминание в самой записи (без внешней
    отправки). Повторный sweep до нового next_check — идемпотентен."""
    now = now or datetime.now(timezone.utc)
    out = []
    with _LOCK:
        for entry in _list_all():
            if not _due_for_check(entry, now):
                continue
            out.append(entry)
            if not entry.get("reminder_draft"):
                draft = dict(
                    to=str(entry.get("other_party") or ""),
                    text="Напоминание: %s — срок %s"
                         % (entry.get("subject"),
                            str(entry.get("due_at") or "-")),
                    reason="наступил срок/next_check",
                    created_at=_now())
                entry["reminder_draft"] = draft
            # следующий контроль — через сутки: повторный sweep не плодит
            # эскалаций и напоминаний (идемпотентность до нового next_check)
            entry["next_check"] = (now + timedelta(days=1)).isoformat()
            _bump(entry, "due_escalated", "system",
                  {"due_at": str(entry.get("due_at") or "")})
            _dump(entry)
    return out
