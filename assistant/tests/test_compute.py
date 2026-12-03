"""Тесты compute-кластера (этап 09, T521): реестр инструментов, воркеры,
очередь заданий, Capability Routing, артефакты, стратегия Planner'а.
Фича 24 (T1521): whitelisted-операции, fencing, idempotency, auth-токен."""
import json
import time

import pytest

from server import compute


@pytest.fixture(autouse=True)
def _compute_dirs(tmp_path, monkeypatch):
    monkeypatch.setattr(compute, "COMPUTE_DIR", tmp_path / "compute")
    monkeypatch.setattr(compute, "JOBS_DIR", tmp_path / "compute" / "jobs")
    monkeypatch.setattr(compute, "WORKERS_FILE", tmp_path / "compute" / "workers.json")
    monkeypatch.setattr(compute, "ARTIFACTS_DIR",
                        tmp_path / "compute" / "artifacts")


# --- Universal Tool Registry -------------------------------------------------

def test_universal_catalog_complete_specs():
    cat = compute.universal_catalog()
    names = [t["name"] for t in cat]
    # engine-инструменты выведены из базового реестра
    assert "bash" in names and "finish" in names
    # bridge-инструменты присутствуют
    assert "bridge.exec" in names and "bridge.db" in names
    for t in cat:
        assert t["version"]
        assert t["input_schema"].get("type") == "object"
        assert t["output_schema"]
        assert t["security"] in ("read", "modify", "external", "high_risk")
        assert t["side_effects"] in ("none", "local_fs", "external", "destructive")
        assert "timeout_s" in t["limits"]
        assert isinstance(t["idempotent"], bool)


def test_security_classes_follow_policy_engine():
    cat = dict()
    for t in compute.universal_catalog():
        cat[t["name"]] = t
    assert cat["bash"]["security"] == "high_risk"
    assert cat["write_file"]["security"] == "modify"
    assert cat["finish"]["security"] == "read"
    assert cat["bridge.exec"]["security"] == "high_risk"


# --- Worker Registry и очередь -----------------------------------------------

def _worker(wid="w1", work_types=None, caps=None):
    compute.register_worker(wid, host="test-host", os_name="test",
                            work_types=work_types or ["calc", "data"],
                            caps=caps or [], max_jobs=2)
    return wid


def test_submit_and_next_lifecycle():
    wid = _worker()
    r = compute.submit_job("calc", {"expression": "2+2"}, priority=0.9,
                            operation="math.calculate")
    assert r["ok"]
    job_id = r["job"]["id"]
    got = compute.next_job(wid)
    assert got["ok"] and got["job"]["id"] == job_id
    assert got["job"]["status"] == "running"
    # повторная выдача без новых заданий — пусто
    assert not compute.next_job(wid)["ok"]
    tok = compute.job_status(job_id)["attempt_token"]
    done = compute.complete_job(job_id, wid, ok=True, result={"out": "4"},
                                attempt_token=tok)
    assert done["ok"] and done["status"] == "done"
    j = compute.job_status(job_id)
    assert j["status"] == "done" and j["result"]["out"] == "4"
    assert j["finished"] and j["started"]


def test_capability_routing_filters_work_types():
    _worker("calc-only", work_types=["calc"])
    compute.submit_job("data", {"numbers": [1, 2]},
                            operation="statistics.summary")
    # воркер без data не получает задание
    assert not compute.next_job("calc-only")["ok"]
    _worker("data-worker", work_types=["data"])
    got = compute.next_job("data-worker")
    assert got["ok"] and got["job"]["type"] == "data"


def test_browser_and_shell_require_explicit_caps():
    _worker("plain", work_types=["browser", "build_test"])
    compute.submit_job("browser", {"url": "http://x"})
    compute.submit_job("build_test", {"cmd": "make test"})
    # без caps browser/shell воркеру не выдаются
    assert not compute.next_job("plain")["ok"]
    _worker("trusted", work_types=["browser", "build_test"],
            caps=["browser", "shell"])
    j1 = compute.next_job("trusted")
    assert j1["ok"] and j1["job"]["type"] == "browser"
    j2 = compute.next_job("trusted")
    assert j2["ok"] and j2["job"]["type"] == "build_test"


