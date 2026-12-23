"""HTTP-ручки compute-кластера (server/compute_api.py): реестр инструментов,
воркеры, очередь заданий, артефакты и токены доступа.
"""
import base64

import pytest
from fastapi.testclient import TestClient

from server import compute, config, main


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    # compute держит пути модульными константами — изолируем в tmp
    comp = tmp_path / "compute"
    for sub in ("jobs", "artifacts"):
        (comp / sub).mkdir(parents=True)
    monkeypatch.setattr(compute, "COMPUTE_DIR", comp)
    monkeypatch.setattr(compute, "JOBS_DIR", comp / "jobs")
    monkeypatch.setattr(compute, "WORKERS_FILE", comp / "workers.json")
    monkeypatch.setattr(compute, "ARTIFACTS_DIR", comp / "artifacts")
    return tmp_path


@pytest.fixture()
def client(env):
    # без lifespan: стартовые события сервера тестам не нужны
    return TestClient(main.app)


def _worker(client, worker_id="w1"):
    r = client.post("/api/compute/workers",
                    json=dict(worker_id=worker_id, host="local", os="macos",
                              work_types=["calc"], caps=["calc"], max_jobs=2))
    assert r.status_code == 200, r.text
    return r.json()


def test_status_and_tools(client, env):
    status = client.get("/api/compute/status").json()
    assert "workers" in status and "jobs_by_status" in status
    tools = client.get("/api/compute/tools").json()
    assert isinstance(tools["tools"], list)


def test_worker_lifecycle(client, env):
    _worker(client)
    beat = client.post("/api/compute/workers/w1/heartbeat")
    assert beat.status_code == 200 and beat.json()["ok"]
    drop = client.delete("/api/compute/workers/w1")
    assert drop.status_code == 200
    gone = client.post("/api/compute/workers/w1/heartbeat")
    assert gone.status_code == 404


def test_worker_requires_id(client, env):
    assert client.post("/api/compute/workers", json=dict()).status_code == 400


def test_unregister_unknown_worker(client, env):
    assert client.delete("/api/compute/workers/ghost").status_code == 404


def test_worker_token_gate(client, env, monkeypatch):
    monkeypatch.setattr(compute, "WORKER_TOKEN", "secret")
    assert client.post("/api/compute/workers", json=dict(worker_id="w")).status_code == 403
    ok = client.post("/api/compute/workers", json=dict(worker_id="w"),
                     headers=dict([("X-Worker-Token", "secret")]))
    assert ok.status_code == 200


def test_submit_token_gate(client, env, monkeypatch):
    monkeypatch.setattr(compute, "SUBMIT_TOKEN", "s2secret")
    r = client.post("/api/compute/jobs", json=dict(type="calc", payload=dict()))
    assert r.status_code == 401
    ok = client.post("/api/compute/jobs", json=dict(type="calc", payload=dict()),
                     headers=dict([("X-Submit-Token", "s2secret")]))
    assert ok.status_code in (200, 400)


def test_job_lifecycle_queue_and_result(client, env):
    _worker(client)
    job = client.post("/api/compute/jobs",
                      json=dict(type="calc", payload=dict(expression="1+1"),
                        operation="math.calculate", op_version="1.0.0")).json()
    assert job["ok"]
    job_id = job["job"]["id"]
    taken = client.post("/api/compute/jobs/next",
                        json=dict(worker_id="w1", work_types=["calc"], wait_s=0)).json()
    assert taken["ok"] and taken["job"]["id"] == job_id
    done = client.post(f"/api/compute/jobs/{job_id}/result",
                       json=dict(worker_id="w1", ok=True, result=dict(value=2),
                             attempt_token=taken["job"]["attempt_token"]))
    assert done.status_code == 200
    state = client.get(f"/api/compute/jobs/{job_id}").json()
    assert state["status"] == "done" and state["result"] == dict(value=2)


