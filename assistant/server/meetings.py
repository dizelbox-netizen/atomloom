"""AI-помощник на встречах (промпт 10/30, задача T1511).

Превращает разрешённые стенограммы встреч в проверенные протоколы:
повестка, решения, поручения-кандидаты, вопросы — каждое утверждение со
ссылкой на фрагмент и тайм-код стенограммы (если он есть). Спорные пункты
(исполнитель/срок не определены, хедж-формулировки) требуют подтверждения
владельца; до approve внешние обязательства не создаются.

Хранилище — state/meetings/<meeting_id>.json; схема — docs/features/
meeting_assistant/PLAN.md. Парсер детерминированный (без LLM): закрытые
корпоративные разговоры не отправляются внешним моделям.
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from datetime import datetime, timedelta
from functools import wraps
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

FINDING_KINDS = ("agenda", "decision", "action", "open_question")
FINDING_VERIFICATIONS = ("pending", "confirmed", "edited", "rejected")
RECORD_STATUSES = ("draft", "approved")

_MAX_TRANSCRIPT = 200_000
_MAX_TEXT = 2000

_MEETINGS_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _MEETINGS_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


# --- хранилище ---------------------------------------------------------------

def _meetings_dir():
    config.MEETINGS.mkdir(parents=True, exist_ok=True)
    return config.MEETINGS


def _meeting_path(meeting_id):
    return _meetings_dir() / (_check_id(meeting_id) + ".json")


def _read(meeting_id):
    p = _meeting_path(meeting_id)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) and data.get("meeting_id") else None


def _write(data):
    store.atomic_write_text(
        _meeting_path(data["meeting_id"]),
        json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _transcript_sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _list_records():
    out = []
    if config.MEETINGS.exists():
        for p in sorted(config.MEETINGS.glob("*.json"), reverse=True):
            try:
                data = json.loads(p.read_text(encoding="utf-8"))
            except (OSError, ValueError):
                continue
            if isinstance(data, dict) and data.get("meeting_id"):
                out.append(data)
    return out


# --- доступ ------------------------------------------------------------------

def _viewer_allowed(rec, viewer):
    """Владелец (owner) и перечисленные участники видят запись; прочие — нет."""
    name = str(viewer or "").strip().lower()
    if not name or name == "owner":
        return True
    for p in rec.get("participants") or []:
        if str(p or "").strip().lower() == name:
            return True
    return False


# --- парсер стенограммы ------------------------------------------------------

_TIME_RE = re.compile(r"^\[?(\d{1,2}):(\d{2})(?::(\d{2}))?\]?[\s.)\-]+")
_HEDGE_RE = re.compile(
    r"\b(может быть|возможно|наверное|давайте подумаем|давай подумаем|"
    r"обсудим|стоит подумать|как насчёт того чтобы|не исключено)\b", re.I)
_DECISION_RE = re.compile(
    r"(решено|решили|договорились|итоговое решение|принято решение|"
    r"^итог\s*[:\-]?)", re.I)
_ACTION_RE = re.compile(
    r"(обязуюсь|я сделаю|бер[её]т на себя|возьм[её]т на себя|подготовит|"
    r"подготовлю|сделает|отправит|напишет|проверит|проверю|сделать|нужно "
    r"сделать|необходимо сделать|отвечает за)", re.I)
_WEEKDAYS = {"понедельник": 0, "вторник": 1, "среда": 2, "среду": 2,
             "четверг": 3, "четвергу": 3, "пятница": 4, "пятнице": 4,
             "суббота": 5, "субботе": 5, "воскресенье": 6}
_DUE_DATE_RE = re.compile(r"\b(до|к)\s+(\d{1,2})[.\-/](\d{1,2})(?:[.\-/](\d{2,4}))?\b", re.I)
_DUE_WD_RE = re.compile(r"\b(?:до|к)\s+(понедельнику|вторнику|сред[еу]|четвергу|пятниц[еу]|суббот[еу]|воскресень[юе])\b", re.I)
_SPEAKER_SPLIT_RE = re.compile(r"^([A-ZА-ЯЁ][\w.\- ]{0,30}?):\s+(.*)$", re.U)
_OPEN_Q_RE = re.compile(r"\?\s*$")


def _strip_time(line):
    """(очищенная строка, таймкод «ЧЧ:ММ:СС»|None)."""
    m = _TIME_RE.match(line)
    if not m:
        return line, None
    parts = [m.group(1), m.group(2)] + ([m.group(3)] if m.group(3) else [])
    return line[m.end():], ":".join(p.zfill(2) for p in parts)


def _split_speaker(text):
    m = _SPEAKER_SPLIT_RE.match(text)
    if m:
        return m.group(1).strip(), m.group(2).strip()
    return None, text


def _parse_due(text, occurred_at):
    """(дедлайн ISO|None). «до/к ДД.ММ» — ближайшая будущая дата; «к
    пятнице» — ближайший будущий день недели от даты встречи."""
    m = _DUE_DATE_RE.search(text)
    if m:
        d, mo = int(m.group(2)), int(m.group(3))
        y = int(m.group(4)) if m.group(4) else None
        if y is None:
            base = None
            try:
                base = datetime.fromisoformat(str(occurred_at)) if occurred_at else None
            except ValueError:
                base = None
            y = base.year if base else datetime.now().year
        try:
            dt = datetime(y, mo, d)
        except ValueError:
            return None
        if y is datetime.now().year:
            while dt < datetime.now():
                dt = dt.replace(year=dt.year + 1)
        return dt.date().isoformat()
    m = _DUE_WD_RE.search(text)
    if m:
        target = _WEEKDAYS.get(m.group(1).lower())
        if target is None:
            return None
        try:
            base = datetime.fromisoformat(str(occurred_at))
        except (ValueError, TypeError):
            base = datetime.now()
        for i in range(1, 8):
            dt = base + timedelta(days=i)
            if dt.weekday() == target:
                return dt.date().isoformat()
    return None


def _parse_owner(text, default_speaker):
    """Исполнитель из «Имя сделает…» / «… отвечает за …»; иначе unknown."""
    m = re.match(r"^([A-ZА-ЯЁ][\w.\-]{1,20})\s+", text)
    if m:
        return m.group(1)
    m = re.search(r"^(?:я|обязуюсь)\b", text, re.I)
    if m and default_speaker:
        return default_speaker
    return "unknown"


def parse_transcript(transcript, occurred_at=None):
    """Детерминированный разбор стенограммы → черновик протокола.

    Возвращает dict с agenda/decisions/actions/open_questions — списками
    findings (без finding_id: их проставляет add при сохранении).
    Каждое утверждение связано с точным фрагментом (строки стенограммы) и
    тайм-кодом. Хедж-фразы не становятся обязательствами; неизвестный
    исполнитель/срок — "unknown"/None и verification=pending.
    """
    agenda, decisions, actions, questions = [], [], [], []
    speaker = None
    prev_hedged = False
    for idx, raw in enumerate(str(transcript or "").splitlines(), start=1):
        line = raw.strip()
        if not line:
            continue
        text, ts = _strip_time(line)
        who, body = _split_speaker(text)
        if who:
            speaker = who
        if not body:
            continue
        span = dict(line_start=idx, line_end=idx, excerpt=body[:300])
        item = dict(kind=None, text=body, speaker=speaker, timestamp=ts,
                    source_span=span, owner=None, due_at=None,
                    verification="pending", edited_text=None, action_task_id=None)
        hedged = bool(_HEDGE_RE.search(body))
        if _OPEN_Q_RE.search(body):
            item["kind"] = "open_question"
            questions.append(item)
            prev_hedged = hedged
            continue
        if hedged:
            # «может быть сделаем» — гипотеза, а не обязательство: в повестку
            # обсуждаемым пунктом, без действий и решений.
            item["kind"] = "open_question"
            questions.append(item)
            prev_hedged = True
            continue
        prev_hedged = False
        if _DECISION_RE.search(body):
            item["kind"] = "decision"
            decisions.append(item)
            continue
        if _ACTION_RE.search(body):
            item["kind"] = "action"
            item["owner"] = _parse_owner(body, speaker)
            item["due_at"] = _parse_due(body, occurred_at)
            if item["owner"] == "unknown" or item["due_at"] is None:
                item["verification"] = "pending"
            actions.append(item)
            continue
        agenda.append(item)
    return dict(agenda=agenda, decisions=decisions, actions=actions,
                open_questions=questions)


def _findings_from_parsed(parsed):
    out = []
    for kind, items in (("agenda", parsed["agenda"]),
                        ("decision", parsed["decisions"]),
                        ("action", parsed["actions"]),
                        ("open_question", parsed["open_questions"])):
        for it in items:
            it = dict(it, kind=kind)
            it["verification"] = "pending"
            out.append(it)
    return out


def _next_finding_ids(findings):
    n = 0
    for f in findings:
        fid = str(f.get("finding_id") or "")
        if fid.startswith("F"):
            try:
                n = max(n, int(fid[1:]))
            except ValueError:
                pass
    return n + 1


def _minutes(rec):
    """Актуальный протокол (draft-версия поверх revisions)."""
    revs = rec.get("revisions") or []
    return rec.get("minutes") or dict(
        version=len(revs) + 1, status="draft", approved_by=None,
        approved_at=None, findings=[])


# --- импорт ------------------------------------------------------------------

@_locked
def import_meeting(transcript_text, title="", occurred_at=None, timezone="Europe/Moscow",
                   participants=None, source_ref="", permissions_note="", by="owner"):
    """Импорт стенограммы → MeetingRecord + черновик протокола.

    Идемпотентность: повторный импорт той же стенограммы (sha256 совпал)
    возвращает существующую запись, ничего не создавая. Аудио здесь не
    конвертируется: STT недоступен — вызывающая сторона получает явную
    ошибку (валидация типов делается на API-слое).
    """
    text = str(transcript_text or "").strip()
    if not text:
        raise ValueError("стенограмма пуста: передайте текст встречи")
    if len(text) > _MAX_TRANSCRIPT:
        raise ValueError("стенограмма длиннее %d знаков" % _MAX_TRANSCRIPT)
    sha = _transcript_sha(text)
    for rec in _list_records():
        if rec.get("transcript_sha256") == sha:
            return rec, False
    rec = dict(
        schema_version=SCHEMA_VERSION,
        meeting_id="M-%s-%s" % (store.now_iso()[:10].replace("-", ""),
                                hashlib.sha1(sha.encode()).hexdigest()[:6]),
        title=str(title or "").strip()[:200] or "Встреча без названия",
        source_ref=str(source_ref or "").strip()[:500],
        transcript_ref=str(source_ref or "").strip()[:500],
        transcript_sha256=sha,
        occurred_at=str(occurred_at or "").strip() or None,
        timezone=str(timezone or "Europe/Moscow"),
        participants=[str(p).strip() for p in (participants or []) if str(p).strip()],
        permissions=dict(
            consent="declared_by_uploader",
            storage="state/meetings (локально, без внешних моделей)",
            note=str(permissions_note or "").strip()[:500],
        ),
        status="draft",
        transcript=text,
        minutes=dict(version=1, status="draft", approved_by=None, approved_at=None,
                     findings=[]),
        revisions=[],
        created_by=str(by or "owner"),
        created_at=store.now_iso(),
        updated_at=store.now_iso(),
    )
    parsed = parse_transcript(text, rec["occurred_at"])
    findings = _findings_from_parsed(parsed)
    for i, f in enumerate(findings, start=_next_finding_ids([])):
        f["finding_id"] = "F%03d" % i
    rec["minutes"]["findings"] = findings
    _write(rec)
    return rec, True


# --- правки, ревизии, approve -------------------------------------------------

@_locked
def update_findings(meeting_id, findings, by="owner"):
    """Правка пунктов протокола: текст, исполнитель, срок, verification.

    Черновик правится на месте; правка после approve создаёт новую ревизию
    (старая версия сохраняется в revisions, новая — draft).
    """
    rec = _read(_check_id(meeting_id))
    if not rec:
        raise KeyError(meeting_id)
    if not isinstance(findings, list):
        raise ValueError("findings — список пунктов")
    minutes = _minutes(rec)
    existing = {f.get("finding_id"): f for f in minutes.get("findings") or []}
    updated = []
    for spec in findings:
        if not isinstance(spec, dict):
            raise ValueError("каждый пункт — объект")
        fid = spec.get("finding_id")
        base = dict(existing.get(fid) or {})
        if not fid or not base:
            raise ValueError("пункт не найден: %r" % (fid,))
        if "text" in spec and str(spec["text"]).strip() and \
                str(spec["text"]) != base.get("text"):
            base["text"] = str(spec["text"]).strip()[:_MAX_TEXT]
            base["edited_text"] = base["text"]
        if "owner" in spec:
            base["owner"] = str(spec["owner"] or "unknown")[:60]
        if "due_at" in spec:
            base["due_at"] = str(spec["due_at"]).strip() or None
        if "verification" in spec:
            v = str(spec["verification"] or "pending")
            if v not in FINDING_VERIFICATIONS:
                raise ValueError("verification — одно из %s" % "|".join(FINDING_VERIFICATIONS))
            base["verification"] = v
        if "action_task_id" in spec:
            base["action_task_id"] = str(spec["action_task_id"] or "")[:60]
        base["updated_at"] = store.now_iso()
        updated.append(base)
    by_id = {f.get("finding_id"): f for f in updated}
    new_findings = [by_id.get(f.get("finding_id"), f)
                    for f in minutes.get("findings") or []]
    if minutes.get("status") == "approved":
        # модификация после approve — новая ревизия, старая сохраняется
        snapshot = dict(minutes)
        rec.setdefault("revisions", []).append(snapshot)
        minutes = dict(version=minutes["version"] + 1, status="draft",
                       approved_by=None, approved_at=None,
                       findings=new_findings)
        rec["status"] = "draft"
    else:
        minutes["findings"] = new_findings
    rec["minutes"] = minutes
    rec["updated_at"] = store.now_iso()
    _write(rec)
    return rec


@_locked
def approve_minutes(meeting_id, approved_by="owner"):
    """Утвердить протокол. Только из draft; повторный approve идемпотентен."""
    rec = _read(_check_id(meeting_id))
    if not rec:
        raise KeyError(meeting_id)
    minutes = _minutes(rec)
    if minutes.get("status") == "approved":
        return rec, False
    minutes["status"] = "approved"
    minutes["approved_by"] = str(approved_by or "owner")[:60]
    minutes["approved_at"] = store.now_iso()
    rec["minutes"] = minutes
    rec["status"] = "approved"
    rec["updated_at"] = store.now_iso()
    _write(rec)
    return rec, True


# --- создание поручений --------------------------------------------------------

@_locked
def create_actions(meeting_id, by="owner"):
    """Создать задачи из ПОДТВЕРЖДЁННЫХ поручений (owner != unknown).

    Только из утверждённого протокола; повторный вызов не создаёт дубли
    (task_id уже записан на пункте). Возвращает список созданных задач.
    """
    rec = _read(_check_id(meeting_id))
    if not rec:
        raise KeyError(meeting_id)
    minutes = _minutes(rec)
    if minutes.get("status") != "approved":
        raise ValueError("протокол не утверждён: сначала approve")
    created = []
    for f in minutes.get("findings") or []:
        if f.get("kind") != "action":
            continue
        if f.get("verification") not in ("confirmed", "edited"):
            continue
        if f.get("owner") in (None, "", "unknown"):
            continue
        if f.get("action_task_id"):
            continue
        due = f.get("due_at")
        text = "Поручение с встречи «%s»: %s" % (rec.get("title"), f.get("text"))
        t = store.create_task(text=text, tags=["meeting", rec["meeting_id"]])
        store.append_log(t["id"], "Поручение из протокола %s (finding %s, "
                                  "исполнитель: %s%s)" % (
            rec["meeting_id"], f.get("finding_id"), f.get("owner"),
            ", срок: %s" % due if due else ""))
        f["action_task_id"] = t["id"]
        created.append(dict(finding_id=f.get("finding_id"), task_id=t["id"],
                            owner=f.get("owner"), due_at=due))
    if created:
        rec["updated_at"] = store.now_iso()
        _write(rec)
    return created


# --- экспорт -------------------------------------------------------------------

def minutes_markdown(rec):
    """Компактный протокол: summary, решения, поручения, unresolved, ссылки."""
    minutes = _minutes(rec)
    lines = ["# %s" % rec.get("title", "Протокол встречи"),
             "",
             "- Дата: %s (%s)" % (rec.get("occurred_at") or "не указана", rec.get("timezone")),
             "- Участники: %s" % (", ".join(rec.get("participants") or []) or "не указаны"),
             "- Статус: %s (версия %s%s)" % (
                 minutes.get("status"), minutes.get("version"),
                 ", утвердил %s" % minutes.get("approved_by") if minutes.get("approved_by") else ""),
             ""]
    findings = minutes.get("findings") or []
    sections = [("agenda", "Повестка"), ("decision", "Решения"),
                ("action", "Поручения"), ("open_question", "Открытые вопросы")]
    actions_rows = []
    for kind, heading in sections:
        items = [f for f in findings if f.get("kind") == kind]
        if not items:
            continue
        lines.append("## %s" % heading)
        for f in items:
            ref = " (строки %s–%s%s)" % (
                f["source_span"]["line_start"], f["source_span"]["line_end"],
                ", %s" % f["timestamp"] if f.get("timestamp") else "") \
                if f.get("source_span") else ""
            if kind == "action":
                actions_rows.append(f)
                lines.append("- [ ] %s — исполнитель: %s%s, статус: %s%s" % (
                    f.get("text"), f.get("owner") or "unknown",
                    ", срок %s" % f["due_at"] if f.get("due_at") else "",
                    f.get("verification"), ref))
            else:
                lines.append("- %s%s" % (f.get("text"), ref))
        lines.append("")
    lines.append("---")
    lines.append("Источник: %s" % (rec.get("source_ref") or "стенограмма из чата задачи"))
    return "\n".join(lines) + "\n"


# --- сводки --------------------------------------------------------------------

def meeting_summary(rec, viewer="owner"):
    return dict(
        meeting_id=rec["meeting_id"], title=rec.get("title"),
        occurred_at=rec.get("occurred_at"), timezone=rec.get("timezone"),
        status=rec.get("status"),
        participants=rec.get("participants"),
        minutes_version=(_minutes(rec).get("version")),
        minutes_status=_minutes(rec).get("status"),
        findings_total=len(_minutes(rec).get("findings") or []),
        created_at=rec.get("created_at"), updated_at=rec.get("updated_at"),
    )


@_locked
def get_meeting(meeting_id, viewer="owner"):
    rec = _read(_check_id(meeting_id))
    if not rec:
        raise KeyError(meeting_id)
    if not _viewer_allowed(rec, viewer):
        raise PermissionError("доступ к записи встречи ограничен участниками")
    return rec


def list_meetings(viewer="owner"):
    return [meeting_summary(r, viewer) for r in _list_records()]
