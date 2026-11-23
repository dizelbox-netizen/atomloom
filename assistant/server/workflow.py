"""Workflow поверх подзадач: этапы с зависимостями (Фаза 2, T384).

Этап = дочерняя задача (WORKFLOW_ENGINE_DESIGN: без новых сущностей).
Новые optional-поля карточки:
- stage_name — имя этапа в графе родителя;
- stage_deps — список имён этапов, от которых зависит;
- stage_join — политика ожидания: "all" (по умолчанию) | "any".
Этап с невыполненными зависимостями очередью НЕ выдаётся (эквивалент
BLOCKED -> READY при завершении последнего зависимого этапа).
Хук on_step_done (release подзадачи) пересчитывает готовые этапы и собирает
родителя, когда все этапы завершены, — теперь и для локальных агентов:
раньше агрегация срабатывала только в движковых путях (runner/_run_task).
"""
from __future__ import annotations

import os
import re
import subprocess
from pathlib import Path, PurePosixPath

from server import plan, profiles, quality, store
from server import events as events_mod

# «Кто может взять» этапа (T487): узел флоу может назначить исполнителя —
# значение пишется в runner задачи-этапа, очередь выдаёт её только ему
# (leases.eligible). any/пусто — обычный роутинг по caps/needs.
STAGE_RUNNERS = ("claude", "opencode", "codex", "engine")


def _name_index(siblings: list[dict]) -> dict:
    """Имя/идентификатор этапа -> карточка (первая с таким ключом; дубли не
    роняют граф). T516: узлы могут нести устойчивый stage_id — deps,
    run_if и rework могут ссылаться как на имя, так и на id."""
    out = {}
    for t in siblings:
        keys = {str(t.get("stage_name") or "").strip(),
                str(t.get("stage_id") or "").strip()}
        for key in keys:
            if key:
                out.setdefault(key, t)
    return out


# Суффиксы deps (T415, уточнение 20:18): «этап@failed» — гейт реакции на
# провал: ждёт РАЗРЕШЕНИЯ этапа (провал или успех), запускать ли этап —
# решает run_if (op failed); без run_if при успехе зависимости этап
# пропускается. «этап@skipped» — зависимость выполнена пропуском.
# Без суффикса / «этап@done» — обычное завершение (done).
DEP_SUFFIXES = ("done", "failed", "skipped")


def parse_dep(dep: str) -> tuple[str, str]:
    """«этап@failed» -> (этап, failed); без суффикса -> (этап, done)."""
    name, _, sfx = str(dep).strip().partition("@")
    sfx = sfx.strip().lower()
    if not name or sfx not in DEP_SUFFIXES:
        return str(dep).strip(), "done"
    return name, sfx


def _dep_state(dep: str, by_name: dict) -> bool:
    """Состояние одной deps-ссылки с учётом суффикса @done/@failed/@skipped."""
    name, sfx = parse_dep(dep)
    target = by_name.get(name)
    if not target:
        return False  # несуществующий этап — никогда (ошибка конфигурации)
    status = str(target.get("status") or "open")
    if sfx == "failed":
        # Гейт: провал запускает этап (условие run_if.failed истинно),
        # успех разрешает оценку run_if — при неистинном условии этап
        # пропускается apply_conditions, а не висит вечно в open.
        return status in ("done", "blocked")
    if sfx == "skipped":
        return status == "done" and bool(target.get("stage_skipped"))
    return status == "done"


def deps_satisfied(task: dict, by_name: dict) -> bool:
    """Выполнены ли зависимости этапа (join: all|any).

    Зависимость, ссылающаяся на несуществующий этап, считается невыполненной
    навсегда — явная ошибка конфигурации, а не «свободный проход».
    """
    deps = [str(d).strip() for d in (task.get("stage_deps") or []) if str(d).strip()]
    if not deps:
        return True
    states = [_dep_state(d, by_name) for d in deps]
    if not states:
        return False
    join = str(task.get("stage_join") or "all").strip().lower()
    return any(states) if join == "any" else all(states)


def stages(parent_id: str) -> list[dict]:
    """Карточки этапов родителя в порядке part_index."""
    parent = store.read_task(parent_id) or {}
    out = []
    for cid in parent.get("children") or []:
        t = store.read_task(cid)
        if t:
            out.append(t)
    out.sort(key=lambda t: int(t.get("part_index") or 0))
    return out


def _inherited_intent(parent_id: str) -> dict | None:
    """Ограничения родителя (intent.constraints) переносятся в подзадачу
    дословно (assistant-006): запрет уровня «не пушить» переживает передачу
    работы этапу — этап не может сделать то, что запрещено родителю."""
    pint = (store.read_task(parent_id) or {}).get("intent")
    if not isinstance(pint, dict):
        return None
    cons = [str(c).strip() for c in (pint.get("constraints") or [])
            if str(c).strip()]
    if not cons:
        return None
    return {"constraints": cons,
            "changes": f"унаследовано от родителя {parent_id}"}


def is_runnable(task: dict) -> bool:
    """Фильтр очереди: этап с невыполненными deps агентам не выдаётся.
    Служебные этапы (tool/gate — исполняются fastpath-скриптом, approval —
    решением владельца) агентам не выдаются никогда. T516: этапы за
    исчерпанным бюджетом автономности родителя тоже не выдаются."""
    if str(task.get("stage_type") or "") in ("tool", "gate", "approval"):
        return False
    if task.get("approval_required"):  # ожидает решения/проверки владельца
        return False
    parent_id = task.get("parent")
    if parent_id:  # процесс на паузе — этапы не выдаются (§27 pause/resume)
        p = store.read_task(str(parent_id))
        if p and p.get("paused"):
            return False
    if budget_block_reason(task):  # T516: бюджет автономности
        return False
    try:
        from server import workspace as ws
        if ws.path_conflicts(task):  # T516: занятые файлы/ресурсы
            return False
    except Exception:
        pass
    if not task.get("stage_deps"):
        return True
    if not parent_id:
        return True  # deps без родителя — не блокируем одиночную задачу
    return deps_satisfied(task, _name_index(stages(parent_id)))


def overview(parent_id: str) -> list[dict]:
    """Обзор графа для UI/API: имя, статус, deps, готовность к запуску."""
    sts = stages(parent_id)
    by_name = _name_index(sts)
    out = []
    for t in sts:
        deps = [str(d).strip() for d in (t.get("stage_deps") or []) if str(d).strip()]
        out.append({
            "id": t.get("id"),
            "stage_id": t.get("stage_id") or None,
            "name": t.get("stage_name") or "",
            "status": t.get("status") or "open",
            "deps": deps,
            "join": t.get("stage_join") or "all",
            "ready": deps_satisfied(t, by_name),
            "type": t.get("stage_type") or "agent",
            "runner": t.get("runner") or None,
            "skipped": bool(t.get("stage_skipped")),
            "approval_required": bool(t.get("approval_required")),
            # T508: текст этапа (что конкретно делает) — иначе в UI по этапам
            # «4/5 готово» не видно, чем занят каждый исполнитель
            "text": (t.get("text") or "")[:400],
            # Фаза 12: прогресс retry-цикла этапа (для UI-монитора)
            "retry_count": int(t.get("retry_count") or 0),
            "max_retries": t.get("max_retries"),
            # §17.1: формальные контракты входов-выходов
            "inputs": t.get("stage_inputs") or [],
            "outputs": t.get("stage_outputs") or [],
        })
    return out


