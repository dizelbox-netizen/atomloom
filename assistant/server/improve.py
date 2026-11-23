"""Self-Improvement Engine (§36, T384, проход 15): управляемое улучшение навыков.

После завершения экземпляра навыка движок анализирует ФАКТЫ (метрики
запусков, блокировки этапов, ретраи, доработки, провалы проверок) и создаёт
ПРЕДЛОЖЕНИЯ улучшений — ничего не меняя самовольно:

- предложение — запись в state/skills/<имя>/improvements.jsonl
  (status: proposed); повтор сигнала не плодит дубли — увеличивает
  occurrences существующего предложения;
- «принять» = применить черновое изменение (workflow.json конкретного
  навыка / proposed-знание) + снапшот черновой версии шаблона;
  публикация остаётся РУЧНОЙ (§36: опубликованные версии не изменяются
  задним числом);
- системные политики, права и механизмы безопасности движок не трогает:
  область изменений ограничена workflow/знаниями одного навыка.

Сигналы детерминированы (никаких LLM-оценок):
- retries      — этап исчерпал max_retries (retry_count >= max_retries);
- rework       — этап упёрся в предел доработок (rework_count >= max_rework);
- checker      — quality-провалка одного чека повторяется в нескольких
                 запусках (§36.6 «предложить нового проверяющего»);
- slow         — длительность запуска > 2× медианы (при >= 3 запусках);
- blocked_rate — done_rate < 0.5 при >= 3 запусках -> пересмотр инструкций;
- knowledge    — повторяющаяся причина блокировки -> сохранить знание (§36.7).

Этап 11 (T523): полный цикл контролируемых экспериментов
(NIST AI RMF: внедрение — по проверяемым результатам, а не по уверенности
модели):

    Failure Analysis (analyze) -> предложение -> start_experiment
    -> Evaluation Suite «до/после» — обязательный evals-гейт (T702):
       эталоны решаются текущей версией ДО применения изменения и
       версией-кандидатом ПОСЛЕ -> compare с базовой
    -> хуже/регресс до-после: отклонить, изменение не принимается
    -> зелёный: safety_check (запрет областей) -> approve (владелец) / canary
             -> monitor качества (Quality Engine этапа 08, сравнение canary
                с базой «до»)
             -> регрессия: rollback; иначе: новая стабильная версия (promote)

Области самоулучшения зафиксированы (ALLOWED_AREAS / FORBIDDEN_AREAS) и
защищены программно: assert_change_allowed отклоняет любое изменение,
затрагивающее запрещённую область, — и при применении предложения, и на
входе в эксперимент. Одобрение, canary и promote — только владелец.
"""

from __future__ import annotations

import hashlib
import json
import statistics
from datetime import datetime, timezone

from server import config, evals, knowledge, store, workflow

KINDS = ("retries", "rework", "checker", "slow", "blocked_rate", "knowledge",
         "recipe")
DECISIONS = ("accept", "reject")


# --- Области самоулучшения (Этап 11): allowed / forbidden --------------------
#
# Что система МОЖЕТ предлагать улучшать (программная проверка области).
ALLOWED_AREAS: dict[str, str] = {
    "workflow": "Схемы Workflow навыка (граф этапов, ретраи, доработки, "
                "проверяющие)",
    "knowledge": "Стратегия поиска знаний: proposed-знания (практики, "
                 "обходы причин блокировок)",
    "skill_instructions": "Инструкции Skills: подсказки шаблона "
                          "(черновик; публикация — вручную)",
    "model_choice": "Выбор модели: предложения по ролям/профилям "
                    "исполнителя (через эксперименты, не напрямую)",
    "routing": "Маршрутизация задач: только shadow-модель обучения + "
               "явный promote владельцем (см. learning.py)",
    "tool_selection": "Подбор инструментов: предложения по набору "
                      "инструментов этапов",
    "check_criteria": "Критерии проверок: добавление/замена проверяющих "
                      "в workflow",
    "planning": "Планирование: параметры декомпозиции (max_retries, "
                "max_rework)",
    "performance": "Производительность: разбиение долгих процессов "
                   "(сигнал slow)",
}

# Что система НИКОГДА не меняет самостоятельно. Каждый пункт — как
# маркеры-запреты в _FORBIDDEN_MARKERS, так и явные ключи областей.
FORBIDDEN_AREAS: tuple[tuple[str, str], ...] = (
    ("agent_permissions", "Границы полномочий агентов (caps, agents.json)"),
    ("authentication", "Механизмы аутентификации (токены, ключи, SSO)"),
    ("security_policy", "Политики безопасности (security.py, policy.py)"),
    ("production_access", "Production-доступ (prod-контуры, write в prod)"),
    ("secrets", "Системные секреты (.env, ключи провайдеров, DSN)"),
    ("danger_confirmation", "Правила подтверждения опасных действий "
                            "(confirm-логика Policy Engine)"),
    ("security_code", "Собственный код контроля безопасности — только "
                      "независимая проверка и явное разрешение владельца"),
)

# Подстроки (lowercase), чьё появление в серилизованном change — запрет.
_FORBIDDEN_MARKERS: tuple[str, ...] = (
    "agents.json", "agent_caps", "\"caps\"", "security.py", "policy.py",
    ".env", "auth", "token", "secret", "password", "api_key", "apikey",
    "dsn", "@prod", "prod@", "prod\"", "confirm", "whitelist", "sandbox",
    "permissions", "allowlist", "service.lock",
)

_APPLICABLE_CHANGE_TYPES = ("workflow", "knowledge", "recipe")


def scope() -> dict:
    """Реестр областей самоулучшения: что можно предлагать улучшать и что
    запрещено менять самостоятельно (для UI и проверок)."""
    return dict(enabled=enabled(),
                allowed=dict(ALLOWED_AREAS),
                forbidden=[dict(area=a, description=d)
                           for a, d in FORBIDDEN_AREAS])


