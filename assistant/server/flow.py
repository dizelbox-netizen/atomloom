"""«Распараллелить» (T479): большая задача -> план -> флоу этапов.

По галке «Распараллелить» при создании задачи промт анализируется
моделью-советником: составляется план, на основе плана — флоу
(граф этапов как workflow.json у навыков: последовательные цепочки через
deps, независимые этапы идут параллельно), и создаются задачи-этапы
(workflow.create_stages). Дальше работает штатный механизм: очередь выдаёт
готовые этапы агентам, завершения собираются в родителя (plan.aggregate).

Фолбэк: если советник недоступен или вернул невалидный граф — текстовое
разбиение plan.decompose_text (параллельные части, без зависимостей).
Если и оно не удалось (короткий текст) — задача возвращается в очередь
как одиночная, в логе честная причина.
"""
from __future__ import annotations

import json
import re
import threading

from server import config, llm, plan, store, workflow

MAX_STAGES = 16     # потолок числа этапов флоу (T508: большое ТЗ —
                    # ~12+ подзадач по пунктам, потолок поднят с 8)
MIN_STAGES = 2      # меньше — распараллеливать нечего
PLANNER = "flow-planner"  # имя «исполнителя», держащего родителя при планировании


def _system_prompt() -> str:
    L, R = chr(123), chr(125)
    spec = (
        L + '"summary": "краткий план в 1-2 предложениях", '
        + '"nodes": [' + L + '"name": "короткое-имя-этапа", '
        + '"text": "самодостаточная постановка этапа (весь нужный '
        + 'контекст внутри)", "deps": []}]' + R
    )
    return (
        "Ты планируешь выполнение большой задачи мультиагентным ассистентом. "
        "Разбей её на этапы и построй флоу: независимые этапы выполняются "
        "ПАРАЛЛЕЛЬНО (не указывай между ними deps), зависящие от результатов "
        "других — ПОСЛЕДОВАТЕЛЬНО (deps: список имён этапов). Этапов от "
        "2 до %d; большой документ с пунктами работ разбивай так, чтобы "
        "КАЖДЫЙ пункт попал в свой этап (для большого ТЗ это обычно 10-16 "
        "этапов), а не в 3-5 укрупнённых. Каждый этап — самостоятельная "
        "задача для одного агента: в text включи всё необходимое (входные "
        "данные, что сделать, что вернуть), этап не должен требовать знания "
        "текста других этапов, и приведи ДЕТАЛЬНЫЙ ПЛАН выполнения — "
        "нумерованные шаги (по ним у подзадачи появится чек-лист). "
        "Совокупность этапов должна покрыть ВСЕ обязательные требования "
        "постановки: в text каждого этапа перечисли, какие требования он "
        "закрывает. Обязательные ограничения постановки (запреты и границы — "
        "«не коммитить», «не изменять исходники» и т.п.) перенеси ДОСЛОВНО "
        "в text каждого затрагиваемого этапа — при передаче исполнителям "
        "они не должны потеряться. Длинная постановка приходит разделами "
        "с пометкой раздел i/N: требования собирай со ВСЕХ разделов, "
        "до последнего. "
        "Верни ТОЛЬКО JSON вида " % MAX_STAGES + spec + " без пояснений."
    )


def _extract_json(text: str) -> dict | None:
    """JSON из ответа модели (блок ```json или первое {…})."""
    raw = (text or "").strip()
    if raw.startswith("```"):
        raw = raw.strip("`")
        if raw.startswith("json"):
            raw = raw[4:]
    try:
        start = raw.find("{")
        end = raw.rfind("}")
        if start >= 0 and end > start:
            data = json.loads(raw[start:end + 1])
            return data if isinstance(data, dict) else None
    except ValueError:
        return None
    return None


def _norm_name(name: str, idx: int) -> str:
    name = re.sub(r"\s+", "-", str(name or "").strip())[:60].strip("-")
    return name or f"этап-{idx}"


# --- Playbook «большая задача за один проход» (T618) -------------------------
# Меры 0/2/3/5 из state/knowledge/big-task-one-pass-playbook.md (v2, кейс
# T569→T602): идейная фаза (штурм вариантов) ДО работы, этап 0 «Верификационная
# стратегия», финальный адверсариальный QA-этап, секция «Готово, когда» с
# проверяемым критерием в каждом этапе. Применяется механически ко ВСЕМ графам
# распараллеливания — модель может забыть, код не забывает.

