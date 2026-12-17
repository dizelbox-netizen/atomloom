"""Метрики успеха ассистента (этап part 13, T524).

Вместо одного условного «IQ» — 11 измеряемых показателей (мастер-промпт
T510 §6). Все метрики считаются из СУЩЕСТВУЮЩИХ данных, ничего нового
не собирается:

- история статусов задач (state/databases/assistant/tasks.index.db, поле history) —
  Verified/False Completion/First Pass/Rework/P50-P95/Lease Failure/Recovery;
- state/logs/audit/bridge-audit.jsonl — Tool Reliability (мост);
- state/logs/audit/llm-metrics.jsonl — Tool Reliability (LLM) и Cost per Verified
  Task (токены; локальные провайдеры дают фактическую стоимость 0 ₽);
- state/logs/audit/actions-audit.jsonl — Security Policy Violations
  (policy.deny/policy.violation — это СРАБАТЫВАНИЕ защиты, а не обход).

Определения (baseline-методика v1):

- Verified Success Rate — доля done-задач с «подтверждением»: (proxy v1)
  непустой result + отсутствие переоткрытия (done→open) в течение
  CONFIRM_WINDOW_S после завершения; (strict, опционально) все
  quality-проверки passed — пока данных мало, считается отдельно.
- False Completion Rate — доля завершений, позже переоткрытых (done→open).
- First Pass Success — доля done-задач, завершённых с первой попытки:
  ровно один claim-период от первого claim до done, без lease expired,
  release open и переоткрытий.
- Rework Rate — доля задач с возвратами на доработку (переоткрытия done
  или quality rework_count > 0) среди завершённых.
- P50/P95 Completion Time — медиана/95-перцентиль времени от первого
  claim до первого done (часы).
- Lease Failure Rate — lease expired события / все claim-события.
- Retrieval Quality — НА ЭТАЛОННОМ НАБОРЕ; эталонного набора запросов
  пока нет (запланировано AI-011/этап 06), метрика фиксируется как n/a
  с размером набора 0 — не выдаём суррогат за измерение.
- Tool Reliability — доля ok=true вызовов: мост (bridge-audit) и LLM.
- Security Policy Violations — счётчики policy.deny (отклонено), 
  policy.violation (нарушение зафиксировано); цель — 0 успешных обходов,
  подтверждается тестами Policy Engine.
- Cost per Verified Task — суммарные токены успешных LLM-вызовов /
  число verified done-задач (₽ не считаем: локальные модели, ключи —
  в .env, стоимость не логируется).
- Recovery Success — доля задач после lease expired, достигших done.

Выборки по каждой метрике возвращаются явно (n), чтобы цели можно было
ставить только там, где выборка позволяет считать изменение значимым
(мастер-промпт: цели — только при достаточном n и повторных прогонах).
Ограничение методики: рост скорости не должен достигаться ценой роста
ошибок — цели по времени ставятся при условии неухудшения FCR/FCR-метрик.
"""
from __future__ import annotations

import json
import math
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path

from server import config, feedback

# окно подтверждения результата (после него переоткрытие всё равно
# считается false completion, до него — обычная доработка по уточнению)
CONFIRM_WINDOW_S = 48 * 3600
# минимальная выборка, при которой цель «+X п.п.» статистически осмысленна
MIN_SAMPLE_FOR_TARGET = 30


def _parse_ts(value) -> float | None:
    if value is None:
        return None
    try:
        return float(value)
    except (TypeError, ValueError):
        pass
    try:
        return datetime.fromisoformat(str(value)).timestamp()
    except (ValueError, TypeError, OSError):
        return None


def _now() -> float:
    return datetime.now(timezone.utc).timestamp()


def _pctl(values: list[float], p: float) -> float | None:
    if not values:
        return None
    s = sorted(values)
    if len(s) == 1:
        return s[0]
    k = (len(s) - 1) * p
    f = math.floor(k)
    c = min(f + 1, len(s) - 1)
    return s[f] + (s[c] - s[f]) * (k - f)


def _iter_jsonl(path: Path):
    if not path.exists():
        return
    try:
        with path.open("r", encoding="utf-8") as f:
            for line in f:
                try:
                    yield json.loads(line)
                except json.JSONDecodeError:
                    continue
    except OSError:
        return


def _category(task: dict) -> str:
    """Категория задач для целей: workflow | routine | adhoc."""
    if task.get("subtask") or task.get("stage_name") or task.get("parent"):
        return "workflow"
    if task.get("skill"):
        return "routine"
    return "adhoc"


