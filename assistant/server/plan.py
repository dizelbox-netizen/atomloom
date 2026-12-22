"""Разбиение больших задач на подзадачи и сборка результатов.

Большая задача (text > MIN_CHARS) при постановке разбивается на смысловые
части: каждая часть — дочерняя задача (tags + "subtask", parent/part_index),
ей назначается исполнитель по кругу из списка ролей exec (см. config.llm_roles).
По завершении ВСЕХ подзадач results собираются в родителя (aggregate): желательно
сводкой модели-советника, при его недоступности — конкатенацией частей.
"""
from __future__ import annotations

import re

from server import clarify, config, llm, store

MIN_CHARS = 1200   # ниже — задача решается целиком, без разбиения
MAX_PARTS = 4      # потолок числа подзадач
PART_MAX = 900     # целевая длина части, символов
ACTIVE_CHILD_STATUSES = ("open", "in_progress", "review", "scheduled")
CHILD_BLOCKER_HEADING = "Выполнение остановилось на подзадачах."


# --- Этап 04 (T516): классификация сложности вместо эвристики по длине ---
# Режимы выполнения. Критерии выбора — в коде ниже (признаки текста задачи),
# а не в длине поручения: задача на 100 символов может требовать недель
# работы, а длинное поручение — быть простым.
EXECUTION_MODES = (
    "fast_path",        # простое действие без планирования
    "single_agent",     # обычная задача одним исполнителем
    "plan_execute",     # несколько последовательных действий
    "multi_agent",      # разные роли / независимые исследования
    "parallel_compute",  # много независимых вычислений
    "human_guided",     # нужны решения/разрешения человека
)

MODE_LABELS = {
    "fast_path": "Fast Path",
    "single_agent": "Single Agent",
    "plan_execute": "Plan & Execute",
    "multi_agent": "Multi-Agent",
    "parallel_compute": "Parallel Compute",
    "human_guided": "Human-Guided",
}

# Признаки: маркеры в тексте задачи -> вес признака. Детерминированно и
# проверяемо тестами; лёгкая эвристика вместо LLM-классификатора (нет
# лишних вызовов моделей на каждую постановку).
_FEATURE_SIGNALS: dict[str, tuple[tuple[str, float], ...]] = {
    # требуемые инструменты/среды
    "tools": (
        (r"\b(деплой|deploy|рестарт|перезапуск|миграци|git\b|mr\b|pr\b|"
         r"конфиг|сертификат|dns|kafka|postgres|база данных|диск|мониторинг)",
         1.0),
    ),
    # необходимые знания (доменные области)
    "knowledge": (
        (r"\b(архитектур|shard|шард|шардинг|протокол|api-контракт|схем[аыы]|"
         r"документаци|confluence|itc|grafana|трейс|метрик)",
         0.8),
    ),
    # неопределённость (нужно исследование, результат заранее неизвестен)
    "uncertainty": (
        (r"\b(разобраться|исследов|изучить|почему|причин[аыу]|расследов|"
         r"найти причину|анализ\s|аудит|проверить гипотез)",
         1.2),
    ),
    # объём данных (массовые операции, выгрузки)
    "data_volume": (
        (r"\b(по всем|каждый|все \d+|выгрузк|массов|список всех|"
         r"\d{2,}\s*(шт|шард|сервис|хост|стран|запис)|перебор)",
         0.7),
    ),
    # необходимость проверки результата
    "verification": (
        (r"\b(проверк|тест|верифицир|сверить|валидаци|контроль|фактчек|"
         r"убедиться)",
         0.8),
    ),
    # риски (ошибки стоят дорого, нужны осторожность/откаты)
    "risk": (
        (r"\b(prod|продовый|боевой|не сломать|без даунтайма|осторожно|"
         r"откат|инцидент|безопасност|миграция данных)",
         1.5),
    ),
    # предполагаемая стоимость (долгая работа, много шагов)
    "cost": (
        (r"\b(недел|долг(ий|ая)|большой объём|пошагово|многоэтапн|"
         r"проект|программа)",
         1.0),
    ),
    # возможность параллельного выполнения
    "parallel": (
        (r"\b(параллельн|одновременно|независим[ыео]|каждый.*(отдельно|"
         r"сво[йяём])|распараллел|массово)",
         1.0),
    ),
    # нужны решения человека
    "human_decision": (
        (r"\b(согласов|аппрув|утверд|спроси(ть)? меня|уточни у|"
         r"прежде чем(?!.*автоматич)|только после (моего )?(подтвержд|"
         r"соглас)|дай мне решить|на моё усмотрение|я решу)",
         2.0),
    ),
    # независимые действия (нумерованные/маркированные шаги = части)
    "steps": (),  # считается структурно (число шагов), не маркерами
}