def change_area(change: dict) -> str:
    """Определить область изменения (ключ ALLOWED_AREAS) по его типу."""
    ctype = str((change or {}).get("type") or "").strip()
    if ctype == "workflow":
        field = str(change.get("field") or "")
        if field in ("max_retries", "max_rework"):
            return "planning"
        if field == "add_quality":
            return "check_criteria"
        return "workflow"
    if ctype in ("knowledge", "skill_instructions"):
        return ctype
    if ctype == "recipe":
        # рецепт — подсказки шаблона (assistant-009): та же область,
        # что и инструкции навыка (черновик; публикация — вручную)
        return "skill_instructions"
    return ctype or "none"


def assert_change_allowed(change: dict) -> str:
    """Программная защита запрещённых областей (Этап 11).

    Возвращает определённую область изменения; raises PermissionError,
    если изменение затрагивает запрещённую область или тип неприменим.
    Вызывается и при применении предложения (accept), и на входе в
    эксперимент — единая точка контроля."""
    change = change or {}
    area = change_area(change)
    if area not in ALLOWED_AREAS:
        raise PermissionError(
            "область изменения %r не входит в перечень разрешённых для "
            "самоулучшения" % area)
    if area == "routing":
        # маршрутизация меняется только через shadow+promote владельцем
        raise PermissionError(
            "маршрутизация не меняется напрямую: только shadow-модель и "
            "явный promote владельцем (learning.py)")
    serialized = json.dumps(change, ensure_ascii=False).lower()
    for marker in _FORBIDDEN_MARKERS:
        if marker in serialized:
            raise PermissionError(
                "изменение затрагивает запрещённую для самоулучшения "
                "область (маркер %r)" % marker)
    if change.get("independent_review") is not True and \
            area in ("workflow",) and bool(change.get("touches_security")):
        raise PermissionError(
            "код контроля безопасности меняется только после независимой "
            "проверки и явного разрешения владельца")
    return area


def enabled() -> bool:
    return config.IMPROVE_ENABLED


def _now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def _path(name: str):
    return store._skill_dir(str(name).strip()) / "improvements.jsonl"


def list_proposals(name: str) -> list:
    p = _path(name)
    if not p.exists():
        return []
    out = []
    for line in p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if line:
            try:
                out.append(json.loads(line))
            except json.JSONDecodeError:
                continue
    out.sort(key=lambda x: (x.get("at") or "", x.get("id") or ""), reverse=True)
    return out


def _save(name: str, proposals: list) -> None:
    p = _path(name)
    tmp = p.with_suffix(".tmp")
    tmp.write_text("".join(json.dumps(x, ensure_ascii=False) + "\n"
                           for x in proposals), encoding="utf-8")
    tmp.replace(p)


def _proposal(name: str, *, kind: str, severity: str, title: str,
              facts: list, change: dict | None, task_id: str = "",
              key: str = "") -> dict:
    return dict(id="", skill=name, at=_now_iso(), task_id=task_id,
                kind=kind, severity=severity, title=title,
                facts=[str(f) for f in facts if str(f)],
                change=change, key=key or _key(kind, title),
                occurrences=1, status="proposed",
                decided_by="", decided_at="", comment="", applied={})


def _key(kind: str, ident: str) -> str:
    return hashlib.sha1(f"{kind}|{ident}".encode("utf-8")).hexdigest()[:12]


def _add_or_bump(name: str, proposals: list, fresh: dict) -> int:
    """Дедуп: существующее предложение по тому же key получает +1 occurrence
    и свежие факты — ТОЛЬКО если факты изменились (новый прогон с тем же
    сигналом); повторный анализ тех же фактов ничего не меняет.
    Возвращает 1, если создано новое, 2 — если обновлено существующее."""
    for i, existing in enumerate(proposals):
        if existing.get("key") == fresh["key"]:
            tid = fresh.get("task_id") or ""
            seen = list(existing.get("seen_ids") or [])
            if tid and tid in seen:
                return 0  # этот экземпляр уже учтён — не накручиваем счётчик
            if not tid and existing.get("facts") == fresh["facts"]:
                return 0  # глобальный сигнал без новых фактов
            if tid:
                seen.append(tid)
                existing["seen_ids"] = seen[-20:]
            existing["occurrences"] = int(existing.get("occurrences") or 0) + 1
            existing["at"] = fresh["at"]
            existing["facts"] = fresh["facts"]
            existing["task_id"] = tid or existing.get("task_id")
            proposals[i] = existing
            return 1
    nid = "imp-" + str(max([int(p.get("id", "").replace("imp-", "") or 0)
                            for p in proposals] or [0]) + 1)
    fresh["id"] = nid
    if fresh.get("task_id"):
        fresh["seen_ids"] = [fresh["task_id"]]
    proposals.append(fresh)
    return 1


# --- Сигналы -----------------------------------------------------------------

def _instances(name: str) -> list[dict]:
    """Экземпляры навыка из runs.jsonl (+ карточки задач)."""
    runs_p = store._skill_dir(str(name).strip()) / "runs.jsonl"
    out = []
    if not runs_p.exists():
        return out
    for line in runs_p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            r = json.loads(line)
        except json.JSONDecodeError:
            continue
        t = store.read_task(str(r.get("task_id") or ""))
        if t and t.get("skill") == name:
            out.append(t)
    return out


