"""Автоматический исследователь (промпт 22/30, задача T1504).

Безопасный цикл: гипотезы -> ограниченные проверки -> доказательный
отчёт. Хранилище — state/research/<run_id>.json; наблюдения
(observations) привязаны к Artifact Registry (server/store: sha256,
access) — параллельного источника истины не создаётся; финальный
отчёт сохраняется в Result Registry (results.py, category="research").

Статусы гипотезы: untested | supported | rejected | inconclusive.
- Статус меняет ТОЛЬКО reconcile по наблюдениям: целостный
  contradict-источник -> rejected; supporting-наблюдение с суждением
  (judge=human|llm) и целым источником -> supported. Детерминированное
  наблюдение само по себе вывод не подтверждает (аналог verify
  evidence_map: ссылка есть, но ничего не доказывает).
- Источник изменён/удалён после поддержки -> inconclusive.
- Численно выдуманная уверенность запрещена: поля вероятности нет,
  необходимость нового эксперимента выражается статусом и
  рекомендуемой проверкой.

Данные источников и ответы LLM — недоверенные: попадают только в
поля observation/claim/prediction (с обрезкой) и никогда не
исполняются; shell research не выполняет вовсе — фактический сбор
(логи/метрики через bridge) делает агент-исполнитель и прикладывает
артефакты.

Цикл управляется пошагово (HTTP не удерживается): continue выполняет
один шаг; остановка — по критериям (вопрос раскрыт, бюджет, нет новых
данных, дедлайн, решение человека — через stop).
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

RUN_STATUSES = ("active", "completed", "stopped")
HYP_STATUSES = ("untested", "supported", "rejected", "inconclusive")
RELATIONS = ("supports", "contradicts", "neutral")
JUDGES = ("", "human", "llm")

DEFAULT_HYPOTHESIS_LIMIT = 3
MAX_HYPOTHESIS_LIMIT = 7
DEFAULT_EXPERIMENT_BUDGET = 5
MAX_EXPERIMENT_BUDGET = 20

_MAX_TEXT = 4000

_MAX_CLAIM = 1000
# лимит LLM-оценок за один шаг (ограничение ветвей/инструментов)
_MAX_JUDGE_CALLS = 3
# подряд шагов без новых наблюдений до честной остановки
_IDLE_LIMIT = 2

_RUNS_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _RUNS_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


def _clip(text, limit):
    return str(text or "").strip()[:limit]


# --- хранилище ---------------------------------------------------------------

def _run_path(run_id):
    config.RESEARCH.mkdir(parents=True, exist_ok=True)
    return config.RESEARCH / (_check_id(run_id) + ".json")


def _read(run_id):
    p = _run_path(run_id)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    if not isinstance(data, dict) or data.get("schema_version") != SCHEMA_VERSION:
        return None
    return data


def _write(run):
    run["updated_at"] = store.now_iso()
    store.atomic_write_text(
        _run_path(run["run_id"]),
        json.dumps(run, ensure_ascii=False, indent=1) + "\n")


def _next_run_id():
    n = 0
    if config.RESEARCH.exists():
        for p in config.RESEARCH.glob("R*.json"):
            if str(p.stem)[1:].isdigit():
                n = max(n, int(str(p.stem)[1:]))
    return "R%03d" % (n + 1)


# --- создание ----------------------------------------------------------------

def create_run(task_id, question, *, scope="", prohibited_sources=None,
               hypothesis_limit=DEFAULT_HYPOTHESIS_LIMIT,
               experiment_budget=DEFAULT_EXPERIMENT_BUDGET,
               deadline="", expected_evidence="", by="agent"):
    """Создать ResearchRun по брифу. Run сразу active; гипотезы
    генерируются при первом continue (LLM) или добавляются вручную."""
    if not store.read_task(task_id):
        raise KeyError(task_id)
    question = _clip(question, 2000)
    if not question:
        raise ValueError("research question обязателен")
    try:
        hlimit = int(hypothesis_limit)
    except (TypeError, ValueError):
        raise ValueError("hypothesis_limit — целое 1..%d" % MAX_HYPOTHESIS_LIMIT)
    try:
        ebudget = int(experiment_budget)
    except (TypeError, ValueError):
        raise ValueError("experiment_budget — целое 1..%d" % MAX_EXPERIMENT_BUDGET)
    if not 1 <= hlimit <= MAX_HYPOTHESIS_LIMIT:
        raise ValueError("hypothesis_limit — целое 1..%d" % MAX_HYPOTHESIS_LIMIT)
    if not 1 <= ebudget <= MAX_EXPERIMENT_BUDGET:
        raise ValueError("experiment_budget — целое 1..%d" % MAX_EXPERIMENT_BUDGET)
    prohibited = [_clip(s, 100) for s in (prohibited_sources or [])
                  if _clip(s, 100)]
    with _RUNS_LOCK:
        run = dict(
            schema_version=SCHEMA_VERSION,
            run_id=_next_run_id(),
            task_id=task_id,
            question=question,
            scope=_clip(scope, 500),
            prohibited_sources=prohibited,
            hypothesis_limit=hlimit,
            experiment_budget=ebudget,
            deadline=_clip(deadline, 40),
            expected_evidence=_clip(expected_evidence, 1000),
            status="active", stop_reason="",
            plan=[
                dict(kind="sources", title="Собрать артефакты-источники",
                     status="pending"),
                dict(kind="reconcile",
                     title="Сверить наблюдения и статусы гипотез",
                     status="pending"),
                dict(kind="experiment",
                     title="Проверки по нерешённым гипотезам",
                     status="pending"),
            ],
            hypotheses=[], observations=[],
            llm_attempted=False,
            reconciled_obs=0, idle_steps=0,
            budget=dict(steps_used=0, experiments_used=0),
            report=None,
            actor=_clip(by, 100) or "agent",
            created_at=store.now_iso(), updated_at=store.now_iso(),
        )
        _write(run)
    store.append_log(task_id, "Research %s создан (вопрос: %s..., лимит "
                     "гипотез %d, бюджет экспериментов %d, by=%s)"
                     % (run["run_id"], question[:80], hlimit, ebudget, by))
    return run


def read_run(run_id):
    run = _read(run_id)
    if run is None:
        raise KeyError(run_id)
    return run


def list_runs(task_id=None):
    """Список run'ов (новые сверху); task_id — фильтр по задаче."""
    if not config.RESEARCH.exists():
        return []
    out = []
    for p in sorted(config.RESEARCH.glob("R*.json"), reverse=True):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        if not isinstance(data, dict) or data.get("schema_version") != SCHEMA_VERSION:
            continue
        if task_id and data.get("task_id") != task_id:
            continue
        out.append(dict(
            run_id=data.get("run_id"), task_id=data.get("task_id"),
            question=data.get("question"), status=data.get("status"),
            stop_reason=data.get("stop_reason"),
            hypotheses=len(data.get("hypotheses") or []),
            observations=len(data.get("observations") or []),
            budget=data.get("budget"),
            created_at=data.get("created_at"),
            updated_at=data.get("updated_at")))
    return out


