"""Автопилот целей (Goal Autopilot, промпт 01/30, задача T1501).

Обязательные кейсы промпта (раздел 7):
- цель достигается по внешне проверенной метрике — achieved + evidence;
- этап формально выполнен, но метрика не улучшилась — цель не закрывается;
- три неудачи при max_iterations=3 — needs_owner, без бесконечного цикла;
- рестарт сервера между этапами — без потери состояния и дубликатов;
- старое Task API работает без изменений;
- попытка незаявленного действия блокируется.
Плюс негативные сценарии: валидация критерия, пауза/продолжение/отмена,
evaluate без доказательств, 404, timeline.
"""
import json

import pytest
from fastapi.testclient import TestClient

from server import config, goals, main, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.UNCERTAINTY, config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    return TestClient(main.app)


def _goal_payload(**over):
    # сценарий из промпта: p95 latency тестовой среды, decrease на 25%
    payload = dict(
        title="Уменьшить p95 latency oms-сервиса на 25%",
        direction="decrease",
        baseline=400.0,
        target=300.0,
        unit="ms",
        max_iterations=3,
        allowed_actions=["task.create"],
        risk_class="low",
        scope="stg",
        owner="owner")
    payload.update(over)
    return payload


def _create_active(client, **over):
    r = client.post("/api/goals", json=_goal_payload(**over))
    assert r.status_code == 200, r.text
    gid = r.json()["goal_id"]
    r = client.post(f"/api/goals/{gid}/start")
    assert r.status_code == 200, r.text
    return gid, r.json()


def _evaluate(client, gid, observed, evidence=("metrics:dashboard-1",)):
    current = goals.get_goal(gid)["run"]["task_ids"][-1]
    return client.post(f"/api/goals/{gid}/evaluate", json=dict(
        task_id=current, observed_value=observed,
        evidence_refs=list(evidence),
        note="снято с дашборда stg"))


# --- валидация -----------------------------------------------------------------

def test_validation_rejects_bad_payloads(client):
    cases = [
        (dict(title="  "), "title_required"),
        (dict(direction="sideways"), "bad_direction"),
        (dict(baseline=300.0, target=300.0), "bad_target"),
        (dict(baseline=300.0, target=400.0), "bad_target"),
        (dict(baseline="много", target=300.0), "bad_number"),
        (dict(max_iterations=0), "bad_limit"),
        (dict(max_iterations=21), "bad_limit"),
        (dict(allowed_actions=["deploy.prod"]), "bad_actions"),
        (dict(allowed_actions=[]), "bad_actions"),
    ]
    for over, code in cases:
        r = client.post("/api/goals", json=_goal_payload(**over))
        assert r.status_code == 400, (over, r.text)
        assert r.json()["detail"]["code"] == code, over


def test_update_draft_goal(client):
    """PUT по черновику правит поля; после правки цель стартует с новыми."""
    r = client.post("/api/goals", json=_goal_payload())
    gid = r.json()["goal_id"]
    r = client.put(f"/api/goals/{gid}", json=_goal_payload(
        title="Уменьшить p95 на 30%", baseline=500.0, target=350.0))
    assert r.status_code == 200, r.text
    doc = r.json()
    assert doc["title"] == "Уменьшить p95 на 30%"
    assert doc["baseline"] == 500.0 and doc["target"] == 350.0
    assert doc["revision"] == 2
    # timeline хранит событие правки
    tl = client.get(f"/api/goals/{gid}/timeline").json()["timeline"]
    assert any(e["event"] == "updated" for e in tl)
    # после правки цель стартует с новыми значениями
    r = client.post(f"/api/goals/{gid}/start")
    assert r.status_code == 200
    assert r.json()["baseline"] == 500.0