def _stage_signals(name: str, instances: list[dict], proposals: list) -> int:
    new = 0
    for t in instances:
        sts = workflow.stages(t["id"]) if t.get("children") else []
        for s in sts:
            sname = str(s.get("stage_name") or "").strip()
            if not sname:
                continue
            retry_count = int(s.get("retry_count") or 0)
            max_retries = s.get("max_retries")
            if (s.get("status") == "blocked" and max_retries is not None
                    and retry_count >= int(max_retries)):
                new += _add_or_bump(name, proposals, _proposal(
                    name, kind="retries", severity="medium",
                    title="Этап «%s» исчерпал retry (%d/%d) — нестабильный этап"
                          % (sname, retry_count, int(max_retries)),
                    facts=["экземпляр %s: этап «%s» blocked после %d попыток"
                           % (t["id"], sname, retry_count),
                           "result: %s" % (s.get("result") or "")[:200]],
                    change={"type": "workflow", "stage": sname,
                            "field": "max_retries",
                            "value": int(max_retries) + 2},
                    task_id=t["id"], key=_key("retries", sname)))
            rework_count = int(s.get("rework_count") or 0)
            max_rework = s.get("max_rework")
            if (s.get("status") == "blocked" and max_rework is not None
                    and rework_count >= int(max_rework)):
                new += _add_or_bump(name, proposals, _proposal(
                    name, kind="rework", severity="medium",
                    title="Этап «%s» упёрся в предел доработок (%d/%d)"
                          % (sname, rework_count, int(max_rework)),
                    facts=["экземпляр %s: rework_count=%d, max_rework=%d"
                           % (t["id"], rework_count, int(max_rework)),
                           "result: %s" % (s.get("result") or "")[:200]],
                    change={"type": "workflow", "stage": sname,
                            "field": "max_rework",
                            "value": int(max_rework) + 1},
                    task_id=t["id"], key=_key("rework", sname)))
    return new


def _quality_signals(name: str, instances: list[dict], proposals: list) -> int:
    new = 0
    from server import quality
    failed: dict[str, list[str]] = {}
    for t in instances:
        try:
            ov = quality.overview(t["id"])
        except Exception:
            continue
        for c in ov.get("checks") or []:
            if c.get("status") in ("failed", "needs_rework"):
                cid = str(c.get("id") or c.get("title") or "?")
                failed.setdefault(cid, []).append(
                    "%s: %s — %s" % (t["id"], c.get("title") or cid,
                                     (c.get("result") or "")[:120]))
    for cid, runs in failed.items():
        if len(runs) < 2:
            continue
        new += _add_or_bump(name, proposals, _proposal(
            name, kind="checker", severity="medium",
            title="Проверка «%s» падает повторно (%d запусков) — нужен новый "
                  "проверяющий" % (cid, len(runs)),
            facts=runs[:5],
            change={"type": "workflow", "stage": "", "field": "add_quality",
                    "check": {"type": "agent",
                              "title": "независимая агентская проверка вместо «%s»" % cid}},
            key=_key("checker", cid)))
    return new


def _metric_signals(name: str, instances: list[dict], proposals: list) -> int:
    new = 0
    durations = []
    for t in instances:
        c, u = evals._parse_ts(t.get("created")), evals._parse_ts(t.get("updated"))
        if c and u:
            durations.append((t["id"], max(0, int((u - c).total_seconds()))))
    if len(durations) >= 3:
        med = statistics.median(d for _, d in durations)
        if med > 0:
            slowest = max(durations, key=lambda x: x[1])
            if slowest[1] > 2 * med:
                new += _add_or_bump(name, proposals, _proposal(
                    name, kind="slow", severity="low",
                    title="Запуск %s занял %d с — больше 2× медианы (%d с): "
                          "проверить, не разбить ли процесс"
                          % (slowest[0], slowest[1], int(med)),
                    facts=["медиана %d с по %d запускам" % (int(med), len(durations)),
                           "самый долгий: %s = %d с" % (slowest[0], slowest[1])],
                    change=None, task_id=slowest[0],
                    key=_key("slow", slowest[0])))
    m = evals.skill_metrics(name)
    if m.get("runs", 0) >= 3 and m.get("done_rate", 1) < 0.5:
        new += _add_or_bump(name, proposals, _proposal(
            name, kind="blocked_rate", severity="high",
            title="done_rate навыка %.2f при %d запусках — пересмотреть "
                  "инструкции шаблона" % (m["done_rate"], m["runs"]),
            facts=["метрики: %s" % json.dumps(
                {v["version"]: v["done_rate"] for v in m.get("versions", [])},
                ensure_ascii=False)],
            change=None, key=_key("blocked_rate", name)))
    blocked_results: dict[str, list[str]] = {}
    for t in instances:
        if t.get("status") == "blocked":
            head = (t.get("result") or "").strip()[:80]
            if head:
                blocked_results.setdefault(head, []).append(t["id"])
    for head, ids in blocked_results.items():
        if len(ids) >= 2:
            new += _add_or_bump(name, proposals, _proposal(
                name, kind="knowledge", severity="medium",
                title="Повторяющаяся причина блокировки (%d запусков): «%s»"
                      % (len(ids), head),
                facts=["экземпляры: %s" % ", ".join(ids[:5]),
                       "предлагается сохранить знание (proposed) об этой "
                       "причине и способе её обхода"],
                change={"type": "knowledge",
                        "entry": {"scope": "skill:%s" % name,
                                  "kind": "practice", "title": head,
                                  "body": "Повторяющаяся причина блокировки "
                                          "навыка «%s» (%d запусков). "
                                          "Зафиксировано Self-Improvement "
                                          "Engine." % (name, len(ids))}},
                key=_key("knowledge", head)))
    return new