# --- гипотезы и наблюдения ----------------------------------------------------

def add_hypothesis(run_id, claim, prediction="", evidence_needed="",
                   by="agent"):
    """Добавить гипотезу вручную. Новый статус всегда untested."""
    with _RUNS_LOCK:
        run = read_run(run_id)
        if run["status"] != "active":
            raise ValueError("research %s завершён" % run_id)
        if len(run["hypotheses"]) >= run["hypothesis_limit"]:
            raise ValueError("достигнут лимит гипотез (%d)"
                             % run["hypothesis_limit"])
        claim = _clip(claim, _MAX_CLAIM)
        if not claim:
            raise ValueError("формулировка гипотезы обязательна")
        h = dict(
            hypothesis_id="H%03d" % (len(run["hypotheses"]) + 1),
            claim=claim,
            prediction=_clip(prediction, _MAX_CLAIM),
            evidence_needed=_clip(evidence_needed, 500),
            status="untested", observation_ids=[], problems=[],
            created_by=_clip(by, 100) or "agent",
            created_at=store.now_iso(), updated_at=store.now_iso())
        run["hypotheses"].append(h)
        _write(run)
    store.append_log(run["task_id"], "Research %s: гипотеза %s добавлена "
                     "(by=%s)" % (run_id, h["hypothesis_id"], by))
    return h


