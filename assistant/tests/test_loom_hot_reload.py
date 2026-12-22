"""A live update must not interrupt calls or activate a broken host."""
import os
import shutil
import threading
import time

import pytest

from server import config, loom_client, loom_runtime


def test_supervisor_validates_candidate_and_drains_original_before_switch(tmp_path, monkeypatch):
    original = os.getenv("ATOMLOOM_TEST_HOST")
    if not original:
        pytest.skip("set ATOMLOOM_TEST_HOST")
    dev = tmp_path / "dev"
    dev.mkdir(mode=0o700)
    binary = dev / "bin" / "atomloom-host"
    binary.parent.mkdir(mode=0o700)
    shutil.copyfile(original, binary)
    binary.chmod(0o700)
    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(loom_client, "DEV", dev)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM", raising=False)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_SOCKET", raising=False)
    (tmp_path / "atomloom").mkdir(mode=0o700)
    loom_runtime.opt_in()

    # Observe an actual failed candidate and the busy gate deterministically.
    broken = threading.Event()
    busy = threading.Event()
    real = loom_client.activate_socket
    def activate(path, previous):
        try:
            return real(path, previous)
        except loom_client.LoomError as exc:
            if exc.code == "host_busy":
                busy.set()
            raise
    monkeypatch.setattr(loom_client, "activate_socket", activate)
    from contextlib import contextmanager
    start = loom_runtime._local_process
    @contextmanager
    def observe(**kw):
        try:
            with start(**kw) as child:
                yield child
        except loom_client.LoomError as exc:
            if exc.code == "host_unavailable":
                broken.set()
            raise
    monkeypatch.setattr(loom_runtime, "_local_process", observe)
    with loom_runtime.managed_host(retry_s=0.05):
        first = loom_client.managed_socket
        assert first and first.is_socket() and loom_client.readiness() == "ready"
        bad = binary.with_suffix(".invalid")
        bad.write_text("#!/bin/sh\nexit 1\n")
        bad.chmod(0o700)
        bad.replace(binary)
        assert broken.wait(5)
        assert first == loom_client.managed_socket and loom_client.readiness() == "ready"
        with loom_client._borrow_socket() as active:
            new = binary.with_suffix(".new")
            shutil.copyfile(original, new)
            new.chmod(0o700)
            new.replace(binary)
            assert busy.wait(5)
            assert active == first == loom_client.managed_socket and loom_client.readiness() == "ready"
        end = time.monotonic() + 5
        while time.monotonic() < end and (first == loom_client.managed_socket or first.exists()):
            time.sleep(.02)
        second = loom_client.managed_socket
        assert second != first and second and second.is_socket() and not first.exists()
        assert loom_client.readiness() == "ready"
    assert not second.exists() and not second.parent.exists() and not first.parent.exists()
    assert loom_client.managed_socket is None and loom_runtime.managed_host_sha256 is None