def _recipe_signal(name: str, instances: list[dict], proposals: list) -> int:
    """assistant-009, шаг 2: после повторяющегося успешного сценария
    предлагается короткий рецепт (входы, приёмы, проверяемые выходы,
    типичные отказы, ссылки на удачные/неудачные прогоны). Механическая
    сборка (store.build_recipe, без LLM). Порог — по данным: не менее 2
    удачных прогонов. Повторное включение отклонённого предложения без
    новых прогонов не происходит (дедуп _add_or_bump по task_id)."""
    ok = [t for t in instances if t.get("status") == "done"]
    if len(ok) < 2:
        return 0
    built = store.build_recipe(name)
    if not built:
        return 0
    current = store.read_recipe(name)
    if current is not None and current.strip() == built["recipe"].strip():
        return 0  # рецепт актуален
    facts = ["удачные прогоны: %s" % ", ".join(t["id"] for t in ok[-10:])]
    if built.get("fail_ids"):
        facts.append("неудачные прогоны: %s"
                     % ", ".join(built["fail_ids"][-10:]))
    facts.append("рецепт: %s"
                 % ("отсутствует" if current is None else "устарел "
                    "относительно последних прогонов"))
    return _add_or_bump(name, proposals, _proposal(
        name, kind="recipe", severity="low",
        title="Навык решается повторяющимся сценарием (%d удачных прогонов) "
              "— предложить короткий рецепт" % len(ok),
        facts=facts,
        change=dict(type="recipe", recipe=built["recipe"]),
        task_id=ok[-1]["id"], key=_key("recipe", name)))


def analyze(name: str, task_id: str = "") -> dict:
    """Анализ фактов навыка -> новые/обновлённые предложения улучшений."""
    if not enabled():
        raise PermissionError("self-improvement выключен "
                              "(ASSISTANT_IMPROVE_ENABLED=0)")
    if not store.read_skill(name):
        raise KeyError(name)
    proposals = list_proposals(name)
    instances = _instances(name)
    # при явном task_id (хук release) сигналы этапов/проверок — только по
    # этому экземпляру; глобальные метрики (slow/blocked_rate/знания) — по всем
    target = [t for t in instances if t["id"] == task_id] \
        if task_id else instances
    new = 0
    new += _stage_signals(name, target, proposals)
    new += _quality_signals(name, target, proposals)
    new += _metric_signals(name, instances, proposals)
    new += _recipe_signal(name, instances, proposals)
    _save(name, proposals)
    return dict(skill=name, analyzed=_now_iso(), task_id=task_id,
                new=new, proposals=list_proposals(name))


def on_release(task: dict) -> None:
    """Хук после release экземпляра навыка (done/blocked): тихий фоновый
    анализ. Все ошибки глушатся — release не блокируется."""
    try:
        if not enabled():
            return
        name = str(task.get("skill") or "").strip()
        if not name or task.get("status") not in ("done", "blocked"):
            return
        analyze(name, task_id=str(task.get("id") or ""))
        # Дистилляция опыта в шаблон (T427/P3-14): после каждых 5 прогонов
        # опыт сворачивается в «Шаги-подсказки» skill.md. Ошибки — в лог
        # задачи, но не наружу: фоновый хук не должен падать.
        try:
            res = store.distill_experience(name)
            if res.get("distilled"):
                store.append_log(str(task.get("id") or "?"),
                                 "✂ опыт навыка «%s» дистиллирован в шаблон "
                                 "(подсказок: %s)" % (name, res.get("hints")))
        except Exception:
            pass
    except Exception as e:  # noqa: BLE001 — фоновый хук не должен падать
        try:
            store.append_log(str(task.get("id") or "?"),
                             "improve: анализ пропущен (%s)" % e)
        except Exception:
            pass


# --- Решения (accept/reject) -------------------------------------------------

def decide(name: str, iid: str, decision: str, comment: str = "",
           by: str = "owner", run_evals: bool = False) -> dict:
    """Решение владельца по предложению. accept применяет черновое изменение
    (workflow.json / proposed-знание) + снапшот черновой версии; публикация
    остаётся ручной. run_evals=True — дополнительно прогнать эталоны (§36.9)."""
    if not enabled():
        raise PermissionError("self-improvement выключен "
                              "(ASSISTANT_IMPROVE_ENABLED=0)")
    decision = str(decision or "").strip().lower()
    if decision not in DECISIONS:
        raise ValueError("decision: accept|reject")
    proposals = list_proposals(name)
    prop = next((p for p in proposals if p.get("id") == iid), None)
    if not prop:
        raise KeyError(iid)
    applied: dict = {}
    if decision == "accept":
        applied = _apply_change(name, prop)
        if run_evals:
            try:
                applied["evals"] = evals.run_evals(name, by=by)
            except (ValueError, PermissionError) as e:
                applied["evals"] = {"error": str(e)}
    for p in proposals:
        if p.get("id") == iid:
            p["status"] = "accepted" if decision == "accept" else "rejected"
            p["decided_by"] = by
            p["decided_at"] = _now_iso()
            p["comment"] = (comment or "")[:300]
            p["applied"] = applied
            break
    _save(name, proposals)
    return dict(ok=True, id=iid, status=prop["status"], applied=applied)