def add_observation(run_id, hypothesis_id, source_type, artifact_id, *,
                    relation="supports", text="", by="agent", judge=""):
    """Привязать наблюдение (evidence) к гипотезе: источник — артефакт
    задачи, существование и права проверяются, sha256 фиксируется.
    Запрещённый брифом источник и дубликат (та же гипотеза + тот же
    артефакт) отклоняются: новая проверка требует нового основания."""
    from server import evidence_map
    if source_type not in evidence_map.EVIDENCE_TYPES:
        raise ValueError("source_type — одно из %s"
                         % "|".join(evidence_map.EVIDENCE_TYPES))
    if relation not in RELATIONS:
        raise ValueError("relation — одно из %s" % "|".join(RELATIONS))
    if judge not in JUDGES:
        raise ValueError("judge — одно из %s" % "|".join(j for j in JUDGES if j))
    with _RUNS_LOCK:
        run = read_run(run_id)
        if run["status"] != "active":
            raise ValueError("research %s завершён" % run_id)
        if source_type in run["prohibited_sources"]:
            raise ValueError("источник %s запрещён брифом исследования"
                             % source_type)
        hyp = next((h for h in run["hypotheses"]
                    if h.get("hypothesis_id") == hypothesis_id), None)
        if hyp is None:
            raise KeyError("гипотеза не найдена: %s" % hypothesis_id)
        if any(o.get("artifact_id") == artifact_id
               for o in run["observations"]
               if o.get("hypothesis_id") == hypothesis_id):
            raise ValueError("наблюдение от %s по гипотезе %s уже "
                             "зарегистрировано: повторная проверка требует "
                             "нового основания" % (artifact_id, hypothesis_id))
        art = store.read_artifact(run["task_id"], artifact_id)
        if not art:
            raise ValueError("артефакт не найден: %s" % artifact_id)
        if art.get("access") == "owner" and str(by or "") != "owner":
            raise PermissionError("артефакт %s доступен только владельцу"
                                  % artifact_id)
        oid = "O%03d" % (len(run["observations"]) + 1)
        obs = dict(
            observation_id=oid, hypothesis_id=hypothesis_id,
            source_type=source_type, artifact_id=artifact_id,
            sha256=str(art.get("sha256") or ""),
            relation=relation, text=_clip(text, _MAX_TEXT),
            judge=judge, judge_note="",
            created_by=_clip(by, 100) or "agent",
            created_at=store.now_iso())
        run["observations"].append(obs)
        hyp["observation_ids"] = (hyp.get("observation_ids") or []) + [oid]
        _write(run)
    store.append_log(run["task_id"], "Research %s: наблюдение %s (%s, %s, "
                     "by=%s)" % (run_id, oid, source_type, relation, by))
    return obs


# --- целостность источников ---------------------------------------------------

def _artifact_integrity(task_id, artifact_id, expected_sha):
    """intact | changed | missing (по Artifact Registry)."""
    art = store.read_artifact(task_id, artifact_id)
    if not art:
        return None, "missing"
    p = art.get("path")
    if not p:
        return art, "intact"
    digest = hashlib.sha256()
    try:
        with Path(p).open("rb") as fh:
            for chunk in iter(lambda: fh.read(256 * 1024), b""):
                digest.update(chunk)
    except OSError:
        return art, "missing"
    return art, ("intact" if digest.hexdigest() == expected_sha else "changed")


# --- LLM (недоверенные данные, только текстовые поля) -------------------------

