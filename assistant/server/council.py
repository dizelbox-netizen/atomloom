"""Совет экспертов (AI Council, промпт 05/30, задача T1503).

Независимые альтернативные решения сложной задачи: несколько РАЗНЫХ
исполнителей (пары provider/model из включённых ролей) готовят варианты
по общему брифу БЕЗ доступа к ответам друг друга; reviewer сравнивает их
по заранее заданной рубрике и готовит DisagreementReport. Согласие
экспертов само по себе НЕ делает результат verified — verified_by
заполняется только фактическими проверками (тесты/артефакты), которых в
MVP нет без подтверждения владельца.

Хранилище — state/councils/<task_id>.json (один активный прогон на задачу);
параллельного источника истины нет: brief строится из карточки задачи,
модели вызываются через существующий llm.chat.

Честность независимости (предусловие промпта): когда доступен один
исполнитель, три вызова одной модели НЕ считаются независимыми источниками —
run.experts_independent=False и статус решения понижается до inconclusive.
"""
from __future__ import annotations

import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"
POLICY_VERSION = "1.0"

RUN_STATUSES = ("running", "completed", "failed")
OPINION_STATUSES = ("ok", "failed", "timeout")
# partial — часть веток упала, ответ собран по оставшимся (по политике);
# inconclusive — сравнение невозможно (одна ветка/рецензент не независим).
DECISION_STATUSES = ("decided", "partial", "inconclusive", "failed")

DEFAULT_MAX_EXPERTS = 3
DEFAULT_TIMEOUT_S = 120
DEFAULT_BUDGET = 6          # максимум вызовов LLM на прогон (эксперты + reviewer)
DEFAULT_CRITERIA = ("корректность", "полнота", "риски", "стоимость")

_MAX_TEXT = 8000

_COUNCIL_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _COUNCIL_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


# --- хранилище ---------------------------------------------------------------

def _run_path(task_id):
    config.COUNCILS.mkdir(parents=True, exist_ok=True)
    return config.COUNCILS / (_check_id(task_id) + ".json")


def _read(task_id):
    p = _run_path(task_id)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) and data.get("task_id") else None


def _write(data):
    store.atomic_write_text(
        _run_path(data["task_id"]),
        json.dumps(data, ensure_ascii=False, indent=1) + "\n")


# --- политика ----------------------------------------------------------------

def default_policy() -> dict:
    """CouncilPolicy по умолчанию: совет на простых задачах отключён —
    запускается только явным вызовом API или для задач сложных режимов."""
    return dict(
        policy_version=POLICY_VERSION,
        max_experts=DEFAULT_MAX_EXPERTS,
        budget=DEFAULT_BUDGET,
        timeout_s=DEFAULT_TIMEOUT_S,
        criteria=list(DEFAULT_CRITERIA),
        review_strategy="rubric",
        require_distinct=True,
    )


def should_council(task: dict) -> bool:
    """Порог риска/сложности: совет по умолчанию для сложных режимов
    (классификация server/plan), на простых задачах — выключен."""
    from server import plan as plan_engine
    try:
        return plan.execution_mode(task or {}) in (
            "multi_agent", "parallel_compute", "human_guided")
    except Exception:
        return False


# --- кандидаты и независимость ----------------------------------------------

def _distinct_candidates(max_experts: int) -> tuple[list[dict], bool]:
    """Различные пары provider/model из включённых ролей (exec + adviser).

    Возвращает (кандидаты, полностью_ли_независимы): дубль пары не даёт
    независимости, поэтому одинаковые роли схлопываются, а нехватку
    кандидатов честно помечает experts_independent=False."""
    seen, out = set(), []
    for role in ("exec", "adviser"):
        for r in config.enabled_llm_roles(role):
            key = (str(r.get("provider") or "").strip().lower(),
                   str(r.get("model") or "").strip())
            if key[0] and key not in seen:
                seen.add(key)
                out.append(dict(provider=key[0], model=key[1]))
            if len(out) >= max_experts:
                break
        if len(out) >= max_experts:
            break
    return out, len(out) >= 2


def _workspace_for(task_id: str, index: int) -> str:
    """Уникальный workspace эксперту: два code-рена никогда не пишут в один
    каталог (изоляция, пункт 7 промпта). Каталог не создаётся до записи."""
    return str(Path(config.WORKSPACES) /
               ("council-%s-e%02d" % (_check_id(task_id), index)))


# --- бриф и вызов эксперта ----------------------------------------------------

EXPERT_SYSTEM = (
    "Ты — независимый эксперт совета. Реши задачу по брифу самостоятельно. "
    "Ответь СТРОГО одним JSON-объектом без markdown-обёртки, с полями: "
    "proposal (строка), assumptions (список строк), evidence_refs (список id), "
    "tests (как проверить), failure_modes (риски), "
    "confidence_description (почему уверен/не уверен).")