STORM_STAGE = "штурм-вариантов"
VERIFY_STAGE = "верификационная-стратегия"
QA_STAGE = "qa-контроль"
_PLAYBOOK_STAGES = (STORM_STAGE, VERIFY_STAGE, QA_STAGE)
# потолок рабочих групп фолбэка: +3 playbook-этапа и +1 итог-обобщение
_FALLBACK_MAX_GROUPS = MAX_STAGES - len(_PLAYBOOK_STAGES) - 1

STORM_TEXT = (
    "Штурм вариантов (идейная фаза, мера 0 playbook «большая задача за один "
    "проход»). ДО создания/запуска рабочих этапов расширь поле зрения "
    "владельца по родительской задаче и оформи результат clarify-блоком "
    "(радиокнопки/чекбоксы) в чате ЭТОЙ задачи:\n"
    "1. Альтернативы реализации: 2-4 способа решить задачу (архитектура, "
    "стек, готовое vs своё) с trade-offs: цена, риски, что даёт каждый.\n"
    "2. Неявные возможности функциональности («а может быть…»): интеграции, "
    "интерфейсы, кэширование/ускорение — что владелец, скорее всего, "
    "захочет, но не назвал.\n"
    "3. Обход платформенных ограничений: известные лимиты целевой среды и "
    "варианты их обхода.\n"
    "Правило: штурм — ОДИН проход предложений, не бесконечные вопросы. "
    "Если владелец молчит — предложи варианты в отчёте и выбери "
    "консервативный вариант по умолчанию, пометив решение в плане. "
    "Подтверждённое владельцем уйдёт в критерии приёмки рабочих этапов, "
    "отклонённое — в не-цели.\n\n"
    "Готово, когда: clarify-блок с вариантами опубликован в чате задачи "
    "(или в отчёте зафиксирован консервативный выбор по умолчанию с "
    "обоснованием)."
)
VERIFY_TEXT = (
    "Верификационная стратегия (этап 0 playbook). Составь для родительской "
    "задачи план проверки: каждому критерию приёмки — способ проверки в "
    "доступной среде (тест, скрипт, ручная проверка). Непроверяемое в "
    "песочнице (другая ОС, устройства, внешние сервисы) — подготовь "
    "smoke-скрипт и чек-лист проверки владельцем, готовые к моменту "
    "сведения этапов.\n\n"
    "Готово, когда: для каждого критерия приёмки указан способ проверки; "
    "для непроверяемого в песочнице подготовлен smoke-скрипт и чек-лист "
    "владельца (пути указаны в отчёте)."
)
QA_TEXT = (
    "Финальный QA-контроль (адверсариальный, playbook). Ты — независимый "
    "контролёр: не доверяя отчётам исполнителей, прогони сценарии "
    "проверки по верификационной стратегии и чек-листам, сверй результаты "
    "этапов с постановкой родительской задачи. Ищи расхождения, "
    "невыполненные требования, непроверенные зоны. Баги — перечисли "
    "конкретно (что, где, как воспроизвести); их исправление вернётся в "
    "этапы через уточнение владельца.\n\n"
    "Готово, когда: по каждому сценарию проверки указан исход "
    "(пройден/провален/непроверяемо), расхождения перечислены конкретно."
)


def ensure_ready_when(text: str) -> str:
    """Мера 5: секция «Готово, когда» с проверяемым критерием обязательна.
    Отсутствует — дописываем шаблон-заглушку: агент этапа обязан заменить её
    конкретным критерием (текст этапа виден в карточке подзадачи)."""
    text = (text or "").rstrip()
    if re.search(r"готово\s*,?\s*когда", text, re.IGNORECASE):
        return text
    return (text + "\n\nГотово, когда: <заполнить исполнителем — "
            "проверяемый критерий готовности этапа>").strip()