_MODE_ORDER = ("human_guided", "parallel_compute", "multi_agent",
               "plan_execute", "single_agent", "fast_path")

# Порог числа шагов (нумерованных/маркированных), после которого задача
# считается многошаговой даже без маркерных слов.
STEPS_THRESHOLD = 4


def _count_steps(text: str) -> int:
    """Число независимых действий: пункты-шаги в тексте задачи."""
    n = 0
    for ln in text.splitlines():
        if re.match(r"^\s*(?:\d+[.)]\s|\-\s\[.\]\s|[-*•]\s)\S", ln):
            n += 1
    return n


def assess_complexity(text: str) -> dict:
    """Оценка сложности задачи: признаки (веса) + число шагов.

    Возвращает {"features": {признак: вес}, "steps": int, "score": float} —
    score = суммарный вес признаков (0..~10+), без нормировки.
    """
    text = text or ""
    features: dict[str, float] = {}
    for name, signals in _FEATURE_SIGNALS.items():
        if not signals:
            continue
        w = 0.0
        for pat, weight in signals:
            if re.search(pat, text, re.IGNORECASE):
                w += weight
        if w:
            features[name] = round(min(w, 3.0), 2)
    steps = _count_steps(text)
    return {"features": features, "steps": steps, "score":
            round(sum(features.values()) + max(0, steps - 1) * 0.4, 2)}


def classify_task(text: str) -> dict:
    """Классификация сложности: выбор режима выполнения (EXECUTION_MODES).

    Критерии зафиксированы в коде (правила ниже), а не в длине текста:
      - human_guided: есть маркеры решения человека (согласование, аппрув);
      - parallel_compute: много независимых шагов с параллелизмом;
      - multi_agent: высокие знания+неопределённость (исследования) и
        несколько независимых действий;
      - plan_execute: несколько шагов ИЛИ инструменты/проверки/риски;
      - fast_path: совсем простое (1 шаг, почти без признаков);
      - иначе single_agent.
    Возвращает {"mode", "label", "score", "features", "steps", "reasons"}.
    """
    a = assess_complexity(text)
    f = a["features"]
    steps = a["steps"]
    # смысловые единицы (разделы/абзацы): массовая работа «по юнитам»
    units = len([u for u in re.split(r"\n(?=#{1,3}\s)|\n{2,}", text or "")
                 if u.strip()])
    reasons: list[str] = []

    def has(*names: str) -> bool:
        return all(n in f for n in names)

    if "human_decision" in f:
        mode = "human_guided"
        reasons.append("требуются решения/подтверждения владельца")
    elif ((steps >= STEPS_THRESHOLD or units >= 3) and "parallel" in f
            and ("data_volume" in f or steps >= STEPS_THRESHOLD)):
        mode = "parallel_compute"
        reasons.append("много независимых действий с параллелизмом "
                       "(шагов %d, единиц %d)" % (steps, units))
    elif ("knowledge" in f or "uncertainty" in f) and steps >= 2 \
            and ("risk" in f or has("knowledge", "uncertainty")):
        mode = "multi_agent"
        reasons.append("разные роли/независимые исследования: знания+"
                       "неопределённость, шагов %d" % steps)
    elif steps >= 2 or any(k in f for k in
                           ("tools", "verification", "risk", "cost",
                            "data_volume")):
        mode = "plan_execute"
        reasons.append("несколько действий или инструменты/проверки/риски")
    elif a["score"] >= 1.0:
        mode = "single_agent"
        reasons.append("обычная задача одного исполнителя")
    else:
        mode = "fast_path"
        reasons.append("простое действие без сложного планирования")
    result = {"mode": mode, "label": MODE_LABELS[mode], "score": a["score"],
              "features": f, "steps": steps, "reasons": reasons}
    # Этап 09 (T521): подсказка вычислительной стратегии — есть ли compute-
    # воркеры и что сулит кластер для этого класса задач.
    try:
        from server import compute as _compute
        result["compute"] = _compute.hint_for_plan(mode, f)
    except Exception:
        pass
    return result