def on_step_done(child_id: str) -> dict:
    """Хук завершения этапа (вызывается release-эндпоинтом при terminal-статусе):
    логирует готовые зависимые этапы и агрегирует родителя, когда все этапы
    завершены. Возвращает сводку {"aggregated", "newly_ready"}."""
    child = store.read_task(child_id) or {}
    parent_id = child.get("parent")
    if not parent_id:
        return {"aggregated": False, "newly_ready": []}
    sts = stages(parent_id)
    by_name = _name_index(sts)
    newly_ready: list[str] = []
    for t in sts:
        if (t.get("status") == "open" and t.get("stage_deps")
                and t["id"] != child_id and deps_satisfied(t, by_name)):
            store.append_log(
                t["id"],
                "▶ Этап «{}» готов: зависимости выполнены "
                "(завершён этап «{}»)".format(
                    t.get("stage_name") or t["id"],
                    child.get("stage_name") or child_id))
            newly_ready.append(t["id"])
    # Rework-циклы (T415): возврат целей на доработку — ДО пересчёта
    # run_if, чтобы сброс downstream опередил пропуск условных этапов.
    try:
        apply_rework(parent_id, child_id)
    except Exception:
        pass
    # Фаза 3: после завершения этапа — пересчёт условий (run_if) и
    # перевод готовых HUMAN_APPROVAL-этапов в ожидание владельца.
    try:
        apply_conditions(parent_id)
        _mark_pending_approvals(parent_id)
        apply_confirm_gate(parent_id)  # T516: порог подтверждения бюджета
    except Exception:
        pass
    # Фаза 6: проверки качества — human-чеки переводят этап в ожидание
    # владельца (script-проверки исполняет maintenance_tick)
    try:
        quality.handle_stage_done(child_id)
    except Exception:
        pass
    aggregated = False
    if child.get("status") in ("done", "blocked", "dropped"):
        aggregated = plan.aggregate(parent_id)
    return {"aggregated": bool(aggregated), "newly_ready": newly_ready}


def _stage_plan(text: str) -> list | None:
    """Чек-лист подзадачи из текста этапа (T508, уточнение владельца):
    нумерованные/маркированные шаги -> пункты плана задачи-этапа.
    Меньше 2 шагов — плана нет (текст этапа и так виден целиком)."""
    items: list = []
    for ln in (text or "").splitlines():
        m = re.match(r"^\s*(?:[-*•]|\d+[.)])\s+(.+?)\s*$", ln)
        if m and 5 <= len(m.group(1)) <= 300:
            items.append({"text": m.group(1), "done": False})
    return items if len(items) >= 2 else None


def _ensure_ready_when(text: str) -> str:
    """T618 (мера 5): секция «Готово, когда» с проверяемым критерием
    обязательна в каждом этапе. Отсутствует — дописывается шаблон-заглушка,
    которую исполнитель этапа обязан заменить конкретным критерием."""
    from server.flow import ensure_ready_when
    return ensure_ready_when(text)


def create_stages(parent_id: str, specs: list[dict]) -> list[str]:
    """Создаёт подзадачи-этапы по структуре: [{name, text, deps, join, runner,
    needs}]. Родитель должен быть без детей (иначе смешаются два графа).
    Возвращает id этапов."""
    parent = store.read_task(parent_id)
    if not parent:
        raise KeyError(parent_id)
    children = parent.get("children") or []
    if children:
        # T499: подзадача-планирование («этапы составит агент») заменяется
        # графом этапов; прочие дети означали бы конфликт двух графов
        leftovers = [c for c in children
                     if "planning" not in ((store.read_task(c) or {})
                                           .get("tags") or [])]
        if leftovers:
            raise ValueError("у родителя уже есть подзадачи")
    if not specs:
        raise ValueError("пустой список этапов")
    names = [str(s.get("name") or "").strip() for s in specs]
    if any(not n for n in names):
        raise ValueError("каждый этап требует непустое имя")
    if len(set(names)) != len(names):
        raise ValueError("имена этапов должны быть уникальны")
    sids = [str(s.get("stage_id") or s.get("id") or "").strip()
            for s in specs]
    live_sids = [s for s in sids if s]
    if len(set(live_sids)) != len(live_sids):
        raise ValueError("id этапов должны быть уникальны")
    if set(live_sids) & set(names):
        raise ValueError("id этапа не должен совпадать с именем этапа")
    for sid in live_sids:
        if _bad_stage_id(sid):
            raise ValueError("id этапа %r: латиница/цифры/._- без @ и "
                             "пробелов" % sid)
    known = set(names) | set(live_sids)
    for i, s in enumerate(specs, 1):
        # deps с суффиксами (T415): «этап@failed» — проверяем базовое имя
        bad = [d for d in (s.get("deps") or []) if parse_dep(d)[0] not in known]
        if bad:
            raise ValueError("неизвестные зависимости этапа %r: %s"
                             % (names[i - 1], ", ".join(bad)))
        if any(parse_dep(d)[0] == names[i - 1] for d in (s.get("deps") or [])):
            raise ValueError("этап %r не может зависеть от себя"
                             % names[i - 1])
    ids = []
    base = (parent.get("text") or "")[:90]
    for i, s in enumerate(specs, 1):
        stype = str(s.get("stage_type") or s.get("type")
                    or "agent").strip().lower() or "agent"
        script = str(s.get("script") or "").strip()
        text = str(s.get("text") or "").strip()
        if not text:
            if stype == "tool":
                text = ("TOOL_ACTION: запустить скрипт scripts/" + script
                        + " (без LLM; exit 0 = успех)")
            elif stype == "gate":
                text = ("QUALITY_GATE: проверка scripts/" + script
                        + " (exit 0 = пропуск дальше)")
            elif stype == "approval":
                text = "HUMAN_APPROVAL: этап требует подтверждения владельца"
            elif stype == "subprocess":
                text = "SUBPROCESS: вложенный workflow-процесс (%d этапов)" \
                       % len(s.get("nodes") or [])
            else:
                text = "Этап «{}»".format(s["name"])
        # T618 (мера 5): «Готово, когда» обязательна (служебные типы этапов
        # со скриптами тоже получают критерий — exit 0)
        text = _ensure_ready_when(text)
        prof_name = str(s.get("profile") or "").strip()
        if prof_name and profiles.get(prof_name) is None:
            raise ValueError("этап %r: неизвестный профиль %r"
                             % (names[i - 1], prof_name))
        needs = s.get("needs") or parent.get("needs")
        if prof_name and not needs:
            needs = profiles.needs_for(prof_name)
        t = store.create_task(
            text=text,
            source=parent.get("source") or "web",
            importance=parent.get("importance") or "normal",
            tags=list(parent.get("tags") or []) + ["subtask", "stage"],
            needs=needs,
            runner=s.get("runner") or parent.get("runner"),
            allow_duplicate=True,
        )
        # Фаза 6: перенумеровать id проверок этапа (локальные q-1..q-N)
        qc = s.get("quality")
        if isinstance(qc, list):
            qc = [dict(c, id="q-%d" % (j + 1), status="pending",
                       evidence=[])
                  for j, c in enumerate(qc) if isinstance(c, dict)]
        store.update_task(
            t["id"], parent=parent_id, part_index=i, subtask=True,
            stage_name=str(s["name"]),
            stage_id=str(s.get("stage_id") or s.get("id") or "").strip()
                     or None,
            stage_deps=list(s.get("deps") or []),
            stage_join=str(s.get("join") or "all"),
            stage_type=stype if stype != "agent" else None,
            stage_script=script or None,
            run_if=s.get("run_if") or None,
            stage_rework=s.get("rework") or None,
            stage_rework_if=s.get("rework_if") or None,
            profile=prof_name or None,
            quality=qc,
            max_rework=s.get("max_rework"),
            max_retries=s.get("max_retries"),
            timeout_s=s.get("timeout_s"),
            stage_inputs=s.get("inputs") or None,
            stage_outputs=s.get("outputs") or None,
            trace_id=store.root_task_id(parent_id),
            intent=_inherited_intent(parent_id))
        # T508: детальный план подзадачи — шаги, извлечённые из текста этапа
        try:
            pl = _stage_plan(text)
            if pl:
                store.set_plan(t["id"], pl)
        except (OSError, ValueError, KeyError):
            pass
        # T516 (подпроцессы): вложенный граф запускается под этапом-обёрткой
        # (этап сам становится workflow-родителем; вложенные этапы — обычные
        # задачи-этапы той же модели, новой сущности не создаётся).
        if stype == "subprocess" and isinstance(s.get("nodes"), list) \
                and s.get("nodes"):
            try:
                create_stages(t["id"],
                              [_node_to_spec(nn) for nn in s["nodes"]])
            except (KeyError, ValueError):
                raise
        ids.append(t["id"])
    store.update_task(parent_id, children=ids,
                      tags=list(parent.get("tags") or []) + ["parent", "workflow"])
    return ids


