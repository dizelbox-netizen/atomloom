"""Проверка карточек вопросов и ответов без изменения состояния задачи."""
from __future__ import annotations

import json
import hashlib
import re

from server import note_kind

_ANSWER_LINE = re.compile(r"(?:^|\n)\d+\. .+ — ")
_FINAL_REPORT = re.compile(r"^\[агент\]\s*(?:\[review\]\s*)?(?:✅\s*)?(?:\*\*)?Итоговый ответ", re.I)


def parse_payload(raw: str) -> dict | None:
    try:
        value = json.loads(raw)
    except (TypeError, ValueError):
        return None
    if (not isinstance(value, dict)
            or "title" in value and not isinstance(value["title"], str)
            or not isinstance(value.get("questions"), list) or not value["questions"]):
        return None
    for question in value["questions"]:
        if (not isinstance(question, dict) or not isinstance(question.get("text"), str)
                or not question["text"].strip()):
            return None
        if "type" in question and question["type"] not in ("single", "multi", "text"):
            return None
        if "options" in question and (not isinstance(question["options"], list)
                or any(not isinstance(option, str) or not option.strip()
                       for option in question["options"])):
            return None
        if any(field in question and not isinstance(question[field], str)
               for field in ("id", "placeholder")):
            return None
        if any(field in question and not isinstance(question[field], bool)
               for field in ("optional", "other")):
            return None
    return value


def _text(note: str) -> str:
    return re.sub(r"\s*⏎\s*", "\n", note_kind.content(note)).replace("\r\n", "\n")


def _answer_title(text: str) -> str:
    return re.sub(r"\s+\(исправлено\):?$", "", text.strip()).rstrip(":").strip()


def _cards(text: str):
    opened = None
    content = 0
    language = ""
    offset = 0
    for line in text.splitlines(keepends=True):
        if opened is None:
            fence = re.sub(r"^\[[^\]\n]{1,24}\]\s+(?=```)", "", line)
            if fence.startswith("```"):
                opened = offset + line.index("```")
                content = offset + len(line)
                language = fence[3:].strip()
        elif line.startswith("```"):
            if language == "clarify" and re.fullmatch(r"`{3,}[ \t]*\r?\n?", line):
                yield text[content:offset].strip(), text[opened:offset + len(line)].rstrip("\r\n")
            opened = None
        offset += len(line)


def is_answer(note: str, payload: dict) -> bool:
    if (not note_kind.is_owner_note(note)
            or note_kind.stored_kind(note) in ("status", "chat", "cancel")):
        return False
    text = _text(note)
    title = _answer_title(payload.get("title") or "")
    if title and _answer_title(text.split("\n", 1)[0]) != title:
        return False
    return all(f"{i + 1}. {question['text']} — " in text
               for i, question in enumerate(payload["questions"]))


def pending_card(notes: list[str], task_id: str = "") -> dict | None:
    """Статус/обсуждение не отвечают на вопрос; повтор отчёта не спрашивает заново.

    Обычное новое поручение владельца заменяет прежнюю развилку, как раньше.
    Структурированный ответ снимает только свою карточку: он не отвечает на
    другие вопросы, опубликованные рядом. Маркеры системных отчётов не дают
    им полномочий владельца.
    """
    if not any(isinstance(note, str) and "clarify" in note for note in notes):
        return None
    notes = [note for note in notes if isinstance(note, str)]
    owners = [(index, note) for index, note in enumerate(notes) if note_kind.is_owner_note(note)]
    cards = {}
    latest = {}
    occurrences = {}
    for index, note in enumerate(notes):
        text = _text(note)
        if not text.startswith("[агент]"):
            continue
        report = "[registry:final-answer]" in text or _FINAL_REPORT.match(text)
        for ordinal, (raw, block) in enumerate(_cards(text)):
            payload = parse_payload(raw)
            if payload is None:
                continue
            signature = json.dumps(payload, ensure_ascii=False, sort_keys=True)
            identity = (note, ordinal)
            occurrences[identity] = occurrences.get(identity, 0) + 1
            key = hashlib.sha256(json.dumps([task_id, note, ordinal, occurrences[identity]],
                                           ensure_ascii=False).encode()).hexdigest()[:24]
            origin = latest.get(signature) if report else None
            if origin is None:
                origin = {"note_index": index, "key": key}
                latest[signature] = origin
            cards.setdefault(index, []).append({**origin, "payload": payload,
                "json": raw, "block": block})
    for index in reversed(range(len(notes))):
        note = notes[index]
        text = _text(note)
        if note_kind.is_owner_note(note):
            kind = note_kind.stored_kind(note)
            if kind in ("status", "chat") or _ANSWER_LINE.search(text):
                continue
            return None
        for card in reversed(cards.get(index, [])):
            later = [owner for at, owner in owners if at > card["note_index"]]
            if any(is_answer(owner, card["payload"]) for owner in later):
                continue
            if any(note_kind.stored_kind(owner) not in ("status", "chat")
                   and not _ANSWER_LINE.search(_text(owner)) for owner in later):
                continue
            return {key: value for key, value in card.items() if key != "payload"}
    return None


def pending_text(notes: list[str]) -> str | None:
    card = pending_card(notes)
    return card["block"] if card else None


def pending_view(notes: list[str], task_id: str) -> dict | None:
    card = pending_card(notes, task_id)
    return {key: value for key, value in card.items() if key != "block"} if card else None


def question_text(block: str) -> str:
    """Человекочитаемый текст clarify-формы из её сырого фенса.

    Бага T3272 (владелец 04.12): центр «Нужен ты» получает из
    store.pending_clarify_text сырой фенс с JSON и показывает его битым
    кодом. Здесь блок разбирается обратно в заголовок и нумерованные
    вопросы с вариантами; пустая строка, если блок не разбирается."""
    for raw, _ in _cards(block or ""):
        payload = parse_payload(raw)
        if payload is None:
            continue
        lines = []
        title = str(payload.get("title") or "").strip()
        if title:
            lines.append(title)
        for number, question in enumerate(payload["questions"], 1):
            line = "%d. %s" % (number, question["text"].strip())
            bits = []
            options = [option.strip() for option in question.get("options") or []
                       if option.strip()]
            if options:
                bits.append("варианты: " + " / ".join(options))
            if question.get("optional"):
                bits.append("необязательно")
            if bits:
                line += " (" + "; ".join(bits) + ")"
            lines.append(line)
        return "\n".join(lines)
    return ""