REVIEWER_SYSTEM = (
    "Ты — reviewer совета экспертов. Сравни варианты по заданной рубрике "
    "фактами и аргументами, НЕ усредняя субъективные оценки. Ответь СТРОГО "
    "одним JSON-объектом с полями: scores (критерий -> candidate_id -> "
    "оценка с обоснованием), selected (candidate_id), "
    "selected_status (preference или verified), "
    "unresolved (список нерешённых разногласий), summary (итог сравнения).")


def _brief(task: dict, criteria: list[str]) -> str:
    return ("Цель задачи:\n%s\n\nКритерии сравнения: %s\n\n"
            "Реши задачу и верни JSON по схеме из системного сообщения."
            % ((task.get("text") or "")[:_MAX_TEXT], ", ".join(criteria)))


def _extract_json(text: str) -> dict | None:
    """Первый валидный JSON-объект из ответа модели (модели любят обёртки)."""
    m = re.search("{", text or "")
    if not m:
        return None
    depth = 0
    start = m.start()
    for i in range(start, len(text)):
        if text[i] == "{"[0]:
            depth += 1
        elif text[i] == "}"[0]:
            depth -= 1
            if depth == 0:
                try:
                    data = json.loads(text[start:i + 1])
                except ValueError:
                    return None
                return data if isinstance(data, dict) else None
    return None


def _call_expert(task: dict, brief: str, candidate: dict,
                 timeout_s: int) -> dict:
    """Один независимый вызов эксперта: только бриф, без чужих выводов.
    Таймаут честный (поток-свидетель), статус ok/failed/timeout."""
    import server.llm as llm
    out = dict(status="failed", proposal="", assumptions=[], evidence_refs=[],
               tests=[], failure_modes=[], confidence_description="", error="")
    box: dict = dict()

    def _call():
        try:
            resp = llm.chat(candidate["model"],
                            [dict(role="user", content=brief)],
                            provider=candidate["provider"],
                            system=EXPERT_SYSTEM)
            box["text"] = resp.text or ""
        except Exception as e:  # noqa: BLE001 — ошибка модели = failed-ветка
            box["error"] = str(e)[:300]

    th = threading.Thread(target=_call, daemon=True)
    th.start()
    th.join(max(5, timeout_s))
    if th.is_alive():
        out["status"] = "timeout"
        out["error"] = "таймаут %d с" % timeout_s
        return out
    if "text" not in box:
        out["error"] = box.get("error") or "пустой ответ модели"
        return out
    data = _extract_json(box["text"])
    if not data or not str(data.get("proposal") or "").strip():
        out["error"] = "ответ не распарсен в схему ExpertOpinion"
        return out
    out.update(
        status="ok",
        proposal=str(data.get("proposal"))[:_MAX_TEXT],
        assumptions=[str(x)[:500] for x in (data.get("assumptions") or [])][:10],
        evidence_refs=[str(x)[:100] for x in (data.get("evidence_refs") or [])][:10],
        tests=[str(x)[:500] for x in (data.get("tests") or [])][:10],
        failure_modes=[str(x)[:500] for x in (data.get("failure_modes") or [])][:10],
        confidence_description=str(data.get("confidence_description") or "")[:500],
    )
    return out


# --- прогон ------------------------------------------------------------------

def _review(task: dict, brief: str, criteria: list[str],
            opinions: list[dict], candidates: list[dict],
            budget_left: int, timeout_s: int) -> tuple[dict | None, bool]:
    """Reviewer по рубрике. Возвращает (comparison, reviewer_independent).
    Reviewer независим, если его пара provider/model не участвует в совете."""
    import server.llm as llm
    roles = [r for r in config.enabled_llm_roles("adviser") if r.get("provider")]
    expert_keys = set((c["provider"], c["model"]) for c in candidates)
    reviewer = next((r for r in roles
                     if (str(r.get("provider")).strip().lower(),
                         str(r.get("model")).strip()) not in expert_keys), None)
    independent = reviewer is not None
    if not reviewer and roles:
        reviewer = roles[0]
    if not reviewer or not opinions or budget_left <= 0:
        return None, False
    payload = dict(brief=brief, criteria=criteria, opinions=[
        dict(candidate_id=o["candidate_id"], proposal=o["proposal"],
             assumptions=o["assumptions"], tests=o["tests"],
             failure_modes=o["failure_modes"],
             confidence_description=o["confidence_description"])
        for o in opinions])
    box: dict = dict()

    def _call():
        try:
            resp = llm.chat(str(reviewer.get("model")),
                            [dict(role="user",
                                  content=json.dumps(payload, ensure_ascii=False))],
                            provider=str(reviewer.get("provider")),
                            system=REVIEWER_SYSTEM)
            box["text"] = resp.text or ""
        except Exception as e:  # noqa: BLE001
            box["error"] = str(e)[:300]

    th = threading.Thread(target=_call, daemon=True)
    th.start()
    th.join(max(5, timeout_s))
    if th.is_alive() or "text" not in box:
        return None, independent
    data = _extract_json(box["text"]) or dict()
    valid_ids = set(o["candidate_id"] for o in opinions)
    selected = str(data.get("selected") or "").strip()
    if selected not in valid_ids and selected not in ("", "не определено"):
        selected = ""
    comparison = dict(
        summary=str(data.get("summary") or "")[:2000],
        scores=data.get("scores") if isinstance(data.get("scores"), dict) else dict(),
        selected=selected or "не определено",
        selected_status=("verified" if data.get("selected_status") == "verified"
                         else "preference"),
        unresolved=[str(x)[:500] for x in (data.get("unresolved") or [])][:10],
        reviewer=dict(provider=str(reviewer.get("provider")),
                      model=str(reviewer.get("model"))),
        reviewer_independent=independent,
    )
    return comparison, independent