# --- Фаза 3 (T384): workflow.json, типы узлов, run_if, tool/gate/approval ---
# Узлы workflow.json навыка: name, type: agent|tool|approval|gate|subprocess,
# id (устойчивый идентификатор, T516), text, deps (имя или id узла), join,
# runner, needs, script (относ. путь в scripts/ навыка), nodes (вложенный
# граф для subprocess),
# run_if: {"stage", "op": succeeded|failed|result_contains, "value"}.
# tool/gate исполняются скриптом (fastpath, без LLM); approval ждёт решения
# владельца; run_if — безопасный предикат над статусом/результатом этапа
# (без eval). Пропущенный этап = done + stage_skipped.
# Rework-циклы (T415): узел может нести rework (список имён целей) +
# rework_if (предикат над собственным завершением: {"op":
# succeeded|failed|result_contains, "value"}). При выполнении условия цель
# переоткрывается (rework_count+1, feedback — результат проверяющего этапа),
# downstream цели сбрасывается в open; предел — max_rework цели.
# T516: корневой узел workflow может нести budget — бюджеты автономности
# (макс. этапов/повторов/LLM-вызовов/времени/параллельности + порог
# подтверждения владельцем).

STAGE_TYPES = ("agent", "tool", "approval", "gate", "subprocess")
_RUN_IF_OPS = ("succeeded", "failed", "result_contains")

# Бюджеты автономности workflow (T516, Этап 04.5): лимиты, за которые
# процесс не выходит без подтверждения владельца.
BUDGET_KEYS = {
    "max_stages": (int, 1),          # макс. число этапов в графе
    "max_retries": (int, 0),         # суммарный предел повторов этапов
    "max_llm_calls": (int, 1),       # макс. обращений к моделям
    "timeout_s": (int, 1),           # лимит времени процесса, сек
    "max_parallel": (int, 1),        # макс. одновременно in_progress этапов
    "confirm_after": (int, 0),       # после N завершённых этапов — вопрос
                                     # владельцу перед продолжением
}


def validate_budget(budget, label: str = "budget") -> list:
    """Валидация блока бюджетов workflow. Возвращает список ошибок."""
    if not isinstance(budget, dict):
        return [label + ": должен быть объектом"]
    errors = []
    for key, (typ, minimum) in BUDGET_KEYS.items():
        if key not in budget:
            continue
        val = budget[key]
        if not isinstance(val, int) or isinstance(val, bool) or val < minimum:
            errors.append("%s.%s: целое >= %d" % (label, key, minimum))
    unknown = [k for k in budget if k not in BUDGET_KEYS]
    if unknown:
        errors.append("%s: неизвестные ключи: %s" % (label, ", ".join(unknown)))
    return errors


def _bad_stage_id(sid: str) -> bool:
    """Идентификатор узла: slug без '@' (суффиксы deps) и пробелов."""
    return (not re.fullmatch(r"[A-Za-z0-9_.-]+", sid) or "@" in sid)


def _bad_script_path(script: str) -> bool:
    pp = PurePosixPath(str(script))
    return pp.is_absolute() or ".." in pp.parts


def _find_cycle(graph: dict) -> list:
    """DFS-поиск цикла по графу deps; возвращает путь-цикл или []."""
    color = dict.fromkeys(graph, 0)  # 0=white, 1=gray, 2=black
    path: list = []

    def dfs(v):
        color[v] = 1
        path.append(v)
        for w in graph.get(v) or []:
            if w not in color:
                continue
            if color.get(w) == 1:
                return path[path.index(w):] + [w]
            if color.get(w) == 0:
                r = dfs(w)
                if r:
                    return r
        color[v] = 2
        path.pop()
        return None

    for v in graph:
        if color.get(v) == 0:
            r = dfs(v)
            if r:
                return r
    return []


# --- §17.1 (T409): формальные контракты входов-выходов этапов workflow ---
# Узел workflow.json может объявить inputs/outputs: списки полей
# {name, type, required?, desc?}. Типы ограничены CONTRACT_TYPES; при запуске
# графа проверяется, что каждый вход этапа покрыт выходами его зависимостей
# (если зависимости сами объявляют выходы).
CONTRACT_TYPES = ("string", "number", "bool", "json", "file")


def validate_contract(value, label: str) -> list:
    """Валидация одного контракта (входа или выхода этапа). Возвращает
    список ошибок (пустой = контракт корректен)."""
    if not isinstance(value, dict):
        return [label + ': должен быть объектом {name, type}']
    errors = []
    name = str(value.get('name') or '').strip()
    if not name:
        errors.append(label + ': пустое name')
    ctype = str(value.get('type') or 'string').strip().lower()
    if ctype not in CONTRACT_TYPES:
        errors.append('%s: неизвестный тип %r (разрешены: %s)'
                      % (label, ctype, ', '.join(CONTRACT_TYPES)))
    if value.get('required') is not None and not isinstance(
            value.get('required'), bool):
        errors.append(label + ': required — булево')
    return errors


def _validate_node_contracts(node: dict, label: str) -> list:
    """Валидация inputs/outputs узла workflow.json."""
    errors = []
    for kind in ('inputs', 'outputs'):
        val = node.get(kind)
        if val is None:
            continue
        if not isinstance(val, list):
            errors.append('%s: %s — список контрактов' % (label, kind))
            continue
        for j, c in enumerate(val, 1):
            for e in validate_contract(c, '%s: %s[%d]' % (label, kind, j)):
                errors.append(e)
    return errors


def _check_contract_flow(defn: dict) -> list:
    """Формальная проверка потока данных: каждый вход узла, у которого есть
    зависимости, должен покрываться выходами этих зависимостей — но только
    когда зависимости сами объявляют выходы (иначе контракт не проверяем)."""
    nodes = defn.get('nodes') if isinstance(defn, dict) else None
    if not isinstance(nodes, list):
        return []
    by_name = {}
    for n in nodes:
        if isinstance(n, dict) and str(n.get('name') or '').strip():
            by_name[str(n.get('name')).strip()] = n
    errors = []
    for n in nodes:
        if not isinstance(n, dict):
            continue
        name = str(n.get('name') or '').strip()
        inputs = n.get('inputs') if isinstance(n.get('inputs'), list) else []
        deps = [str(d).strip() for d in (n.get('deps') or [])
                if str(d).strip()]
        if not inputs or not deps:
            continue
        dep_outputs = []
        declared = False
        for d in deps:
            dn = by_name.get(d)
            outs = dn.get('outputs') if isinstance(dn, dict) else None
            if isinstance(outs, list) and outs:
                declared = True
                for o in outs:
                    if isinstance(o, dict):
                        dep_outputs.append(str(o.get('name') or '').strip())
        if not declared:
            continue
        inames = [str(c.get('name') or '').strip()
                  for c in inputs if isinstance(c, dict)]
        missing = [i for i in inames if i and i not in dep_outputs]
        if missing:
            errors.append("узел «%s»: вход(ы) %s не покрыт(ы) выходами "
                          "зависимостей"
                          % (name, ', '.join('«%s»' % m for m in missing)))
    return errors


