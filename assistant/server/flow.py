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

MAX_STAGES = 8      # потолок числа этапов флоу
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
        "2 до 8, каждый этап — самостоятельная задача "
        "для одного агента: в text включи всё необходимое (входные данные, "
        "что сделать, что вернуть), этап не должен требовать знания текста "
        "других этапов. Верни ТОЛЬКО JSON вида " + spec + " без пояснений."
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


def analyze_prompt(text: str) -> dict | None:
    """Промт -> флоу {summary, nodes: [{name, text, deps}]}.

    Возвращает None, если советник недоступен или граф не прошёл
    валидацию workflow (имена, deps, циклы) — вызывающий делает фолбэк.
    """
    try:
        resp = llm.chat_with_fallback("", [
            dict(role="system", content=_system_prompt()),
            dict(role="user", content=(text or "")[:8000]),
        ], role="adviser", temperature=config.LLM_TEMPERATURE_ADVISER)
    except Exception:
        return None
    data = _extract_json(resp.text or "")
    if not data:
        return None
    nodes = data.get("nodes")
    if not isinstance(nodes, list) or len(nodes) < MIN_STAGES:
        return None
    nodes = nodes[:MAX_STAGES]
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
    defn = {"nodes": nodes}
    if workflow.validate_workflow(defn):
        return None
    return {"summary": str(data.get("summary") or "").strip(), "nodes": nodes}


def begin_parallelize(task_id: str) -> None:
    """Синхронно при создании задачи: родитель уходит из очереди на время
    планирования (иначе агент успеет взять «нераспараллеленную» задачу)."""
    store.update_task(task_id, status="in_progress", assignee=PLANNER)
    store.append_log(task_id, "🧮 Распараллеливание: анализирую промт и "
                              "составляю флоу этапов…")


def _fallback_parallel(task: dict) -> list[str] | None:
    """Без LLM: текстовое разбиение на параллельные части."""
    parts = plan.decompose_text(task.get("text") or "")
    if len(parts) < 2:
        return None
    return plan.create_subtasks(task, parts)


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
_AGG_RE = re.compile(
    r"сравн|свед|обобщ|суммир|итог\w|общ(?:ую|ий|ая|его|ей)|сводн|вывод\w|"
    r"свод\w|объедин", re.IGNORECASE)
_BULLET_RE = re.compile(r"^\s*(?:[-*•]|\d+[.)])\s+")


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
    """Маркированный/нумерованный список -> этап на пункт (параллельно)."""
    lines = (text or "").splitlines()
    idx = [i for i, ln in enumerate(lines) if _BULLET_RE.match(ln)]
    if len(idx) < MIN_STAGES:
        return None
    items = [re.sub(r"^\s*(?:[-*•]|\d+[.)])\s+", "", lines[i]).strip()
             for i in idx]
    if any(not i or len(i) > 200 for i in items) or len(items) > MAX_STAGES:
        return None
    head = "\n".join(lines[:idx[0]]).strip()
    tail = "\n".join(ln for ln in lines[idx[-1] + 1:]
                     if not _BULLET_RE.match(ln)).strip()
    nodes = [{"name": _norm_name(it, i), "deps": [], "type": "agent",
              "text": ((head + "\n" if head else "") + it).strip()}
             for i, it in enumerate(items, 1)]
    names = [n["name"] for n in nodes]
    agg = _agg_sentences(tail or head)
    if agg:
        nodes.append({"name": "итог-обобщение",
                      "text": agg + " (по результатам предыдущих этапов)",
                      "deps": list(names), "type": "agent"})
    return {"summary": "Разбивка по списку из %d пунктов (без LLM)"
            % len(items), "nodes": nodes}


def _fallback_flow(task: dict) -> dict | None:
    """Фолбэк без LLM: настоящий флоу по явному перечислению/списку."""
    text = task.get("text") or ""
    for splitter in (_split_bullets, _split_enumeration):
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
    if not defn:
        # фолбэк 1: явное перечисление/список -> настоящий флоу с deps
        fdefn = _fallback_flow(task)
        if fdefn:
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
    if not defn:
        # фолбэк 2: разбиение по абзацам (план не строится — части без deps)
        ids = _fallback_parallel(task) or []
        source = "paragraph"
    if not ids:
        # распараллелить не удалось — возвращаем в очередь одиночкой
        store.update_task(task_id, status="open", assignee="")
        store.append_log(task_id,
                         "⚠ Распараллеливание не удалось: советник не "
                         "доступен, в тексте нет явного перечисления/"
                         "списка и текст слишком короткий для разбивки "
                         "по абзацам — задача остаётся одиночной")
        return {"ok": False, "reason": "no_llm_and_no_split"}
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
    # а агрегатор сам поставит done/blocked, когда этапы завершатся)
    store.update_task(task_id, status="open", assignee="")
    return {"ok": True, "stages": ids}


def run_in_background(task_id: str) -> None:
    """Фоновый запуск parallelize_task (из create_task)."""
    threading.Thread(target=parallelize_task, args=(task_id,),
                     daemon=True).start()
