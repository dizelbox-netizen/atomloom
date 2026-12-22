"""Интерактивные блоки результата в чате задачи (T1520, промпт 15/30).

Агент публикует в чат задачи заметку с фенсом ```result-blocks — JSON
со списком блоков. Сервер валидирует и регистрирует блоки как серверную
истину (state/result_blocks/<task_id>.json); фронтенд рендерит их
интерактивно (таблица с сортировкой, diff, chart, approval-кнопки),
решения владельца сохраняются на сервере.

Безопасность:
- белый список типов блоков; неизвестный тип/версия — 422 при публикации,
  фронт рендерит фолбэк без исполнения;
- данные блоков — только JSON-структуры со строками/числами; никакого
  HTML/JS из LLM (фронт рендерит через React-текст);
- approval-действия применяются ТОЛЬКО через серверный API: проверка
  ревизии блока (устаревшее действие не применяется), аудит актора,
  идемпотентность повторного вызова;
- лимиты размера: блок ≤ 256 КБ, документ ≤ 1 МБ, строк таблицы ≤ 5000.
"""
from __future__ import annotations

import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config

SCHEMA_VERSION = 1
# Белый список типов блоков (расширение — только с валидатором данных)
BLOCK_TYPES = ("table", "diff", "chart", "approval", "deck")
BLOCK_VERSION = 1
MAX_BLOCK_BYTES = 256 * 1024
MAX_DOC_BYTES = 1024 * 1024
MAX_TABLE_ROWS = 5000
MAX_DIFF_LINES = 20000
MAX_APPROVAL_ITEMS = 200
MAX_DECK_SLIDES = 40
MAX_DECK_BULLETS = 20
MAX_DECK_TITLE = 200
MAX_DECK_BODY = 2000
MAX_DECK_NOTE = 2000
# допустимые решения approval-действия (data.decisions управляет набором)
DEFAULT_DECISIONS = ("approve", "reject")

_ID_RE = re.compile(r"[A-Za-z0-9_.\-]{1,128}")
_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _LOCK:
            return func(*args, **kwargs)
    return wrapped


class ResultBlockError(ValueError):
    """Некорректный блок (публикация отклонена)."""


class ResultRevisionConflict(Exception):
    """Действие относится к устаревшей ревизии блока."""

    def __init__(self, block_id: str, revision: int):
        super().__init__(f"блок {block_id} изменился: актуальная ревизия {revision}")
        self.block_id = block_id
        self.revision = revision


def _blocks_dir() -> "Path":
    return config.RESULT_BLOCKS


def _doc_path(task_id: str) -> "Path":
    if not _ID_RE.fullmatch(str(task_id or "")):
        raise ResultBlockError("некорректный task_id: %r" % (task_id,))
    return _blocks_dir() / f"{task_id}.json"


def _check_str_list(value, field: str, max_len: int = 200) -> list[str]:
    if not isinstance(value, list):
        raise ResultBlockError(f"{field}: ожидался массив")
    out = []
    for v in value:
        if not isinstance(v, str) or not v.strip():
            raise ResultBlockError(f"{field}: элементы — непустые строки")
        out.append(v[:max_len])
    return out