def test_job_next_unknown_worker(client, env):
    r = client.post("/api/compute/jobs/next", json=dict(worker_id="ghost", wait_s=0))
    assert r.status_code == 404


def test_job_next_requires_id(client, env):
    assert client.post("/api/compute/jobs/next", json=dict()).status_code == 400


def test_job_result_conflict_without_lease(client, env):
    _worker(client)
    job = client.post("/api/compute/jobs",
                      json=dict(type="calc", payload=dict(expression="1+1"),
                        operation="math.calculate", op_version="1.0.0")).json()
    job_id = job["job"]["id"]
    r = client.post(f"/api/compute/jobs/{job_id}/result",
                    json=dict(worker_id="w1", ok=True))
    assert r.status_code == 409


def test_job_status_unknown(client, env):
    assert client.get("/api/compute/jobs/ghost").status_code == 404


def test_jobs_list_filter(client, env):
    _worker(client)
    client.post("/api/compute/jobs", json=dict(type="calc", payload=dict(expression="1"),
                        operation="math.calculate", op_version="1.0.0"))
    listing = client.get("/api/compute/jobs", params=dict(status="queued")).json()
    assert all(j["status"] == "queued" for j in listing["jobs"])


def test_code_job_requires_owner_decision(client, env):
    r = client.post("/api/compute/jobs/code",
                    json=dict(type="calc", payload=dict(code="1+1")),
                    headers=dict([("X-Assistant-Agent", "claude#1")]))
    assert r.status_code == 403


def test_artifact_roundtrip(client, env):
    _worker(client)
    job = client.post("/api/compute/jobs",
                      json=dict(type="calc", payload=dict(expression="1"),
                        operation="math.calculate", op_version="1.0.0")).json()
    job_id = job["job"]["id"]
    data = base64.b64encode(b"csv-bytes").decode()
    up = client.post(f"/api/compute/jobs/{job_id}/artifacts",
                     json=dict(worker_id="w1", name="out.csv", data_b64=data))
    assert up.status_code == 200
    down = client.get(f"/api/compute/jobs/{job_id}/artifacts/out.csv")
    assert down.status_code == 200
    assert down.content == b"csv-bytes"


def test_artifact_bad_base64(client, env):
    _worker(client)
    job = client.post("/api/compute/jobs",
                      json=dict(type="calc", payload=dict(expression="1"),
                        operation="math.calculate", op_version="1.0.0")).json()
    r = client.post(f"/api/compute/jobs/{job['job']['id']}/artifacts",
                    json=dict(worker_id="w1", name="x", data_b64="!!!not-base64"))
    assert r.status_code == 400


def test_artifact_download_unknown(client, env):
    r = client.get("/api/compute/jobs/ghost/artifacts/x")
    assert r.status_code == 404


def test_progress_and_cancel(client, env):
    _worker(client)
    job = client.post("/api/compute/jobs",
                      json=dict(type="calc", payload=dict(expression="1"),
                        operation="math.calculate", op_version="1.0.0")).json()
    job_id = job["job"]["id"]
    taken = client.post("/api/compute/jobs/next",
                        json=dict(worker_id="w1", wait_s=0)).json()
    token = taken["job"].get("attempt_token")
    prog = client.post(f"/api/compute/jobs/{job_id}/progress",
                       json=dict(worker_id="w1", attempt_token=token,
                                 progress=0.5, message="полпути"))
    assert prog.status_code == 200
    cancel = client.post(f"/api/compute/jobs/{job_id}/cancel", json=dict(actor="owner"))
    assert cancel.status_code in (200, 409)


def test_operations_and_sweep_and_strategy(client, env):
    ops = client.get("/api/compute/operations").json()
    assert isinstance(ops["operations"], dict)
    assert client.post("/api/compute/sweep").json()["ok"] is True
    strat = client.post("/api/compute/strategy", json=dict(task_text="посчитай 2+2"))
    assert strat.status_code == 200