def test_required_caps_gating():
    _worker("nocaps")
    compute.submit_job("calc", {"expression": "1"},
                            operation="math.calculate", required_caps=["gpu"])
    assert not compute.next_job("nocaps")["ok"]
    _worker("gpu", caps=["gpu"])
    assert compute.next_job("gpu")["ok"]


def test_priority_order():
    _worker()
    lo = compute.submit_job("calc", {"expression": "1"},
                            operation="math.calculate", priority=0.1)["job"]["id"]
    hi = compute.submit_job("calc", {"expression": "2"},
                            operation="math.calculate", priority=0.9)["job"]["id"]
    first = compute.next_job("w1")["job"]["id"]
    assert first == hi
    assert compute.next_job("w1")["job"]["id"] == lo


def test_payload_limits():
    assert not compute.submit_job("calc", dict())["ok"]
    assert not compute.submit_job("nope", {"a": 1})["ok"]
    big = {"blob": "x" * (compute.PAYLOAD_MAX_BYTES + 10)}
    r = compute.submit_job("calc", big, code_authorized=True)
    assert not r["ok"] and "too large" in r["error"]


def test_fail_requeues_until_attempts_exhausted():
    _worker()
    job_id = compute.submit_job("calc", {"expression": "1"},
                            operation="math.calculate")["job"]["id"]
    compute.next_job("w1")
    r = compute.complete_job(job_id, "w1", ok=False, error="boom",
                             attempt_token=compute.job_status(job_id)["attempt_token"])
    assert r["requeued"]
    # вторая попытка падает — задание failed
    compute.next_job("w1")
    r2 = compute.complete_job(job_id, "w1", ok=False, error="boom",
                              attempt_token=compute.job_status(job_id)["attempt_token"])
    assert r2["status"] == "failed"
    assert compute.job_status(job_id)["error"] == "boom"


def test_complete_foreign_job_rejected():
    _worker("a")
    _worker("b")
    job_id = compute.submit_job("calc", {"expression": "1"},
                            operation="math.calculate")["job"]["id"]
    compute.next_job("a")
    assert not compute.complete_job(job_id, "b", ok=True,
                                    attempt_token=compute.job_status(job_id)["attempt_token"])["ok"]


def test_sweep_requeues_stale_running():
    _worker("ghost")
    job_id = compute.submit_job("calc", {"expression": "1"},
                            operation="math.calculate")["job"]["id"]
    compute.next_job("ghost")
    # воркер протух: heartbeat не обновлялся дольше WORKER_STALE_S
    workers = compute._load_workers()
    workers["ghost"].last_seen -= compute.WORKER_STALE_S + 5
    compute._save_workers(workers)
    moved = compute.sweep_jobs()
    assert moved == [job_id]
    assert compute.job_status(job_id)["status"] == "queued"


# --- Artifact Exchange -------------------------------------------------------

def test_artifact_roundtrip_and_sha256():
    _worker()
    job_id = compute.submit_job("data", {"numbers": [1]},
                            operation="statistics.summary")["job"]["id"]
    data = b"col1,col2" + chr(10).encode() + b"1,2"
    r = compute.put_artifact(job_id, "out.csv", data)
    assert r["ok"] and r["sha256"]
    import hashlib
    assert r["sha256"] == hashlib.sha256(data).hexdigest()
    j = compute.job_status(job_id)
    assert j["artifacts"][0]["name"] == "out.csv"
    p = compute.artifact_path(job_id, "out.csv")
    assert p is not None and p.read_bytes() == data
    assert compute.artifact_path(job_id, "../escape") is None


# --- Стратегия Planner -------------------------------------------------------

def test_strategy_no_workers_never_suggests_cluster():
    for mode in ("parallel_compute", "plan_execute", "fast_path"):
        r = compute.strategy(mode=mode, features={"parallel": 1})
        assert r["strategy"] == "local", r
        assert r["workers_online"] == 0


def test_strategy_parallel_split_with_two_workers():
    _worker("a")
    _worker("b")
    r = compute.strategy(mode="parallel_compute",
                         features={"parallel": 1, "data_volume": 1})
    assert r["strategy"] == "parallel_split"
    assert r["workers_online"] == 2


def test_strategy_worker_for_compute_one_worker():
    _worker("a")
    r = compute.strategy(mode="plan_execute",
                         features={"data_volume": 1}, payload_bytes=4096)
    assert r["strategy"] == "compute_worker"
    assert r["est_overhead_s"] > 0