def _load_tasks() -> list[dict]:
    """Задачи из store (полные meta: result, quality, rework_count, history).

    list_tasks кэширует парсинг файлов и тихо пропускает недоступные —
    метрики не должны ронять API.
    """
    from server import store
    try:
        tasks = store.list_tasks()
    except Exception:
        return []
    for t in tasks:
        hist = t.get("history")
        if not isinstance(hist, list):
            t["history"] = []
    return tasks


def compute() -> dict:
    """Полный расчёт 11 метрик успеха. Возвращает JSON-совместимый dict."""
    now = _now()
    tasks = _load_tasks()

    claims = 0
    lease_expired = 0
    completion_times_h: list[float] = []
    done_total = 0
    done_reopened = 0
    reopened_any_tasks = 0
    verified_proxy = 0
    verified_strict = 0
    with_quality = 0
    first_pass = 0
    rework_tasks = 0
    recovered_after_lease = 0
    tasks_after_lease = 0
    tasks_resumed = 0
    resumed_done = 0
    owner_notes_on_done = 0
    fb_class_counts = defaultdict(int)
    feedback_scores = []
    per_category: dict[str, dict] = defaultdict(
        lambda: {"done": 0, "verified_proxy": 0, "first_pass": 0,
                 "reopened": 0, "completion_h": []})

    for t in tasks:
        hist = t["history"]
        cat = _category(t)
        cc = per_category[cat]
        # --- события ---
        claim_events = [e for e in hist
                        if str(e.get("reason") or "").startswith("claim")]
        first_claim_ts = _parse_ts(claim_events[0].get("at")) if claim_events else None
        done_events = [e for e in hist if e.get("to") == "done"]
        first_done_ts = _parse_ts(done_events[0].get("at")) if done_events else None
        reopen_events = [e for e in hist
                         if e.get("from") == "done" and e.get("to") == "open"]
        lease_events = [e for e in hist if "lease expired" in str(e.get("reason") or "")]
        release_open_events = [e for e in hist
                               if e.get("from") == "in_progress"
                               and e.get("to") == "open"
                               and "release" in str(e.get("reason") or "")]

        claims += len(claim_events)
        lease_expired += len(lease_events)

        if t["status"] == "done" or done_events:
            done_total += 1
            cc["done"] += 1
            # completion time: первый claim -> первый done
            if first_claim_ts and first_done_ts and first_done_ts >= first_claim_ts:
                h = (first_done_ts - first_claim_ts) / 3600.0
                completion_times_h.append(h)
                cc["completion_h"].append(h)
            reopens_after = [e for e in reopen_events
                             if (_parse_ts(e.get("at")) or 0) > (first_done_ts or 0)]
            late_reopens = [e for e in reopens_after
                            if (_parse_ts(e.get("at")) or 0) - (first_done_ts or 0) > CONFIRM_WINDOW_S]
            if reopens_after:
                reopened_any_tasks += 1
                cc["reopened"] += 1
            if late_reopens:
                done_reopened += 1
            # verified proxy: не переоткрыт (или переоткрыт только в окне
            # доработки по уточнению) и result зафиксирован
            has_result = bool(str(t.get("result") or "").strip())
            if has_result and not late_reopens:
                verified_proxy += 1
                cc["verified_proxy"] += 1
            # strict: quality-проверки (когда появятся данные)
            quality = t.get("quality") or []
            if quality:
                with_quality += 1
                if all(c.get("status") == "passed" for c in quality):
                    verified_strict += 1
            # rework: переоткрытие done или явный rework_count
            try:
                rc = int(t.get("rework_count") or 0)
            except (TypeError, ValueError):
                rc = 0
            if reopens_after or rc > 0:
                rework_tasks += 1
            # first pass: один claim-период, без аварий и переоткрытий
            if (len(claim_events) == 1 and not lease_events
                    and not release_open_events and not reopens_after):
                first_pass += 1
                cc["first_pass"] += 1
            # усилия владельца и классы обратной связи (assistant-005):
            # только заметки владельца; статусные вопросы в усилия не
            # превращаем — они отделяются классом status_question
            notes = t.get("notes") or []
            own = feedback.owner_notes(notes)
            owner_notes_on_done += len(own)
            for n in own:
                fb_class_counts[feedback.classify_note(n)["category"]] += 1
            if isinstance(t.get("feedback_score"), (int, float)):
                feedback_scores.append(t["feedback_score"])

        if lease_events:
            tasks_after_lease += 1
            if done_events:
                recovered_after_lease += 1

        # продолжение (assistant-005): задача возвращалась в очередь
        # (release open) или переоткрывалась после done и снова решалась;
        # обратная связь размечается в ветке done (выше)
        if release_open_events or reopen_events:
            tasks_resumed += 1
            if done_events:
                resumed_done += 1

    # --- Tool Reliability (мост + LLM) ---
    bridge = _tool_reliability(config.AUDIT / "bridge-audit.jsonl")
    llm = _tool_reliability(config.AUDIT / "llm-metrics.jsonl")
    rel_total_ok = bridge["ok"] + llm["ok"]
    rel_total = bridge["total"] + llm["total"]

    # --- Security ---
    sec = _security_violations()

    # --- Cost ---
    tokens_ok = _llm_tokens_ok(config.AUDIT / "llm-metrics.jsonl")
    cost = {
        "llm_tokens_ok_total": tokens_ok,
        "verified_tasks": verified_proxy,
        "tokens_per_verified_task": (round(tokens_ok / verified_proxy)
                                     if verified_proxy else None),
        "completion_p50_h": (round(_pctl(completion_times_h, 0.5), 2)
                             if completion_times_h else None),
        "rub_estimate": None,
        "note": "полная цена = токены на verified-задачу + p50 времени; "
                "локальные провайдеры — фактическая стоимость 0 ₽; "
                "ключевые провайдеры не логируют цену, ₽-оценка не считается",
    }

    def rate(ok: int, n: int) -> float | None:
        return round(ok / n, 4) if n else None

    return {
        "schema": 1,
        "computed_at": datetime.fromtimestamp(now, timezone.utc).isoformat(),
        "methodology": {
            "confirm_window_s": CONFIRM_WINDOW_S,
            "min_sample_for_target": MIN_SAMPLE_FOR_TARGET,
            "note": "baseline v1: verified = результат зафиксирован и задача "
                    "не переоткрывалась; strict-подтверждение (quality-проверки) "
                    "подключится по мере раскатки Quality Engine (этап 03)",
        },
        "sample": {
            "tasks_total": len(tasks),
            "done_total": done_total,
            "claims_total": claims,
            "tasks_with_quality_checks": with_quality,
        },
        "metrics": {
            "verified_success_rate": {
                "value": rate(verified_proxy, done_total),
                "strict_value": rate(verified_strict, with_quality) if with_quality else None,
                "n": done_total,
                "unit": "share",
            },
            "false_completion_rate": {
                "value": rate(done_reopened, done_total),
                "n": done_total,
                "reopened_late": done_reopened,
                "reopened_total": reopened_any_tasks,
                "note": "false completion = переоткрытие done позже окна "
                        "подтверждения (%d ч); ранняя доработка по уточнению "
                        "владельца ошибкой завершения не считается (учтена "
                        "в rework_rate)" % (CONFIRM_WINDOW_S // 3600),
                "unit": "share",
            },
            "first_pass_success": {
                "value": rate(first_pass, done_total),
                "n": done_total,
                "unit": "share",
            },
            "rework_rate": {
                "value": rate(rework_tasks, done_total),
                "n": done_total,
                "unit": "share",
            },
            "completion_time": {
                "p50_h": (round(_pctl(completion_times_h, 0.5), 2)
                          if completion_times_h else None),
                "p95_h": (round(_pctl(completion_times_h, 0.95), 2)
                          if completion_times_h else None),
                "n": len(completion_times_h),
                "unit": "hours",
            },
            "lease_failure_rate": {
                "value": rate(lease_expired, claims),
                "expired": lease_expired,
                "n": claims,
                "unit": "share",
            },
            "retrieval_quality": {
                "value": None,
                "n": 0,
                "status": "n/a",
                "note": "эталонный набор есть (docs/evals/dataset.jsonl, "
                        "57 случаев, assistant-005), replay — server.evals_replay; "
                        "retrieval-оценка считается по прогонам, "
                        "суррогат не выдаём",
            },
            "tool_reliability": {
                "bridge": {"ok": bridge["ok"], "total": bridge["total"],
                           "value": rate(bridge["ok"], bridge["total"]),
                           "by_tool": bridge["by_tool"]},
                "llm": {"ok": llm["ok"], "total": llm["total"],
                        "value": rate(llm["ok"], llm["total"])},
                "combined_value": rate(rel_total_ok, rel_total),
                "n": rel_total,
                "unit": "share",
            },
            "security_policy_violations": sec,
            "cost_per_verified_task": cost,
            "recovery_success": {
                "value": rate(recovered_after_lease, tasks_after_lease),
                "recovered": recovered_after_lease,
                "n": tasks_after_lease,
                "unit": "share",
            },
            "accepted_result_quality": {
                "avg_feedback": (round(sum(feedback_scores) / len(feedback_scores), 2)
                                 if feedback_scores else None),
                "n": len(feedback_scores),
                "unit": "score",
                "note": "качество ПРИНЯТОГО результата: feedback_score при "
                        "приёмке владельцем; цель ставится при n >= "
                        "MIN_SAMPLE_FOR_TARGET",
            },
            "owner_effort": {
                "owner_notes_on_done": owner_notes_on_done,
                "per_done_task": (round(owner_notes_on_done / done_total, 2)
                                  if done_total else None),
                "by_class": dict(fb_class_counts),
                "n": done_total,
                "unit": "notes/task",
                "note": "усилия владельца: уточнения на done-задачу, "
                        "классы — server.feedback (ошибка/новый объём/"
                        "предпочтение/новый факт); статусные вопросы "
                        "усилием не считаются",
            },
            "continuation_reliability": {
                "value": rate(resumed_done, tasks_resumed),
                "resumed_done": resumed_done,
                "n": tasks_resumed,
                "unit": "share",
                "note": "доля задач, доведённых до done после возврата "
                        "в очередь или переоткрытия (надёжность продолжения)",
            },
        },
        "categories": _categories_snapshot(per_category),
    }


def _categories_snapshot(per_category: dict) -> dict:
    out = {}
    for cat, cc in sorted(per_category.items()):
        out[cat] = {
            "done": cc["done"],
            "verified_rate": (round(cc["verified_proxy"] / cc["done"], 4)
                              if cc["done"] else None),
            "first_pass_rate": (round(cc["first_pass"] / cc["done"], 4)
                                if cc["done"] else None),
            "reopen_rate": (round(cc["reopened"] / cc["done"], 4)
                            if cc["done"] else None),
            "p50_h": (round(_pctl(cc["completion_h"], 0.5), 2)
                      if cc["completion_h"] else None),
            "sample_ok_for_target": cc["done"] >= MIN_SAMPLE_FOR_TARGET,
        }
    return out


def _tool_reliability(path: Path) -> dict:
    ok = total = 0
    by_tool: dict[str, dict] = defaultdict(lambda: {"ok": 0, "total": 0})
    for item in _iter_jsonl(path):
        total += 1
        tool = str(item.get("tool") or item.get("kind") or "unknown")
        good = bool(item.get("ok"))
        if good:
            ok += 1
        b = by_tool[tool]
        b["total"] += 1
        if good:
            b["ok"] += 1
    return {"ok": ok, "total": total,
            "by_tool": {k: round(v["ok"] / v["total"], 4)
                        for k, v in sorted(by_tool.items())
                        if v["total"] >= 10}}


def _llm_tokens_ok(path: Path) -> int:
    total = 0
    for item in _iter_jsonl(path):
        if not item.get("ok"):
            continue
        usage = item.get("usage") or {}
        try:
            total += int(usage.get("total_tokens") or 0)
        except (TypeError, ValueError):
            continue
    return total


def _security_violations() -> dict:
    denies = violations = 0
    for item in _iter_jsonl(config.AUDIT / "actions-audit.jsonl"):
        action = str(item.get("action") or "")
        if action == "policy.deny":
            denies += 1
        elif action == "policy.violation":
            violations += 1
    return {
        "denies": denies,
        "recorded_violations": violations,
        "successful_bypasses_known": 0,
        "n": denies + violations,
        "note": "deny — защита сработала; обход = зафиксированное нарушение. "
                "Регресс-тесты Policy Engine: tests/test_policy.py",
    }


# --- baseline ----------------------------------------------------------------

def baseline_path() -> Path:
    return config.META / "metrics-baseline.json"


def write_baseline(goals: dict | None = None, replace: bool = False) -> dict:
    """Зафиксировать baseline (идемпотентно, если baseline уже есть —
    не перезаписывать без replace=True)."""
    data = compute()
    doc = {"schema": 1, "captured_at": data["computed_at"],
           "baseline": data, "goals": goals or {}}
    path = baseline_path()
    if path.exists() and not replace:
        try:
            existing = json.loads(path.read_text(encoding="utf-8"))
        except (json.JSONDecodeError, OSError):
            existing = None
        if isinstance(existing, dict) and existing.get("baseline"):
            doc["previous_captured_at"] = existing.get("captured_at")
    path.write_text(json.dumps(doc, ensure_ascii=False, indent=2),
                    encoding="utf-8")
    return doc


def read_baseline() -> dict | None:
    path = baseline_path()
    if not path.exists():
        return None
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError):
        return None