def validate_workflow(defn, scripts_dir=None) -> list:
    """Валидация workflow.json до запуска. Возвращает список ошибок
    (пустой = граф корректен): структура, типы, скрипты, deps (существование
    по имени ИЛИ stage_id, самодеп, циклы), run_if (op/stage), бюджет.
    scripts_dir — проверить существование скриптов этапов tool/gate."""
    if not isinstance(defn, dict):
        return ["workflow должен быть JSON-объектом"]
    nodes = defn.get("nodes")
    if not isinstance(nodes, list) or not nodes:
        return ["nodes: непустой список этапов"]
    errors: list = []
    # бюджет автономности корневого графа (T516)
    errors.extend(validate_budget(defn.get("budget") or {}, "budget"))
    names: list = []
    sids: list = []
    for i, n in enumerate(nodes, 1):
        label = "узел %d" % i
        if not isinstance(n, dict):
            errors.append(label + ": должен быть объектом")
            continue
        name = str(n.get("name") or "").strip()
        if not name:
            errors.append(label + ": пустое имя")
            continue
        label = "узел «%s»" % name
        names.append(name)
        # T516: устойчивый идентификатор узла (не только имя)
        sid = str(n.get("id") or "").strip()
        if sid:
            if _bad_stage_id(sid):
                errors.append("%s: id %r — латиница/цифры/._- без @ и "
                              "пробелов" % (label, sid))
            else:
                sids.append(sid)
        ntype = str(n.get("type") or "agent").strip().lower()
        if ntype not in STAGE_TYPES:
            errors.append("%s: неизвестный тип %r (разрешены: %s)"
                          % (label, ntype, ", ".join(STAGE_TYPES)))
        if ntype == "subprocess":
            sub = n.get("nodes")
            if not isinstance(sub, list) or not sub:
                errors.append(label + ": subprocess требует вложенный "
                                      "список nodes")
            else:
                for e in validate_workflow({"nodes": sub}):
                    errors.append("%s.nodes: %s" % (label, e))
        script = str(n.get("script") or "").strip()
        if script and _bad_script_path(script):
            errors.append(label + ": script — относительный путь внутри навыка")
        if ntype in ("tool", "gate") and not script:
            errors.append("%s: тип %s требует script" % (label, ntype))
        if (scripts_dir is not None and script and not _bad_script_path(script)
                and not (Path(scripts_dir) / script).exists()):
            errors.append("%s: скрипт не найден: %s" % (label, script))
        prof = str(n.get("profile") or "").strip()
        if prof and profiles.get(prof) is None:
            errors.append("%s: неизвестный профиль %r" % (label, prof))
        # T487: «кто может взять» — runner этапа (кроме any/пусто) должен
        # быть известным исполнителем очереди, иначе этап никто не возьмёт
        runr = n.get("runner")
        if runr is not None:
            if not isinstance(runr, str):
                errors.append(label + ": runner — строка (имя агента)")
            else:
                runr_n = runr.strip().lower()
                if runr_n not in ("", "any", "*") and runr_n not in STAGE_RUNNERS:
                    errors.append(
                        "%s: неизвестный runner %r (разрешены: any, %s)"
                        % (label, runr, ", ".join(STAGE_RUNNERS)))
        deps = n.get("deps") or []
        if not isinstance(deps, list):
            errors.append(label + ": deps — список имён этапов")
        rif = n.get("run_if")
        if rif is not None:
            if not isinstance(rif, dict):
                errors.append(label + ": run_if — объект")
            else:
                op = str(rif.get("op") or "").strip().lower()
                if op not in _RUN_IF_OPS:
                    errors.append("%s: run_if.op — %s"
                                  % (label, "|".join(_RUN_IF_OPS)))
                if not str(rif.get("stage") or "").strip():
                    errors.append(label + ": run_if.stage обязателен")
        rw = n.get("rework")
        if rw is not None:
            if not isinstance(rw, list) or not all(
                    isinstance(x, str) for x in rw):
                errors.append(label + ": rework — список имён этапов")
            elif rw and not isinstance(n.get("rework_if"), dict):
                errors.append(label + ": rework требует rework_if (условие "
                                     "возврата)")
        rif2 = n.get("rework_if")
        if rif2 is not None:
            if not isinstance(rif2, dict):
                errors.append(label + ": rework_if — объект")
            else:
                op = str(rif2.get("op") or "").strip().lower()
                if op not in _RUN_IF_OPS:
                    errors.append("%s: rework_if.op — %s"
                                  % (label, "|".join(_RUN_IF_OPS)))
                if op == "result_contains" and not str(rif2.get("value") or ""):
                    errors.append(label + ": rework_if.value обязателен для "
                                          "result_contains")
        # Фаза 6: проверки качества узла (quality[])
        q = n.get("quality")
        if q is not None:
            if not isinstance(q, list):
                errors.append(label + ": quality — список проверок")
            else:
                for j, qc in enumerate(q, 1):
                    for e in quality.validate_check(
                            qc, scripts_dir if scripts_dir is not None
                            else None):
                        errors.append("%s: quality[%d]: %s"
                                      % (label, j, e))
        for e in _validate_node_contracts(n, label):
            errors.append(e)
        if n.get("max_rework") is not None:
            try:
                if int(n.get("max_rework")) < 1:
                    raise ValueError
            except (TypeError, ValueError):
                errors.append(label + ": max_rework — целое >= 1")
        if n.get("max_retries") is not None:
            try:
                if int(n.get("max_retries")) < 0:
                    raise ValueError
            except (TypeError, ValueError):
                errors.append(label + ": max_retries — целое >= 0")
    dup = [n for n in sorted(set(names)) if names.count(n) > 1]
    if dup:
        errors.append("дубли имён этапов: %s" % ", ".join(dup))
    dup_ids = [n for n in sorted(set(sids)) if sids.count(n) > 1]
    if dup_ids:
        errors.append("дубли id этапов: %s" % ", ".join(dup_ids))
    # имя и id не должны пересекаться (однозначность ссылок deps)
    clash = sorted(set(names) & set(sids))
    if clash:
        errors.append("id совпадает с именем этапа: %s" % ", ".join(clash))
    # ссылки deps/run_if/rework резолвятся по имени ИЛИ по stage_id (T516)
    known = set(names) | set(sids)
    graph: dict = dict()
    for n in nodes:
        if not isinstance(n, dict):
            continue
        name = str(n.get("name") or "").strip()
        if not name:
            continue
        deps = [str(d).strip() for d in (n.get("deps") or [])
                if isinstance(d, (str, int))]
        for d in deps:
            dname, dsfx = parse_dep(d)
            if "@" in d and dsfx == "done" and not d.endswith("@done"):
                errors.append("узел «%s»: deps «%s» — суффикс не из %s"
                              % (name, d, "|".join(DEP_SUFFIXES)))
                continue
            if dname not in known:
                errors.append("узел «%s»: неизвестная зависимость «%s»" % (name, d))
            elif dname == name or dname == str(n.get("id") or "").strip():
                errors.append("узел «%s»: не может зависеть от себя" % name)
        graph[name] = [parse_dep(d)[0] for d in deps]
        rif = n.get("run_if")
        if isinstance(rif, dict):
            st = str(rif.get("stage") or "").strip()
            if st and st not in known:
                errors.append("узел «%s»: run_if.stage «%s» — неизвестный этап"
                              % (name, st))
        rw = n.get("rework")
        if isinstance(rw, list):
            for rname in rw:
                rn = str(rname).strip()
                if not rn:
                    continue
                if rn not in known:
                    errors.append("узел «%s»: rework «%s» — неизвестный этап"
                                  % (name, rn))
                elif rn == name:
                    errors.append("узел «%s»: не может возвращать сам себя"
                                  % name)
    if not errors:
        cyc = _find_cycle(graph)
        if cyc:
            errors.append("цикл зависимостей: %s" % " -> ".join(cyc))
    if not errors:
        errors.extend(_check_contract_flow(defn))
    return errors


def _node_to_spec(n: dict) -> dict:
    """Узел workflow.json -> spec для create_stages (T516)."""
    return dict(
        name=str(n.get("name") or "").strip(),
        text=str(n.get("text") or "").strip(),
        deps=[str(d).strip() for d in (n.get("deps") or [])
              if str(d).strip()],
        join=str(n.get("join") or "all"),
        runner=n.get("runner"),
        needs=n.get("needs"),
        profile=n.get("profile"),
        stage_type=str(n.get("type") or "agent").strip().lower(),
        stage_id=str(n.get("id") or "").strip() or None,
        script=str(n.get("script") or "").strip(),
        run_if=n.get("run_if") if isinstance(n.get("run_if"), dict) else None,
        rework=[str(x).strip() for x in n.get("rework") or []
                if str(x).strip()] if isinstance(n.get("rework"), list) else None,
        rework_if=n.get("rework_if") if isinstance(n.get("rework_if"), dict) else None,
        quality=n.get("quality") if isinstance(n.get("quality"), list) else None,
        max_rework=n.get("max_rework"),
        max_retries=n.get("max_retries"),
        timeout_s=n.get("timeout_s"),
        inputs=n.get("inputs") if isinstance(n.get("inputs"), list) else None,
        outputs=n.get("outputs") if isinstance(n.get("outputs"), list) else None,
        nodes=n.get("nodes") if isinstance(n.get("nodes"), list) else None,
    )


def launch_stages(parent_id: str, defn: dict, scripts_dir=None) -> list:
    """Создаёт этапы workflow.json под родителем (родитель без детей).
    Невалидный граф не запускается (ValueError). Бюджет автономности
    (defn["budget"], T516) сохраняется на родителе и учитывается очередью
    и тиком обслуживания."""
    errs = validate_workflow(defn, scripts_dir)
    if errs:
        raise ValueError("workflow.json невалиден: " + "; ".join(errs))
    specs = [_node_to_spec(n) for n in (defn.get("nodes") or [])
             if isinstance(n, dict)]
    ids = create_stages(parent_id, specs)
    budget = defn.get("budget")
    if isinstance(budget, dict) and budget:
        from datetime import datetime, timezone
        store.update_task(parent_id, workflow_budget=budget,
                          workflow_started=datetime.now(
                              timezone.utc).isoformat())
        store.append_log(parent_id,
                         "⚖ Бюджет автономности: %s"
                         % ", ".join("%s=%s" % (k, v)
                                     for k, v in sorted(budget.items())))
    return ids