def test_strategy_large_payload_stays_local():
    _worker("a")
    r = compute.strategy(mode="plan_execute", features={"data_volume": 1},
                         payload_bytes=compute.PAYLOAD_MAX_BYTES)
    assert r["strategy"] == "local"
    assert "payload" in r["reason"]


def test_strategy_simple_tool_and_human_decision():
    _worker("a")
    assert compute.strategy(simple_tool=True)["strategy"] == "tool"
    r2 = compute.strategy(mode="plan_execute", features={"human_decision": 1})
    assert r2["strategy"] == "delegate_agent"


# --- API ---------------------------------------------------------------------

def test_api_compute_flow(tmp_path):
    from fastapi.testclient import TestClient
    from server import main
    # без with: lifespan сервера (фоновые циклы) тестам не нужен
    c = TestClient(main.app)
    if True:
        r = c.get("/api/compute/tools")
        assert r.status_code == 200
        tools = r.json()["tools"]
        assert any(t["name"] == "bash" for t in tools)

        r = c.post("/api/compute/workers", json=dict(
            worker_id="api-w", os="Windows", work_types=["calc"], max_jobs=1))
        assert r.status_code == 200 and r.json()["ok"]

        # S2: сырой код в публичном submit отклоняется
        r = c.post("/api/compute/jobs", json=dict(
            type="calc", payload={"code": "print(1)"}))
        assert r.status_code == 400 and "raw code" in r.json()["detail"]

        # whitelisted-операция проходит штатно
        r = c.post("/api/compute/jobs", json=dict(
            type="calc", payload={"expression": "2+2"},
            operation="math.calculate"))
        assert r.status_code == 200
        job_id = r.json()["job"]["id"]

        r = c.post("/api/compute/jobs/next", json=dict(
            worker_id="api-w", wait_s=0))
        assert r.status_code == 200 and r.json()["ok"]
        token = r.json()["job"]["attempt_token"]

        r = c.post(f"/api/compute/jobs/{job_id}/result", json=dict(
            worker_id="api-w", ok=True, result={"out": "1"},
            attempt_token=token))
        assert r.status_code == 200

        r = c.get(f"/api/compute/jobs/{job_id}")
        assert r.json()["status"] == "done"

        r = c.get("/api/compute/status")
        assert r.status_code == 200
        st = r.json()
        assert st["jobs_by_status"].get("done") == 1
        assert any(w["id"] == "api-w" for w in st["workers"])

        r = c.post("/api/compute/strategy", json=dict(
            mode="plan_execute", features={"data_volume": 1}))
        assert r.status_code == 200 and r.json()["strategy"] == "compute_worker"


def test_api_submit_validation():
    from fastapi.testclient import TestClient
    from server import main
    # без with: lifespan сервера (фоновые циклы) тестам не нужен
    c = TestClient(main.app)
    if True:
        r = c.post("/api/compute/jobs", json=dict(type="nope", payload={"a": 1}))
        assert r.status_code == 400
        r = c.post("/api/compute/jobs", json=dict(type="calc", payload=dict()))
        assert r.status_code == 400
        r = c.post("/api/compute/jobs/next", json=dict(worker_id="ghost"))
        assert r.status_code == 404


# --- Фича 24 (T1521): whitelisted-операции, fencing, idempotency --------------

def test_operation_registry_whitelist():
    ops = compute.OPERATIONS
    assert set(ops) == {"math.calculate", "statistics.summary", "files.process"}
    for name, spec in ops.items():
        assert spec["version"] and spec["work_type"] in compute.WORK_TYPES
        assert spec["params"] and spec["required"]


def test_submit_operation_validates_params():
    _worker()
    ok = compute.submit_job("calc", {"expression": "2+2*3"},
                            operation="math.calculate")
    assert ok["ok"] and ok["job"]["operation"] == "math.calculate"
    assert ok["job"]["op_version"] == "1.0.0"
    assert ok["job"]["schema_version"] == 1
    assert ok["job"]["type"] == "calc"  # work_type из реестра операций
    # неизвестная операция — отказ
    r = compute.submit_job("calc", {"x": 1}, operation="os.shell")
    assert not r["ok"] and "unknown operation" in r["error"]
    # невалидные параметры
    r = compute.submit_job("calc", {}, operation="math.calculate")
    assert not r["ok"] and "missing required" in r["error"]
    r = compute.submit_job("data", {"numbers": ["a"]},
                           operation="statistics.summary")
    assert not r["ok"] and "numeric" in r["error"]
    # неверная версия операции
    r = compute.submit_job("calc", {"expression": "1"},
                           operation="math.calculate", op_version="9.9")
    assert not r["ok"] and "version" in r["error"]


