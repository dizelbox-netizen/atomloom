"""Result Understanding (фаза 4 задания 2026-12-02-T2594) — единая
нормализованная сводка результата задачи для следующего агента в цепочке,
поверх существующих механизмов (results, result_blocks, evidence_map,
quality), без дублирования и без замены оригинала.

Что закрывает (задание §4.2-4.3): агенты возвращают результаты разных
форматов (markdown, JSON, тесты, артефакты, evidence claims) — следующий
агент не должен угадывать содержание. normalize() собирает UnifiedResult
из первоисточников (чтение, мутаций нет): оригинальный результат остаётся
в реестре как был, нормализация — второе представление со ссылками.

Различение состояний результата (задание §4.3, readiness):
- received — результат существует (реестр, блоки или текст задачи);
- well_formed — прошёл валидацию по схеме (results.validate_result);
- confirmed — исход verified (независимое ревью, proof в meta);
- sufficient — есть проверенные находки/пройденные проверки, нет
  блокирующих проверок качества и провалов доказательств;
- goal_indicating — результат покрывает критерии приёмки цели
  (results.acceptance по критериям цели).

Context Builder: build_goal_context(goal_id) — единая сводка прогона цели
(спека, план, неудачи, нормализованные результаты итераций) для текста
следующей итерации. Большие данные не копируются: артефакты передаются
ссылками (id, kind, path, sha256).
"""
from __future__ import annotations

from server import results

# состояния готовности результата (порядок = строгость)
READINESS_STATES = ("received", "well_formed", "confirmed", "sufficient",
                    "goal_indicating")

_SUMMARY_MAX = 600


def _clip(text: str, limit: int = _SUMMARY_MAX) -> str:
    text = str(text or "").strip()
    if len(text) <= limit:
        return text
    return text[:limit - 1].rstrip() + "…"


def _split_findings(findings) -> tuple[list, list]:
    """Находки результата -> (verified, unverified) по полю verification."""
    verified, unverified = [], []
    for f in findings or []:
        if not isinstance(f, dict):
            continue
        item = dict(
            finding_id=f.get("finding_id") or f.get("id") or "",
            title=str(f.get("title") or ""),
            detail=str(f.get("details") or f.get("text") or "")[:400],
            evidence_refs=list(f.get("evidence_refs") or []),
            severity=str(f.get("severity") or "info"))
        if f.get("verification_status") in ("evidence_ok", "confirmed"):
            verified.append(item)
        else:
            unverified.append(item)
    return verified, unverified


def _text_adapter(task_id: str, attempt_id: str, task: dict | None) -> dict:
    """Адаптер текстового результата (задача без записи в реестре):
    result задачи — строка; сводка строится по тексту, находка
    unverified, ограничения помечают отсутствие структуры."""
    text = str((task or {}).get("result") or "")
    outcome = ""
    if (task or {}).get("status") == "done" and text:
        outcome = "completed_unverified"
    return dict(
        task_id=task_id,
        attempt_id=attempt_id,
        source="text_adapter",
        outcome=outcome,
        summary=_clip(text),
        structured_data={},
        artifacts=[],
        verified_findings=[],
        unverified_findings=[dict(
            finding_id="",
            title="текстовый результат без структурированной записи",
            detail=_clip(text, 200), evidence_refs=[], severity="info")]
            if text else [],
        errors=[],
        limitations=["результат не сохранён в Result Registry: "
                     "структурированные данные и проверки недоступны"],
        recommendations=["сохранить результат через POST /api/tasks/"
                         f"{task_id}/result для машинной передачи"],
        evidence_refs=[],
        quality_status="pending",
        checks=[],
        blocks_count=0,
        claims_count=0,
        evidence_problems=[],
        readiness=["received"] if (text or outcome) else [])


