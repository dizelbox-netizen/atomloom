"""Типы сообщений владельца в чате задачи (assistant-002, 13.11).

Владелец пишет в чат задачи разное: спросить статус, уточнить деталь,
согласиться с вариантом, изменить объём, обсудить или отменить задачу.
Раньше всё считалось «уточнением»: задача реоупенилась, план рос, счётчик
попыток сбрасывался, решатель перезапускался — даже на «что там?».

Разметка типа — двухступенчатая (шаги 1–2 assistant-002): сначала явный
выбор в UI (Composer передаёт kind), затем консервативный авто-детект по
правилам для сообщений без явного типа (голос, старые клиенты); правило
одно — автоматически распознаются ТОЛЬКО вопрос о статусе и отмена, всё
неопознанное — уточнение (прежнее поведение). Модель подключается при
реальной неоднозначности вручную — сейчас не вызывается.

Первоисточник: docs/audits/2026-11-12-assistant.md, раздел Г
(задачи 2026-11-12-T736 / 2026-11-12-T744).
"""

import copy
import hashlib
import json
import re

# Все допустимые типы заметки владельца. clarify — прежнее поведение
# (уточнение): план, сброс попыток, resume. Остальные — см. MARKER.
KINDS = ("status", "clarify", "scope", "decision", "cancel", "chat")

# Маркеры типа, дописываемые в начало текста заметки: видны владельцу в
# чате и парсятся /notes-count — [статус]/[обсуждение]/[отмена] уточнениями
# владельца НЕ считаются, решатель из-за них не перезапускается.
MARKER = dict()
MARKER["status"] = "[статус]"
MARKER["scope"] = "[объём]"
MARKER["decision"] = "[решение]"
MARKER["cancel"] = "[отмена]"
MARKER["chat"] = "[обсуждение]"

# Заметки с этими маркерами в начале (первые 40 знаков строки) не считаются
# уточнениями владельца (notes-count, T744).
OWNER_NOTES_EXCLUDE = ("[агент]", "[статус]", "[обсуждение]", "[отмена]")

# Вопрос о состоянии: сообщение КОРОТКОЕ и начинается с маркера статуса.
# Консервативно — без слов-действий («поменяй», «добавь») оно бы сюда
# не попало по длине, но подстраховка не помешает: список явно про статус.
_STATUS_RE = re.compile(
    r"^(что там|что по (задаче|статусу|прогрессу)|как дела|какие дела|"
    r"какой статус|каков статус|статус|прогресс|"
    r"что происходит|что сейчас|чем занят|чем занимаешься|"
    r"как продвигается|как успехи|долго ещё|сколько ещё|"
    r"когда (будет|готово)|готово ли|что с задачей|есть ли новости)(?=$|[.!?,:;\s])",
    re.I,
)

# Отмена: явные глаголы остановки в начале сообщения. «не надо»/«не делай»
# НЕ детектим — это чаще уточнение («не делай через API, сделай скриптом»).
_CANCEL_RE = re.compile(
    r"(?:(?:пожалуйста|прошу)[,\s]+)?"
    r"(?:отмени(?:те)?|отменить|отменяй|отменяю|отмена|"
    r"прекрати(?:те)?|останови(?:те)?|закрой(?:те)?|сними(?:те)?|отзови(?:те)?)"
    r"(?:\s+(?:(?:эту|текущую|всю)\s+)?"
    r"(?:задачу|работу|выполнение(?:\s+задачи)?|решение\s+задачи))?"
    r"(?:[,\s]+пожалуйста)?[.!?\s]*",
    re.I,
)

# «стоп» — только как отдельное короткое слово: «стоп, а ещё добавь X» —
# не отмена (продолжает требования).
_STOP_RE = re.compile(r"^стоп[.!?\s]*$", re.I)

# Ограничение длины авто-детекта статуса: развёрнутый текст с маркером
# статуса в начале почти всегда содержит и новое требование.
_MAX_STATUS_LEN = 120