def test_unsafe_math_expr_rejected():
    for bad in ("__import__('os').system('ls')", "open('/etc/passwd')",
                "().__class__", "1/0"):
        assert compute._unsafe_math_expr(bad), bad
    assert compute._unsafe_math_expr("2 + 3 * (4 - 1)") is None
    r = compute.submit_job("calc", {"expression": "__import__('os')"},
                           operation="math.calculate")
    assert not r["ok"] and "unsafe" in r["error"]


def test_safe_math_eval_value():
    assert compute.safe_math_eval("2 + 3 * (4 - 1)") == 11
    assert compute.safe_math_eval("-2 ** 2") == -4  # унарный минус перед степенью
    with pytest.raises(ValueError):
        compute.safe_math_eval("9 ** 9 ** 9")


def test_two_workers_claim_one_lease():
    """Два воркера претендуют на одно задание — аренда у одного."""
    _worker("a")
    _worker("b")
    compute.submit_job("calc", {"expression": "1"}, operation="math.calculate")
    ra = compute.next_job("a")
    rb = compute.next_job("b")
    assert ra["ok"] and not rb["ok"]  # задание одно — lease единственный
    assert ra["job"]["attempt_token"]


def test_stale_worker_complete_rejected_fencing():
    """Старый воркер после истечения аренды не перезаписывает результат."""
    _worker("slow")
    _worker("fast")
    job_id = compute.submit_job("calc", {"expression": "1"},
                                operation="math.calculate")["job"]["id"]
    first = compute.next_job("slow")["job"]
    old_token = first["attempt_token"]
    # воркер slow протух — sweep возвращает задание в очередь
    workers = compute._load_workers()
    workers["slow"].last_seen -= compute.WORKER_STALE_S + 5
    compute._save_workers(workers)
    compute.sweep_jobs()
    # задание забрал fast — новый fencing token
    second = compute.next_job("fast")["job"]
    assert second["attempt_token"] != old_token
    # отчёт старого воркера с прежним токеном отклоняется
    r = compute.complete_job(job_id, "slow", ok=True, result={"v": 1},
                             attempt_token=old_token)
    assert not r["ok"] and r["error"] == "job_not_yours"
    # даже с верным worker_id, но старым токеном — fencing
    r = compute.complete_job(job_id, "fast", ok=True, result={"v": 1},
                             attempt_token=old_token)
    assert not r["ok"] and r["error"] == "stale_attempt"
    assert compute.job_status(job_id)["result"] is None
    # правильный токен проходит
    r = compute.complete_job(job_id, "fast", ok=True, result={"v": 1},
                             attempt_token=second["attempt_token"])
    assert r["ok"] and compute.job_status(job_id)["status"] == "done"


def test_idempotent_submit_no_duplicate():
    _worker()
    r1 = compute.submit_job("data", {"numbers": [1, 2, 3]},
                            operation="statistics.summary",
                            idempotency_key="wf-step-42")
    r2 = compute.submit_job("data", {"numbers": [1, 2, 3]},
                            operation="statistics.summary",
                            idempotency_key="wf-step-42")
    assert r1["ok"] and r2["ok"]
    assert r1["job"]["id"] == r2["job"]["id"]
    assert r2.get("idempotent_replay") is True
    assert len(compute.list_jobs()) == 1


def test_workflow_ref_and_policy_stored():
    _worker()
    r = compute.submit_job("data", {"numbers": [1]},
                           operation="statistics.summary",
                           workflow_ref="task-2026-11-30-T1601/step-2",
                           policy={"allow_external": False})
    j = r["job"]
    assert j["workflow_ref"] == "task-2026-11-30-T1601/step-2"
    assert j["policy"] == {"allow_external": False}


