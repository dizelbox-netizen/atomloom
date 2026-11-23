"""Evaluation & Improvement (Фаза 9, T384): метрики навыков по версиям,
эталонный набор (evals) и запуск экземпляров-эталонов.

База для управляемого улучшения (мастер-промпт §20-21):
- метрики берутся из фактов: runs.jsonl навыка + карточки задач-экземпляров
  (status, skill_version, feedback_score, длительность) - никаких LLM-оценок;
- эталонный набор - state/skills/<имя>/evals.jsonl: случаи с полями
  id/inputs/criteria (criteria - проверяемые условия готовности, а не код);
  запуск создаёт ОБЫЧНЫЕ экземпляры навыка с меткой eval в теле, они
  решаются штатной очередью, результат сверяется с критериями.
"""

from __future__ import annotations

import json
import re
from datetime import datetime, timezone

from server import config, store

EVALS_TAG = "eval"
EVAL_MARK = "eval-ref:"


def enabled() -> bool:
    return config.EVALS_ENABLED


def _now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def _parse_ts(v):
    if not v:
        return None
    try:
        return datetime.fromisoformat(str(v).replace("Z", "+00:00"))
    except ValueError:
        return None


def skill_metrics(name: str) -> dict:
    """Метрики навыка из фактов: runs.jsonl + задачи-экземпляры.
    Агрегация по версии шаблона (skill_version) - база сравнения версий."""
    d = store._skill_dir(name)
    runs_p = d / "runs.jsonl"
    runs = []
    if runs_p.exists():
        for line in runs_p.read_text(encoding="utf-8").splitlines():
            line = line.strip()
            if not line:
                continue
            try:
                runs.append(json.loads(line))
            except json.JSONDecodeError:
                continue
    by_version = {}
    recent = []
    for r in runs:
        t = store.read_task(str(r.get("task_id") or ""))
        if not t:
            continue
        version = str(t.get("skill_version") or "draft")
        duration_s = None
        c, u = _parse_ts(t.get("created")), _parse_ts(t.get("updated"))
        if c and u:
            duration_s = max(0, int((u - c).total_seconds()))
        fb = t.get("feedback_score")
        recent.append(dict(task_id=t["id"], version=version, status=t.get("status"),
                           duration_s=duration_s, at=r.get("at"),
                           feedback=fb if isinstance(fb, (int, float)) else None))
        if version not in by_version:
            by_version[version] = dict(version=version, runs=0, done=0, blocked=0,
                                       durations=[], feedbacks=[])
        agg = by_version[version]
        agg["runs"] += 1
        if t.get("status") == "done":
            agg["done"] += 1
        elif t.get("status") == "blocked":
            agg["blocked"] += 1
        if duration_s is not None:
            agg["durations"].append(duration_s)
        if isinstance(fb, (int, float)):
            agg["feedbacks"].append(fb)
    versions = []
    for agg in by_version.values():
        durations = agg.pop("durations")
        feedbacks = agg.pop("feedbacks")
        agg["done_rate"] = round(agg["done"] / agg["runs"], 2) if agg["runs"] else 0
        agg["avg_duration_s"] = int(sum(durations) / len(durations)) if durations else None
        agg["avg_feedback"] = round(sum(feedbacks) / len(feedbacks), 2) if feedbacks else None
        versions.append(agg)
    versions.sort(key=lambda x: x["version"])
    total_runs = sum(v["runs"] for v in versions)
    total_done = sum(v["done"] for v in versions)
    return dict(skill=name, runs=total_runs,
                done_rate=round(total_done / total_runs, 2) if total_runs else 0,
                versions=versions, recent=recent[-20:])


# --- Эталонный набор (evals) -------------------------------------------------

def _evals_path(name: str):
    return store._skill_dir(name) / "evals.jsonl"


def list_evals(name: str) -> list:
    p = _evals_path(name)
    if not p.exists():
        return []
    out = []
    for line in p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError:
            continue
    return out