def execution_mode(task: dict) -> str:
    """Режим выполнения задачи (классификация, не длина текста).
    Служебное поле execution_mode на карточке приоритетнее (установлен
    владельцем/навыком) — иначе авторасчёт по тексту."""
    explicit = str(task.get("execution_mode") or "").strip().lower()
    if explicit in EXECUTION_MODES:
        return explicit
    return classify_task(task.get("text") or "")["mode"]


def decompose_text(text: str, *, min_chars: int = MIN_CHARS,
                   max_parts: int = MAX_PARTS,
                   part_max: int = PART_MAX) -> list[str]:
    """Разбивает большой текст на смысловые части по границам абзацев.

    Режет ТОЛЬКО по границам (абзацов/разделов `##`), никогда внутри абзаца.
    Короткий текст и текст без границ отдаёт целиком.
    """
    text = (text or "").strip()
    if not text or len(text) <= min_chars:
        return [text]
    # единицы: разделы markdown (## ...) и абзацы; заголовок «приклеен» к телу
    units = [u.strip() for u in re.split(r"\n(?=#{1,3}\s)|\n{2,}", text) if u.strip()]
    if len(units) < 2:
        return [text]
    chunks: list[str] = []
    cur: list[str] = []
    cur_len = 0
    for u in units:
        need = cur_len + len(u) + 2
        if cur and need > part_max and len(chunks) < max_parts - 1:
            chunks.append("\n\n".join(cur))
            cur, cur_len = [], 0
        cur.append(u)
        cur_len += len(u) + 2
    if cur:
        chunks.append("\n\n".join(cur))
    # перестраховка от лишних частей (слишком много крупных абзацев) — слить хвост
    while len(chunks) > max_parts:
        chunks[-2] += "\n\n" + chunks.pop()
    return [c for c in chunks if c.strip()]


def _assign_executor(part_index: int) -> dict:
    """Исполнитель для подзадачи i по кругу из списка ролей exec."""
    try:
        roles = config.llm_roles("exec")
    except Exception:
        roles = []
    if not roles:
        return {}
    role = roles[(part_index - 1) % len(roles)]
    return {"provider": role.get("provider", ""), "model": role.get("model", "")}


def create_subtasks(parent: dict, parts: list[str]) -> list[str]:
    """Создаёт задачи-подзадачи; заполняет детей и исполнителей (meta)."""
    ids: list[str] = []
    base = (parent.get("text") or "")[:90]
    for i, part in enumerate(parts, 1):
        t = store.create_task(
            text=f"{part.strip()}\n\n(подзадача запроса «{base}…», соберётся "
                 f"в родителе по завершении)",
            source=parent.get("source") or "web",
            importance=parent.get("importance") or "normal",
            tags=list(parent.get("tags") or []) + ["subtask"],
            needs=parent.get("needs"),
            runner=parent.get("runner"),
            allow_duplicate=True,
        )
        store.update_task(t["id"], parent=parent.get("id") or "",
                          part_index=i, subtask=True,
                          executor=_assign_executor(i))
        ids.append(t["id"])
    store.update_task(parent.get("id") or "", children=ids,
                      tags=list(parent.get("tags") or []) + ["parent"])
    return ids


DECOMPOSE_MODES = ("multi_agent", "parallel_compute")


# T618 (мера 0): штурм-подзадача в decompose-пути (POST /api/tasks с
# decompose=true) — идейная фаза перед параллельными частями.
STORM_SUBTASK_TEXT = (
    "Штурм вариантов (идейная фаза, мера 0 playbook «большая задача за один "
    "проход») для родительской задачи «%s…». Предложи в чате ЭТОЙ задачи "
    "clarify-блоком: 1) 2-4 альтернативы реализации с trade-offs (цена, "
    "риски, что даёт каждая); 2) неявные возможности функциональности "
    "(«а может быть…»: интеграции, интерфейсы, кэширование); 3) обход "
    "платформенных ограничений целевой среды. Один проход предложений; "
    "если владелец молчит — консервативный вариант по умолчанию с "
    "обоснованием.\n\n"
    "Готово, когда: clarify-блок с вариантами опубликован в чате задачи "
    "(или консервативный выбор по умолчанию зафиксирован в отчёте)."
)