def _llm_hypotheses(run):
    """Генерация гипотез ролью adviser (если настроена). Ответ LLM —
    данные: принимаются только валидные JSON-объекты с текстовыми
    полями (с обрезкой); невалидный ответ гипотез не создаёт.
    Возвращает (список, ошибка|'')."""
    from server import config as cfg, llm
    if not cfg.enabled_llm_roles("adviser"):
        return [], "LLM-роль adviser не настроена — гипотезы добавляются вручную"
    prompt = (
        "Ты методолог исследований. По вопросу построй до %d проверяемых "
        "гипотез. Ответь ТОЛЬКО JSON-массивом объектов с полями: claim "
        "(фальсифицируемое утверждение), prediction (что наблюдаем, если "
        "гипотеза верна), evidence_needed (какие данные нужны). Без текста "
        "вне JSON.\nВопрос: %s\nОбласть: %s\nОжидаемые доказательства: %s"
        "\nЗапрещённые источники: %s"
        % (run["hypothesis_limit"], run["question"], run["scope"] or "-",
           run["expected_evidence"] or "-",
           ", ".join(run["prohibited_sources"]) or "нет"))
    try:
        resp = llm.chat_with_fallback("", [{"role": "user",
                                            "content": prompt}],
                                      role="adviser",
                                      temperature=cfg.LLM_TEMPERATURE_ADVISER,
                                      task=dict(text=run["question"]))
        raw = (resp.text or "").strip()
        start, end = raw.find("["), raw.rfind("]")
        if start < 0 or end <= start:
            raise ValueError("в ответе LLM нет JSON-массива")
        items = json.loads(raw[start:end + 1])
        if not isinstance(items, list):
            raise ValueError("ожидался JSON-массив")
    except Exception as e:  # noqa: BLE001 — LLM недоступна, цикл идёт вручную
        return [], "генерация гипотез не удалась: %s" % str(e)[:200]
    out = []
    for item in items[:run["hypothesis_limit"]]:
        if not isinstance(item, dict) or not _clip(item.get("claim"), 50):
            continue
        out.append(dict(
            hypothesis_id="H%03d" % (len(run["hypotheses"]) + len(out) + 1),
            claim=_clip(item.get("claim"), _MAX_CLAIM),
            prediction=_clip(item.get("prediction"), _MAX_CLAIM),
            evidence_needed=_clip(item.get("evidence_needed"), 500),
            status="untested", observation_ids=[], problems=[],
            created_by="llm",
            created_at=store.now_iso(), updated_at=store.now_iso()))
    return out, ("" if out else "LLM вернул невалидный список гипотез")


def _llm_judge(run, observation, hypothesis):
    """LLM-оценка «подтверждает ли наблюдение гипотезу» (да/нет/неясно).
    Содержимое наблюдения исполняется только как текст промпта.
    Возвращает (получено ли суждение, пометка)."""
    from server import config as cfg, llm
    if not cfg.enabled_llm_roles("adviser"):
        return False, ""
    prompt = (
        "Гипотеза: %s\nОжидание: %s\nНаблюдение (источник: %s): %s\n"
        "Подтверждает ли наблюдение гипотезу? Ответь ровно одним словом: "
        "да | нет | неясно"
        % (hypothesis["claim"], hypothesis.get("prediction") or "-",
           observation["source_type"], observation["text"][:1500]))
    try:
        resp = llm.chat_with_fallback("", [{"role": "user",
                                            "content": prompt}],
                                      role="adviser", temperature=0.0,
                                      task=dict(text=run["question"]))
        verdict = (resp.text or "").strip().lower()
    except Exception:  # noqa: BLE001 — суждение недоступно, наблюдение без него
        return False, ""
    return True, "llm: %s" % _clip(verdict, 200)


# --- reconcile ----------------------------------------------------------------