def save_evals(name: str, cases: list) -> list:
    """Заменить эталонный набор. Случай: id, title, inputs, criteria -
    проверяемые условия готовности (строки), не исполнимый код."""
    if not isinstance(cases, list) or not cases:
        raise ValueError("cases: непустой список случаев")
    cleaned = []
    seen = set()
    for i, c in enumerate(cases, 1):
        if not isinstance(c, dict):
            raise ValueError("случай %d: должен быть объектом" % i)
        cid = str(c.get("id") or "").strip() or "case-%d" % i
        if cid in seen:
            raise ValueError("дубли id случая: %s" % cid)
        seen.add(cid)
        criteria = [str(x).strip() for x in (c.get("criteria") or []) if str(x).strip()]
        if not criteria:
            raise ValueError("случай %s: criteria обязателен" % cid)
        cleaned.append(dict(id=cid,
                            title=str(c.get("title") or "").strip() or cid,
                            inputs=c.get("inputs") or dict(),
                            criteria=criteria))
    p = _evals_path(name)
    tmp = p.with_suffix(".tmp")
    tmp.write_text("".join(json.dumps(c, ensure_ascii=False) + "\n" for c in cleaned),
                   encoding="utf-8")
    tmp.replace(p)
    return cleaned


def run_evals(name: str, case_ids=None, by: str = "owner",
              allow_workflow: bool = False) -> dict:
    """Запустить эталоны: на каждый случай создаётся ОБЫЧНЫЙ экземпляр
    навыка (run_skill) с критериями в тексте и тегом eval - решается
    штатной очередью; результат потом сверяется с критериями.

    allow_workflow=True — для явных owner-прогонов этапного навыка
    (improve-эксперименты, T702): ночной/автоматический прогон остаётся
    закрыт (07.11: экземпляр-эталон этапного навыка разворачивается в
    полный пайплайн с реальной работой агентов)."""
    if not enabled():
        raise PermissionError("evaluation выключен (ASSISTANT_EVALS_ENABLED=0)")
    cases = list_evals(name)
    if not cases:
        raise ValueError("эталонный набор пуст (evals.jsonl)")
    # Составные навыки (workflow.json с этапами) в eval-прогон не запускаем:
    # экземпляр-эталон разворачивается в ПОЛНЫЙ пайплайн — с исполнимыми
    # tool-этапами и реальной работой агентов (07.11: ночной evals-прогон
    # создал 25 задач, агенты начали разработку и исполнение скриптов).
    # Эвал такого навыка — отдельное решение владельца, не ночной прогон
    # (improve-эксперименты проходят с allow_workflow=True).
    if store.read_skill_workflow(name) is not None and not allow_workflow:
        raise ValueError(
            "навык с этапами (workflow.json) не прогоняется через evals/run: "
            "экземпляр-эталон разворачивается в полный пайплайн с исполнимыми "
            "этапами. Эвал этапного навыка — вручную, по решению владельца")
    want = set(str(c).strip() for c in (case_ids or []) if str(c).strip())
    created = []
    for c in cases:
        if want and c["id"] not in want:
            continue
        criteria = "\n".join("- " + x for x in c["criteria"])
        text = ("Запуск эталона «%s» навыка «%s» (%s).\n\n"
                "Критерии готовности (проверяются по факту результата):\n%s\n\n"
                "%s %s" % (c["title"], name, c["id"], criteria, EVAL_MARK, c["id"]))
        # trigger="eval": эталонные прогоны не ограничены max_concurrent
        # навыка — прогоны «до/после» эксперимента сосуществуют по дизайну
        # (лимит защищает обычные manual/schedule-запуски, не замеры).
        t = store.run_skill(name, inputs=c.get("inputs") or dict(),
                            trigger="eval")
        # текст эталона - в тело экземпляра (frontmatter не трогаем)
        t = store.set_task_text(t["id"], text)
        t = store.update_task(t["id"], tags=[EVALS_TAG])
        created.append(dict(case=c["id"], task_id=t["id"]))
    return dict(ok=True, created=created, by=by, at=_now_iso())


def eval_case_of_task(t: dict):
    """id эталона из текста задачи (метка eval-ref) или None."""
    m = re.search(re.escape(EVAL_MARK) + r"\s*([\w.-]+)", str(t.get("text") or ""))
    return m.group(1) if m else None