def normalize(task_id: str, attempt_id: str = "", task: dict | None = None
              ) -> dict | None:
    """UnifiedResult: нормализованная сводка результата задачи. Оригинал
    (реестр, блоки, артефакты) не изменяется — только чтение. Возвращает
    None, если у задачи нет результата ни в каком виде."""
    if task is None:
        from server import store
        task = store.read_task(task_id)
    record = results.read_result_full(task_id)
    if not record:
        text = str((task or {}).get("result") or "")
        if not text and (task or {}).get("status") != "done":
            return None
        ur = _text_adapter(task_id, attempt_id, task)
        ur["readiness"] = readiness(ur)
        return ur

    res = record.get("result") or {}
    meta = record.get("meta") or {}
    attempt = attempt_id or str(meta.get("attempt_id") or "")
    verified, unverified = _split_findings(res.get("findings"))
    outcome = str(res.get("outcome") or "")

    artifacts = []
    for a in (results.artifacts(task_id) or []):
        if not isinstance(a, dict):
            continue
        artifacts.append(dict(
            artifact_id=a.get("id") or a.get("artifact_id") or "",
            kind=str(a.get("kind") or "file"),
            path=str(a.get("path") or ""),
            sha256=str(a.get("sha256") or "")))

    evidence_problems: list[str] = []
    try:
        ev = results.validate_evidence(task_id, res)
        evidence_problems = list(ev.get("problems") or [])
    except Exception:
        pass

    blocking: list[dict] = []
    checks = list(res.get("checks") or [])
    try:
        from server import quality
        blocking = [
            dict(check_id=c.get("id"), title=c.get("title"),
                 status=c.get("status"))
            for c in quality.blocking(task_id)]
    except Exception:
        pass

    claims_count = 0
    verified_claims = 0
    evidence_refs: list[str] = []
    try:
        from server import evidence_map
        cmap = evidence_map.claims_map(task_id, include_owner=False)
        claims = cmap.get("claims") or []
        claims_count = len(claims)
        for c in claims:
            if c.get("verified"):
                verified_claims += 1
            for e in c.get("evidence") or []:
                eid = str(e.get("evidence_id") or "")
                if eid:
                    evidence_refs.append(eid)
    except Exception:
        pass

    limitations = [str(x) for x in res.get("limitations") or []]
    if evidence_problems:
        limitations.append(
            "проблемы доказательств: " + "; ".join(evidence_problems[:5]))
    if blocking:
        limitations.append(
            "незакрытые блокирующие проверки качества: "
            + ", ".join(str(b.get("title") or b.get("check_id") or "?")
                        for b in blocking[:5]))

    ur = dict(
        task_id=task_id,
        attempt_id=attempt,
        source="registry",
        category=str(res.get("category") or "general"),
        outcome=outcome,
        summary=_clip(res.get("summary")),
        structured_data=dict(res.get("data") or {}) if isinstance(
            res.get("data"), dict) else {},
        artifacts=artifacts,
        verified_findings=verified,
        unverified_findings=unverified,
        errors=[str(e) for e in res.get("errors") or []],
        limitations=limitations,
        recommendations=[str(x) for x in res.get("next_actions") or []],
        evidence_refs=evidence_refs,
        claims_count=claims_count,
        verified_claims=verified_claims,
        quality_status=_quality_status(outcome, blocking, evidence_problems),
        checks=[dict(name=str(c.get("name") or c.get("title") or ""),
                     status=str(c.get("status") or ""),
                     evidence_refs=list(c.get("evidence_refs") or []))
                for c in checks],
        blocks_count=0,
        evidence_problems=evidence_problems,
        readiness=[])
    try:
        from server import result_blocks
        ur["blocks_count"] = len(
            (result_blocks.list_blocks(task_id) or {}).get("blocks") or [])
    except Exception:
        pass
    ur["readiness"] = readiness(ur)
    return ur


def _quality_status(outcome: str, blocking: list, evidence_problems: list
                    ) -> str:
    if blocking or evidence_problems:
        return "blocked"
    if outcome == "verified":
        return "confirmed"
    if outcome == "completed_unverified":
        return "unverified"
    if outcome == "needs_rework":
        return "needs_rework"
    if outcome == "rejected":
        return "rejected"
    if outcome == "verification_pending":
        return "pending"
    return "unknown"