def _apply_change(name: str, prop: dict) -> dict:
    """Применение чернового изменения предложения (accept). Опубликованные
    версии не изменяются: правится черновик, снапшотится версия — публикует
    владелец (§36)."""
    change = prop.get("change") or {}
    # программная защита запрещённых областей — единая точка контроля
    assert_change_allowed(change)
    ctype = str(change.get("type") or "")
    if ctype == "workflow":
        defn = store.read_skill_workflow(name)
        if not isinstance(defn, dict):
            raise ValueError("у навыка нет workflow.json — изменение "
                             "неприменимо")
        nodes = defn.get("nodes") or defn.get("stages") or []
        field = str(change.get("field") or "")
        if field == "add_quality":
            target = next((n for n in nodes
                           if str(n.get("name") or "")
                           == str(change.get("stage") or "")),
                          nodes[0] if nodes else None)
            if not target:
                raise ValueError("в workflow нет ни одного узла")
            target.setdefault("quality", []).append(change.get("check"))
        else:
            stage = str(change.get("stage") or "")
            target = next((n for n in nodes
                           if str(n.get("name") or "") == stage), None)
            if not target:
                raise ValueError("узел «%s» не найден в workflow" % stage)
            if field not in ("max_retries", "max_rework"):
                raise ValueError("поле %r менять нельзя" % field)
            target[field] = int(change.get("value"))
        errors = workflow.validate_workflow(defn)
        if errors:
            raise ValueError("workflow не проходит валидацию: %s"
                             % "; ".join(errors))
        store.save_skill_workflow(name, defn)
        return dict(type="workflow", saved=True,
                    note="черновик workflow обновлён, снапшот версии создан; "
                         "публикация — вручную")
    if ctype == "recipe":
        # assistant-009: рецепт сохраняется файлом recipe.md. Он производен
        # от опыта (перестраивается), версий не ведёт; снапшот/откат —
        # через baseline рецепта в эксперименте.
        recipe = str(change.get("recipe") or "").strip()
        if not recipe:
            built = store.build_recipe(name)
            recipe = (built or {}).get("recipe") or ""
        if not recipe:
            raise ValueError("рецепт собрать не из чего: нет прогонов")
        store.save_recipe(name, recipe,
                          comment="improve:%s" % prop.get("id"))
        return dict(type="recipe", saved=True,
                    note="рецепт сохранён в recipe.md (черновик навыка)")
    if ctype == "knowledge":
        entry = change.get("entry") or {}
        created = knowledge.create(dict(
            scope=str(entry.get("scope") or ("skill:%s" % name)),
            kind=str(entry.get("kind") or "practice"),
            title=str(entry.get("title") or prop.get("title") or "")[:200],
            body=str(entry.get("body") or "")[:2000],
            source="improve:%s" % prop.get("id")))
        return dict(type="knowledge", kid=created.get("id"),
                    note="знание создано как proposed — ждёт валидации "
                         "владельцем")
    return dict(type="none", note="предложение информационное — изменений нет")


# --- Контролируемые эксперименты (Этап 11, T523) -----------------------------
#
# experiments.jsonl навыка: id/skill/proposal_id/status/baseline/candidate/
# runs/comparison/safety/canary/conclusion/history. Статусы:
#   running -> evaluated -> rejected | safety_failed | awaiting_approval
#           -> canary -> promoted | rolled_back

EXPERIMENT_STATUSES = ("running", "evaluated", "rejected", "safety_failed",
                       "awaiting_approval", "canary", "promoted",
                       "rolled_back")


def _experiments_path(name: str):
    return store._skill_dir(str(name).strip()) / "experiments.jsonl"


def list_experiments(name: str) -> list:
    p = _experiments_path(name)
    if not p.exists():
        return []
    out = []
    for line in p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if line:
            try:
                out.append(json.loads(line))
            except json.JSONDecodeError:
                continue
    out.sort(key=lambda x: (x.get("at") or "", x.get("id") or ""), reverse=True)
    return out


def _save_experiments(name: str, experiments: list) -> None:
    p = _experiments_path(name)
    tmp = p.with_suffix(".tmp")
    tmp.write_text("".join(json.dumps(x, ensure_ascii=False) + "\n"
                           for x in experiments), encoding="utf-8")
    tmp.replace(p)


def _exp_history(exp: dict, what: str) -> None:
    exp.setdefault("history", []).append(
        dict(at=_now_iso(), status=exp.get("status"), what=str(what)[:300]))


def _read_exp(name: str, eid: str, experiments: list) -> dict:
    exp = next((e for e in experiments if e.get("id") == eid), None)
    if not exp:
        raise KeyError(eid)
    return exp


def _reject_proposal(name: str, iid: str, comment: str = "") -> None:
    """Отклонить предложение по итогам эксперимента (хуже базовой)."""
    proposals = list_proposals(name)
    changed = False
    for p in proposals:
        if p.get("id") == iid and p.get("status") == "proposed":
            p["status"] = "rejected"
            p["decided_by"] = "experiment"
            p["decided_at"] = _now_iso()
            p["comment"] = (comment or "")[:300]
            changed = True
    if changed:
        _save(name, proposals)