def _eval_run_if(rif: dict, by_name: dict) -> bool:
    """Безопасный предикат run_if над завершённым зависимым этапом."""
    dep = by_name.get(str(rif.get("stage") or "").strip())
    if not dep:
        return False
    op = str(rif.get("op") or "").strip().lower()
    if op == "succeeded":
        return dep.get("status") == "done" and not dep.get("stage_skipped")
    if op == "failed":
        return dep.get("status") == "blocked"
    if op == "result_contains":
        return str(rif.get("value") or "") in str(dep.get("result") or "")
    return False


def apply_conditions(parent_id: str) -> list:
    """CONDITIONAL_BRANCH: этап с run_if, чьи deps выполнены, пропускается
    (done + stage_skipped), если предикат не выполнен. Повтор до стабильности
    (пропуск может закрыть/открыть следующие условия)."""
    skipped: list = []
    for _ in range(10):
        sts = stages(parent_id)
        by_name = _name_index(sts)
        changed = False
        for t in sts:
            rif = t.get("run_if")
            if not isinstance(rif, dict) or t.get("status") != "open":
                continue
            if not deps_satisfied(t, by_name):
                continue
            if _eval_run_if(rif, by_name):
                continue  # условие выполнено — этап ждёт обычного запуска
            store.update_task(t["id"], status="done", stage_skipped=True,
                              result="пропущен: условие run_if не выполнено")
            store.append_log(t["id"], "⏭ Этап пропущен: run_if не выполнен")
            skipped.append(t["id"])
            changed = True
        if not changed:
            break
    return skipped


def _eval_rework_if(rif: dict, task: dict) -> bool:
    """Предикат rework_if над собственным завершением этапа (T415)."""
    op = str(rif.get("op") or "").strip().lower()
    if op == "succeeded":
        return task.get("status") == "done" and not task.get("stage_skipped")
    if op == "failed":
        return task.get("status") == "blocked"
    if op == "result_contains":
        return str(rif.get("value") or "") in str(task.get("result") or "")
    return False


def apply_rework(parent_id: str, done_stage_id: str) -> list:
    """REWORK_LOOPS (T415): этап с rework (цели) + rework_if (условие над
    своим завершением) возвращает целевые этапы на доработку. Цель
    переоткрывается (open, rework_count+1, обратная связь — результат
    проверяющего этапа в заметки и лог), весь downstream цели сбрасывается
    в open (клиринг result/stage_skipped/approval_required). Предел —
    max_rework цели (по умолчанию 3); после него цель блокируется.
    Возвращает список id переоткрытых/сброшенных этапов."""
    stage = store.read_task(done_stage_id) or {}
    targets = stage.get("stage_rework") or []
    rif = stage.get("stage_rework_if")
    if not targets or not isinstance(rif, dict):
        return []
    if stage.get("status") not in ("done", "blocked"):
        return []
    if stage.get("stage_skipped"):
        return []
    if not _eval_rework_if(rif, stage):
        return []
    sts = stages(parent_id)
    by_name = _name_index(sts)
    sname = str(stage.get("stage_name") or done_stage_id)
    feedback = str(stage.get("result") or "").strip()[:800] \
        or "замечания не указаны"
    reopened: list = []
    overflow: list = []  # цели, заблокированные по пределу доработок
    for raw in targets:
        target = by_name.get(str(raw).strip())
        if not target or target["id"] == done_stage_id:
            continue
        try:
            count = int(target.get("rework_count") or 0) + 1
        except (TypeError, ValueError):
            count = 1
        try:
            limit = max(1, int(target.get("max_rework") or 3))
        except (TypeError, ValueError):
            limit = 3
        tname = str(target.get("stage_name") or target["id"])
        if count > limit:
            store.update_task(
                target["id"], status="blocked",
                result="предел доработок (%d): этап «%s» снова не принят"
                       % (limit, sname))
            store.append_log(
                target["id"],
                "⛔ Этап «%s» заблокирован: предел доработок (%d) — «%s»"
                % (tname, limit, feedback[:120]))
            overflow.append(tname)
            continue
        store.update_task(
            target["id"], status="open", rework_count=count,
            result=None, stage_skipped=False, approval_required=False)
        store.append_note(
            target["id"],
            "[rework] Доработка %d/%d — возврат от этапа «%s»: %s"
            % (count, limit, sname, feedback))
        store.append_log(
            target["id"],
            "↩ Возврат на доработку %d/%d от этапа «%s»: %s"
            % (count, limit, sname, feedback[:160]))
        reopened.append(target["id"])
    if overflow:  # предел доработок — решение владельца (голосом, T415)
        _speak_owner(parent_id)
    if not reopened:
        return []
    reset = _reset_downstream(parent_id, reopened)
    return sorted(reset | set(reopened))


def _reset_downstream(parent_id: str, reopened_ids: list[str]) -> set:
    """Сброс downstream переоткрытых этапов: всё ниже по deps идёт заново
    (очищаются результаты, пропуски run_if и ожидания апрува) — включая
    завершённые downstream-этапы, их результаты более недействительны.
    Возвращает множество id сброшенных этапов."""
    sts = stages(parent_id)
    id_by_name = {str(t.get("stage_name") or ""): t["id"] for t in sts}
    deps_by_name = {str(t.get("stage_name") or ""): list(t.get("stage_deps") or [])
                    for t in sts}
    reset: set = set()
    frontier = [str(t.get("stage_name") or "") for t in sts
                if t["id"] in set(reopened_ids)]
    seen: set = set()
    while frontier:
        nm = frontier.pop()
        if not nm or nm in seen:
            continue
        seen.add(nm)
        for child, deps in deps_by_name.items():
            if any(parse_dep(d)[0] == nm for d in deps) and child not in seen:
                frontier.append(child)
    for cn in sorted(seen):
        cid = id_by_name.get(cn)
        if not cid or cid in set(reopened_ids):
            continue
        store.update_task(cid, status="open", result=None,
                          stage_skipped=False, approval_required=False)
        store.append_log(cid, "↺ Этап «%s» сброшен на перезапуск "
                              "(возврат цели на доработку)" % cn)
        reset.add(cid)
    return reset


def _mark_pending_approvals(parent_id: str) -> list:
    """HUMAN_APPROVAL: готовые (deps выполнены) этапы в open переводятся в
    blocked + approval_required — ожидают решения владельца. Очередь такие
    этапы не выдаёт (is_runnable)."""
    from server import queue_service
    sts = stages(parent_id)
    by_name = _name_index(sts)
    out: list = []
    for t in sts:
        if t.get("stage_type") != "approval" or t.get("status") != "open":
            continue
        if not deps_satisfied(t, by_name):
            continue
        store.update_task(t["id"], status="blocked", approval_required=True)
        store.append_log(t["id"], "⏸ Этап ожидает подтверждения владельца "
                                  "(HUMAN_APPROVAL)")
        try:
            queue_service.append_history(t["id"], from_status="open",
                                         to_status="blocked", actor="workflow",
                                         reason="waiting approval")
        except (KeyError, OSError):
            pass
        out.append(t["id"])
    if out:  # T415: голосом «Требуется ручное действие по задаче …»
        _speak_owner(parent_id)
    return out


# --- T516 (Этап 04.4): Adaptive Planning — корректировка плана по итогам ----
# Агент обнаружил новое обстоятельство -> предложил изменение -> система
# проверила зависимости и бюджет -> план обновился БЕЗ повреждения
# завершённых этапов. Это операция над КОНКРЕТНЫМ Workflow Run (задачей-
# родителем); правка опубликованного Skill — другая операция (skills API).

_UPDATABLE_FIELDS = ("text", "runner", "needs", "join")