def validate_block(raw: dict) -> dict:
    """Валидация одного блока. Возвращает нормализованный блок без ревизии."""
    if not isinstance(raw, dict):
        raise ResultBlockError("блок: ожидался объект")
    block_id = str(raw.get("block_id") or "")
    if not _ID_RE.fullmatch(block_id):
        raise ResultBlockError("block_id: 1-128 символов [A-Za-z0-9_.-]")
    btype = str(raw.get("type") or "")
    if btype not in BLOCK_TYPES:
        raise ResultBlockError(f"type: неизвестный тип {btype!r} "
                               f"(разрешены: {'|'.join(BLOCK_TYPES)})")
    version = raw.get("version", BLOCK_VERSION)
    if not isinstance(version, int) or version < 1:
        raise ResultBlockError("version: положительное целое")
    data = raw.get("data")
    if not isinstance(data, dict):
        raise ResultBlockError("data: ожидался объект")
    size = len(json.dumps(raw, ensure_ascii=False))
    if size > MAX_BLOCK_BYTES:
        raise ResultBlockError(f"блок {block_id}: {size} байт > лимита {MAX_BLOCK_BYTES}")

    if btype == "table":
        head = _check_str_list(data.get("head") or [], "table.head", 100)
        if not head:
            raise ResultBlockError("table.head: пусто")
        rows = data.get("rows")
        if not isinstance(rows, list) or len(rows) > MAX_TABLE_ROWS:
            raise ResultBlockError(f"table.rows: массив до {MAX_TABLE_ROWS} строк")
        norm_rows = []
        for r in rows:
            if not isinstance(r, list):
                raise ResultBlockError("table.rows: строка — массив")
            norm_rows.append([("" if c is None else str(c))[:2000] for c in r])
        data = {"head": head, "rows": norm_rows}
    elif btype == "diff":
        text = data.get("text")
        if not isinstance(text, str):
            raise ResultBlockError("diff.text: ожидалась строка")
        lines = text.split("\n")
        if len(lines) > MAX_DIFF_LINES:
            raise ResultBlockError(f"diff.text: больше {MAX_DIFF_LINES} строк")
        data = {"text": text, "lang": str(data.get("lang") or "diff")[:20]}
    elif btype == "chart":
        labels = _check_str_list(data.get("labels") or [], "chart.labels", 60)
        values = data.get("values")
        if (not isinstance(values, list) or len(values) != len(labels)
                or not all(isinstance(v, (int, float)) for v in values)):
            raise ResultBlockError("chart.values: числа, длина = labels")
        data = {"labels": labels, "values": values,
                "unit": str(data.get("unit") or "")[:20]}
    elif btype == "approval":
        items_raw = data.get("items")
        if not isinstance(items_raw, list) or not items_raw:
            raise ResultBlockError("approval.items: непустой массив")
        if len(items_raw) > MAX_APPROVAL_ITEMS:
            raise ResultBlockError(f"approval.items: до {MAX_APPROVAL_ITEMS} пунктов")
        items = []
        for it in items_raw:
            if not isinstance(it, dict):
                raise ResultBlockError("approval.items: элемент — объект")
            item_id = str(it.get("id") or "")
            if not _ID_RE.fullmatch(item_id):
                raise ResultBlockError("approval.items[].id: [A-Za-z0-9_.-]")
            text = str(it.get("text") or "").strip()
            if not text:
                raise ResultBlockError("approval.items[].text: пусто")
            items.append({"id": item_id, "text": text[:2000]})
        decisions = _check_str_list(data.get("decisions") or list(DEFAULT_DECISIONS),
                                    "approval.decisions", 20)
        if not decisions:
            raise ResultBlockError("approval.decisions: пусто")
        data = {"items": items, "decisions": decisions,
                "title": str(data.get("title") or "Требуется утверждение")[:200]}
    elif btype == "deck":
        title = str(data.get("title") or "").strip()[:MAX_DECK_TITLE]
        if not title:
            raise ResultBlockError("deck.title: пусто")
        slides_raw = data.get("slides")
        if not isinstance(slides_raw, list) or not slides_raw:
            raise ResultBlockError("deck.slides: непустой массив")
        if len(slides_raw) > MAX_DECK_SLIDES:
            raise ResultBlockError(f"deck.slides: до {MAX_DECK_SLIDES} слайдов")
        slides = []
        for s in slides_raw:
            if not isinstance(s, dict):
                raise ResultBlockError("deck.slides[]: элемент — объект")
            slide_title = str(s.get("title") or "").strip()[:MAX_DECK_TITLE]
            body = str(s.get("body") or "").strip()[:MAX_DECK_BODY]
            subtitle = str(s.get("subtitle") or "").strip()[:MAX_DECK_TITLE]
            bullets_raw = s.get("bullets") or []
            if not isinstance(bullets_raw, list):
                raise ResultBlockError("deck.slides[].bullets: массив")
            if len(bullets_raw) > MAX_DECK_BULLETS:
                raise ResultBlockError(
                    f"deck.slides[].bullets: до {MAX_DECK_BULLETS} пунктов")
            bullets = [b.strip()[:200] for b in bullets_raw if isinstance(b, str) and b.strip()]
            if not slide_title and not body and not bullets and not subtitle:
                raise ResultBlockError("deck.slides[]: нужен title, subtitle, body или bullets")
            notes = str(s.get("notes") or "").strip()[:MAX_DECK_NOTE] or None
            slides.append({
                "title": slide_title or None,
                "subtitle": subtitle or None,
                "bullets": bullets,
                "body": body or None,
                "notes": notes,
            })
        data = {"title": title, "slides": slides}

    actions = []
    for a in raw.get("actions") or []:
        if not isinstance(a, dict):
            raise ResultBlockError("actions[]: элемент — объект")
        action_id = str(a.get("action_id") or "")
        if not _ID_RE.fullmatch(action_id):
            raise ResultBlockError("actions[].action_id: [A-Za-z0-9_.-]")
        actions.append({
            "action_id": action_id,
            "label": str(a.get("label") or action_id)[:100],
            "target_item": (str(a["target_item"])[:128]
                            if a.get("target_item") else None),
            "decisions": _check_str_list(
                a.get("decisions") or (["approve", "reject"] if btype == "approval"
                                       else ["apply"]), "actions[].decisions", 20),
        })
    if btype == "approval" and not actions:
        raise ResultBlockError("approval: нужен actions[] с целевыми действиями")

    return {"block_id": block_id, "type": btype, "version": version,
            "data": data, "actions": actions}