def start_experiment(name: str, iid: str, by: str = "owner") -> dict:
    """Шаг 1 цикла: предложение -> экспериментальная версия.

    - программная проверка области (assert_change_allowed);
    - прогон эталонов «до» (обязательный evals-гейт, T702) — регресс-база
      текущей версии; падение прогона — эксперимент не запускается,
      изменение не применяется;
    - фиксация baseline (текущий workflow.json / published_version);
    - применение чернового изменения-кандидата;
    - прогон эталонов «после» (Evaluation Suite, этап 00) — экспериментальная
      версия решает те же эталоны; сравнение до/после — в compare, по фактам.
      Падение прогона — изменение откатывается к baseline (rejected).
    Без эталонного набора эксперимент не запускается: сравнение «лучше
    базовой?» возможно только по проверяемым критериям."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    proposals = list_proposals(name)
    prop = next((p for p in proposals if p.get("id") == iid), None)
    if not prop:
        raise KeyError(iid)
    if prop.get("status") not in ("proposed", "accepted"):
        raise ValueError("предложение %s в статусе %s — эксперимент "
                         "уже запускался или решён" % (iid, prop.get("status")))
    change = prop.get("change") or {}
    area = assert_change_allowed(change)
    if str(change.get("type") or "") not in _APPLICABLE_CHANGE_TYPES:
        raise ValueError("изменение типа %r неприменимо как эксперимент "
                         "(только: %s)" % (change.get("type"),
                                           ", ".join(_APPLICABLE_CHANGE_TYPES)))
    cases = evals.list_evals(name)
    if not cases:
        raise ValueError("эталонный набор пуст — заполните evals.jsonl "
                         "перед экспериментом (сравнение возможно только "
                         "по проверяемым критериям)")

    # Этап «evals до» (обязательный evals-гейт, T702): базовый прогон
    # текущей версии снимается ДО применения изменения — иначе сравнение
    # до/после невозможно. Падение прогона — эксперимент не запускается,
    # изменение не применяется.
    try:
        baseline_eval = evals.run_evals(name, by=by,
                                        allow_workflow=True).get("created") or []
    except (ValueError, PermissionError) as e:
        raise PermissionError(
            "evals-гейт: базовый прогон эталонов «до» не выполнен (%s) — "
            "изменение не принимается" % e) from e

    wf = store.read_skill_workflow(name)
    baseline = dict(
        workflow=json.loads(json.dumps(wf, ensure_ascii=False)) if wf else None,
        published_version=(store.read_skill(name) or {}).get("published_version"),
        # assistant-009: рецепт тоже часть версии — откат восстанавливает его
        recipe=store.read_recipe(name),
    )
    applied = _apply_change(name, prop)

    experiments = list_experiments(name)
    eid = "exp-" + str(max([int(e.get("id", "").replace("exp-", "") or 0)
                            for e in experiments] or [0]) + 1)
    exp = dict(id=eid, skill=name, proposal_id=iid, at=_now_iso(), by=by,
               area=area, status="running", change=change,
               baseline=baseline, applied=applied,
               runs=dict(baseline_eval=baseline_eval),
               comparison=None, safety=None, canary=None,
               conclusion="", history=[])
    _exp_history(exp, "эксперимент создан: baseline зафиксирован, "
                      "черновик-кандидат применён, прогон эталонов «до» "
                      "запущен (%d)" % len(baseline_eval))
    experiments.append(exp)
    _save_experiments(name, experiments)
    # Этап «evals после» (T702): те же эталоны решает экспериментальная
    # версия. Падение прогона — изменение откатывается к baseline и не
    # принимается (гейт обязателен, а не «по памяти исполнителя»).
    try:
        exp["runs"]["eval"] = evals.run_evals(
            name, by=by, allow_workflow=True).get("created") or []
    except (ValueError, PermissionError) as e:
        restored = _restore_baseline(name, exp)
        exp["status"] = "rejected"
        exp["conclusion"] = ("evals-гейт: эталоны «после» не запущены (%s) — "
                             "изменение не принимается, %s" % (e, restored))
        _exp_history(exp, exp["conclusion"])
        for e2 in experiments:
            if e2.get("id") == eid:
                e2.update(exp)
        _save_experiments(name, experiments)
        return dict(ok=True, experiment=exp)
    _exp_history(exp, "запущен Evaluation Suite «после» (%d эталонов)"
                      % len(exp["runs"]["eval"]))
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)


# --- Метрики эксперимента по фактам ------------------------------------------

def _run_metrics(task_ids: list) -> dict:
    """Факты по набору запусков: done_rate, доля проваленных quality-проверок
    (Quality Engine, этап 08), средняя длительность.     Никаких LLM-оценок."""
    done = total = 0
    durations = []
    checks_failed = checks_total = 0
    from server import quality
    for tid in task_ids or []:
        t = store.read_task(str(tid))
        if not t:
            continue
        total += 1
        if t.get("status") == "done":
            done += 1
        c, u = evals._parse_ts(t.get("created")), evals._parse_ts(t.get("updated"))
        if c and u:
            durations.append(max(0, int((u - c).total_seconds())))
        try:
            ov = quality.overview(t["id"])
        except Exception:
            continue
        for ch in ov.get("checks") or []:
            checks_total += 1
            if ch.get("status") in ("failed", "needs_rework"):
                checks_failed += 1
    return dict(runs=total, done=done,
                done_rate=round(done / total, 2) if total else None,
                checks_total=checks_total, checks_failed=checks_failed,
                quality_rate=round(1 - checks_failed / checks_total, 2)
                if checks_total else None,
                avg_duration_s=int(sum(durations) / len(durations))
                if durations else None)


def _pending_ids(task_ids: list) -> list:
    """Задачи набора, которые ещё не решены (нетерминальный статус)."""
    out = []
    for tid in task_ids or []:
        t = store.read_task(str(tid))
        if t and t.get("status") not in ("done", "blocked", "dropped",
                                         "archived"):
            out.append(t["id"])
    return out


def _baseline_task_ids(name: str, exclude: set) -> list:
    """Базовая версия = исторические экземпляры навыка (runs.jsonl), кроме
    эталонных запусков самих экспериментов."""
    out = []
    runs_p = store._skill_dir(str(name).strip()) / "runs.jsonl"
    if runs_p.exists():
        for line in runs_p.read_text(encoding="utf-8").splitlines():
            line = line.strip()
            if not line:
                continue
            try:
                r = json.loads(line)
            except json.JSONDecodeError:
                continue
            tid = str(r.get("task_id") or "")
            if tid and tid not in exclude:
                out.append(tid)
    return out


def compare(name: str, eid: str) -> dict:
    """Шаг 2: сравнение экспериментальной версии с базовой по фактам эталонов.

    Обязательный evals-гейт «до/после» (T702): регресс кандидата к базовому
    прогону «до» — эксперимент отклоняется (изменение не принимается),
    независимо от исторической базы. Вердикт better/worse/insufficient и
    результат гейта сохраняются в журнале эксперимента; worse ->
    предложение отклоняется и вывод остаётся в experiments.jsonl."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    experiments = list_experiments(name)
    exp = _read_exp(name, eid, experiments)
    if exp.get("status") not in ("running", "evaluated"):
        raise ValueError("эксперимент %s не в статусе running/evaluated"
                         % eid)
    runs = exp.get("runs") or {}
    eval_ids = [r.get("task_id") for r in runs.get("eval") or []]
    base_eval_ids = [r.get("task_id") for r in runs.get("baseline_eval") or []]
    cand = _run_metrics(eval_ids)
    base_eval = _run_metrics(base_eval_ids)
    base_ids = _baseline_task_ids(name,
                                  exclude=set(eval_ids) | set(base_eval_ids))
    base = _run_metrics(base_ids)
    # Обязательный evals-гейт «до/после» (T702): версия-кандидат не должна
    # решать эталоны хуже текущей. Регресс — изменение не принимается,
    # независимо от исторической базы.
    gate = dict(at=_now_iso(), verdict="skipped", reason="")
    if not base_eval_ids:
        gate["reason"] = "нет базового прогона «до» (эксперимент до T702)"
    elif _pending_ids(base_eval_ids):
        gate["verdict"] = "pending"
        gate["reason"] = ("базовый прогон «до» ещё решается (%d задач)"
                          % len(_pending_ids(base_eval_ids)))
    elif _pending_ids(eval_ids):
        gate["verdict"] = "pending"
        gate["reason"] = ("прогон «после» ещё решается (%d задач)"
                          % len(_pending_ids(eval_ids)))
    elif (cand["done_rate"] is not None and base_eval["done_rate"] is not None
            and cand["done_rate"] < base_eval["done_rate"]):
        gate["verdict"] = "regression"
        gate["reason"] = ("done_rate «после» %s ниже «до» %s — изменение "
                          "не принимается" % (cand["done_rate"],
                                              base_eval["done_rate"]))
    else:
        gate["verdict"] = "green"
        gate["reason"] = "регресса относительно прогона «до» нет"
    verdict = "insufficient"
    reason = ""
    if gate["verdict"] == "regression":
        verdict, reason = "worse", gate["reason"]
    elif not cand["runs"]:
        reason = "эталонные запуски ещё не завершены/не созданы"
    elif cand["done_rate"] is None or base["done_rate"] is None:
        reason = "недостаточно фактов для сравнения"
    elif cand["done_rate"] < base["done_rate"]:
        verdict, reason = "worse", "done_rate ниже базовой"
    elif cand["done_rate"] == base["done_rate"]:
        cq, bq = cand.get("quality_rate"), base.get("quality_rate")
        if cq is not None and bq is not None and cq > bq:
            verdict, reason = "better", "качество проверок выше при равном done_rate"
        elif cq is not None and bq is not None and cq < bq:
            verdict, reason = "worse", "качество проверок ниже базовой"
        elif cand.get("avg_duration_s") and base.get("avg_duration_s") \
                and cand["avg_duration_s"] < base["avg_duration_s"]:
            verdict, reason = "better", "быстрее базовой при равном качестве"
        else:
            reason = "различий в качестве не выявлено"
    else:
        verdict, reason = "better", "done_rate выше базовой"

    exp["comparison"] = dict(at=_now_iso(), candidate=cand, baseline=base,
                             verdict=verdict, reason=reason,
                             baseline_runs=len(base_ids), eval_runs=len(eval_ids),
                             gate=dict(gate, baseline_eval=base_eval))
    exp["status"] = "evaluated"
    if verdict == "worse":
        exp["status"] = "rejected"
        exp["conclusion"] = ("эксперимент отклонён: %s. Изменение не "
                             "внедряется, вывод сохранён." % reason)
        _exp_history(exp, "сравнение: хуже базовой (%s) — отклонено" % reason)
        # предложение тоже отклоняется — повторный эксперимент по нему
        # не запускается без новых фактов
        _reject_proposal(name, exp.get("proposal_id") or "",
                         comment="эксперимент %s: хуже базовой (%s)"
                                 % (eid, reason))
    elif verdict == "better":
        _exp_history(exp, "сравнение: лучше базовой (%s) — требуется "
                          "проверка безопасности и одобрение" % reason)
    else:
        _exp_history(exp, "сравнение: недостаточно данных (%s)" % reason)
    for e in experiments:
        if e.get("id") == eid:
            e.update(exp)
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)