# Действия-слова: «долго ещё? заодно поменяй приоритет…» — не вопрос о
# статусе, а уточнение с новым требованием. Наличие любого из них в тексте
# отменяет детект статуса (сообщение остаётся уточнением, как раньше).
_ACTION_RE = re.compile(
    r"\b(?:поменя(?:й|йте|ть)|измени(?:те|ть)?|добав(?:ь|ьте|ить)|"
    r"убер(?:и|ите)|удал(?:и|ите|ить)|сдела(?:й|йте|ть)|исправ(?:ь|ьте|ить)|"
    r"передела(?:й|йте|ть)|перепи(?:ши|шите|сать)|провер(?:ь|ьте|ить)|"
    r"перенеси(?:те)?|перенести|отмени(?:те|ть)?|верни(?:те)?|вернуть|"
    r"постав(?:ь|ьте|ить)|созда(?:й|йте|ть)|напиши(?:те)?|написать|"
    r"запусти(?:те|ть)?|останови(?:те|ть)?|закрой(?:те)?|закрыть|"
    r"прикрепи(?:те|ть)?|оформи(?:те|ть)?|подготов(?:ь|ьте|ить)|"
    r"посчита(?:й|йте|ть)|найди(?:те)?|найти|продолж(?:и|ите|ить)|"
    r"отправ(?:ь|ьте|ить|ляй|ляйте|лять)|(?:о)?публику(?:й|йте)|"
    r"(?:о)?публиковать|сохрани(?:те|ть)?|"
    r"перезапусти(?:те|ть)?|перезапуска(?:й|йте|ть)|начни(?:те)?|начать|"
    r"меня(?:й|йте|ть)|изменя(?:й|йте|ть)|добавля(?:й|йте|ть)|"
    r"удаля(?:й|йте|ть)|отменя(?:й|йте|ть)|трога(?:й|йте|ть)|выполня(?:й|йте|ть)|"
    r"без|только|кроме|вместо|не\s+(?:надо|нужно|забудь(?:те)?|делай(?:те)?))\b",
    re.I,
)


def detect_kind(text: str):
    """Консервативный авто-детект типа по тексту. Возвращает только
    'status' или 'cancel'; не уверены — None (вызывающий код считает
    сообщение уточнением, прежнее поведение)."""
    t = (text or "").strip()
    if not t:
        return None
    if _CANCEL_RE.fullmatch(t) or _STOP_RE.fullmatch(t):
        return "cancel"
    if (len(t) <= _MAX_STATUS_LEN and _STATUS_RE.match(t)
            and not _ACTION_RE.search(t)):
        return "status"
    return None


def tagged(text: str, kind: str) -> str:
    """Текст заметки с маркером типа (clarify — без маркера, как раньше)."""
    m = MARKER.get(kind)
    if m and kind != "clarify":
        return m + " " + text
    return text