def test_progress_and_cancel():
    _worker()
    job_id = compute.submit_job("calc", {"expression": "1"},
                                operation="math.calculate")["job"]["id"]
    got = compute.next_job("w1")["job"]
    # прогресс с верным токеном
    r = compute.progress_job(job_id, "w1",
                             attempt_token=got["attempt_token"],
                             progress=0.5, message="половина")
    assert r["ok"] and r["progress"]["value"] == 0.5
    # прогресс с чужим токеном отклоняется
    assert not compute.progress_job(job_id, "w1",
                                    attempt_token="wrong")["ok"]
    # отмена: queued-задание больше не выдаётся, running — отчёт отклонён
    r = compute.cancel_job(job_id)
    assert r["ok"] and compute.job_status(job_id)["status"] == "cancelled"
    assert not compute.complete_job(job_id, "w1", ok=True,
                                    attempt_token=got["attempt_token"])["ok"]
    # повторная отмена завершённого — отказ
    assert not compute.cancel_job(job_id)["ok"]


def test_worker_token_not_leaked_to_worker():
    """Секрет воркеров не попадает в задание и в реестр воркеров."""
    compute.WORKER_TOKEN = "s3cret"
    try:
        _worker()
        j = compute.submit_job("calc", {"expression": "1"},
                               operation="math.calculate")["job"]
        assert "s3cret" not in json.dumps(j)
        assert "s3cret" not in json.dumps(
            {w.id: w.__dict__ for w in compute._load_workers().values()})
        assert "s3cret" not in json.dumps(compute.list_workers())
    finally:
        compute.WORKER_TOKEN = ""


def test_api_operation_flow_with_token_and_progress(tmp_path):
    from fastapi.testclient import TestClient
    from server import main
    c = TestClient(main.app)
    old_token = compute.WORKER_TOKEN
    compute.WORKER_TOKEN = "t24"
    try:
        # без токена worker-ручки закрыты
        assert c.post("/api/compute/workers", json=dict(
            worker_id="w")).status_code == 403
        h = {"X-Worker-Token": "t24"}
        r = c.post("/api/compute/workers", headers=h, json=dict(
            worker_id="win-1", os="Windows 11",
            work_types=["calc", "data"], max_jobs=1))
        assert r.status_code == 200 and r.json()["ok"]

        r = c.post("/api/compute/jobs", json=dict(
            operation="statistics.summary",
            payload={"numbers": [1, 2, 3, 4]},
            idempotency_key="e2e-1", workflow_ref="t/1"))
        assert r.status_code == 200
        job_id = r.json()["job"]["id"]

        # идемпотентный повтор не создаёт дубль
        r2 = c.post("/api/compute/jobs", json=dict(
            operation="statistics.summary",
            payload={"numbers": [1, 2, 3, 4]}, idempotency_key="e2e-1"))
        assert r2.json()["job"]["id"] == job_id

        r = c.post("/api/compute/jobs/next", headers=h,
                   json=dict(worker_id="win-1", wait_s=0))
        assert r.status_code == 200
        token = r.json()["job"]["attempt_token"]

        # прогресс — worker-ручка с токеном (без него 403)
        r = c.post(f"/api/compute/jobs/{job_id}/progress", json=dict(
            worker_id="win-1", attempt_token=token, progress=0.9))
        assert r.status_code == 403
        r = c.post(f"/api/compute/jobs/{job_id}/progress", headers=h, json=dict(
            worker_id="win-1", attempt_token=token, progress=0.9))
        assert r.status_code == 200

        # результат с fencing-токеном
        r = c.post(f"/api/compute/jobs/{job_id}/result", headers=h, json=dict(
            worker_id="win-1", ok=True,
            result={"count": 4, "mean": 2.5}, attempt_token=token))
        assert r.status_code == 200
        assert c.get(f"/api/compute/jobs/{job_id}").json()["status"] == "done"

        # реестр операций доступен
        r = c.get("/api/compute/operations")
        assert r.status_code == 200
        assert "math.calculate" in r.json()["operations"]
    finally:
        compute.WORKER_TOKEN = old_token


def test_api_cancel_and_untrusted_operation(tmp_path):
    from fastapi.testclient import TestClient
    from server import main
    c = TestClient(main.app)
    # недоверенная операция не ставится в очередь
    r = c.post("/api/compute/jobs", json=dict(
        operation="os.shell", payload={"cmd": "rm -rf /"}))
    assert r.status_code == 400
    # произвольный shell-код в payload операции отклонён валидацией
    r = c.post("/api/compute/jobs", json=dict(
        operation="math.calculate",
        payload={"expression": "__import__('os').system('x')"}))
    assert r.status_code == 400

    # cancel через API
    r = c.post("/api/compute/jobs", json=dict(
        operation="math.calculate", payload={"expression": "1"}))
    job_id = r.json()["job"]["id"]
    assert c.post(f"/api/compute/jobs/{job_id}/cancel",
                  json=dict(actor="owner")).status_code == 200
    assert c.get(f"/api/compute/jobs/{job_id}").json()["status"] == "cancelled"