def _apply_playbook(defn: dict) -> dict:
    """Меры 0/2/3: доводит граф до playbook-структуры.

    Штурм (без deps) → верификационная стратегия (после штурма) → рабочие
    этапы (каждый зависит от стратегии) → финальный QA (после всех рабочих).
    Существующие этапы с этими именами нормализуются, а не дублируются;
    тексты рабочих этапов получают секцию «Готово, когда» (мера 5).
    """
    nodes = [dict(n) for n in (defn.get("nodes") or []) if isinstance(n, dict)]
    is_pb = lambda n: str(n.get("name") or "").strip() in _PLAYBOOK_STAGES
    work = [n for n in nodes if not is_pb(n)]
    wnames = [str(n.get("name") or "").strip() for n in work]
    storm = next((n for n in nodes
                  if str(n.get("name") or "").strip() == STORM_STAGE), None)
    if storm is None:
        storm = {"name": STORM_STAGE, "type": "agent"}
    storm["text"] = ensure_ready_when(
        str(storm.get("text") or "").strip() or STORM_TEXT)
    storm["deps"] = []
    verify = next((n for n in nodes
                   if str(n.get("name") or "").strip() == VERIFY_STAGE), None)
    if verify is None:
        verify = {"name": VERIFY_STAGE, "type": "agent"}
    verify["text"] = ensure_ready_when(
        str(verify.get("text") or "").strip() or VERIFY_TEXT)
    verify["deps"] = [STORM_STAGE]
    qa = next((n for n in nodes
               if str(n.get("name") or "").strip() == QA_STAGE), None)
    if qa is None:
        qa = {"name": QA_STAGE, "type": "agent"}
    qa["text"] = ensure_ready_when(str(qa.get("text") or "").strip() or QA_TEXT)
    qa["deps"] = list(wnames)  # финальный контроль — после всех рабочих
    for n in work:
        deps = [d for d in (n.get("deps") or [])
                if str(d).strip() not in _PLAYBOOK_STAGES]
        n["deps"] = [VERIFY_STAGE] + [str(d).strip() for d in deps if str(d).strip()]
        n["text"] = ensure_ready_when(str(n.get("text") or ""))
    return {"summary": str(defn.get("summary") or ""),
            "nodes": [storm, verify] + work + [qa]}


PROMPT_CHUNK = 8000  # потолок одного раздела постановки для советника

# пометка раздела собирается через chr(): квадратные скобки с %d внутри
# режутся песочницей записывающего агента (прецедент chr(123) выше)
SECTION_FMT = chr(91) + "раздел %d/%d" + chr(93) + chr(10)


def _prompt_chunks(text: str) -> list[str]:
    """Длинная постановка — по разделам, без потери хвоста (assistant-001:
    прежняя жёсткая обрезка на 8000 знаках отрезала конец постановки вместе
    с требованиями и ограничениями). Режем только по границам
    разделов/абзацев (plan.decompose_text); одиночный абзац длиннее потолка
    идёт целиком — текст постановки не теряется никогда."""
    text = (text or "").strip()
    if not text:
        return []
    return plan.decompose_text(text, min_chars=PROMPT_CHUNK,
                               max_parts=64, part_max=PROMPT_CHUNK)


def analyze_prompt(text: str) -> dict | None:
    """Промт -> флоу {summary, nodes: [{name, text, deps}]}.

    Возвращает None, если советник недоступен или граф не прошёл
    валидацию workflow (имена, deps, циклы) — вызывающий делает фолбэк.

    T496 (уточнение владельца): если доступных советников в настройках нет
    ни одного (не настроены или выключены) — LLM не вызываем вовсе,
    советником будет сам ИИ-агент.
    assistant-001 (12.11): длинная постановка идёт разделами — хвост
    с требованиями и ограничениями не теряется.
    """
    if not config.enabled_llm_roles("adviser"):
        return None
    chunks = _prompt_chunks(text)
    if not chunks:
        return None
    msgs = [dict(role="system", content=_system_prompt())]
    for i, ch in enumerate(chunks, 1):
        head = "" if len(chunks) == 1 else SECTION_FMT % (i, len(chunks))
        msgs.append(dict(role="user", content=head + ch))
    try:
        resp = llm.chat_with_fallback(
            "", msgs, role="adviser",
            # assistant-008: характеристики постановки — роутеру (shadow)
            task=dict(text=text),
            temperature=config.LLM_TEMPERATURE_ADVISER)
    except Exception:
        return None
    data = _extract_json(resp.text or "")
    if not data:
        return None
    nodes = data.get("nodes")
    if not isinstance(nodes, list) or len(nodes) < MIN_STAGES:
        return None
    # T618: playbook добавляет 3 служебных этапа (штурм/стратегия/QA) —
    # рабочие этапы режем с запасом, чтобы граф не раздувался за потолок
    nodes = nodes[:MAX_STAGES - len(_PLAYBOOK_STAGES)]
    names: set[str] = set()
    for i, n in enumerate(nodes, 1):
        if not isinstance(n, dict):
            return None
        if not str(n.get("text") or "").strip():
            return None
        name = _norm_name(n.get("name"), i)
        if name in names:
            return None
        names.add(name)
        n["name"] = name
        deps = n.get("deps")
        if not isinstance(deps, list):
            n["deps"] = []
        else:
            n["deps"] = [_norm_name(d, 0) for d in deps if str(d).strip()]
        # этап из запроса — агенту (LLM не создаёт tool/gate/approval)
        n["type"] = "agent"
    defn = _apply_playbook({"nodes": nodes})
    if workflow.validate_workflow(defn):
        return None
    return {"summary": str(data.get("summary") or "").strip(), "nodes": defn["nodes"]}