def _reconcile(run):
    """Пересчёт статусов гипотез по наблюдениям (идемпотентен):
    - целостный contradict-источник -> rejected (перекрывает всё);
    - supporting-наблюдение с суждением (human|llm) и целым источником
      -> supported;
    - источника сломан у поддержанной ранее -> inconclusive;
    - иначе прежний статус (наблюдение без суждения не подтверждает)."""
    for h in run["hypotheses"]:
        obs = [o for o in run["observations"]
               if o.get("hypothesis_id") == h["hypothesis_id"]]
        contradicted = False
        supporting = []
        problems = []
        for o in obs:
            art, integrity = _artifact_integrity(
                run["task_id"], o.get("artifact_id"), o.get("sha256"))
            if art is None:
                problems.append("артефакт %s не найден" % o.get("artifact_id"))
                continue
            if integrity == "changed":
                problems.append("артефакт %s изменён после регистрации "
                                "(sha256)" % o.get("artifact_id"))
                continue
            if integrity == "missing":
                problems.append("файл артефакта %s отсутствует"
                                % o.get("artifact_id"))
                continue
            if o.get("relation") == "contradicts":
                contradicted = True
            elif (o.get("relation") == "supports"
                  and o.get("judge") in ("human", "llm")):
                supporting.append(o)
        if contradicted:
            status = "rejected"
        elif h["status"] == "supported" and problems:
            status = "inconclusive"
        elif supporting and h["status"] in ("untested", "inconclusive"):
            status = "supported"
        else:
            status = h["status"]
        h["status"] = status
        h["problems"] = problems[:10]
        h["observation_ids"] = [o["observation_id"] for o in obs]
        h["updated_at"] = store.now_iso()


# --- отчёт и финализация ------------------------------------------------------

def _report(run):
    """Финальный доказательный отчёт: факты, гипотезы, опровергнутое,
    неопределённость, рекомендуемая проверка. supported — подтверждение
    по текущим данным, НЕ установленная root cause (disclaimer)."""
    facts = []
    for o in run["observations"]:
        art, integrity = _artifact_integrity(
            run["task_id"], o.get("artifact_id"), o.get("sha256"))
        if integrity == "intact":
            facts.append(dict(observation_id=o["observation_id"],
                              hypothesis_id=o["hypothesis_id"],
                              source_type=o["source_type"],
                              artifact_id=o["artifact_id"],
                              relation=o["relation"],
                              text=o["text"][:500]))
    gaps, next_checks = [], []
    for h in run["hypotheses"]:
        if not h.get("observation_ids"):
            gaps.append(dict(hypothesis_id=h["hypothesis_id"],
                             claim=h["claim"],
                             evidence_needed=h.get("evidence_needed")
                             or "источники не указаны"))
        if h["status"] in ("untested", "inconclusive"):
            note = ""
            if h.get("problems"):
                note = "; проблемы: " + "; ".join(h["problems"][:3])
            next_checks.append("эксперимент по гипотезе %s: %s%s"
                               % (h["hypothesis_id"], h["claim"], note))
    return dict(
        question=run["question"], scope=run["scope"], facts=facts,
        hypotheses=[dict(hypothesis_id=h["hypothesis_id"], claim=h["claim"],
                         prediction=h.get("prediction") or "",
                         status=h["status"],
                         observation_ids=h.get("observation_ids") or [],
                         problems=h.get("problems") or [])
                    for h in run["hypotheses"]],
        supported=[h["claim"] for h in run["hypotheses"]
                   if h["status"] == "supported"],
        rejected=[h["claim"] for h in run["hypotheses"]
                  if h["status"] == "rejected"],
        uncertain=[h["claim"] for h in run["hypotheses"]
                   if h["status"] in ("untested", "inconclusive")],
        gaps=gaps, next_experiment=next_checks,
        stop_reason=run.get("stop_reason") or "",
        disclaimer="supported — подтверждение по собранным данным, "
                   "не установленная root cause")


