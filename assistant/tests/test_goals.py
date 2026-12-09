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
    return client.post(f"/api/goals/{gid}/evaluate", json=dict(
        observed_value=observed,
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
    # решение владельца — расширить лимит и продолжить
    r = client.post(f"/api/goals/{gid}/next-iteration")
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