@_locked
def run_council(task_id: str, *, max_experts: int = DEFAULT_MAX_EXPERTS,
                criteria: list[str] | None = None,
                timeout_s: int = DEFAULT_TIMEOUT_S,
                budget: int = DEFAULT_BUDGET,
                idempotency_key: str = "", actor: str = "owner",
                background: bool = True) -> dict:
    """Запустить совет экспертов для задачи. Повторный вызов с тем же
    idempotency_key возвращает существующий прогон (дубль не создаётся);
    активный прогон не перезапускается."""
    task = store.read_task(task_id)
    if not task:
        raise KeyError(task_id)
    existing = _read(task_id)
    if existing and idempotency_key and \
            existing.get("idempotency_key") == idempotency_key:
        return existing
    if existing and existing.get("status") == "running":
        return existing  # активный прогон не дублируем
    crit = [str(c).strip() for c in (criteria or DEFAULT_CRITERIA) if str(c).strip()]
    if not crit:
        raise ValueError("критерии сравнения не могут быть пустыми")
    policy = default_policy()
    policy.update(max_experts=max(2, int(max_experts)),
                  timeout_s=max(5, int(timeout_s)),
                  budget=max(2, int(budget)),
                  criteria=crit)
    candidates, independent = _distinct_candidates(policy["max_experts"])
    if not candidates:
        raise ValueError("нет доступных моделей для совета: роль exec не настроена")
    run = dict(
        schema_version=SCHEMA_VERSION, task_id=task_id,
        run_id="council-" + store.now_iso().replace(":", "").replace("-", ""),
        policy=policy, brief_text=_brief(task, crit),
        idempotency_key=str(idempotency_key or "")[:100],
        experts=[dict(candidate_id="E%02d" % (i + 1), provider=c["provider"],
                      model=c["model"], status="pending",
                      workspace=_workspace_for(task_id, i + 1))
                 for i, c in enumerate(candidates)],
        experts_independent=independent,
        opinions=[], comparison=None, decision=None,
        status="running", actor=str(actor or "owner"),
        created_at=store.now_iso(), updated_at=store.now_iso(),
    )
    _write(run)
    store.append_log(task_id, "Совет экспертов запущен (%d кандидатов, "
                     "независимость: %s)" % (len(candidates), independent))
    if background:
        th = threading.Thread(target=_execute, args=(task_id,),
                              daemon=True, name="council-" + task_id)
        th.start()
    else:
        _execute(task_id)
    return _read(task_id) or run


