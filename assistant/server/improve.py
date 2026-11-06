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
"""

from __future__ import annotations

import hashlib
import json
import statistics
from datetime import datetime, timezone

from server import config, evals, knowledge, store, workflow

KINDS = ("retries", "rework", "checker", "slow", "blocked_rate", "knowledge")
DECISIONS = ("accept", "reject")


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