def maybe_decompose_task(task: dict) -> list[str] | None:
    """Если задача по сложности требует нескольких исполнителей — разбивает
    её на подзадачи и возвращает их id.

    Этап 04 (T516): решение принимает КЛАССИФИКАЦИЯ СЛОЖНОСТИ (режим
    multi_agent / parallel_compute), а не длина текста. Прочие режимы
    (fast_path, single_agent, plan_execute, human_guided) выполняются
    целиком — лишние вызовы моделей и ошибки координации не нужны.
    T618 (меры 0/4): первым идёт штурм-этап (идейная фаза), родитель
    получает бета-гейт — авто-done у него не будет.
    Возвращает None, если разбиение не нужно.
    """
    if task.get("children") or task.get("schedule"):
        return None  # уже разбита / по расписанию — не трогаем
    text = task.get("text") or ""
    if execution_mode(task) not in DECOMPOSE_MODES:
        return None
    parts = decompose_text(text)
    if len(parts) < 2:
        return None
    base = (text or "")[:90]
    parts = [STORM_SUBTASK_TEXT % base] + parts
    ids = create_subtasks(task, parts)
    try:
        store.update_task(task.get("id") or "", beta_gate=True)
    except (KeyError, OSError, ValueError):
        pass
    return ids


def is_parent(task_id: str) -> bool:
    """Задача-родитель (у неё есть подзадачи): сама на исполнение не берётся.
    Перегрузка: принимает id ИЛИ уже прочитанную карточку (dict) — в горячем
    пути очереди карточка уже распарсена, повторное чтение файла лишнее."""
    if isinstance(task_id, dict):
        return bool(task_id.get("children"))
    t = store.read_task(task_id) or {}
    return bool(t.get("children"))


def has_live_children(task) -> bool:
    """Есть ли у задачи подзадачи, которые ещё выполняются или ждут запуска.

    Перегрузка как у is_parent: id ИЛИ уже прочитанная карточка (dict).
    Очередь пропускает родителя, у которого все подзадачи завершены —
    иначе после реоупена (T775) он висел open вечно: is_parent его
    отсекал, а новых подзадач нет. Битые ссылки (подзадача удалена)
    живыми не считаются."""
    if isinstance(task, dict):
        children = task.get("children") or []
    else:
        children = (store.read_task(task) or {}).get("children") or []
    for cid in children:
        st = (store.read_task(cid) or {}).get("status")
        if st in ACTIVE_CHILD_STATUSES:
            return True
    return False


def superseed_children(parent_id: str, *, actor: str = "system",
                       reason: str = "") -> list[str]:
    """T622 (P1 из T558): каскадное закрытие открытых подзадач при закрытии
    родителя (blocked/done/dropped). Без каскада открытые потомки оставались
    висеть в очереди и разбирались агентами впустую (17 subtask заморожены
    в цепочке go-dev). Закрываются ТОЛЬКО открытые потомки (status=open,
    рекурсивно по children): in_progress с живой арендой агент дорешает сам,
    завершённые остаются в истории. Возвращает id закрытых подзадач."""
    from server import leases, queue_service  # цикл импорта: лениво
    closed: list[str] = []
    queue = [parent_id]
    seen = {parent_id}
    while queue:
        cur = queue.pop(0)
        for raw in ((store.read_task(cur) or {}).get("children") or []):
            cid = str(raw)
            if cid in seen:
                continue
            seen.add(cid)
            k = store.read_task(cid)
            if not k:
                continue
            queue.append(cid)
            if str(k.get("status") or "open") != "open":
                continue
            why = reason or "родитель закрыт"
            # расинхрон «open + аренда»: аренду снимаем, иначе sweep будет
            # обслуживать протухшую аренду уже закрытой подзадачи
            lease = leases.info(cid)
            if lease:
                leases.release(cid, str(lease.get("agent") or "?"),
                               run_id=str(lease.get("run_id") or ""))
            prev = str(k.get("status") or "open")
            store.update_task(cid, status="dropped", result=why[:2000])
            store.append_log(cid, "⏹ Подзадача закрыта каскадом: " + why[:160])
            try:
                queue_service.append_history(cid, from_status=prev,
                                             to_status="dropped", actor=actor,
                                             reason=why[:200])
            except (KeyError, OSError):
                pass
            closed.append(cid)
    if closed:
        store.append_log(parent_id,
                         "⏹ Родитель закрыт — открытые подзадачи закрыты "
                         "каскадом (%d): %s" % (len(closed), ", ".join(closed)))
    return closed


