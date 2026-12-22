"""Opt-in cross-build checks with isolated sockets and an inert owner prompt."""
from contextlib import contextmanager
import os
from pathlib import Path
import subprocess
import tempfile
import time

import httpx
import pytest

from server import approval_skill, loom_client, loom_planner


@contextmanager
def process(binary, monkeypatch):
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="loom-upgrade-") as root:
        socket = Path(root) / "only-test.sock"
        monkeypatch.setattr(loom_client, "managed_socket", socket)
        child = subprocess.Popen([binary, "-socket", socket], cwd=root, env={"PATH": "/usr/bin:/bin"})
        try:
            for _ in range(500):
                if socket.is_socket():
                    break
                assert child.poll() is None
                time.sleep(.01)
            assert socket.is_socket()
            yield
        finally:
            child.terminate()
            child.wait(timeout=5)


def legacy(action, **fields):
    # Exercise the original wire format using a client independent of the application.
    with httpx.Client(transport=httpx.HTTPTransport(uds=str(loom_client.socket_path())),
                      trust_env=False, timeout=5) as client:
        response = client.post("http://localhost/v1", json=dict(protocol=1, action=action, **fields))
        response.raise_for_status()
        return response.json()


@pytest.mark.parametrize("rollback", [False, True], ids=["upgrade", "rollback"])
def test_owner_checkpoint_and_active_plan_survive_host_change(monkeypatch, rollback):
    former = os.getenv("ATOMLOOM_PREVIOUS_TEST_HOST")
    current = os.getenv("ATOMLOOM_TEST_HOST")
    if not former or not current:
        pytest.skip("Provide both old and new test binaries")
    assert not os.path.samefile(former, current)
    hosts = [(former, legacy), (current, loom_client.LocalEngine().call)]
    if rollback:
        hosts.reverse()
    (before, start), (after, resume) = hosts
    example = loom_planner.template("owner-review")
    active = approval_skill.template_v1()
    args = dict(document=example["document"], input={"text": "  Test request  "}, run="test-upgrade")
    with process(before, monkeypatch):
        pin = start("validate", document=active["document"])["hash"]
        pending = start("run", **args)
        assert pending["status"] == "waiting" and pending["completed"] == 1
        assert pending["question"]["request"] == "Test request"
    with process(after, monkeypatch):
        assert resume("validate", document=active["document"])["hash"] == pin
        assert resume("validate", document=args["document"])["hash"] == pending["hash"]
        result = resume("run", **args, answers={"review": "  Accepted  "}, checkpoint=pending["checkpoint"])
        assert result["status"] == "succeeded" and result["completed"] == 3
        assert result["hash"] == pending["hash"] and result["outputs"] == {"answer": "Accepted"}
