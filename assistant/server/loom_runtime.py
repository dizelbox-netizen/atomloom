"""Opt-in local host. Only the Python process that starts the child stops it."""
from __future__ import annotations

from contextlib import contextmanager, ExitStack
import hashlib
import logging
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import threading
import time

from server import config, loom_client
from server.loom_client import LoomError

managed_host_sha256: str | None = None


def marker() -> Path:
    return config.STATE / "atomloom" / "managed-host"


def _private(path: Path, *, directory=False) -> bool:
    try:
        st = path.lstat()
    except OSError:
        return False
    kind = stat.S_ISDIR if directory else stat.S_ISREG
    return kind(st.st_mode) and st.st_uid == os.getuid() and not st.st_mode & 0o077


def opt_in():
    """Called explicitly by the local installer after a verified installation."""
    flag = marker()
    if not _private(flag.parent, directory=True):
        raise LoomError("unsafe_path")
    if not flag.exists():
        fd = os.open(flag, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        os.close(fd)
    if not _private(flag):
        raise LoomError("unsafe_path")


@contextmanager
def _local_process(*, replacing: Path | None = None):
    global managed_host_sha256
    binary = loom_client.DEV / "bin" / "atomloom-host"
    if not binary.exists():
        raise LoomError("not_built")
    if not (_private(binary.parent.parent, directory=True)
            and _private(binary.parent, directory=True) and _private(binary)):
        raise LoomError("unsafe_path")
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="atomloom-") as directory:
        path = Path(directory) / "host.sock"
        # An update replaces the file atomically. Report the executable we
        # started, even when a future build has already been staged on disk.
        with binary.open("rb") as executable:
            identity = os.fstat(executable.fileno())
            digest = hashlib.file_digest(executable, "sha256").hexdigest()
        command = [binary]
        if not config.EVAL_REPLAY:
            command.extend(["-http-grants", config.STATE.resolve() / "atomloom" / "http-host"])
            interpreter = os.environ.get("ASSISTANT_ATOMLOOM_BROWSER_PYTHON", "")
            driver = os.environ.get("ASSISTANT_ATOMLOOM_BROWSER_DRIVER", "")
            if Path(interpreter).is_absolute() and Path(driver).is_absolute():
                command.extend(["-browser-python", interpreter, "-browser-driver", driver])
        command.extend(["-socket", path])
        process = subprocess.Popen(command, cwd=directory,
                                   env={"PATH": "/usr/bin:/bin"}, stdin=subprocess.DEVNULL)
        try:
            if not os.path.samestat(identity, binary.stat()):
                raise LoomError("host_unavailable")
            # Probe the new socket directly. Browser requests must continue
            # using the previous process until the candidate has passed.
            engine = loom_client.LocalEngine()
            deadline = time.monotonic() + 5
            while process.poll() is None and time.monotonic() < deadline:
                if path.exists():
                    try:
                        engine.check_catalog(engine._request_at(path, "catalog"))
                        break
                    except LoomError as exc:
                        if exc.code == "host_upgrade_required" and replacing is None:
                            logging.getLogger("uvicorn").warning(loom_client.UPGRADE_MESSAGE)
                            break
                        if exc.code != "host_unavailable":
                            raise
                time.sleep(0.025)
            else:
                raise LoomError("host_unavailable")
            if (process.poll() is not None or not os.path.samestat(identity, binary.stat())
                    or not _private(binary) or replacing is not None and not _managed()):
                raise LoomError("host_unavailable")
            process.loom_identity = identity
            loom_client.activate_socket(path, replacing)
            managed_host_sha256 = digest
            yield process
        finally:
            if loom_client.retire_socket(path):
                managed_host_sha256 = None
            if process.poll() is None:
                process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()


@contextmanager
def local_host():
    with _local_process():
        yield loom_client.managed_socket


def _managed():
    flag = marker()
    return (not config.EVAL_REPLAY and "ASSISTANT_ATOMLOOM" not in os.environ
            and "ASSISTANT_ATOMLOOM_SOCKET" not in os.environ
            and _private(flag.parent, directory=True) and _private(flag))


@contextmanager
def managed_host(*, retry_s=5):
    # Explicit external configuration and an explicit opt-out always win.
    if not _managed():
        yield
        return
    stop = threading.Event()
    log = logging.getLogger("uvicorn")
    stack = ExitStack()
    try:
        def start(target):
            try:
                return target.enter_context(_local_process())
            except (LoomError, OSError) as exc:
                log.warning("AtomLoom startup failed: %s", exc)
                return None

        def supervise(child):
            nonlocal stack
            while not stop.wait(retry_s):
                if not _managed():
                    return
                if child is not None and child.poll() is None:
                    # The installer atomically replaces the binary. Reuse
                    # the running host when its identity has not changed.
                    binary = loom_client.DEV / "bin" / "atomloom-host"
                    previous = loom_client.managed_socket
                    try:
                        if previous is None or os.path.samestat(child.loom_identity, binary.stat()):
                            continue
                        with ExitStack() as candidate:
                            next_child = candidate.enter_context(_local_process(replacing=previous))
                            old, stack = stack, candidate.pop_all()
                            child = next_child
                            old.close()
                            log.info("Switched to the checked AtomLoom host")
                    except (LoomError, OSError) as exc:
                        if not isinstance(exc, LoomError) or exc.code != "host_busy":
                            log.warning("AtomLoom update deferred: %s", exc)
                    continue
                # Replace only our child. Never replay a formula or an external action.
                stack.close()
                if stop.is_set():
                    return
                child = start(stack)
                if child is not None:
                    log.info("AtomLoom host recovered")

        thread = threading.Thread(target=supervise, args=(start(stack),), name="atomloom-host", daemon=True)
        thread.start()
        try:
            yield
        finally:
            stop.set()
            thread.join()
    finally:
        stack.close()