def _sync_parent_plan(parent_id: str, children_ids: list) -> int:
    """T529: чекбоксы плана родителя — этапы, решённые подзадачами, и
    обработанные уточнения владельца отмечаются выполненными. Раньше они
    оставались пустыми: полностью решённая задача показывала владельцу
    «план не выполнен»."""
    texts = []
    for cid in children_ids:
        k = store.read_task(cid) or {}
        if k.get("status") != "done":
            continue
        if k.get("stage_name"):
            texts.append("Этап «%s»" % k["stage_name"])
        if "clarification" in (k.get("tags") or []):
            texts.append("Уточнение владельца: "
                         + (k.get("text") or "").strip()[:120])
    if not texts:
        return 0
    return store.complete_plan_items(parent_id, texts)


def clarification_subtask(parent_id: str, text: str):
    """Уточнение владельца к задаче-родителю -> подзадача-уточнение (T529).

    Родитель сам из очереди не берётся (is_parent): реоупненная уточнением
    родительская задача раньше висела open вечно — агенты её пропускают,
    а этапы workflow завершены, новые никто не создаёт. Живой случай: T510,
    уточнение «тезисно в 30 тезисах…» провисело open 40+ минут нетронутым.
    По завершении подзадачи aggregate() пересоберёт родителя и отметит
    пункт в его плане. Возвращает id подзадачи или None."""
    parent = store.read_task(parent_id) or {}
    body = str(text or "").strip()
    if not parent.get("children") or not body:
        return None
    t = store.create_task(
        text=body,
        source=parent.get("source") or "web",
        importance=parent.get("importance") or "normal",
        tags=list(dict.fromkeys(
            [str(x) for x in (parent.get("tags") or [])]
            + ["subtask", "clarification"])),
        needs=parent.get("needs"),
        runner=parent.get("runner"),
        allow_duplicate=True,
    )
    store.update_task(t["id"], parent=parent_id,
                      part_index=len(parent["children"]) + 1,
                      subtask=True, trace_id=store.root_task_id(parent_id))
    store.update_task(parent_id, children=list(parent["children"]) + [t["id"]])
    store.append_log(parent_id,
                     "＋ Уточнение владельца оформлено подзадачей %s" % t["id"])
    return t["id"]


def unstrand_reopened_parents() -> list:
    """Backstop для старых хвостов (T529): родитель, реоупненный уточнением
    владельца ДО фикса, висит open вечно (агенты пропускают его по
    is_parent, этапы завершены). Оформляем последнее уточнение владельца
    подзадачей. Идемпотентно: родитель с неконечной или уже созданной
    подзадачей-уточнением не трогается."""
    out = []
    for t in store.list_tasks(status="open"):
        children = t.get("children") or []
        if not children or owner_question_root(t) == t["id"]:
            continue
        kids = [(store.read_task(cid) or {}) for cid in children]
        if any(k.get("status") in ACTIVE_CHILD_STATUSES for k in kids):
            continue
        if any("clarification" in (k.get("tags") or []) for k in kids):
            continue
        notes = [str(n) for n in (t.get("notes") or [])
                 if not str(n).startswith("[агент]")]
        if not notes:
            continue
        body = re.sub(r"^\d{4}-\d{2}-\d{2}T[\d:]+:\s*", "", notes[-1]).strip()
        cid = clarification_subtask(t["id"], body)
        if cid:
            out.append(cid)
    return out