def begin_parallelize(task_id: str) -> None:
    """Синхронно при создании задачи: родитель уходит из очереди на время
    планирования (иначе агент успеет взять «нераспараллеленную» задачу)."""
    store.update_task(task_id, status="in_progress", assignee=PLANNER)
    store.append_log(task_id, "🧮 Распараллеливание: анализирую промт и "
                              "составляю флоу этапов…")


# --- Фолбэк без LLM: разбиение по явному перечислению (уточнение T479) -------
# Кейс T480: советник не настроен, текст — один абзац с перечислением
# «в городах: Москва, Киров, Адлер» — decompose_text (режет по абзацам) такое
# не берёт. Явное перечисление = готовый флоу: этап на элемент параллельно,
# финальный этап-обобщение со deps на все (если в тексте есть «сравнить/
# составить общую таблицу» и т.п.).

# существительное, вводящее перечисление (белый список — иначе
# «например: …» давал бы ложные срабатывания)
_ENUM_LEAD = (
    r"(?:городах?|стран\w*|регион\w*|сервер\w*|хост\w*|узл\w*|инстанс\w*|"
    r"кластер\w*|шард\w*|файл\w*|каталог\w*|папк\w*|репозитори\w*|ветк\w*|"
    r"сервис\w*|систем\w*|проект\w*|окружени\w*|сред\w*|команд\w*|пул\w*|"
    r"канал\w*|тем\w*|групп\w*|очеред\w*|директор\w*|пользовател\w*)"
)
_ENUM_RE = re.compile(
    r"(?<![\wа-яё])((?:в |для )?" + _ENUM_LEAD + r")\s*:\s*([^.:!?\n]{1,300}?)"
    r"(?=[.!?;\n]|$)", re.IGNORECASE)
_ENUM_ITEM_MAX = 40      # элемент перечисления — короткое слово/имя
_BULLET_ITEM_MAX = 400   # пункт списка — уже самодостаточный текст этапа
_BULLET_MAX_ITEMS = 400  # защита от «списка» на весь документ (500+ строк)
_HEAD_MAX_SECTIONS = 200 # секций заголовков не больше — иначе это не
                         # документ, а шумовая разметка; >MAX_STAGES секции
                         # группируются в этапы
_AGG_RE = re.compile(
    r"сравн|свед|обобщ|суммир|итог\w|общ(?:ую|ий|ая|его|ей)|сводн|вывод\w|"
    r"свод\w|объедин", re.IGNORECASE)
_BULLET_RE = re.compile(r"^\s*(?:[-*•]|\d+[.)])\s+")
_HEADING_RE = re.compile(r"#{1,4}\s+\S")