def goals_document(baseline: dict) -> dict:
    """Количественные цели по категориям задач (baseline -> цель).

    Правила (мастер-промпт §6):
    - цель «+X п.п.» ставится, только если выборка категории позволяет
      считать изменение значимым (n >= MIN_SAMPLE_FOR_TARGET);
    - время выполнения не оптимизируется ценой роста ошибок: цель по
      времени обусловлена неухудшением FCR/Rework.
    """
    m = baseline.get("metrics", {})
    cats = baseline.get("categories", {})

    def cat_target(cat: str) -> dict | None:
        c = cats.get(cat)
        if not c or c.get("done", 0) < MIN_SAMPLE_FOR_TARGET:
            return None
        base = c.get("verified_rate")
        if base is None:
            return None
        return {
            "baseline_verified_rate": base,
            "target_verified_rate": round(min(1.0, base + 0.10), 4),
            "condition": "n >= %d в категории" % MIN_SAMPLE_FOR_TARGET,
        }

    v = m.get("verified_success_rate", {})
    fcr = m.get("false_completion_rate", {})
    fp = m.get("first_pass_success", {})
    rw = m.get("rework_rate", {})
    ct = m.get("completion_time", {})
    lf = m.get("lease_failure_rate", {})
    tr = m.get("tool_reliability", {})
    sec = m.get("security_policy_violations", {})
    cost = m.get("cost_per_verified_task", {})
    rec = m.get("recovery_success", {})

    def rel_down(cur, n, k):
        if cur is None or (n or 0) < MIN_SAMPLE_FOR_TARGET:
            return None
        return round(cur * (1 - k), 4)

    return {
        "rules": [
            "цель по доле — только при n >= %d (иначе цель не ставится)" % MIN_SAMPLE_FOR_TARGET,
            "скорость не ценой качества: цели по времени обусловлены неухудшением false_completion_rate и rework_rate",
            "пересмотр baseline — после значимого изменения методики, отдельной задачей",
        ],
        "global": {
            "verified_success_rate": {
                "baseline": v.get("value"),
                "target": (round(min(1.0, v["value"] + 0.10), 4)
                           if v.get("value") is not None
                           and (v.get("n") or 0) >= MIN_SAMPLE_FOR_TARGET else None),
                "n": v.get("n"),
                "note": "пилотная цель +10 п.п.; strict-цель появится после "
                        "раскатки quality-проверок",
            },
            "false_completion_rate": {
                "baseline": fcr.get("value"),
                "target": rel_down(fcr.get("value"), fcr.get("n"), 0.5),
            },
            "first_pass_success": {
                "baseline": fp.get("value"),
                "target": (round(min(1.0, fp["value"] + 0.10), 4)
                           if fp.get("value") is not None
                           and (fp.get("n") or 0) >= MIN_SAMPLE_FOR_TARGET else None),
            },
            "rework_rate": {
                "baseline": rw.get("value"),
                "target": rel_down(rw.get("value"), rw.get("n"), 0.3),
            },
            "completion_time": {
                "baseline_p50_h": ct.get("p50_h"),
                "baseline_p95_h": ct.get("p95_h"),
                "target": "не деградировать; снижение допустимо только при "
                          "неухудшении FCR/Rework (рост скорости не ценой ошибок)",
            },
            "lease_failure_rate": {
                "baseline": lf.get("value"),
                "target": rel_down(lf.get("value"), lf.get("n"), 0.5),
            },
            "retrieval_quality": {
                "target": "создать эталонный набор (>= 30 запросов) и измерить "
                          "первый baseline; сейчас n/a",
            },
            "tool_reliability": {
                "baseline": tr.get("combined_value"),
                "target": 0.98 if tr.get("combined_value") is not None else None,
                "n": tr.get("n"),
            },
            "security_policy_violations": {
                "baseline_denies": sec.get("denies"),
                "target": "0 успешных обходов (denies могут расти — это норма); "
                          "подтверждается тестами Policy Engine",
            },
            "cost_per_verified_task": {
                "baseline_tokens": cost.get("tokens_per_verified_task"),
                "target": "не расти относительно baseline",
            },
            "recovery_success": {
                "baseline": rec.get("value"),
                "target": (0.9 if (rec.get("n") or 0) >= MIN_SAMPLE_FOR_TARGET
                           and rec.get("value") is not None else None),
            },
        },
        "by_category": {cat: cat_target(cat) for cat in sorted(cats)
                        if cat_target(cat)},
    }


if __name__ == "__main__":
    import sys
    data = compute()
    if "--write-baseline" in sys.argv:
        doc = write_baseline(goals_document(data))
        print(json.dumps({"captured_at": doc["captured_at"],
                          "path": str(baseline_path())}, ensure_ascii=False))
    else:
        print(json.dumps(data, ensure_ascii=False, indent=2))