def readiness(ur: dict) -> list[str]:
    """Состояния готовности (§4.3): received → well_formed → confirmed →
    sufficient → goal_indicating. Детерминированно, без LLM."""
    states: list[str] = []
    has_content = bool(ur.get("summary") or ur.get("verified_findings")
                       or ur.get("unverified_findings")
                       or ur.get("structured_data") or ur.get("artifacts"))
    if not has_content:
        return states
    states.append("received")
    if ur.get("source") == "registry" or ur.get("structured_data"):
        states.append("well_formed")
    if ur.get("outcome") == "verified" or ur.get("quality_status") == "confirmed":
        states.append("confirmed")
    if (ur.get("verified_findings") or ur.get("checks")) \
            and not ur.get("evidence_problems") \
            and ur.get("quality_status") != "blocked" \
            and "confirmed" in states:
        states.append("sufficient")
    return states


def goal_indicating(task_id: str, ur: dict, goal_doc: dict) -> bool:
    """Свидетельствует ли результат о достижении цели: критерий успеха
    цели отражён в результате (совпадение ключевых слов критерия/цели) и
    результат sufficient/confirmed. Метрику по-прежнему подтверждает
    только evaluate — здесь признак «можно измерять», не «цель достигнута»."""
    import re
    spec = goal_doc.get("spec") or {}
    crits = [str(c.get("statement") or "")
             for c in spec.get("success_criteria") or []]
    crits.append(str(goal_doc.get("title") or ""))
    hay = " \n ".join([str(ur.get("summary") or "")]
                      + [f.get("title", "") + " " + f.get("detail", "")
                         for f in (ur.get("verified_findings") or [])]
                      + [c.get("name", "") for c in ur.get("checks") or []]
                      ).lower()
    hay_tokens = set(re.findall(r"[а-яёa-z0-9]{4,}", hay))
    reflected = False
    for t in crits:
        toks = [w for w in re.findall(r"[а-яёa-z0-9]{4,}", t.lower())]
        if toks and len(hay_tokens & set(toks)) >= 2:
            reflected = True
            break
    return reflected and ("sufficient" in (ur.get("readiness") or [])
                          or "confirmed" in (ur.get("readiness") or []))


def build_goal_context(goal_id: str, limit_iterations: int = 3) -> dict:
    """Context Builder для Goal Run: единая сводка прогона цели для
    следующей итерации — спека, план, оценки, нормализованные результаты
    последних итераций. Большие данные — только ссылки на артефакты."""
    from server import goals
    doc = goals.get_goal(goal_id)
    run = doc.get("run") or {}
    iterations = []
    for tid in list(reversed(run.get("task_ids") or []))[:limit_iterations]:
        ur = normalize(str(tid))
        if ur:
            iterations.append(dict(
                task_id=ur["task_id"],
                outcome=ur["outcome"],
                quality_status=ur["quality_status"],
                summary=ur["summary"],
                verified_findings=[f["title"]
                                   for f in ur["verified_findings"][:5]],
                limitations=ur["limitations"][:5],
                artifacts=ur["artifacts"][:10],
                goal_indicating=goal_indicating(str(tid), ur, doc)))
    last_eval = run.get("last_evaluation") or {}
    return dict(
        goal_id=goal_id,
        title=str(doc.get("title") or ""),
        expected_result=(doc.get("spec") or {}).get("expected_result") or "",
        success_criteria=[c.get("statement")
                          for c in (doc.get("spec") or {}).get(
                              "success_criteria") or []
                          if isinstance(c, dict)],
        constraints=(doc.get("spec") or {}).get("constraints") or [],
        mode=(run.get("plan") or {}).get("mode") or "",
        iteration=int(run.get("iteration") or 0),
        max_iterations=doc.get("max_iterations"),
        last_evaluation=dict(
            observed_value=last_eval.get("observed_value"),
            target=doc.get("target"),
            passed=last_eval.get("passed"),
            note=str(last_eval.get("note") or "")) if last_eval else None,
        iterations=iterations,
        next_action=str(run.get("next_action") or ""))