def parse_payload(text: str) -> list[dict] | None:
    """Разбор фенса ```result-blocks. None — некорректный payload
    (фронтенд тогда показывает сырой JSON как код-блок)."""
    try:
        payload = json.loads(text)
    except (ValueError, TypeError):
        return None
    if not isinstance(payload, dict) or payload.get("schema_version") != SCHEMA_VERSION:
        return None
    blocks = payload.get("blocks")
    if not isinstance(blocks, list) or not blocks:
        return None
    out = []
    for raw in blocks:
        try:
            out.append(validate_block(raw))
        except ResultBlockError:
            return None
    return out


FENCE = "```result-blocks"
_FENCE_RE = None


def extract_fences(text: str) -> list[str]:
    """Тела всех фенсов ```result-blocks в тексте заметки."""
    global _FENCE_RE
    if _FENCE_RE is None:
        _FENCE_RE = re.compile(
            re.escape(FENCE) + r"\s*\n(.*?)\n\s*```", re.DOTALL)
    return _FENCE_RE.findall(text or "")


def _read_doc(task_id: str) -> dict:
    p = _doc_path(task_id)
    if p.exists():
        try:
            return json.loads(p.read_text(encoding="utf-8"))
        except (ValueError, OSError):
            pass
    return {"schema_version": SCHEMA_VERSION, "task_id": task_id, "blocks": []}


def _write_doc(task_id: str, doc: dict) -> None:
    from server import store
    _blocks_dir().mkdir(parents=True, exist_ok=True)
    payload = json.dumps(doc, ensure_ascii=False)
    if len(payload) > MAX_DOC_BYTES:
        raise ResultBlockError("документ блоков превышает лимит 1 МБ")
    store.atomic_write_text(_doc_path(task_id), payload)