def _grouped(items: list, max_groups: int = MAX_STAGES) -> list[list]:
    """Список -> группы: не более max_groups, порядок сохранён.

    2..max_groups элементов — этап на каждый; больше — равные
    последовательные группы (кейс T498: список из ~100 пунктов не должен
    валить весь фолбэк, этап = несколько соседних пунктов)."""
    if len(items) <= max_groups:
        return [[i] for i in items]
    per = -(-len(items) // max_groups)
    return [items[i:i + per] for i in range(0, len(items), per)]


def _dedup(names: list[str], name: str) -> str:
    """Уникальное имя этапа (validate_workflow отклоняет повторы)."""
    base, k = name, 2
    while name in names:
        name = f"{base}-{k}"
        k += 1
    names.append(name)
    return name


def _agg_sentences(text: str) -> str:
    """Предложения-обобщения (там, где текст просит общий итог)."""
    return " ".join(s.strip() for s in re.split(r"(?<=[.!?])\s+", text)
                    if s.strip() and _AGG_RE.search(s))


def _nodes_from_enum(head: str, items: list[str], rest: str) -> dict | None:
    """Флоу из перечисления: этап на элемент (параллельно) + итог со deps."""
    if not (MIN_STAGES <= len(items) <= MAX_STAGES):
        return None
    if any(not i or len(i) > _ENUM_ITEM_MAX for i in items):
        return None
    # тело этапа — rest без предложений-обобщений (они уйдут в итоговый этап)
    body = " ".join(s.strip() for s in re.split(r"(?<=[.!?])\s+", rest)
                    if s.strip() and not _AGG_RE.search(s))
    nodes = []
    names = []
    for i, item in enumerate(items, 1):
        stage_text = ((body.rstrip(". ") + " ") if body.strip(". ") else "") + head + ": " + item
        nodes.append({"name": _norm_name(item, i), "text": stage_text,
                      "deps": [], "type": "agent"})
        names.append(_norm_name(item, i))
    agg = _agg_sentences(rest or head)
    if agg and len(nodes) < MAX_STAGES:
        nodes.append({"name": "итог-обобщение",
                      "text": agg + " (по результатам предыдущих этапов)",
                      "deps": list(names), "type": "agent"})
    return {"summary": "Разбивка по перечислению «%s: …» (без LLM)" % head,
            "nodes": nodes}


def _split_enumeration(text: str) -> dict | None:
    """«в городах: A, B и C» -> флоу из этапов-элементов (+ итог)."""
    m = _ENUM_RE.search(text or "")
    if not m:
        return None
    items = [p.strip(" -•") for p in re.split(r",|\s+и\s+", m.group(2))
             if p.strip(" -•")]
    if not (MIN_STAGES <= len(items) <= MAX_STAGES):
        return None
    if any(len(i) > _ENUM_ITEM_MAX for i in items):
        return None
    head = m.group(1)
    rest = ((text[:m.start()] or "") + " " + (text[m.end():] or ""))
    rest = re.sub(r"\s+", " ", rest).replace(" .", ".").strip()
    return _nodes_from_enum(head, items, rest)


def _split_bullets(text: str) -> dict | None:
    """Маркированный/нумерованный список -> этап на пункт (параллельно).

    Пунктов больше MAX_STAGES — соседние пункты группируются в этап
    (кейс T498: список из ~100 пунктов раньше валил весь фолбэк)."""
    lines = (text or "").splitlines()
    idx = [i for i, ln in enumerate(lines) if _BULLET_RE.match(ln)]
    if len(idx) < MIN_STAGES:
        return None
    items = [re.sub(r"^\s*(?:[-*•]|\d+[.)])\s+", "", lines[i]).strip()
             for i in idx]
    if any(not i or len(i) > _BULLET_ITEM_MAX for i in items):
        return None
    if len(items) > _BULLET_MAX_ITEMS:
        return None
    head = "\n".join(lines[:idx[0]]).strip()
    tail = "\n".join(ln for ln in lines[idx[-1] + 1:]
                     if not _BULLET_RE.match(ln)).strip()
    nodes: list[dict] = []
    names: list[str] = []
    for gi, grp in enumerate(_grouped(items, _FALLBACK_MAX_GROUPS), 1):
        if len(grp) == 1:
            label, gtext = grp[0], grp[0]
        else:
            label = grp[0] + " и ещё %d" % (len(grp) - 1)
            gtext = "\n".join("- " + it for it in grp)
        name = _dedup(names, _norm_name(label, gi))
        nodes.append({"name": name, "deps": [], "type": "agent",
                      "text": ((head + "\n" if head else "") + gtext).strip()})
    agg = _agg_sentences(tail or head)
    if agg:
        nodes.append({"name": "итог-обобщение",
                      "text": agg + " (по результатам предыдущих этапов)",
                      "deps": list(names), "type": "agent"})
    return {"summary": "Разбивка по списку из %d пунктов (без LLM)"
            % len(items), "nodes": nodes}


def _split_headings(text: str) -> dict | None:
    """Markdown-заголовки -> этап на секцию (кейс T498: большой структурированный
    документ без явного перечисления, но с секциями «### N. …»).

    Секций больше MAX_STAGES — соседние секции группируются в этап; заголовки
    валидны, только если секций не больше _HEAD_MAX_SECTIONS (иначе это не
    документ, а шумовая разметка)."""
    lines = (text or "").splitlines()
    hidx = [i for i, ln in enumerate(lines) if _HEADING_RE.match(ln)]
    if len(hidx) < MIN_STAGES or len(hidx) > _HEAD_MAX_SECTIONS:
        return None
    sections: list[tuple[str, str]] = []
    for j, i in enumerate(hidx):
        end = hidx[j + 1] if j + 1 < len(hidx) else len(lines)
        title = lines[i].lstrip("#").strip()
        body = "\n".join(lines[i + 1:end]).strip()
        if not title:
            return None
        sections.append((title, body))
    head = "\n".join(lines[:hidx[0]]).strip()
    nodes: list[dict] = []
    names: list[str] = []
    for gi, grp in enumerate(_grouped(sections, _FALLBACK_MAX_GROUPS), 1):
        label = " + ".join(t for t, _ in grp)[:60]
        gtext = "\n\n".join(
            (("## " + t) if len(grp) > 1 else t) + (("\n" + b) if b else "")
            for t, b in grp)
        # T508: преамбула документа (head) — только в ПЕРВЫЙ этап: в каждом
        # этапе она вытесняла суть задания с первых строк текста
        if head and gi == 1:
            gtext = head + "\n\n" + gtext
        name = _dedup(names, _norm_name(label, gi))
        nodes.append({"name": name, "deps": [], "type": "agent",
                      "text": gtext})
    return {"summary": "Разбивка по %d секциям заголовков (без LLM)"
            % len(sections), "nodes": nodes}


def _scattered_bullets(text: str) -> bool:
    """Маркированные списки встречаются >=3 отдельными блоками по документу
    (между ними — обычный текст)."""
    blocks, in_block, gap = 0, False, 0
    for ln in (text or "").splitlines():
        if _BULLET_RE.match(ln):
            if not in_block:
                blocks += 1
                in_block = True
            gap = 0
        elif ln.strip():
            gap += 1
            if gap > 1:
                in_block = False
    return blocks >= 3


def _fallback_flow(task: dict, allow_headings: bool = True) -> dict | None:
    """Фолбэк без LLM: настоящий флоу по явному перечислению/списку/секциям.

    allow_headings=False (T499: советников нет, план составляет живой агент)
    выключает механическую нарезку по заголовкам: секции документа без
    смыслового анализа дают «фейковые» этапы (урок T496)."""
    text = task.get("text") or ""
    order = [_split_bullets, _split_enumeration]
    # Списки, рассыпанные по документу с заголовками (T498: 338 пунктов в
    # десятках секций), не дают самодостаточных этапов — контекст секции
    # теряется. Тогда сначала пробуем заголовки, списки — запасной вариант;
    # без заголовков (планирование у агента) остаются только перечисления.
    if _scattered_bullets(text) and _HEADING_RE.search(text):
        order = ([_split_enumeration, _split_headings, _split_bullets]
                 if allow_headings else [_split_enumeration])
    elif allow_headings:
        order.append(_split_headings)
    for splitter in order:
        defn = splitter(text)
        if defn and not workflow.validate_workflow(defn):
            return defn
    return None


def _plan_items(summary: str, nodes: list[dict], stage_ids: list[str]) -> list:
    items: list = []
    if summary:
        items.append({"text": summary, "done": True})
    for n, _sid in zip(nodes, stage_ids):
        deps = ", ".join(n.get("deps") or [])
        label = "Этап «%s»" % n["name"] + (" ← " + deps if deps else "")
        items.append({"text": label, "done": False,
                      "children": [{"text": (n.get("text") or "")[:200],
                                    "done": False}]})
    items.append({"text": "Проверка результата: этапы завершены, "
                          "результаты собраны в родителе", "done": False})
    return items


# --- T499: планирование живым агентом, когда советников нет ------------------
_PLANNER_TEXT = (
    "Планирование распараллеливания для родительской задачи %s.\n"
    "\n"
    "Советники LLM не настроены — по поручению владельца план и флоу в\n"
    "этом случае составляет сам ИИ-агент. Проанализируй текст родителя,\n"
    "разбей работу на этапы и создай их. Саму родительскую задачу НЕ решать.\n"
    "\n"
    "Порядок:\n"
    "1. Прочитай текст родителя: файл задачи найди командой\n"
    "   find state/tasks -name \"%s.md\"\n"
    "   (или GET http://127.0.0.1:8700/api/tasks/%s).\n"
    "2. Разбей работу на достаточное число самостоятельных этапов.\n"
    "   Большое ТЗ (10+ страниц, много пунктов) — это обычно 10-16\n"
    "   этапов (допустимо до 16): КАЖДЫЙ пункт ТЗ должен попасть в\n"
    "   какой-то этап, не своди всё к 3-5 укрупнённым. Текст этапа\n"
    "   самодостаточен (не «см. текст задачи»), имена этапов уникальны,\n"
    "   deps — имена предыдущих этапов; сводный итоговый этап (если\n"
    "   нужен) с deps на остальные. Текст этапа НАЧИНАЙ С СУТИ задания\n"
    "   (что конкретно сделать), служебные сведения (номер родителя,\n"
    "   рабочий каталог, ограничения) — ПОСЛЕ сути: первые строки текста\n"
    "   видны владельцу в карточке подзадачи, и по ним должно быть\n"
    "   понятно, чем занят этап (T508). ПОСЛЕ сути приведи ДЕТАЛЬНЫЙ\n"
    "   ПЛАН выполнения — нумерованные шаги (что сделать, где — файлы,\n"
    "   системы, команды; как проверить результат): шаги автоматически\n"
    "   станут чек-листом плана подзадачи.\n"
    "   Секция «Готово, когда» с ПРОВЕРЯЕМЫМ критерием ОБЯЗАТЕЛЬНА в\n"
    "   каждом этапе (последней секцией текста).\n"
    "2а. Playbook «большая задача за один проход» — граф ОБЯЗАН содержать:\n"
    "   - ПЕРВЫЙ этап «штурм-вариантов» (без deps): альтернативы\n"
    "     реализации, неявные функциональные возможности («а может\n"
    "     быть…»), обход платформенных ограничений; результат —\n"
    "     clarify-блок владельцу в чате этапа;\n"
    "   - ВТОРОЙ этап «верификационная-стратегия» (deps: [штурм-вариантов]):\n"
    "     каждому критерию приёмки — способ проверки; непроверяемое в\n"
    "     песочнице — smoke-скрипт + чек-лист владельца;\n"
    "   - все рабочие этапы с deps: [верификационная-стратегия] (+ свои\n"
    "     зависимости между собой);\n"
    "   - ФИНАЛЬНЫЙ этап «qa-контроль» (deps: все рабочие этапы):\n"
    "     независимый адверсариальный контролёр перед сведением — прогон\n"
    "     сценариев проверки, поиск расхождений и непроверенных зон.\n"
    "3. Создай этапы ОДНИМ вызовом API:\n"
    "   POST http://127.0.0.1:8700/api/tasks/%s/stages\n"
    "   JSON-тело: ключ stages — список объектов с полями name (уникальное\n"
    "   имя этапа), text (самодостаточное описание работы этапа), deps\n"
    "   (список имён предыдущих этапов; у первого этапа deps пустой).\n"
    "4. Проверь, что API вернул ids созданных этапов, и заверши свою\n"
    "   задачу release done, перечислив этапы в result.\n"
    "\n"
    "Если текст принципиально не декомпозируется на самостоятельные этапы —\n"
    "release blocked с конкретной причиной: родитель получит blocked, и\n"
    "владелец решит, что делать дальше.\n"
)


def _spawn_planner(task: dict) -> str | None:
    """T499: советников LLM нет — план и флоу составляет живой ИИ-агент
    (поручение владельца: «ИИ-агент сам должен решить, какой план и какое
    флоу сформировать»). Создаёт подзадачу-планирование (тег planning),
    связывает её с родителем; этапы подзадача создаёт через
    POST /api/tasks/<id>/stages — create_stages заменяет её графом этапов."""
    pid = str(task.get("id") or "")
    if not pid:
        return None
    try:
        t = store.create_task(
            text=_PLANNER_TEXT % (pid, pid, pid, pid),
            source=task.get("source") or "web",
            importance=task.get("importance") or "normal",
            tags=["subtask", "planning"],
            needs="bash",
            allow_duplicate=True,
        )
        store.update_task(t["id"], parent=pid, part_index=0, subtask=True,
                          trace_id=store.root_task_id(pid))
        # T618 (меры 0/2/3/4): планирование живым агентом тоже идёт по
        # playbook — требования ниже; бета-гейт ставится сразу
        store.update_task(pid, children=[t["id"]], beta_gate=True,
                          tags=list(task.get("tags") or [])
                          + ["parent", "workflow"])
        store.append_log(pid, "🤖 Советников нет — план составит ИИ-агент: "
                              "подзадача %s (этапы — через POST "
                              "/api/tasks/%s/stages)" % (t["id"], pid))
        return str(t["id"])
    except (OSError, ValueError, KeyError):
        return None


def parallelize_task(task_id: str) -> dict:
    """Полный проход: анализ -> флоу -> этапы. Вызывается фоном после
    создания задачи. Гарантированно завершает родителя либо этапами
    (children -> из очереди изъят сам), либо возвратом в open."""
    task = store.read_task(task_id)
    if not task:
        return {"ok": False, "reason": "task not found"}
    if task.get("children"):
        return {"ok": False, "reason": "уже есть подзадачи"}
    defn = analyze_prompt(task.get("text") or "")
    source = "llm" if defn else ""
    ids: list[str] = []
    if defn:
        try:
            ids = workflow.launch_stages(task_id, {"nodes": defn["nodes"]})
        except (KeyError, ValueError):
            defn, ids = None, []
    adviser_on = bool(config.enabled_llm_roles("adviser"))
    if not defn:
        # фолбэк 1: явное перечисление/список -> настоящий флоу с deps.
        # Без советников (T499) заголовки не режем механически: осмысленный
        # план из секций документа составит живой агент (см. ниже).
        fdefn = _fallback_flow(task, allow_headings=adviser_on)
        if fdefn:
            # T618: фолбэк-граф тоже доводится до playbook-структуры
            fdefn = _apply_playbook(fdefn)
            try:
                ids = workflow.launch_stages(task_id, fdefn)
                defn, source = fdefn, "enum"
                n_par = sum(1 for n in fdefn["nodes"] if not n.get("deps"))
                store.append_log(task_id,
                                 "🧩 Советник недоступен — текст разбит по "
                                 "явному перечислению: %d этапов (%d "
                                 "параллельно + итог с deps)"
                                 % (len(ids), n_par))
            except (KeyError, ValueError):
                ids = []
    if not ids and not adviser_on:
        # T499 (уточнение владельца 16:32): советников нет ни одного — план
        # и флоу составляет сам ИИ-агент. Создаём подзадачу-планирование:
        # агент анализирует текст родителя и создаёт этапы через
        # POST /api/tasks/<id>/stages. Родитель остаётся с детьми — очередь
        # его не выдаёт, итог соберёт агрегатор после завершения этапов.
        planner_id = _spawn_planner(task)
        if planner_id:
            store.update_task(task_id, status="open", assignee="")
            return dict(ok=True, planning=planner_id)
    if not ids:
        # распараллелить не удалось — возвращаем в очередь одиночкой.
        # Фолбэк «резать текст по абзацам» убран (T496): на большом вставленном
        # документе он создавал подзадачи-куски без смысла («фейковые задачи»).
        # Этот отказ достижим только при настроенном, но недоступном советнике:
        # без советников планирование уходит живому агенту (T499).
        store.update_task(task_id, status="open", assignee="")
        why = ("советник недоступен (проверьте модель на странице "
               "«Подключения»)")
        store.append_log(task_id,
                         "⚠ Распараллеливание не удалось: %s, а в тексте "
                         "нет явного перечисления или списка из 2-%d "
                         "пунктов, пригодных для разбиения — задача "
                         "остаётся одиночной" % (why, MAX_STAGES))
        return {"ok": False, "reason": "no_llm_and_no_split"}
    # T618 (мера 4): бета-гейт — распараллеленная задача после сведения
    # этапов становится beta (не done) и закрывается подтверждением владельца
    if ids:
        try:
            store.update_task(task_id, beta_gate=True)
        except (KeyError, OSError, ValueError):
            pass
    if source == "llm":
        store.append_log(task_id, "🧩 Флоу создан: %d этапов (%s)"
                         % (len(ids), ", ".join(
                             str(n.get("name") or "") for n in defn["nodes"])))
    if defn is not None:
        try:
            store.set_plan(task_id, _plan_items(defn.get("summary") or "",
                                                defn["nodes"], ids))
        except (KeyError, ValueError, OSError):
            pass
    # родитель снова в очереди статусов (у него дети — очередь его не выдаёт,
    # а агрегатор сам поставит beta/blocked, когда этапы завершатся)
    store.update_task(task_id, status="open", assignee="")
    return {"ok": True, "stages": ids}


def run_in_background(task_id: str) -> None:
    """Фоновый запуск parallelize_task (из create_task)."""
    threading.Thread(target=parallelize_task, args=(task_id,),
                     daemon=True).start()