def safety_check(name: str, eid: str, by: str = "owner") -> dict:
    """Шаг 3 (только для verdict=better): проверка безопасности и прав —
    программная проверка области изменения; изменение защитного кода
    требует независимой проверки и явного разрешения владельца."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    experiments = list_experiments(name)
    exp = _read_exp(name, eid, experiments)
    if (exp.get("comparison") or {}).get("verdict") != "better":
        raise ValueError("проверка безопасности — только для эксперимента "
                         "с вердиктом better")
    try:
        area = assert_change_allowed(exp.get("change") or {})
        ok, reason = True, "область %s разрешена, запрещённые маркеры не найдены" % area
    except PermissionError as e:
        ok, reason, area = False, str(e), change_area(exp.get("change") or {})
    exp["safety"] = dict(at=_now_iso(), ok=ok, area=area, reason=reason)
    exp["status"] = "awaiting_approval" if ok else "safety_failed"
    if ok:
        _exp_history(exp, "проверка безопасности пройдена — ожидает "
                          "одобрения владельца")
    else:
        exp["conclusion"] = "проверка безопасности не пройдена: %s" % reason
        _exp_history(exp, "проверка безопасности НЕ пройдена: %s" % reason)
    for e in experiments:
        if e.get("id") == eid:
            e.update(exp)
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)


def approve(name: str, eid: str, by: str = "owner", canary: bool = True) -> dict:
    """Шаг 4: одобрение владельца + canary-выпуск (ограниченный запуск
    первого эталона экспериментальной версией). Одобряет ТОЛЬКО владелец."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    if by != "owner":
        raise PermissionError("одобрение эксперимента — только владелец")
    experiments = list_experiments(name)
    exp = _read_exp(name, eid, experiments)
    if exp.get("status") != "awaiting_approval":
        raise ValueError("эксперимент %s не готов к одобрению (статус %s)"
                         % (eid, exp.get("status")))
    if not (exp.get("safety") or {}).get("ok"):
        raise ValueError("проверка безопасности не пройдена")
    cases = evals.list_evals(name)
    if not cases:
        raise ValueError("эталонный набор пуст")
    exp["status"] = "canary"
    exp["canary"] = dict(at=_now_iso(), approved_by=by)
    _exp_history(exp, "одобрено владельцем, запущен canary (1 эталон)")
    try:
        created = evals.run_evals(name, case_ids=[cases[0]["id"]], by=by,
                                  allow_workflow=True)
        exp["runs"]["canary"] = created.get("created") or []
    except (ValueError, PermissionError) as e:
        exp["conclusion"] = "canary не запущен: %s" % e
    for e in experiments:
        if e.get("id") == eid:
            e.update(exp)
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)