@_locked
def publish(task_id: str, blocks: list[dict], actor: str = "agent",
            attempt_id: str | None = None) -> dict:
    """Регистрация/обновление блоков задачи. Блок с существующим block_id
    и изменившимися данными получает rev+1 (публикация — серверная истина)."""
    from server import store
    if not store.read_task(task_id):
        raise KeyError(task_id)
    doc = _read_doc(task_id)
    existing = {b["block_id"]: b for b in doc.get("blocks") or []}
    for norm in blocks:
        block_id = norm["block_id"]
        prev = existing.get(block_id)
        if prev and prev.get("type") != norm["type"]:
            raise ResultBlockError(
                f"блок {block_id}: тип {prev['type']} нельзя заменить на {norm['type']}")
        if prev and (prev.get("data") != norm["data"]
                     or prev.get("actions") != norm["actions"]):
            norm["rev"] = int(prev.get("rev") or 1) + 1
        elif prev:
            norm["rev"] = int(prev.get("rev") or 1)
        else:
            norm["rev"] = 1
        norm.setdefault("published_at", store.now_iso())
        norm["published_by"] = actor
        if attempt_id:
            norm["attempt_id"] = str(attempt_id)[:128]
        existing[block_id] = norm
    doc["blocks"] = list(existing.values())
    doc["updated_at"] = store.now_iso()
    _write_doc(task_id, doc)
    return doc


def register_from_note(task_id: str, note_text: str, actor: str = "agent") -> int:
    """Хук store/main: найти фенсы result-blocks в заметке и зарегистрировать
    блоки. Возвращает число зарегистрированных блоков; ошибки валидации
    игнорируются (заметка остаётся читаемым текстом, фронт покажет фолбэк)."""
    count = 0
    for body in extract_fences(note_text):
        blocks = parse_payload(body)
        if blocks:
            try:
                publish(task_id, blocks, actor=actor)
                count += len(blocks)
            except (ResultBlockError, KeyError, OSError):
                pass
    return count


def list_blocks(task_id: str) -> dict:
    doc = _read_doc(task_id)
    return {"schema_version": doc.get("schema_version"), "task_id": task_id,
            "blocks": doc.get("blocks") or []}


@_locked
def apply_action(task_id: str, block_id: str, action_id: str, decision: str,
                 actor: str, expected_revision: int | None = None,
                 comment: str | None = None) -> dict:
    """Применить решение владельца к блоку. Проверки: блок и действие
    существуют, решение входит в допустимые, ревизия актуальна (409-сценарий),
    идемпотентность — тот же actor+action+decision повторно не дублируется."""
    from server import store
    if not store.read_task(task_id):
        raise KeyError(task_id)
    if actor not in ("owner", "agent"):
        raise ResultBlockError("actor: owner|agent")
    doc = _read_doc(task_id)
    block = next((b for b in doc.get("blocks") or []
                  if b.get("block_id") == block_id), None)
    if block is None:
        raise KeyError(block_id)
    action = next((a for a in block.get("actions") or []
                   if a.get("action_id") == action_id), None)
    if action is None:
        raise KeyError(action_id)
    allowed = action.get("decisions") or list(DEFAULT_DECISIONS)
    if decision not in allowed:
        raise ResultBlockError(f"decision: допустимо {'|'.join(allowed)}")
    rev = int(block.get("rev") or 1)
    if expected_revision is not None and int(expected_revision) != rev:
        raise ResultRevisionConflict(block_id, rev)
    decisions = block.setdefault("decisions", [])
    prev = next((d for d in decisions if d.get("action_id") == action_id), None)
    if prev and prev.get("decision") == decision and prev.get("actor") == actor:
        # идемпотентность: повторный клик/ретрай — состояние без изменений
        return {"block": block, "already_applied": True}
    if prev:
        decisions.remove(prev)
    decisions.append({
        "action_id": action_id,
        "decision": decision,
        "actor": actor,
        "at": store.now_iso(),
        "revision": rev,
        "comment": (comment or "")[:1000],
    })
    block["rev"] = rev + 1
    doc["updated_at"] = store.now_iso()
    _write_doc(task_id, doc)
    return {"block": block, "already_applied": False}
