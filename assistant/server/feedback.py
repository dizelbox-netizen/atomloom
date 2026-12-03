"""Разметка обратной связи владельца (assistant-005, T739).

Детерминированная классификация уточнений владельца (не LLM) — данные
для метрик: усилия владельца, адресность доработок, надёжность
продолжения (assistant-005, шаг 4). Классификация ничего не меняет сама:
поведением управляют assistant-002 (типы сообщений) и приоритет
источников; класс — статистика.

Категории:
- status_question — вопрос о статусе/пинг («что там?», «как успехи»);
- cancel          — отмена/закрытие задачи;
- decision        — решение по ожидающему вопросу (да/нет/вариант);
- error_fix       — исправление ошибки/неверного факта в результате;
- new_scope       — новый объём (добавь, ещё, плюс);
- preference      — предпочтение/стиль/формат на будущее;
- new_fact        — новый факт или уточнение исходных данных;
- other           — не классифицировано.

Правила намеренно консервативные: сомнение -> other. Порядок важен —
первые совпадения приоритетнее (пинг не должен считаться ошибкой).
"""

from __future__ import annotations

import re

from server import note_kind

CATEGORIES = ("status_question", "cancel", "decision", "error_fix",
              "new_scope", "preference", "new_fact", "other")

# (категория, шаблон) — проверяются по порядку, до первого совпадения
RULES = (
    ("status_question", (r"что там", r"как успех", r"как продвиг", r"как дела",
                         r"какой статус", r"как статус", r"что по задаче",
                         r"когда будет", r"ты жив", r"почему молчишь")),
    ("cancel", (r"отмен\w* задач", r"закрой задачу", r"закрыть задачу",
                r"не делай больше", r"сними задачу")),
    ("decision", (r"^\s*(да|нет|ок|окей|одобряю|подтверждаю|принято)\s*[.!]?\s*$",
                  r"^\s*вариант\s*\d", r"делай вариант",
                  r"^выбирай\s+вариант", r"^\s*[1-5]\s*$")),
    ("error_fix", (r"неверн", r"неправильно", r"это не так", r"ошибка в",
                   r"ошибся", r"перепровер", r"не сходится",
                   r"цифры не те", r"факт неверн", r"не подтвержд")),
    ("new_scope", (r"добавь", r"добавить ещё", r"сделай ещё", r"плюс\s",
                   r"также сделай", r"дополнител", r"расширь", r"ещё и\s")),
    ("preference", (r"предпочит", r"в следующий раз", r"впредь",
                    r"делай короче", r"подробнее", r"стиль", r"не используй",
                    r"используй только", r"формат", r"больше не\s",
                    # P1-04 (T1513): предпочтение с областью действия —
                    # «для этой команды отвечай кратко»
                    r"для (этой|нашей|данной) (команды|группы|проекта|рассылки)",
                    r"отвеча\w* кратк")),
    ("new_fact", (r"кстати", r"уточнение:", r"обновлени:", r"данные:",
                  r"изменилось", r"теперь уже", r"ссылка:", r"появил")))


def classify_note(text: str) -> dict:
    """Класс уточнения владельца: dict(category, matched). Пустое — other."""
    raw = str(text or "")
    if not note_kind.is_owner_note(raw):
        return dict(category="other", matched=[])
    explicit = note_kind.stored_kind(raw)
    categories = {"status": "status_question", "scope": "new_scope",
                  "decision": "decision", "cancel": "cancel", "chat": "other"}
    if explicit in categories:
        return dict(category=categories[explicit], matched=["kind=" + explicit])
    t = note_kind.content(raw).strip().lower()
    if not t:
        return dict(category="other", matched=[])
    detected = note_kind.detect_kind(t)
    if detected in ("status", "cancel"):
        return dict(category=categories[detected], matched=["kind=" + detected])
    for cat, patterns in RULES:
        if cat in ("status_question", "cancel"):
            continue
        for p in patterns:
            if re.search(p, t):
                return dict(category=cat, matched=[p])
    return dict(category="other", matched=[])


def is_owner_note(note: str) -> bool:
    """Только владелец: явно помеченные отчёты системы/ревью исключаются."""
    return note_kind.is_owner_note(note)


def owner_notes(notes) -> list[str]:
    return [n for n in (notes or []) if is_owner_note(n)]


def feedback_profile(notes) -> dict:
    """Свод классов по списку заметок задачи (только владелец)."""
    counts = dict((c, 0) for c in CATEGORIES)
    for n in owner_notes(notes):
        counts[classify_note(n)["category"]] += 1
    total = sum(counts.values())
    return dict(total=total, counts=counts)