def content(note: str) -> str:
    """Текст заметки без времени, служебного маркера и отметки редактирования."""
    text = re.sub(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:\s*", "", note).strip()
    text = re.sub(r"\s+\(изменено \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\)$", "", text)
    for marker in MARKER.values():
        if text.startswith(marker + " ") or text == marker:
            return text[len(marker):].strip()
    return text


def stored_kind(note: str) -> str | None:
    text = re.sub(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:\s*", "", note).strip()
    return next((kind for kind, marker in MARKER.items()
                 if text == marker or text.startswith(marker + " ")), None)


def is_owner_note(note: str) -> bool:
    """Явные агентские и системные отчёты не являются словами владельца.
    Заметка-реестр (тег [registry:…] в любом месте — у живых реестров маркер
    в конце текста) — системная публикация: без этой проверки реестр
    дежурства, опубликованный без маркера [агент], считался уточнением
    владельца, целиком копировался в intent.requirements и ломал файл
    задачи (T3718: незакрытый fence из текста реестра делал заметки
    непарсимыми — вкладка реестра исчезала)."""
    head = re.sub(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:\s*", "", str(note)).strip()
    if head.startswith(("[агент]", "[registry:", "[rework]")):
        return False
    return "[registry:" not in head


def validate_intent(value: object) -> dict:
    if not isinstance(value, dict):
        raise ValueError("intent должен быть словарём")
    allowed = {"mode", "goal", "scope", "requirements", "constraints", "changes"}
    out = {k: copy.deepcopy(v) for k, v in value.items() if k in allowed}
    if "mode" in out and out["mode"] not in ("answer", "research", "plan", "execute", "wait"):
        raise ValueError("неизвестный режим intent.mode")
    for key in ("goal", "scope"):
        if key in out and (not isinstance(out[key], str) or not out[key].strip()):
            raise ValueError("intent.%s должен быть непустой строкой" % key)
    for key in ("requirements", "constraints", "changes"):
        if key in out and (not isinstance(out[key], list)
                           or any(not isinstance(v, str) or not v.strip() for v in out[key])):
            raise ValueError("intent.%s должен быть списком непустых строк" % key)
    return out


def _strings(value: object) -> list[str]:
    if isinstance(value, str):
        return [value] if value.strip() else []
    return [v for v in value if isinstance(v, str) and v.strip()] \
        if isinstance(value, list) else []


def owner_updates(task: dict) -> list[dict]:
    """Действующие уточнения владельца без статусов, обсуждений и отчётов."""
    updates = []
    for index, note in enumerate(task.get("notes") or []):
        if not isinstance(note, str):
            continue
        if not is_owner_note(note):
            continue
        kind = stored_kind(note) or "clarify"
        if kind not in ("clarify", "scope", "decision"):
            continue
        stamp = re.match(r"^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}):", note)
        edited = re.search(r"\(изменено (\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})\)$", note)
        text = content(note)
        if not text:
            continue
        updates.append({"index": index, "kind": kind, "text": text,
                        "at": edited.group(1) if edited else stamp.group(1) if stamp else ""})
    return updates


def updates_version(updates: list[dict]) -> str:
    """Версия поручений не меняется от сдвига индексов при правках отчётов."""
    snapshot = [(row["kind"], row["text"], row["at"]) for row in updates]
    return hashlib.sha256(json.dumps(snapshot, ensure_ascii=False).encode()).hexdigest()


def amend_plan(items: list, previous: str, text: str, kind: str) -> list | None:
    """Заменяет связанный с правкой пункт, не сбрасывая независимые шаги."""
    old_text = tagged(content(previous), stored_kind(previous) or "clarify")
    old_items = {prefix + old_text[:120] for prefix in
                 ("Уточнение владельца: ", "Уточнение владельца (изменено): ")}
    old_requirement = "Требование: «Уточнение владельца: " + content(previous) + "»"
    changed = False
    out = copy.deepcopy(items or [])

    def replace(nodes):
        nonlocal changed
        kept = []
        for node in nodes:
            title = str(node.get("text") or "")
            if title in old_items:
                changed = True
                if kind not in ("clarify", "scope", "decision"):
                    continue
                node["text"] = "Уточнение владельца (изменено): " + tagged(text, kind)[:120]
                node["done"] = False
            if title.startswith(old_requirement):
                changed = True
                continue
            node["children"] = replace(node.get("children") or [])
            kept.append(node)
        return kept

    out = replace(out)
    return out if changed else None


# Капы intent-карточки (T3469, 09.12): amend_intent копирует ВСЕ уточнения
# владельца в requirements/changes при каждом сообщении — без капы карточка
# растёт неограниченно (T3174: intent = 2 МБ, файл 7.9 МБ, парсится при
# каждом обращении). Полная история остаётся в notes/журнале; в intent —
# компактная карточка: последние N записей, каждая не длиннее лимита.
INTENT_MAX_ENTRIES = 50
_INTENT_MAX_LEN = 2000


def _cap_intent_strings(items: list[str], *, max_entries: int = INTENT_MAX_ENTRIES,
                        max_len: int = _INTENT_MAX_LEN) -> list[str]:
    """Последние max_entries строк, каждая — однострочная и не длиннее
    max_len (маркер «…»). Переносы схлопываются (T3718): многострочное
    уточнение владельца в requirements при рендере плана ломает структуру
    файла задачи (незакрытый fence из текста реестра делает заметки
    непарсимыми — вкладка реестра исчезает). Полный текст остаётся в notes.
    Не-строковые элементы (словари/числа из PATCH intent) сериализуются
    в одну строку — 14.12 четыре 500 на PATCH из-за dict в списке."""
    kept = []
    for s in items:
        if not isinstance(s, str):
            s = json.dumps(s, ensure_ascii=False)
        kept.append(re.sub(r"\s+", " ", s).strip())
    kept = [s if len(s) <= max_len else s[:max_len] + "…" for s in kept]
    return [s for s in kept if s][-max_entries:]


def amend_intent(task: dict, text: str, kind: str, *, at: str,
                 previous: str | None = None, explicit: dict | None = None) -> dict | None:
    """Уточнение обновляет карточку, сохраняя исходные ограничения и источник."""
    current = copy.deepcopy(task.get("intent") or {})
    if not isinstance(current, dict):
        current = {}
    requirement_prefix = "Уточнение владельца: "
    change_prefix = "Сообщение владельца ("
    previous_requirement = requirement_prefix + content(previous) if previous is not None else None
    has_previous = previous_requirement in _strings(current.get("requirements"))
    if kind not in ("clarify", "scope", "decision") and not has_previous:
        return None
    if not current:
        goal = re.split(r"\n## (?:План|Уточнения|Журнал)(?:\n|$)",
                        str(task.get("text") or task.get("title") or ""), maxsplit=1)[0].strip()
        if goal:
            current["goal"] = goal
    constraints = _strings(current.get("constraints"))
    existing_changes = _strings(current.get("changes"))
    if explicit:
        current.update(copy.deepcopy(explicit))
        constraints.extend(c for c in _strings(explicit.get("constraints")) if c not in constraints)
        current["changes"] = existing_changes + [c for c in _strings(explicit.get("changes"))
                                                 if c not in existing_changes]
    requirements = [r for r in _strings(current.get("requirements"))
                    if not r.startswith(requirement_prefix)]
    changes = [c for c in _strings(current.get("changes")) if not c.startswith(change_prefix)]
    for update in owner_updates(task):
        requirement = requirement_prefix + update["text"]
        if requirement not in requirements:
            requirements.append(requirement)
        changes.append(f"{change_prefix}{update['at'] or at}, {update['kind']}): {update['text']}")
    current["requirements"] = _cap_intent_strings(requirements)
    current["changes"] = _cap_intent_strings(changes)
    if constraints or "constraints" in current:
        current["constraints"] = constraints
    return current