def maybe_aggregate_parent(child_id: str) -> bool:
    """Хук завершения подзадачи: собрать результаты в родителя, если все
    подзадачи уже завершены (иначе — False, ждём остальных)."""
    child = store.read_task(child_id)
    parent_id = (child or {}).get("parent")
    if not parent_id:
        return False
    return aggregate(parent_id)


def owner_question_root(task: dict) -> str | None:
    task_id = task["id"]
    root_id = store.root_task_id(task_id) if task.get("parent") else task_id
    root = store.read_task(root_id) if root_id != task_id else task
    skill_name = (root or {}).get("skill")
    skill = store.read_skill(skill_name) if skill_name else None
    if ((skill or {}).get("settings") or {}).get("owner_question_scope") == "root":
        return root_id
    return None


def _summary(cards: list[dict]) -> str:
    parts = []
    for i, card in enumerate(cards, 1):
        result = (card.get("result") or "").strip()
        if card.get("status") != "done":
            result = f"[{card.get('status')}] " + (result or "без результата")
        parts.append(f"### Часть {card.get('part_index') or i}\n{result}")
    return "\n\n".join(parts)


def _can_aggregate(parent: dict | None) -> bool:
    return bool(parent and parent.get("status") not in ("dropped", "archived")
                and not (parent.get("status") == "in_progress" and parent.get("assignee"))
                and not clarify.pending_text(parent.get("notes") or []))