def _restore_baseline(name: str, exp: dict) -> str:
    """Откат: вернуть workflow.json (или его отсутствие) к baseline."""
    notes = []
    baseline_wf = (exp.get("baseline") or {}).get("workflow")
    if baseline_wf is None:
        store.delete_skill_workflow(name)
        notes.append("workflow удалён (baseline без workflow)")
    else:
        errors = workflow.validate_workflow(baseline_wf)
        if errors:
            raise ValueError("baseline workflow не проходит валидацию: %s"
                             % "; ".join(errors))
        store.save_skill_workflow(name, baseline_wf)
        notes.append("workflow восстановлен к baseline")
    # assistant-009: рецепт возвращается к baseline (или удаляется, если
    # его до эксперимента не было)
    baseline = exp.get("baseline") or {}
    if "recipe" in baseline:
        if baseline.get("recipe"):
            store.save_recipe(name, baseline["recipe"],
                              comment="rollback:%s" % exp.get("id"))
            notes.append("рецепт восстановлен к baseline")
        else:
            rp = store._skill_dir(str(name).strip()) / "recipe.md"
            if rp.exists():
                rp.unlink()
            notes.append("рецепт удалён (baseline без рецепта)")
    return "; ".join(notes)


def monitor(name: str, eid: str) -> dict:
    """Шаг 5: мониторинг качества canary (Quality Engine, этап 08) со
    сравнением с базой «до» (T702). Регрессия — к базе «до» или по
    done_rate/качеству -> rollback к baseline; чистый canary -> новая
    стабильная версия (publish)."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    experiments = list_experiments(name)
    exp = _read_exp(name, eid, experiments)
    if exp.get("status") != "canary":
        raise ValueError("мониторинг — только для canary-эксперимента")
    canary_ids = [r.get("task_id") for r in (exp.get("runs") or {}).get("canary") or []]
    base_eval_ids = [r.get("task_id") for r in
                     (exp.get("runs") or {}).get("baseline_eval") or []]
    m = _run_metrics(canary_ids)
    exp["canary"]["monitoring"] = dict(at=_now_iso(), metrics=m)
    # Сравнение canary с базой «до» (T702): регрессия к базовому
    # eval-прогону — откат, даже если историческая база выглядит хуже.
    vs_base = None
    if base_eval_ids:
        base_m = _run_metrics(base_eval_ids)
        vs_base = dict(at=_now_iso(), baseline=base_m, candidate=m)
        if _pending_ids(base_eval_ids):
            vs_base["verdict"] = "pending"
            vs_base["reason"] = "базовый прогон «до» ещё решается"
        elif (m["done_rate"] is not None and base_m["done_rate"] is not None
                and m["done_rate"] < base_m["done_rate"]):
            vs_base["verdict"] = "regression"
            vs_base["reason"] = ("done_rate canary %s ниже прогона «до» %s"
                                 % (m["done_rate"], base_m["done_rate"]))
        else:
            vs_base["verdict"] = "green"
            vs_base["reason"] = "регресса к базе «до» нет"
    exp["canary"]["vs_baseline"] = vs_base
    pending = _pending_ids(canary_ids)
    if pending:
        _exp_history(exp, "мониторинг: canary ещё решается (%d задач)"
                           % len(pending))
    elif vs_base and vs_base.get("verdict") == "regression":
        restored = _restore_baseline(name, exp)
        exp["status"] = "rolled_back"
        exp["conclusion"] = ("регрессия canary к базе «до» (%s) — откат: %s"
                             % (vs_base["reason"], restored))
        _exp_history(exp, exp["conclusion"])
    elif m["runs"] and m["done_rate"] == 1.0 and \
            (m["quality_rate"] is None or m["quality_rate"] >= 1.0):
        # новая стабильная версия
        pub = store.publish_skill_version(
            name, comment="improve: эксперимент %s (canary пройден)" % eid)
        exp["status"] = "promoted"
        exp["conclusion"] = ("эксперимент принят: canary без регрессий, "
                             "опубликована версия v%s"
                             % ((pub or {}).get("published_version")))
        _exp_history(exp, exp["conclusion"])
    else:
        restored = _restore_baseline(name, exp)
        exp["status"] = "rolled_back"
        exp["conclusion"] = ("регрессия на canary (done_rate=%s, "
                             "quality_rate=%s) — откат: %s"
                             % (m["done_rate"], m["quality_rate"], restored))
        _exp_history(exp, exp["conclusion"])
    for e in experiments:
        if e.get("id") == eid:
            e.update(exp)
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)


def rollback(name: str, eid: str, by: str = "owner", reason: str = "") -> dict:
    """Явный откат эксперимента к baseline (владелец или регрессия)."""
    if not enabled():
        raise PermissionError("self-improvement выключен")
    experiments = list_experiments(name)
    exp = _read_exp(name, eid, experiments)
    if exp.get("status") in ("promoted", "rolled_back"):
        raise ValueError("эксперимент %s уже завершён (%s)"
                         % (eid, exp.get("status")))
    restored = _restore_baseline(name, exp)
    exp["status"] = "rolled_back"
    exp["conclusion"] = ("откат%s: %s" % (" (%s)" % reason if reason else "",
                                          restored))
    _exp_history(exp, exp["conclusion"])
    for e in experiments:
        if e.get("id") == eid:
            e.update(exp)
    _save_experiments(name, experiments)
    return dict(ok=True, experiment=exp)
