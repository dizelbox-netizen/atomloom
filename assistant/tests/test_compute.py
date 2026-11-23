"""Тесты compute-кластера (этап 09, T521): реестр инструментов, воркеры,
очередь заданий, Capability Routing, артефакты, стратегия Planner'а."""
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
    r = compute.submit_job("calc", {"code": "print(2+2)"}, priority=0.9)
    assert r["ok"]
    job_id = r["job"]["id"]
    got = compute.next_job(wid)
    assert got["ok"] and got["job"]["id"] == job_id
    assert got["job"]["status"] == "running"
    # повторная выдача без новых заданий — пусто
    assert not compute.next_job(wid)["ok"]
    done = compute.complete_job(job_id, wid, ok=True, result={"out": "4"})
    assert done["ok"] and done["status"] == "done"
    j = compute.job_status(job_id)
    assert j["status"] == "done" and j["result"]["out"] == "4"
    assert j["finished"] and j["started"]


def test_capability_routing_filters_work_types():
    _worker("calc-only", work_types=["calc"])
    compute.submit_job("data", {"code": "x"})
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
    compute.submit_job("calc", {"code": "x"}, required_caps=["gpu"])
    assert not compute.next_job("nocaps")["ok"]
    _worker("gpu", caps=["gpu"])
    assert compute.next_job("gpu")["ok"]


def test_priority_order():
    _worker()
    lo = compute.submit_job("calc", {"code": "a"}, priority=0.1)["job"]["id"]
    hi = compute.submit_job("calc", {"code": "b"}, priority=0.9)["job"]["id"]
    first = compute.next_job("w1")["job"]["id"]
    assert first == hi
    assert compute.next_job("w1")["job"]["id"] == lo


def test_payload_limits():
    assert not compute.submit_job("calc", dict())["ok"]
    assert not compute.submit_job("nope", {"a": 1})["ok"]
    big = {"blob": "x" * (compute.PAYLOAD_MAX_BYTES + 10)}
    r = compute.submit_job("calc", big)
    assert not r["ok"] and "too large" in r["error"]


def test_fail_requeues_until_attempts_exhausted():
    _worker()
    job_id = compute.submit_job("calc", {"code": "x"})["job"]["id"]
    compute.next_job("w1")
    r = compute.complete_job(job_id, "w1", ok=False, error="boom")
    assert r["requeued"]
    # вторая попытка падает — задание failed
    compute.next_job("w1")
    r2 = compute.complete_job(job_id, "w1", ok=False, error="boom")
    assert r2["status"] == "failed"
    assert compute.job_status(job_id)["error"] == "boom"


def test_complete_foreign_job_rejected():
    _worker("a")
    _worker("b")
    job_id = compute.submit_job("calc", {"code": "x"})["job"]["id"]
    compute.next_job("a")
    assert not compute.complete_job(job_id, "b", ok=True)["ok"]


def test_sweep_requeues_stale_running():
    _worker("ghost")
    job_id = compute.submit_job("calc", {"code": "x"})["job"]["id"]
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
    job_id = compute.submit_job("data", {"code": "x"})["job"]["id"]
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

        r = c.post("/api/compute/jobs", json=dict(
            type="calc", payload={"code": "print(1)"}))
        assert r.status_code == 200
        job_id = r.json()["job"]["id"]

        r = c.post("/api/compute/jobs/next", json=dict(
            worker_id="api-w", wait_s=0))
        assert r.status_code == 200 and r.json()["ok"]

        r = c.post(f"/api/compute/jobs/{job_id}/result", json=dict(
            worker_id="api-w", ok=True, result={"out": "1"}))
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