def _finalize(run, stop_reason, by):
    """Завершить run: статус, отчёт, артефакт (Artifact Registry) и
    структурированный результат (Result Registry). При исчерпанном
    бюджете итог честно частичный: нерешённые гипотезы — uncertain."""
    run["status"] = ("completed" if stop_reason == "question_answered"
                     else "stopped")
    run["stop_reason"] = _clip(stop_reason, 200)
    rep = _report(run)
    run["report"] = rep
    _write(run)
    store.append_log(run["task_id"], "Research %s завершён (%s): supported "
                     "%d, rejected %d, uncertain %d, by=%s"
                     % (run["run_id"], stop_reason, len(rep["supported"]),
                        len(rep["rejected"]), len(rep["uncertain"]), by))
    art = None
    try:
        art = store.add_artifact(
            run["task_id"], atype="text",
            text=json.dumps(rep, ensure_ascii=False, indent=1),
            name="research-%s" % run["run_id"],
            created_by=str(by or "agent"),
            origin="research:%s" % run["run_id"],
            note="отчёт автоматического исследователя (промпт 22/30)")
    except Exception:  # noqa: BLE001 — реестр недоступен, отчёт остаётся в run
        pass
    try:
        from server import results
        findings = []
        for h in run["hypotheses"]:
            refs = [o.get("artifact_id") for o in run["observations"]
                    if o.get("hypothesis_id") == h["hypothesis_id"]]
            st = dict(supported="confirmed", rejected="refuted").get(
                h["status"], "unverified")
            findings.append(dict(id="H:" + h["hypothesis_id"],
                                 title=h["claim"], severity="info",
                                 verification_status=st,
                                 evidence_refs=refs))
        limitations = ["гипотеза без наблюдений: %s" % g["hypothesis_id"]
                       for g in rep["gaps"]]
        limitations += [p for h in run["hypotheses"]
                        for p in (h.get("problems") or [])]
        results.save_result(run["task_id"], dict(
            schema_version=results.SCHEMA_VERSION, category="research",
            status="completed", outcome="verification_pending",
            summary="Исследование %s: %s (стоп: %s; supported %d, rejected "
                    "%d, uncertain %d)"
                    % (run["run_id"], run["question"], stop_reason,
                       len(rep["supported"]), len(rep["rejected"]),
                       len(rep["uncertain"])),
            findings=findings, limitations=limitations,
            next_actions=rep["next_experiment"],
            artifacts=[art["id"]] if art else []), by=str(by or "agent"))
    except Exception:  # noqa: BLE001 — реестр результата не блокирует run
        pass
    return dict(run_id=run["run_id"], step="finalize",
                action=run["stop_reason"], run=run)


def _step_view(run, step, action, message):
    return dict(run_id=run["run_id"], step=step, action=action,
                message=message, run=run)


# --- цикл ---------------------------------------------------------------------