def amend_stages(parent_id: str, additions: list | None = None,
                 updates: list | None = None) -> dict:
    """Адаптивная корректировка плана конкретного запуска workflow:
      - additions: новые этапы [{name, text, deps, join, runner, needs}]
        (deps могут ссылаться и на существующие этапы);
      - updates: [{name|id, text?, runner?, needs?, join?, deps?}] — правка
        ТОЛЬКО ещё не начатых этапов (open).
    Завершённые (done/blocked/dropped) и идущие (in_progress) этапы
    изменить нельзя — ValueError. Циклы в обновлённом графе отклоняются.
    Возвращает {"added": [...id], "updated": [...id]}.
    """
    parent = store.read_task(parent_id)
    if not parent:
        raise KeyError(parent_id)
    sts = stages(parent_id)
    if not sts:
        raise ValueError("у задачи нет этапов workflow")
    additions = additions or []
    updates = updates or []
    existing_names = [str(t.get("stage_name") or "") for t in sts]
    existing_ids = [str(t.get("stage_id") or "") for t in sts]
    by_key = _name_index(sts)
    added: list[str] = []
    updated: list[str] = []

    # 1) обновления существующих этапов (только не начатые)
    for u in updates:
        if not isinstance(u, dict):
            raise ValueError("updates: элементы — объекты")
        key = str(u.get("id") or u.get("name") or "").strip()
        target = by_key.get(key)
        if not target:
            raise ValueError("update: неизвестный этап «%s»" % key)
        if target.get("status") != "open":
            raise ValueError(
                "этап «%s» в статусе %s — завершённые и идущие этапы "
                "план не меняет (защита сделанной работы)"
                % (key, target.get("status")))
        fields = {}
        text_changed = False
        if "text" in u and str(u.get("text") or "").strip():
            # текст этапа живёт в теле задачи, а не во frontmatter
            store.set_task_text(target["id"], str(u["text"]).strip())
            text_changed = True
        if "join" in u:
            fields["stage_join"] = str(u.get("join") or "all")
        if "runner" in u:
            fields["runner"] = u.get("runner") or None
        if "needs" in u:
            fields["needs"] = u.get("needs") or None
        if "deps" in u:
            new_deps = [str(d).strip() for d in (u.get("deps") or [])
                        if str(d).strip()]
            for d in new_deps:
                dn = parse_dep(d)[0]
                if dn not in (set(existing_names) | set(existing_ids)):
                    raise ValueError("update «%s»: неизвестная зависимость "
                                     "«%s»" % (key, dn))
            fields["stage_deps"] = new_deps
        if fields or text_changed:
            if fields:
                store.update_task(target["id"], **fields)
            store.append_log(target["id"],
                             "✎ План скорректирован (adaptive planning)")
            updated.append(target["id"])

    # 2) защита графа от циклов после обновлений
    refreshed = stages(parent_id)
    graph = {str(t.get("stage_name") or ""):
             [parse_dep(d)[0] for d in (t.get("stage_deps") or [])]
             for t in refreshed}
    cyc = _find_cycle(graph)
    if cyc:
        raise ValueError("обновление создаёт цикл зависимостей: %s"
                         % " -> ".join(cyc))

    # 3) добавления новых этапов (children расширяется, нумерация продолжается)
    if additions:
        for s in additions:
            if not isinstance(s, dict) or not str(s.get("name") or "").strip():
                raise ValueError("additions: каждый этап требует имя")
            nm = str(s["name"]).strip()
            if nm in existing_names:
                raise ValueError("additions: имя «%s» уже есть в графе" % nm)
        specs = []
        for s in additions:
            spec = dict(s)
            spec.setdefault("text", "")
            specs.append(spec)
        # create_stages требует родителя без детей — используем прямой путь:
        # создаём этапы тем же кодом через временный приём «children+add»
        parent_children = list(parent.get("children") or [])
        next_index = len(parent_children) + 1
        for i, spec in enumerate(specs, next_index):
            _append_stage(parent_id, parent, spec, i)
            added.append(spec["name"])
        # повторная проверка ацикличности с учётом добавленных
        refreshed = stages(parent_id)
        graph = {str(t.get("stage_name") or ""):
                 [parse_dep(d)[0] for d in (t.get("stage_deps") or [])]
                 for t in refreshed}
        cyc = _find_cycle(graph)
        if cyc:
            raise ValueError("добавление создаёт цикл зависимостей: %s"
                             % " -> ".join(cyc))
    if added or updated:
        store.append_log(
            parent_id,
            "✎ Adaptive planning: план скорректирован (+%d этапов, %d "
            "обновлено); завершённые этапы не тронуты"
            % (len(added), len(updated)))
    return {"added": added, "updated": updated}


def _append_stage(parent_id: str, parent: dict, spec: dict, index: int) -> str:
    """Добавление одного этапа в существующий граф (adaptive planning).
    deps должны ссылаться на уже известные имена/id (проверяется)."""
    name = str(spec["name"]).strip()
    known = set(str(t.get("stage_name") or "") for t in stages(parent_id))
    known |= set(str(t.get("stage_id") or "") for t in stages(parent_id))
    deps = [str(d).strip() for d in (spec.get("deps") or []) if str(d).strip()]
    bad = [d for d in deps if parse_dep(d)[0] not in known]
    if bad:
        raise ValueError("этап %r: неизвестные зависимости: %s"
                         % (name, ", ".join(bad)))
    if name in known:
        raise ValueError("этап %r уже существует" % name)
    stype = str(spec.get("stage_type") or spec.get("type") or "agent")
    text = _ensure_ready_when(str(spec.get("text") or "").strip()
                              or "Этап «%s»" % name)
    t = store.create_task(
        text=text,
        source=parent.get("source") or "web",
        importance=parent.get("importance") or "normal",
        tags=list(parent.get("tags") or []) + ["subtask", "stage"],
        needs=spec.get("needs") or parent.get("needs"),
        runner=spec.get("runner") or parent.get("runner"),
        allow_duplicate=True,
    )
    store.update_task(
        t["id"], parent=parent_id, part_index=index, subtask=True,
        stage_name=name,
        stage_id=str(spec.get("stage_id") or spec.get("id") or "").strip()
                 or None,
        stage_deps=deps,
        stage_join=str(spec.get("join") or "all"),
        run_if=spec.get("run_if") or None,
        trace_id=store.root_task_id(parent_id),
        intent=_inherited_intent(parent_id))
    store.append_log(t["id"], "＋ Этап добавлен adaptive planning-ом")
    children = list((store.read_task(parent_id) or {}).get("children") or [])
    children.append(t["id"])
    store.update_task(parent_id, children=children)
    return t["id"]


# --- T516 (Этап 04.2): адресные повторные запуски и Resume после сбоя --------

def rerun_stage(parent_id: str, name: str) -> dict:
    """Адресный перезапуск одного этапа (по имени или stage_id): этап и его
    downstream возвращаются в open; завершённые независимые этапы НЕ
    повторяются (план не повторяет сделанную работу)."""
    target = None
    for t in stages(parent_id):
        if ((t.get("stage_name") or "").strip() == str(name).strip()
                or (t.get("stage_id") or "").strip() == str(name).strip()):
            target = t
            break
    if not target:
        raise KeyError(name)
    if target.get("status") not in _TERMINAL:
        raise ValueError("этап «%s» ещё не завершён (статус %s) — перезапуск "
                         "не нужен" % (name, target.get("status")))
    store.update_task(target["id"], status="open", result=None,
                      stage_skipped=False, approval_required=False)
    store.append_log(target["id"], "↻ Адресный перезапуск этапа (по запросу)")
    reset = _reset_downstream(parent_id, [target["id"]])
    store.append_log(parent_id,
                     "↻ Перезапуск этапа «%s» (+%d зависимых сброшено)"
                     % (name, len(reset)))
    return {"rerun": target["id"], "downstream_reset": sorted(reset)}


def retry_failed(parent_id: str) -> dict:
    """Resume после сбоя: все blocked-этапы возвращаются в open (downstream
    пересчитается хуком завершения). Завершённые done-этапы не трогаются."""
    reopened: list[str] = []
    for t in stages(parent_id):
        if t.get("status") == "blocked" and not t.get("approval_required"):
            store.update_task(t["id"], status="open", result=None,
                              stage_skipped=False)
            store.append_log(t["id"], "↻ Возобновление после сбоя: этап "
                                      "возвращён в очередь")
            reopened.append(t["id"])
    if reopened:
        p = store.read_task(parent_id) or {}
        if p.get("paused"):
            store.update_task(parent_id, paused=False)
            store.append_log(parent_id, "▶ Процесс возобновлён (снят с паузы)")
    return {"reopened": reopened}


def _speak_owner(task_id: str) -> None:
    """Голосовое уведомление владельца (T415, уточнение 20:22) — фон."""
    try:
        import threading
        from server import notify
        threading.Thread(target=notify.speak_owner_action, args=(task_id,),
                         daemon=True).start()
    except Exception:
        pass