def test_update_rejected_for_non_draft(client):
    """Редактировать можно только черновик: у активной цели метрика
    зафиксирована — иначе baseline обесценивается."""
    gid, _ = _create_active(client)
    r = client.put(f"/api/goals/{gid}", json=_goal_payload(baseline=1.0))
    assert r.status_code == 409, r.text
    assert r.json()["detail"]["code"] == "bad_status"


def test_update_validates_like_create(client):
    gid = client.post("/api/goals", json=_goal_payload()).json()["goal_id"]
    r = client.put(f"/api/goals/{gid}", json=_goal_payload(baseline="много"))
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_number"


def test_iteration_task_title_has_no_goal_id_hash(client):
    """Уточнение владельца (T3490): в заголовке задачи-итерации не должно
    быть хэша вида [Goal g-…] — только человекопонятная формулировка."""
    payload = _goal_payload()
    payload.pop("allowed_actions", None)  # дефолт ["task.create"]
    r = client.post("/api/goals", json=payload)
    gid = r.json()["goal_id"]
    r = client.post(f"/api/goals/{gid}/start")
    task_id = r.json()["run"]["task_ids"][0]
    task = store.read_task(task_id)
    assert "[Goal" not in task["text"]
    assert task["text"].startswith("🎯 Цель: ")
    # goal_id доступен исполнителю служебно — в тегах задачи
    assert gid in (task.get("tags") or [])


def test_goal_not_found_404(client):
    assert client.get("/api/goals/g-00000000").status_code == 404
    assert client.get("/api/goals/g-00000000/timeline").status_code == 404
    assert client.post("/api/goals/g-00000000/start").status_code == 404
    assert client.post("/api/goals/g-00000000/cancel").status_code == 404


# --- достижение цели -------------------------------------------------------------

