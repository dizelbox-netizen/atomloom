"""T3424 (08.12): reap осиротевших heartbeat-циклов — второй класс зомби.

Шторм T3174: долгоживущий Python-цикл файлом (state/runtime/<id>-hb-loop.py)
11 часов молотил 409 раз в минуту; старый reap ловил только bash
'while true' в cmdline. Проверяем: (1) Python-скрипт с URL heartbeat и
while True гасится, если задача без аренды; (2) при живой аренде процесс
не трогается; (3) обычный python-скрипт без heartbeat не трогается.
"""
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, leases, main


def _free_port() -> int:
    """Свободный localhost-порт: тестовые зомби бьются в «мёртвый» адрес,
    а не в живой сервер (ревью T3439 F001 — иначе реальные 409 в access-логе
    и мусор в счётчике zombie_heartbeats, плюс гонка с боевым reap'ом)."""
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.KNOWLEDGE, config.CONTEXT, config.SKILLS):
        d.mkdir(parents=True)
    return TestClient(main.app)


def _spawn(script: Path) -> subprocess.Popen:
    return subprocess.Popen(
        [sys.executable, str(script)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def _alive(proc: subprocess.Popen) -> bool:
    return proc.poll() is None


def test_reap_kills_python_hb_loop_without_lease(tmp_path, monkeypatch):
    # reap смотрит только скрипты из state/ (как у боевого зомби T3174)
    rt = tmp_path / "state" / "runtime"
    rt.mkdir(parents=True)
    port = _free_port()
    script = rt / "t3174-hb-loop.py"
    script.write_text(
        "import time, urllib.request\n"
        "body = b'{}'\n"
        "while True:\n"
        f"    r = urllib.request.Request('http://127.0.0.1:{port}/api/tasks/"
        "2026-12-04-T3174/heartbeat', data=body)\n"
        "    time.sleep(60)\n"
    )
    proc = _spawn(script)
    try:
        # ждём, пока процесс появится в выводе ps (реап читает ps -axo)
        for _ in range(100):
            out = subprocess.run(["ps", "-axo", "pid=,command="],
                                 capture_output=True, text=True).stdout
            if str(script) in out:
                break
            time.sleep(0.02)
        monkeypatch.setattr(leases, "info", lambda tid: None)
        killed = main._reap_orphan_heartbeats()
        assert proc.pid in killed
        # SIGKILL доставляется асинхронно. Дождёмся завершения дочернего процесса.
        assert proc.wait(timeout=3) == -signal.SIGKILL
    finally:
        proc.kill()


def test_reap_spares_python_hb_loop_with_live_lease(tmp_path, monkeypatch):
    rt = tmp_path / "state" / "runtime"
    rt.mkdir(parents=True)
    port = _free_port()
    script = rt / "live-hb-loop.py"
    script.write_text(
        "import time, urllib.request\n"
        f"URL = 'http://127.0.0.1:{port}/api/tasks/T-LIVE/heartbeat'\n"
        "while True:\n"
        "    try:\n"
        "        urllib.request.urlopen(URL)\n"
        "    except Exception:\n"
        "        pass\n"
        "    time.sleep(60)\n"
    )
    proc = _spawn(script)
    try:
        time.sleep(0.05)
        monkeypatch.setattr(leases, "info", lambda tid: {"agent": "claude"})
        killed = main._reap_orphan_heartbeats()
        assert proc.pid not in killed
        assert _alive(proc)
    finally:
        proc.kill()


def test_reap_spares_plain_python_script(tmp_path, monkeypatch):
    rt = tmp_path / "state" / "runtime"
    rt.mkdir(parents=True)
    script = rt / "plain.py"
    script.write_text("import time\ntime.sleep(60)\n")
    proc = _spawn(script)
    try:
        time.sleep(0.05)
        monkeypatch.setattr(leases, "info", lambda tid: None)
        killed = main._reap_orphan_heartbeats()
        assert proc.pid not in killed
        assert _alive(proc)
    finally:
        proc.kill()


def test_reap_kills_bash_hb_script_without_lease(tmp_path, monkeypatch):
    # T4442 (22.12): bash-вариант зомби (state/runtime/t4333-hb.sh) —
    # cmdline 'bash .../t4333-hb.sh' без 'while true', не .py: старый
    # reap не видел, 462×409 за день. Признаки — в самом файле скрипта.
    rt = tmp_path / "state" / "runtime"
    rt.mkdir(parents=True)
    port = _free_port()
    script = rt / "t4333-hb.sh"
    script.write_text(
        "#!/bin/bash\n"
        "while true; do\n"
        f"  curl -s -X POST http://127.0.0.1:{port}/api/tasks/"
        "2026-12-22-T4333/heartbeat -d '{}' >/dev/null\n"
        "  sleep 55\n"
        "done\n"
    )
    proc = subprocess.Popen(
        ["bash", str(script)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(100):
            out = subprocess.run(["ps", "-axo", "pid=,command="],
                                 capture_output=True, text=True).stdout
            if str(script) in out:
                break
            time.sleep(0.02)
        monkeypatch.setattr(leases, "info", lambda tid: None)
        killed = main._reap_orphan_heartbeats()
        assert proc.pid in killed
        assert proc.wait(timeout=3) == -signal.SIGKILL
    finally:
        proc.kill()


def test_health_exposes_zombie_heartbeats(client, monkeypatch):
    monkeypatch.setattr(main, "_zombie_409", {})
    tid = client.post("/api/tasks", json={"text": "зомби health"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode", "lease_s": 600}
                      ).json()["lease"]["run_id"]
    client.post(f"/api/tasks/{tid}/release",
                json={"agent": "opencode", "status": "done", "run_id": rid,
                      "result": "готово"})
    # первый 409 — тихий (штатный финальный бит companion), второй — зомби
    client.post(f"/api/tasks/{tid}/heartbeat",
                json={"agent": "opencode", "run_id": rid})
    client.post(f"/api/tasks/{tid}/heartbeat",
                json={"agent": "opencode", "run_id": rid})
    health = client.get("/api/health").json()
    zh = health["zombie_heartbeats"]
    assert zh["total"] >= 2
    top = [(e["task_id"], e["count"]) for e in zh["top"]]
    assert (tid, 2) in top