# --- Security hardening S2 (аудит T2212): сырой код — только через
# --- отдельную owner-процедуру -----------------------------------------------

def test_raw_code_rejected_in_public_submit():
    r = compute.submit_job("calc", {"code": "print(1)"})
    assert not r["ok"] and "raw code" in r["error"]
    r2 = compute.submit_job("data", {"code": "import os"})
    assert not r2["ok"] and "raw code" in r2["error"]
    # idempotent-ветка не обходит запрет: ключ без повторного задания
    r3 = compute.submit_job("calc", {"code": "print(2)"},
                            idempotency_key="nonexistent-key")
    assert not r3["ok"] and "raw code" in r3["error"]


def test_code_job_owner_procedure_marks_policy_and_cap():
    r = compute.submit_code_job("calc", {"code": "print(1)"})
    assert r["ok"]
    j = r["job"]
    assert j["policy"]["raw_code"] is True
    assert j["requirements"]["caps"] == ["code"]
    # не-calc/data типы в кодовой процедуре запрещены
    r2 = compute.submit_code_job("files", {"op": "list"})
    assert not r2["ok"]


def test_code_job_routing_requires_code_cap():
    r = compute.submit_code_job("calc", {"code": "print(1)"})
    _worker("plain", work_types=["calc"])
    # воркер без cap "code" сырой код не получает
    assert not compute.next_job("plain")["ok"]
    _worker("coder", work_types=["calc"], caps=["code"])
    got = compute.next_job("coder")
    assert got["ok"] and got["job"]["id"] == r["job"]["id"]


def test_api_code_job_requires_owner_decision():
    from fastapi.testclient import TestClient
    from server import main
    c = TestClient(main.app)
    job = dict(type="calc", payload=dict(code="print(1)"))
    # агент не может поставить сырой код (заголовок атрибуции отклоняется)
    r = c.post("/api/compute/jobs/code", json=job,
               headers={"X-Assistant-Agent": "claude"})
    assert r.status_code == 403
    # loopback не-агент = владелец (ADR-0002)
    r2 = c.post("/api/compute/jobs/code", json=job)
    assert r2.status_code == 200
    assert r2.json()["job"]["policy"]["raw_code"] is True


def test_api_submit_token(monkeypatch):
    from fastapi.testclient import TestClient
    from server import main
    monkeypatch.setattr(compute, "SUBMIT_TOKEN", "st-secret")
    c = TestClient(main.app)
    job = dict(type="calc", payload=dict(expression="1"),
               operation="math.calculate")
    r = c.post("/api/compute/jobs", json=job)
    assert r.status_code == 401
    r2 = c.post("/api/compute/jobs", json=job,
                headers={"X-Submit-Token": "st-secret"})
    assert r2.status_code == 200


def _load_worker_module():
    import importlib.util
    from pathlib import Path
    p = Path(__file__).resolve().parents[1] / "worker" / "compute_worker.py"
    spec = importlib.util.spec_from_file_location("compute_worker_test", str(p))
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


def test_worker_refuses_raw_code_without_allow_code(tmp_path):
    w = _load_worker_module()
    job = dict(type="calc", payload=dict(code="print(1)"), timeout_s=10)
    ok, _res, error, _arts = w.execute(job, str(tmp_path),
                                       allow_shell=False, allow_browser=False)
    assert not ok and "--allow-code" in error


def test_worker_raw_code_runs_isolated_without_secrets(tmp_path, monkeypatch):
    w = _load_worker_module()
    monkeypatch.setenv("ASSISTANT_SECRET_PROBE", "leak-me")
    code = ("import os\n"
            "print('LEAK' if os.environ.get('ASSISTANT_SECRET_PROBE') "
            "else 'CLEAN')")
    job = dict(type="calc", payload=dict(code=code), timeout_s=30)
    ok, res, error, _arts = w.execute(job, str(tmp_path), allow_shell=False,
                                      allow_browser=False, allow_code=True)
    assert ok, error
    assert "CLEAN" in res["stdout"] and "leak-me" not in res["stdout"]