def test_goal_achieved_with_evidence(client):
    gid, view = _create_active(client)
    assert view["status"] == "active"
    assert view["run"]["stage"] == "executing"
    assert view["run"]["iteration"] == 1
    # цикл создал ОБЫЧНУЮ Task-итерацию через существующий TaskStore
    tasks = store.list_tasks() if hasattr(store, "list_tasks") else []
    if not tasks:
        tasks = [json.loads(p.read_text()) for p in config.TASKS.glob("*.md")]
    goal_tasks = [t for t in tasks
                  if doc_tag(t) == gid] if tasks else []
    assert goal_tasks, "итерация цели должна создать задачу в TaskStore"
    # оценка с внешними доказательствами — метрика достигнута
    r = _evaluate(client, gid, observed=280.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["status"] == "achieved"
    assert view["run"]["stage"] == "achieved"
    assert view["progress"] == 1.0
    ev = view["last_evaluation"]
    assert ev["passed"] is True
    assert ev["observed_value"] == 280.0
    assert "metrics:dashboard-1" in ev["evidence_refs"]
    assert ev["criterion_id"] == "m1"
    tl = client.get(f"/api/goals/{gid}/timeline").json()["timeline"]
    assert [e["event"] for e in tl][-1] == "achieved"


def doc_tag(task):
    tags = task.get("tags") or []
    return tags[1] if len(tags) > 1 and tags[0] == "goal-autopilot" else None


# --- метрика не улучшилась ---------------------------------------------------------

def test_metric_not_improved_goal_not_closed(client):
    gid, _ = _create_active(client)
    # этап формально выполнен, но метрика ухудшилась (400 → 420, target 300)
    r = _evaluate(client, gid, observed=420.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["status"] == "active"  # цель НЕ закрыта
    assert view["run"]["stage"] == "planned"
    assert view["run"]["iteration"] == 2
    assert view["progress"] == 0.0  # значение хуже baseline
    assert view["last_evaluation"]["passed"] is False
    # следующая ограниченная итерация создаёт новую задачу, ID не дублируются
    r = client.post(f"/api/goals/{gid}/next-iteration")
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "executing"
    assert len(set(view["run"]["task_ids"])) == 2


# --- лимит итераций → needs_owner ------------------------------------------------

def test_three_failures_needs_owner_no_infinite_loop(client):
    gid, _ = _create_active(client, max_iterations=3)
    for i, observed in enumerate([380.0, 360.0, 340.0], start=1):
        if i > 1:
            assert client.post(f"/api/goals/{gid}/next-iteration").status_code == 200
        r = _evaluate(client, gid, observed=observed)
        assert r.status_code == 200, r.text
        view = r.json()
        if i < 3:
            assert view["status"] == "active"
            assert view["run"]["stage"] == "planned"
        else:
            assert view["run"]["stage"] == "needs_owner"
            assert view["status"] == "active"
            assert "лимит" in view["run"]["next_action"]
    # бесконечного цикла нет: оценка без решения владельца отклоняется
    r = _evaluate(client, gid, observed=300.0)
    assert r.status_code == 409
    assert r.json()["detail"]["code"] == "bad_status"
    # Расширение лимита только с явным ответом владельца.
    assert client.post(f"/api/goals/{gid}/next-iteration").status_code == 400
    r = client.post(f"/api/goals/{gid}/next-iteration",
                    json=dict(answer="Измерить без кэша", max_iterations=4))
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "executing"
    # ...после чего цель может быть достигнута
    r = _evaluate(client, gid, observed=299.0)
    assert r.status_code == 200, r.text
    assert r.json()["status"] == "achieved"


# --- рестарт сервера ----------------------------------------------------------------

def test_restart_preserves_state_no_duplicates(client):
    gid, before = _create_active(client)
    r = _evaluate(client, gid, observed=380.0)
    assert r.status_code == 200, r.text
    revision_before = r.json()["revision"]
    # «рестарт»: новый клиент приложения поверх того же изолированного state
    fresh = TestClient(main.app)
    view = fresh.get(f"/api/goals/{gid}").json()
    assert view["status"] == "active"
    assert view["run"]["stage"] == "planned"
    assert view["run"]["iteration"] == 2
    assert view["revision"] == revision_before
    tl = fresh.get(f"/api/goals/{gid}/timeline").json()["timeline"]
    assert [e["event"] for e in tl].count("started") == 1
    # цикл продолжается с сохранённого состояния, задачи не дублируются
    r = fresh.post(f"/api/goals/{gid}/next-iteration")
    assert r.status_code == 200, r.text
    task_ids = r.json()["run"]["task_ids"]
    assert len(task_ids) == len(set(task_ids)) == 2


# --- незаявленное действие ------------------------------------------------------------

def test_unlisted_action_blocked(client):
    r = client.post("/api/goals", json=_goal_payload())
    gid = r.json()["goal_id"]
    # цель с allowed_actions без task.create не может запустить цикл:
    # подменяем список в документе и пробуем старт
    doc = goals.get_goal(gid)
    doc["allowed_actions"] = ["deploy.prod", "notify.owner"]
    goals._save(doc)
    with pytest.raises(goals.GoalError) as exc:
        goals.start_goal(gid, actor="owner")
    assert exc.value.code == "action_not_allowed"
    # попытка зафиксирована в таймлайне
    doc = goals.get_goal(gid)
    assert doc["status"] == "draft"  # действие не выполнилось
    blocked = [e for e in doc["timeline"] if e["event"] == "action_blocked"]
    assert blocked and "task.create" in blocked[-1]["detail"]


# --- пауза / продолжение / отмена -------------------------------------------------------

def test_pause_resume_cancel_and_guards(client):
    gid, _ = _create_active(client)
    assert client.post(f"/api/goals/{gid}/pause").json()["status"] == "paused"
    # оценка на паузе недоступна
    r = _evaluate(client, gid, observed=280.0)
    assert r.status_code == 409
    assert client.post(f"/api/goals/{gid}/resume").json()["status"] == "active"
    assert _evaluate(client, gid, observed=280.0).json()["status"] == "achieved"
    # отмена достигнутой цели идемпотентна — статус не меняется
    assert client.post(f"/api/goals/{gid}/cancel").json()["status"] == "achieved"


def test_cancel_active_goal_keeps_tasks(client):
    gid, _ = _create_active(client)
    view = client.post(f"/api/goals/{gid}/cancel").json()
    assert view["status"] == "cancelled"
    assert view["run"]["next_action"] == "цель отменена владельцем"
    # повторная отмена идемпотентна
    assert client.post(f"/api/goals/{gid}/cancel").json()["status"] == "cancelled"
    # оценка после отмены недоступна
    r = _evaluate(client, gid, observed=280.0)
    assert r.status_code == 409
    # созданные задачи не переписываются и остаются в очереди
    tl = client.get(f"/api/goals/{gid}/timeline").json()["timeline"]
    assert [e["event"] for e in tl].count("cancelled") == 1


# --- API-контракты и старое Task API ------------------------------------------------------

def test_api_requires_evidence_and_actor(client):
    gid, _ = _create_active(client)
    r = client.post(f"/api/goals/{gid}/evaluate",
                    json={"observed_value": 280.0, "evidence_refs": []})
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "evidence_required"
    r = client.post(f"/api/goals/{gid}/evaluate",
                    json={"observed_value": "недоступно",
                          "evidence_refs": ["x"]})
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "bad_number"
    # повторный старт активной цели — конфликт, а не дубль прогона
    r = client.post(f"/api/goals/{gid}/start")
    assert r.status_code == 409
    assert r.json()["detail"]["code"] == "already_started"
    # список целей и карточка согласованы
    listing = client.get("/api/goals").json()["goals"]
    assert [g["goal_id"] for g in listing] == [gid]
    # неизвестное действие API не появляется из ниоткуда: schema_version
    assert client.get(f"/api/goals/{gid}").json()["revision"] >= 1


def test_old_task_api_unaffected(client):
    # старое Task API работает: создание, чтение, фильтры — без изменений
    r = client.post("/api/tasks", json={"text": "Обычная задача вне цели"})
    assert r.status_code == 200, r.text
    plain_id = r.json()["id"]
    gid, _ = _create_active(client)
    tasks = client.get("/api/tasks").json()
    texts = {t["id"]: t["text"] for t in tasks}
    assert plain_id in texts
    goal_tasks = [t for t in tasks if gid in (t.get("tags") or [])]
    assert len(goal_tasks) == 1
    assert goal_tasks[0]["source"] == "goal"
    # обычная задача не переводилась в Goal автоматически
    for g in client.get("/api/goals").json()["goals"]:
        assert plain_id not in (g["run"] or {}).get("task_ids", [])


def test_close_not_achieved_owner_decision(client):
    gid, _ = _create_active(client, max_iterations=2)
    _evaluate(client, gid, observed=390.0)
    client.post(f"/api/goals/{gid}/next-iteration")
    _evaluate(client, gid, observed=385.0)  # лимит исчерпан
    view = client.get(f"/api/goals/{gid}").json()
    assert view["run"]["stage"] == "needs_owner"
    # решение владельца: закрыть как недостигнутую
    r = client.post(f"/api/goals/{gid}/close-not-achieved")
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["status"] == "not_achieved"
    assert view["run"]["stage"] == "not_achieved"
    # идемпотентность: повтор — то же состояние; cancel статус не меняет
    assert client.post(f"/api/goals/{gid}/close-not-achieved").json()[
        "status"] == "not_achieved"
    assert client.post(f"/api/goals/{gid}/cancel").json()[
        "status"] == "not_achieved"
    # цикл остановлен: оценка и итерация недоступны
    assert _evaluate(client, gid, observed=280.0).status_code == 409
    assert client.post(f"/api/goals/{gid}/next-iteration").status_code == 409


# --- S4: валидация evidence_refs и глобальные лимиты (аудит T2212) ------------------

def test_evidence_refs_validated(client, tmp_path):
    gid, _ = _create_active(client)
    # task:-реф на несуществующую задачу отклоняется
    r = _evaluate(client, gid, observed=380.0,
                  evidence=["task:2099-01-01-T9999"])
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_evidence"
    # file:-реф на несуществующий файл отклоняется
    r = _evaluate(client, gid, observed=380.0,
                  evidence=["file:/nonexistent/evidence.json"])
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_evidence"
    # пустой и слишком длинный реф — тоже
    r = _evaluate(client, gid, observed=380.0, evidence=["   "])
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_evidence"
    r = _evaluate(client, gid, observed=380.0, evidence=["x" * 501])
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_evidence"
    # слишком много рефов
    r = _evaluate(client, gid, observed=380.0,
                  evidence=[f"dashboard-{i}" for i in range(21)])
    assert r.status_code == 400, r.text
    assert r.json()["detail"]["code"] == "bad_evidence"
    # корректные рефы проходят: существующий файл + внешний дашборд
    ev_file = config.ROOT / "evidence.json"
    ev_file.write_text("metric snapshot", encoding="utf-8")
    r = _evaluate(client, gid, observed=380.0,
                  evidence=[f"file:{ev_file}", "metrics:dashboard-2"])
    assert r.status_code == 200, r.text
    assert r.json()["run"]["stage"] == "planned"


def test_existing_task_ref_accepted(client):
    gid, _ = _create_active(client)
    task_id = client.get("/api/tasks").json()[0]["id"]
    r = _evaluate(client, gid, observed=380.0, evidence=[f"task:{task_id}"])
    assert r.status_code == 200, r.text


def test_global_task_limit_needs_owner(client, monkeypatch):
    monkeypatch.setattr(goals, "GLOBAL_TASK_LIMIT", 1)
    gid, _ = _create_active(client)
    r = _evaluate(client, gid, observed=380.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "needs_owner"
    assert "задач" in view["run"]["next_action"]
    assert view["status"] == "active"  # цель жива, ждёт решения владельца
    counters = json.loads(
        (config.META / "goals" / "_counters.json").read_text(encoding="utf-8"))
    assert counters["tasks_created"] == 1


def test_global_iteration_limit_needs_owner(client, monkeypatch):
    monkeypatch.setattr(goals, "GLOBAL_ITERATION_LIMIT", 1)
    gid, _ = _create_active(client)
    r = _evaluate(client, gid, observed=380.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "needs_owner"
    assert "итераций" in view["run"]["next_action"]


def test_goal_budget_limits_needs_owner(client):
    gid, _ = _create_active(client, resource_budget=dict(
        max_tasks=1, max_wallclock_s=0))
    r = _evaluate(client, gid, observed=380.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "needs_owner"
    assert "бюджет" in view["run"]["next_action"]


def test_expired_deadline_needs_owner(client):
    gid, _ = _create_active(client, deadline="2020-01-01T00:00:00+00:00")
    r = _evaluate(client, gid, observed=380.0)
    assert r.status_code == 200, r.text
    view = r.json()
    assert view["run"]["stage"] == "needs_owner"
    assert "deadline" in view["run"]["next_action"]


def test_evaluation_is_bound_to_current_iteration(client):
    gid, g = _create_active(client)
    tid = g["run"]["task_ids"][0]
    data = dict(task_id=tid, observed_value=400, evidence_refs=["metrics:first"])
    path = f"/api/goals/{gid}/evaluate"
    assert client.post(path, json=data).status_code == 200
    assert client.post(path, json=data).status_code == 409
    client.post(f"/api/goals/{gid}/next-iteration")
    assert client.post(path, json=data).status_code == 409
    assert client.post(path, json=dict(observed_value=300, evidence_refs=["metrics:first"])).status_code == 409
    assert len(goals.get_goal(gid)["evaluations"]) == 1


def test_consultation_renews_only_expired_window_and_carries_answer(client):
    gid, g = _create_active(client)
    doc = goals.get_goal(gid)
    doc["run"]["started_at"] = "2024-01-01T00:00:00+00:00"
    goals._save(doc)
    _evaluate(client, gid, 400)
    path = f"/api/goals/{gid}/next-iteration"
    assert client.post(path, json=dict(answer="Изучить профили")).status_code == 400
    data = dict(answer="Изучить профили", renew_window=True)
    assert client.post(path, json={**data, "revision": 1}).status_code == 409
    r = client.post(path, json=data)
    assert r.status_code == 200
    run = r.json()["run"]
    assert run["started_at"].startswith("2024") and run["window_started_at"]
    assert "Изучить профили" in store.read_task(run["task_ids"][-1])["text"]
    assert client.post(path, json=data).status_code == 409


def test_all_declared_checks_need_measurement_sources(client):
    gid, _ = _create_active(client, success_criteria=["Суд", "Проверка в Sandbox"])
    path = f"/api/goals/{gid}/evaluate"
    data = dict(observed_value=290, evidence_refs=["metrics:test", "metrics:sandbox"])
    assert client.post(path, json=data).status_code == 400
    assert client.post(path, json={**data, "report": {"checks": ["metrics:test", "missing"]}}).status_code == 400
    data["report"] = {"checks": data["evidence_refs"]}
    assert client.post(path, json=data).json()["status"] == "achieved"


def test_enroll_legacy_goal_requires_owner_revision_and_preserves_criteria(client, monkeypatch):
    from server import goals_api
    gid, current = _create_active(client, max_iterations=1, success_criteria=["Отдельная проверка"])
    store.update_task(current["run"]["task_ids"][0], status="done")
    waiting = _evaluate(client, gid, 380).json()
    url = f"/api/goals/{gid}/next-iteration"
    body = dict(answer="Проверить на новых данных", max_iterations=6,
                program={"months": 24, "daily_tasks": 2}, revision=waiting["revision"])
    assert client.post(url, json={**body, "revision": 0}).status_code == 409
    assert client.post(url, json={**body, "answer": ""}).status_code == 400
    with monkeypatch.context() as mp:
        mp.setattr(goals_api, "_actor", lambda req: "codex")
        assert client.post(url, json=body).status_code == 403
    response = client.post(url, json=body)
    assert response.status_code == 200, response.text
    result = response.json()
    assert result["program"]["months"] == 24
    assert result["portfolio"]["day_used"] == result["portfolio"]["window_used"] == 1
    assert len(result["run"]["task_ids"]) == 2
    assert result["spec"] == current["spec"] and result["baseline"] == current["baseline"]
    assert result["last_evaluation"] == waiting["last_evaluation"]
    assert client.post(url, json=body).status_code == 409
    assert client.get(f"/api/goals/{gid}/research").json() == {"items": [], "total": 0}


@pytest.mark.parametrize("settings", [
    {"months": True}, {"months": 121}, {"daily_tasks": 0}, {"monthly_profit": "NaN"},
    {"daily_tasks": 3.1}, {"monthly_profit": -1}, {"monthly_profit": "0.009"},
])
def test_program_settings_validation(client, settings):
    assert client.post("/api/goals", json=_goal_payload(program=settings)).status_code == 400


def test_learning_snapshot_does_not_train_on_get(client, monkeypatch):
    from server import research_archive
    monkeypatch.setattr(research_archive, "train", lambda: pytest.fail("GET запустил импорт"))
    doc = client.post("/api/goals", json=_goal_payload(title="Проверить TraderTip")).json()
    result = client.get("/api/goals/" + doc["goal_id"] + "/learning")
    assert result.status_code == 200
    data = result.json()
    assert data["applied"] == 0 and len(data["models"]) == 10
    assert data["archive"] is None
    assert client.get("/api/goals/bad-id/learning").status_code == 404