def aggregate(parent_id: str) -> bool:
    """Собирает результаты подзадач в родителя, если все они завершены.

    Возвращает True, если пока завершилась (сборка выполнена или ещё ждём).
    Итог — сводка советника (если он жив и есть), иначе конкатенация частей.
    """
    parent = store.read_task(parent_id)
    if not _can_aggregate(parent):
        return False
    children = parent.get("children") or []
    if not children:
        return False
    cards = [card for tid in children if (card := store.read_task(tid))]
    cards = [card for i, card in sorted(enumerate(cards, 1),
                                       key=lambda pair: int(pair[1].get("part_index") or pair[0]))]
    if not cards:
        return False
    if any(card.get("status", "open") in ACTIVE_CHILD_STATUSES
           for card in cards):
        return False  # не все подзадачи завершены — ждём
    # T499: если дети — только подзадачи-планирование, этапы созданы не
    # были; «план без этапов» не делает родителя done
    if all("planning" in (card.get("tags") or []) for card in cards):
        result = ("Планирование завершилось без создания этапов — "
                  "текст подзадачи-планирования:\n" + _summary(cards))
        with store._WRITE_LOCK:
            current = store.read_task(parent_id)
            if not _can_aggregate(current) or current.get("rev") != parent.get("rev"):
                return False
            store.update_task(parent_id, status="blocked", result=result)
        try:
            store.append_note(parent_id, "[агент] " + result)
        except Exception:
            pass
        return True
    combined = _summary(cards)
    # dropped-подзадача — снятая с работы (T3956), а не блокер: иначе родитель
    # навсегда блокировался списком отменённых черновиков (инцидент 22.12,
    # T4272: три dropped-черновика держали родителя в blocked).
    blockers = [card for card in cards
                if card.get("status") not in ("done", "dropped")]
    all_done = not blockers
    if all_done and owner_question_root(parent) == parent_id:
        # Координатор отвечает за оставшиеся шаги между этапами и за итог.
        with store._WRITE_LOCK:
            current = store.read_task(parent_id)
            if not _can_aggregate(current) or current.get("rev") != parent.get("rev"):
                return False
            _sync_parent_plan(parent_id, children)
            if (current.get("status") == "blocked"
                    and (current.get("result") or "").startswith(CHILD_BLOCKER_HEADING)):
                from server import queue_service
                store.update_task(parent_id, status="open",
                                  result="Все переданные этапы завершены. Координатор продолжит работу.")
                queue_service.append_history(parent_id, from_status="blocked", to_status="open",
                                             actor="system", reason="блокировка подзадач снята")
        return False
    result = (_llm_merge(combined) or combined) if all_done else ""
    # T618 (мера 4): бета-гейт — родитель с beta_gate (ставится при
    # распараллеливании) или тегом beta-gate НЕ закрывается done
    # автоматически: все этапы готовы -> статус beta, done — только после
    # подтверждения владельца. Исключение — вложенный subprocess-этап: его
    # закрывает внешний граф (там свой QA), бета-гейт не держит его.
    is_inner_stage = bool(parent.get("parent")) and bool(
        parent.get("stage_name") or parent.get("stage_deps"))
    beta_gate = (all_done and not is_inner_stage
                 and (bool(parent.get("beta_gate"))
                      or "beta-gate" in (parent.get("tags") or [])))
    if all_done and beta_gate:
        status = "beta"
        result += ("\n\n⏸ **Бета-гейт**: все этапы собраны, результат в "
                   "статусе беты. Подтвердите готовность — кнопка "
                   "«Подтвердить бета» в карточке задачи (POST /api/tasks/"
                   + str(parent_id) + "/confirm); замечания — просто "
                   "ответом в чат, задача вернётся в работу.")
    elif all_done:
        status = "done"
    else:
        status = "blocked"
        reasons = []
        for card in blockers:
            cid = card["id"]
            reason = " ".join((card.get("result") or "").split())
            if card.get("status") == "waits_owner":
                reason = "В подзадаче ожидается ответ."
            elif card.get("status") == "beta":
                reason = "В подзадаче ожидается подтверждение результата."
            if len(reason) > 320:
                reason = reason[:319] + "…"
            reasons.append(f"- [{cid}](?task={cid}) — {reason or 'Откройте подзадачу, чтобы проверить её статус.'}")
        result = CHILD_BLOCKER_HEADING + "\n\n" + "\n".join(reasons)
    with store._WRITE_LOCK:
        current = store.read_task(parent_id)
        if not _can_aggregate(current) or current.get("rev") != parent.get("rev"):
            return False
        if status == "blocked" and current.get("status") == status and current.get("result") == result:
            return True
        store.update_task(parent_id, status=status, result=result)
        if current.get("status") != status:
            from server import queue_service
            queue_service.append_history(parent_id, from_status=current.get("status"),
                                         to_status=status, actor="system",
                                         reason="собраны результаты подзадач")
    if beta_gate:
        try:
            store.append_note(parent_id,
                              "[агент] ⏸ Бета-гейт: этапы завершены, "
                              "результат собран — ожидает подтверждения "
                              "владельцем (done ставится только после "
                              "проверки).")
        except Exception:
            pass
        store.append_log(parent_id,
                         "⏸ Бета-гейт: родитель в статусе beta — ждёт "
                         "подтверждения владельца (не done)")
    # T529: отмечаем решённые этапы/уточнения в плане родителя
    try:
        _sync_parent_plan(parent_id, children)
    except Exception:
        pass
    # T516 (подпроцессы): собранный родитель может сам быть этапом внешнего
    # графа (subprocess-узел) — продвигаем внешний workflow, иначе внешний
    # граф не узнает о завершении вложенного.
    if parent.get("parent") and (parent.get("stage_name")
                                 or parent.get("stage_deps")):
        try:
            from server import workflow as _wf
            _wf.on_step_done(parent_id)
        except Exception:
            pass
    # Итоговый ответ обязан быть виден в чате основной задачи (T489): свод
    # только в result родителя владелец в чате не видит. Публикуем как
    # заметку агента — она не возобновляет задачу и не считается уточнением.
    try:
        body = result if all_done else result + "\n\n## Результаты подзадач\n\n" + combined
        store.append_note(parent_id, "[агент] " + body)
    except Exception:
        pass
    return True


def _llm_merge(combined: str) -> str | None:
    """Сводка советником; недоступность советника → None (fallback ниже).

    T496: доступных советников в настройках нет — LLM не вызываем, свод
    собирает fallback (конкатенация, агент-родитель)."""
    if not config.enabled_llm_roles("adviser"):
        return None
    try:
        resp = llm.chat_with_fallback("", [{
            "role": "user",
            "content": "Собери единый актуальный ответ из результатов "
                       f"параллельных частей задачи (сохрани факты, ссылки и "
                       f"таблицы; убери дубли и противоречия):\n\n{combined}"}],
            role="adviser", temperature=config.LLM_TEMPERATURE_ADVISER,
            # assistant-008: контекст сводки — роутеру (shadow)
            task=dict(text=combined))
        return (resp.text or "").strip() or None
    except Exception:
        return None