def continue_run(run_id, by="agent"):
    """Один шаг цикла исследования (структурированный результат шага,
    HTTP не удерживается): генерация гипотез -> LLM-оценка новых
    supporting-наблюдений (<= _MAX_JUDGE_CALLS за шаг) -> reconcile ->
    критерии остановки. IDLE_LIMIT шагов без новых наблюдений — честная
    остановка no_new_evidence (повтор одних выводов)."""
    with _RUNS_LOCK:
        run = read_run(run_id)
        if run["status"] != "active":
            raise ValueError("research %s завершён (%s)" % (run_id,
                                                            run["status"]))
        if run.get("deadline") and store.now_iso() > run["deadline"]:
            return _finalize(run, "deadline", by)
        if run["budget"]["experiments_used"] >= run["experiment_budget"]:
            return _finalize(run, "budget_exhausted", by)
        # шаг 1: гипотез нет — генерация (одна попытка за существование run)
        if not run["hypotheses"]:
            if run.get("llm_attempted"):
                return _step_view(
                    run, "hypotheses", "hypotheses_needed",
                    "гипотез нет: LLM уже пробовали, добавьте вручную "
                    "POST /api/research/runs/%s/hypotheses" % run_id)
            run["llm_attempted"] = True
            created, err = _llm_hypotheses(run)
            run["hypotheses"] = created
            _write(run)
            store.append_log(run["task_id"],
                             "Research %s: генерация гипотез — %s"
                             % (run_id, ("создано %d" % len(created))
                                if created else (err or "не создано")))
            if not created:
                return _step_view(run, "hypotheses", "hypotheses_needed",
                                  err or "гипотезы не сгенерированы")
            return _step_view(run, "hypotheses", "hypotheses_created",
                              "создано гипотез: %d" % len(created))
        # шаг 2: LLM-оценка новых supporting-наблюдений без суждения
        new_obs = run["observations"][int(run.get("reconciled_obs") or 0):]
        judged = 0
        for o in new_obs:
            if judged >= _MAX_JUDGE_CALLS:
                break
            if o.get("relation") != "supports" or o.get("judge"):
                continue
            hyp = next((h for h in run["hypotheses"]
                        if h["hypothesis_id"] == o["hypothesis_id"]), None)
            if hyp is None or hyp["status"] == "rejected":
                continue
            ok, note = _llm_judge(run, o, hyp)
            if ok:
                o["judge"] = "llm"
                o["judge_note"] = note
                judged += 1
        # шаг 3: reconcile на каждом шаге (целостность источников может
        # измениться и без новых наблюдений); эксперимент-батч — только
        # по новым наблюдениям
        _reconcile(run)
        if new_obs:
            run["budget"]["experiments_used"] += 1
            run["budget"]["steps_used"] += 1
            run["reconciled_obs"] = len(run["observations"])
            run["idle_steps"] = 0
            unresolved = [h for h in run["hypotheses"]
                          if h["status"] in ("untested", "inconclusive")]
            for item in run["plan"]:
                if item["kind"] == "sources" and run["observations"]:
                    item["status"] = "done"
                elif item["kind"] == "reconcile":
                    item["status"] = "done"
                elif item["kind"] == "experiment":
                    item["status"] = "done" if not unresolved else "in_progress"
        else:
            run["idle_steps"] = int(run.get("idle_steps") or 0) + 1
            if run["idle_steps"] >= _IDLE_LIMIT:
                return _finalize(run, "no_new_evidence", by)
            _write(run)
            return _step_view(
                run, "reconcile", "evidence_needed",
                "новых наблюдений нет: приложите артефакты "
                "(POST .../observations); шагов без прогресса: %d/%d"
                % (run["idle_steps"], _IDLE_LIMIT))
        # шаг 4: критерии остановки
        unresolved = [h for h in run["hypotheses"]
                      if h["status"] in ("untested", "inconclusive")]
        if not unresolved and run["hypotheses"]:
            return _finalize(run, "question_answered", by)
        if run["budget"]["experiments_used"] >= run["experiment_budget"]:
            return _finalize(run, "budget_exhausted", by)
        _write(run)
        store.append_log(run["task_id"],
                         "Research %s: шаг %d — supported %d, rejected %d, "
                         "uncertain %d (бюджет %d/%d)"
                         % (run_id, run["budget"]["steps_used"],
                            len([h for h in run["hypotheses"]
                                 if h["status"] == "supported"]),
                            len([h for h in run["hypotheses"]
                                 if h["status"] == "rejected"]),
                            len(unresolved),
                            run["budget"]["experiments_used"],
                            run["experiment_budget"]))
        return _step_view(
            run, "reconcile", "continue",
            "гипотез решено: %d из %d"
            % (len(run["hypotheses"]) - len(unresolved),
               len(run["hypotheses"])))


def stop_run(run_id, reason="human_decision", by="owner"):
    """Остановить run (в т.ч. критерий «требуется решение человека»)
    с честным частичным итогом."""
    if not str(reason or "").strip():
        raise ValueError("причина остановки обязательна")
    with _RUNS_LOCK:
        run = read_run(run_id)
        if run["status"] != "active":
            raise ValueError("research %s уже завершён" % run_id)
        return _finalize(run, reason, by)