def is_approval_waiting(task: dict) -> bool:
    return (str(task.get("stage_type") or "") == "approval"
            and bool(task.get("approval_required"))
            and task.get("status") == "blocked")


# --- T516 (Этап 04.5): бюджеты автономности workflow -------------------------
# Лимиты хранятся на родителе (workflow_budget, ставится launch_stages).
# Очередь (is_runnable) и тик обслуживания не выдают новые этапы, когда
# бюджет исчерпан; порог confirm_after переводит дальнейшие этапы в
# ожидание решения владельца (через decide_stage с approve/reject).

_TERMINAL = ("done", "blocked", "dropped")


def _budget_of(parent_id: str) -> dict:
    p = store.read_task(str(parent_id or "")) or {}
    b = p.get("workflow_budget")
    return b if isinstance(b, dict) else {}


def budget_block_reason(task: dict) -> str | None:
    """Почему этап нельзя выдавать по бюджету родителя (None = можно)."""
    parent_id = task.get("parent")
    if not parent_id:
        return None
    b = _budget_of(parent_id)
    if not b:
        return None
    sts = stages(str(parent_id))
    status = task.get("status")
    # параллельность: уже идущих не меньше лимита (новые не выдаём)
    mp = b.get("max_parallel")
    if isinstance(mp, int) and status == "open":
        running = sum(1 for t in sts if t.get("status") == "in_progress")
        if running >= mp:
            return "бюджет параллельности исчерпан (%d/%d)" % (running, mp)
    # повторы: суммарный предел retry по всем этапам
    mr = b.get("max_retries")
    if isinstance(mr, int) and mr > 0 and status == "open":
        used = sum(int(t.get("retry_count") or 0) + int(t.get("rework_count")
                                                      or 0) for t in sts)
        if used >= mr:
            return "бюджет повторов исчерпан (%d/%d)" % (used, mr)
    # время: с запуска процесса (workflow_started или created) прошло больше
    # лимита timeout_s
    ts = b.get("timeout_s")
    if isinstance(ts, int) and ts > 0 and status == "open":
        p = store.read_task(str(parent_id)) or {}
        started = str(p.get("workflow_started") or p.get("created") or "")
        try:
            from datetime import datetime, timezone
            t0 = datetime.fromisoformat(started.replace("Z", "+00:00"))
            age = (datetime.now(timezone.utc) - t0).total_seconds()
            if age > ts:
                return "бюджет времени исчерпан (%d > %d с)" % (age, ts)
        except (ValueError, TypeError):
            pass
    return None


def apply_confirm_gate(parent_id: str) -> list:
    """Порог подтверждения (confirm_after): когда завершённых этапов не
    меньше порога, открытые agent-этапы переводятся в ожидание владельца
    (blocked + approval_required). Решение — decide_stage: approve
    продолжает процесс (этап снова open), reject останавливает его."""
    from server import queue_service
    b = _budget_of(parent_id)
    ca = b.get("confirm_after")
    if not isinstance(ca, int) or ca <= 0:
        return []
    sts = stages(parent_id)
    done = sum(1 for t in sts if t.get("status") == "done")
    if done < ca:
        return []
    by_name = _name_index(sts)
    gated: list = []
    for t in sts:
        if t.get("status") != "open" or t.get("stage_type"):
            continue  # служебные типы не гейтим (tool/gate сами завершатся)
        if not deps_satisfied(t, by_name):
            continue
        store.update_task(t["id"], status="blocked", approval_required=True)
        store.append_log(t["id"],
                         "⏸ Порог подтверждения (%d этапов готово): "
                         "ожидается решение владельца" % done)
        try:
            queue_service.append_history(t["id"], from_status="open",
                                         to_status="blocked", actor="workflow",
                                         reason="confirm gate")
        except (KeyError, OSError):
            pass
        gated.append(t["id"])
    if gated:
        _speak_owner(parent_id)
    return gated


def decide_stage(parent_id: str, name: str, decision: str,
                 comment: str = "") -> dict:
    """Решение владельца по HUMAN_APPROVAL-этапу: approve -> done (и далее
    on_step_done: разблокируются зависимые этапы), reject -> open (доработка,
    комментарий уходит в чат этапа).
    Для confirm-gate этапов (T516: обычный агент-этап, остановленный порогом
    подтверждения) наоборот: approve -> этап снова open (процесс продолжён),
    reject -> процесс ставится на паузу."""
    from server import queue_service
    decision = str(decision or "").strip().lower()
    if decision not in ("approve", "reject"):
        raise ValueError("decision: approve|reject")
    target = None
    for t in stages(parent_id):
        if ((t.get("stage_name") or "").strip() == str(name).strip()
                or (t.get("stage_id") or "").strip() == str(name).strip()):
            target = t
            break
    if not target:
        raise KeyError(name)
    stype = str(target.get("stage_type") or "")
    if stype != "approval" and not target.get("approval_required"):
        raise ValueError("этап «%s» не ожидает решения владельца" % name)
    tid = target["id"]
    if stype == "approval":
        if decision == "approve":
            if target.get("status") != "blocked":
                raise ValueError("этап не ожидает подтверждения (статус %s)"
                                 % target.get("status"))
            store.update_task(tid, status="done", approval_required=False,
                              result=("одобрено владельцем"
                                      + (": " + comment if comment else "")))
            store.append_log(tid, "✅ Владелец подтвердил этап")
            queue_service.append_history(tid, from_status="blocked",
                                         to_status="done", actor="owner",
                                         reason="approval"
                                                + (": " + comment if comment else ""))
            on_step_done(tid)
            return store.read_task(tid)
        store.update_task(tid, status="open", approval_required=False)
        store.append_log(tid, "↩ Владелец отклонил результат этапа — доработка")
        if comment:
            store.append_note(tid, "[владелец] Замечание к этапу: " + comment)
        queue_service.append_history(tid, from_status="blocked",
                                     to_status="open", actor="owner",
                                     reason="reject"
                                            + (": " + comment if comment else ""))
        return store.read_task(tid)
    # confirm-gate (обычный этап, остановленный бюджетом подтверждения)
    if decision == "approve":
        store.update_task(tid, status="open", approval_required=False)
        store.append_log(tid, "✅ Владелец разрешил продолжение процесса")
        queue_service.append_history(tid, from_status="blocked",
                                     to_status="open", actor="owner",
                                     reason="confirm continue")
        return store.read_task(tid)
    store.update_task(parent_id, paused=True)
    store.append_log(parent_id,
                     "⏸ Владелец отклонил продолжение — процесс на паузе"
                     + (": " + comment if comment else ""))
    queue_service.append_history(parent_id, from_status="in_progress",
                                 to_status="in_progress", actor="owner",
                                 reason="confirm reject (pause)")
    return store.read_task(parent_id)


def cancel_workflow(parent_id: str, actor: str = "owner") -> dict:
    """Остановка процесса (§27): незавершённые этапы -> dropped, родитель ->
    dropped с итогом. Завершённые (done/blocked) этапы остаются в истории
    (результаты и артефакты не теряются)."""
    from server import queue_service
    parent = store.read_task(parent_id)
    if not parent:
        raise KeyError(parent_id)
    sts = stages(parent_id)
    if not sts:
        raise ValueError("у задачи нет этапов workflow")
    terminal = ("done", "blocked", "dropped")
    cancelled: list[str] = []
    for t in sts:
        if t.get("status") in terminal:
            continue
        prev = str(t.get("status") or "open")
        store.update_task(t["id"], status="dropped",
                          result="этап отменён: процесс остановлен",
                          approval_required=False)
        store.append_log(t["id"],
                         "⏹ Этап отменён: процесс остановлен владельцем")
        try:
            queue_service.append_history(
                t["id"], from_status=prev, to_status="dropped",
                actor=actor, reason="workflow cancel")
        except (KeyError, OSError):
            pass
        cancelled.append(t["id"])
    store.update_task(parent_id, status="dropped",
                      result="процесс остановлен (отменено этапов: %d из %d)"
                             % (len(cancelled), len(sts)))
    store.append_log(parent_id, "⏹ Workflow остановлен владельцем")
    try:
        queue_service.append_history(
            parent_id, from_status=str(parent.get("status") or "open"),
            to_status="dropped", actor=actor, reason="workflow cancel")
    except (KeyError, OSError):
        pass
    # T622 (P1 из T558): этапы уже закрыты выше, но у этапа могут быть свои
    # открытые потомки (вложенные подзадачи) — закрываем их каскадом
    try:
        from server import plan
        plan.superseed_children(parent_id, actor=actor,
                                reason="родитель закрыт (workflow отменён)")
    except (KeyError, OSError, ValueError):
        pass
    return {"cancelled": cancelled, "total": len(sts)}