def _execute(task_id: str) -> None:
    """Исполнение прогона: бриф -> независимые эксперты -> reviewer -> решение."""
    run = _read(task_id)
    if not run:
        return
    policy = run["policy"]
    calls_left = policy["budget"]
    task = store.read_task(task_id) or dict()
    candidates = [dict(provider=e["provider"], model=e["model"])
                  for e in run["experts"]]
    opinions, experts = [], []
    for expert in run["experts"]:
        if calls_left <= 0:
            experts.append(dict(expert, status="skipped",
                                reason="исчерпан бюджет вызовов"))
            continue
        t0 = store.now_iso()
        res = _call_expert(task, run["brief_text"],
                           dict(provider=expert["provider"], model=expert["model"]),
                           policy["timeout_s"])
        calls_left -= 1
        experts.append(dict(expert, status=res["status"], error=res["error"]))
        if res["status"] == "ok":
            opinions.append(dict(
                candidate_id=expert["candidate_id"],
                provider=expert["provider"], model=expert["model"],
                proposal=res["proposal"], assumptions=res["assumptions"],
                evidence_refs=res["evidence_refs"], tests=res["tests"],
                failure_modes=res["failure_modes"],
                confidence_description=res["confidence_description"],
                cost=dict(chars=len(res["proposal"]) + len(res["tests"]) * 100),
                started_at=t0, finished_at=store.now_iso(),
                workspace=expert["workspace"]))
    comparison, reviewer_independent = None, False
    if calls_left > 0 and opinions:
        comparison, reviewer_independent = _review(
            task, run["brief_text"], policy["criteria"], opinions, candidates,
            calls_left, policy["timeout_s"])
    decision = _decide(run, experts, opinions, comparison,
                       reviewer_independent)
    with _COUNCIL_LOCK:
        run = _read(task_id) or run
        run.update(experts=experts, opinions=opinions, comparison=comparison,
                   decision=decision, status="completed",
                   updated_at=store.now_iso())
        if not opinions:
            run["status"] = "failed"
        _write(run)
    store.append_log(task_id,
                     "Совет экспертов завершён: %d/%d мнений, решение: %s"
                     % (len(opinions), len(experts),
                        (decision or dict()).get("status")))
    try:
        from server import events
        events.outbox_append(dict(type="task:updated",
                                  task=store.read_task(task_id)))
    except Exception:
        pass


def _decide(run: dict, experts: list[dict], opinions: list[dict],
            comparison: dict | None,
            reviewer_independent: bool) -> dict:
    """Решение совета по ЧЕСТНЫМ правилам:
    - ни одного валидного мнения -> failed;
    - меньше двух целых мнений или независимость неполная -> пометка в
      unresolved и понижение до inconclusive (без выбора reviewer);
    - упавшие ветки -> partial;
    - выбранное — предпочтение reviewer (selected_status=preference),
      verified только по фактическим проверкам (verified_by заполняет
      владелец через POST /council/decision);
    - согласие экспертов само по себе не проверка — в unresolved.
    """
    failed = [e for e in experts or []
              if e.get("status") in ("failed", "timeout", "skipped")]
    unresolved = list((comparison or dict()).get("unresolved") or [])
    verified_by: list = []
    if not opinions:
        return dict(status="failed", selected="не определено",
                    criteria=run["policy"]["criteria"],
                    unresolved=["ни один эксперт не вернул валидное мнение"],
                    verified_by=verified_by, created_at=store.now_iso())
    degraded = (len(opinions) < 2 or not run.get("experts_independent")
                or (comparison is not None and not reviewer_independent))
    selected = "не определено"
    status = "inconclusive"
    if comparison and comparison.get("selected") not in ("", "не определено"):
        selected = comparison["selected"]
        if comparison.get("selected_status") == "verified":
            # «проверено тестом» требует фактов: ссылок на реальные проверки
            # нет — статус честно понижен до preference
            comparison["selected_status"] = "preference"
            unresolved.append("reviewer пометил вариант verified без "
                              "фактических проверок — помечено как предпочтение")
        if not degraded:
            status = "decided"
    if degraded:
        unresolved.insert(0, "независимость совета неполная: сравнение "
                          "носит справочный характер")
    if comparison and comparison.get("selected") not in ("", "не определено"):
        status = "partial" if (degraded or failed) else status
    if failed:
        unresolved.append("упавшие ветки: %s" % ", ".join(
            e["candidate_id"] for e in failed))
    return dict(status=status, selected=selected,
                criteria=(comparison or dict()).get("scores") or dict(),
                unresolved=unresolved[:10], verified_by=verified_by,
                created_at=store.now_iso())


@_locked
def council_get(task_id: str) -> dict | None:
    return _read(task_id)


@_locked
def owner_decision(task_id: str, selected: str, comment: str = "",
                   by: str = "owner", verified_by: list | None = None) -> dict:
    """Решение владельца по совету: фиксирует выбранный вариант и (опц.)
    фактические проверки для verified_by — только они делают результат
    verified (предпочтение reviewer и проверка тестом различаются в UI)."""
    run = _read(task_id)
    if not run:
        raise KeyError("совет для задачи не запускался: %s" % task_id)
    valid = set(o["candidate_id"] for o in run.get("opinions") or [])
    if str(selected) not in valid and str(selected) != "не определено":
        raise ValueError("selected — один из %s или 'не определено'"
                         % (", ".join(sorted(valid)) or "-"))
    dec = run.get("decision") or dict()
    dec.update(
        status="decided", selected=str(selected),
        selected_by=str(by or "owner"), comment=str(comment or "")[:2000],
        verified_by=list(verified_by or []),
        verified=bool(verified_by),
        decided_at=store.now_iso())
    run["decision"] = dec
    run["updated_at"] = store.now_iso()
    _write(run)
    store.append_log(task_id, "Решение владельца по совету: %s%s"
                     % (selected, " (verified)" if verified_by else ""))
    return run