def set_workflow_paused(parent_id: str, paused: bool) -> dict:
    """Пауза/возобновление процесса (§27): paused у родителя. Этапы на паузе
    не выдаются очередью (is_runnable) и не исполняются тиком."""
    parent = store.read_task(parent_id)
    if not parent:
        raise KeyError(parent_id)
    if not stages(parent_id):
        raise ValueError("у задачи нет этапов workflow")
    store.update_task(parent_id, paused=bool(paused))
    store.append_log(parent_id,
                     "⏸ Workflow поставлен на паузу" if paused
                     else "▶ Workflow возобновлён")
    return {"task_id": parent_id, "paused": bool(paused)}


def _stage_script_path(task: dict):
    """Путь к скрипту этапа (scripts/ навыка родителя) или None."""
    script_rel = str(task.get("stage_script") or "").strip()
    if not script_rel or _bad_script_path(script_rel):
        return None
    parent = store.read_task(str(task.get("parent") or "")) or {}
    slug = str(parent.get("skill") or "").strip()
    if not slug:
        return None
    cand = store._skill_dir(store._safe_slug(slug)) / "scripts" / script_rel
    return cand if cand.exists() else None


def run_tool_stage(task_id: str) -> bool:
    """TOOL_ACTION / QUALITY_GATE: детерминированное исполнение этапа
    скриптом навыка (fastpath, без LLM). exit 0 -> done (gate — «пройден»),
    иначе -> blocked (этап провален). Возвращает True, если этап обработан;
    False — не тот тип/скрипт или аренда у другого исполнителя."""
    from server import leases, queue_service
    t = store.read_task(task_id) or {}
    stype = str(t.get("stage_type") or "")
    if stype not in ("tool", "gate"):
        return False
    script = _stage_script_path(t)
    if script is None:
        store.update_task(task_id, status="blocked",
                          result="скрипт этапа не найден: "
                                 + str(t.get("stage_script") or ""))
        store.append_log(task_id, "⏹ tool-stage: скрипт не найден")
        on_step_done(task_id)
        return True
    try:
        leases.claim(task_id, "fastpath", pid=0)
    except Exception:
        return False
    queue_service.append_history(task_id, from_status="open",
                                 to_status="in_progress", actor="fastpath",
                                 reason="claim stage script")
    store.append_log(task_id, "▶ Этап взят fastpath: scripts/"
                              + str(t.get("stage_script")))
    # §30/§34: типизированные события инструментального звена трассировки
    try:
        events_mod.emit("STEP_STARTED", task_id=task_id,
                        payload=dict(stage=t.get("stage_name"),
                                     stage_type=stype,
                                     script=str(t.get("stage_script"))))
    except Exception:
        pass
    timeout_s = 300
    try:
        timeout_s = max(5, int(t.get("timeout_s") or 300))
    except (TypeError, ValueError):
        pass
    cwd = "."
    try:
        cwd = str(script.parents[4])
    except IndexError:
        pass
    timed_out = False
    out = err = ""
    proc = subprocess.Popen(["bash", str(script)], stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, text=True, cwd=cwd,
                            start_new_session=True)
    try:
        out, err = proc.communicate(timeout=timeout_s)
    except subprocess.TimeoutExpired:
        timed_out = True
        try:
            os.killpg(proc.pid, 9)
        except (OSError, ValueError):
            pass
        try:
            out, err = proc.communicate(timeout=10)
        except (OSError, ValueError):
            out, err = "", ""
    code = proc.poll()
    out = (out or "").strip()
    if timed_out:
        status = "blocked"
        result = "таймаут %d с" % timeout_s
    elif code != 0:
        status = "blocked"
        result = ("скрипт завершился с кодом %s; stderr: %s"
                  % (code, (err or "").strip()[-300:]))
    else:
        status = "done"
        result = out or ("gate: пройден" if stype == "gate" else "ок")
    # §30: STEP_TOOL_EXECUTED / STEP_GATE_* + STEP_FAILED при провале
    try:
        if stype == "tool":
            events_mod.emit("STEP_TOOL_EXECUTED", task_id=task_id,
                            payload=dict(script=str(t.get("stage_script")),
                                         exit_code=code,
                                         status=status, result=result[:300]))
        elif status == "done":
            events_mod.emit("STEP_GATE_PASSED", task_id=task_id,
                            payload=dict(script=str(t.get("stage_script"))))
        else:
            events_mod.emit("STEP_GATE_FAILED", task_id=task_id,
                            payload=dict(script=str(t.get("stage_script")),
                                         result=result[:300]))
        if status == "blocked":
            events_mod.emit("STEP_FAILED", task_id=task_id,
                            payload=dict(stage=t.get("stage_name"),
                                         status=status, result=result[:300]))
    except Exception:
        pass
    # §39.2 Retry: проваленный tool/gate-этап возвращается в open, пока не
    # исчерпан max_retries (retry_count инкрементируется на каждую попытку).
    if status == "blocked":
        try:
            max_retries = max(0, int(t.get("max_retries") or 0))
        except (TypeError, ValueError):
            max_retries = 0
        retry_count = int(t.get("retry_count") or 0)
        if retry_count < max_retries:
            ok = queue_service.finish_fastpath(
                task_id, status="open",
                result="retry %d/%d: %s" % (retry_count + 1, max_retries,
                                            result[:180]))
            if ok:
                store.update_task(task_id, retry_count=retry_count + 1)
                store.append_log(
                    task_id, "↻ Этап (%s) провален, повтор %d/%d: %s"
                    % (stype, retry_count + 1, max_retries, result[:150]))
                return True  # этап снова open — on_step_done не вызывается
    ok = queue_service.finish_fastpath(task_id, status=status,
                                       result=result[:2000])
    if not ok:
        return True
    if status == "done":
        store.append_log(task_id, "⚡ Этап (%s) выполнен скриптом: %s"
                         % (stype, out[:120] or "ok"))
    else:
        store.append_log(task_id, "⏹ Этап (%s) провален: %s"
                         % (stype, result[:200]))
    on_step_done(task_id)
    return True


def maintenance_tick(sync: bool = False) -> dict:
    """Тик обслуживания workflow (вызывается планировщиком): запуск готовых
    tool/gate-этапов скриптом, перевод готовых approval-этапов в ожидание
    владельца, пропуск этапов по run_if. sync=True — исполнять скрипты
    в вызывающем потоке (тесты/отладка); штатно — в daemon-потоках.
    Возвращает сводку."""
    started: list = []
    approvals: list = []
    skipped: list = []
    parent_ids = set()
    for t in store.list_tasks():
        if not (t.get("stage_type") or t.get("run_if")):
            continue
        pid = str(t.get("parent") or "")
        if pid:
            parent_ids.add(pid)
    for pid in sorted(parent_ids):
        try:
            if (store.read_task(pid) or {}).get("paused"):
                continue  # §27: процесс на паузе — тик его не обслуживает
            skipped.extend(apply_conditions(pid))
            approvals.extend(_mark_pending_approvals(pid))
            approvals.extend(apply_confirm_gate(pid))
            sts = stages(pid)
            by_name = _name_index(sts)
            for t in sts:
                if t.get("status") != "open":
                    continue
                st = str(t.get("stage_type") or "")
                if st not in ("tool", "gate"):
                    continue
                if budget_block_reason(t):  # T516: бюджет автономности
                    continue
                if not deps_satisfied(t, by_name) or t["id"] in started:
                    continue
                started.append(t["id"])
                if sync:
                    run_tool_stage(t["id"])
                else:
                    import threading
                    threading.Thread(target=run_tool_stage, args=(t["id"],),
                                     daemon=True).start()
        except (KeyError, OSError, ValueError):
            continue
    try:
        from server import compute as _compute
        compute_swept = _compute.sweep_jobs()
    except Exception:
        compute_swept = []
    return {"started": started, "approvals": approvals, "skipped": skipped,
            "compute_swept": compute_swept,
            "quality": quality.maintenance_tick(sync=sync)}
