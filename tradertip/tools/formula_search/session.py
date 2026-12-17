"""One local, network-denied Go replay process per Python thread."""
import atexit
from contextlib import contextmanager
import json
import subprocess
import sys
import threading
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
BIN = ROOT / "research/lab-work/formula-search/bin"
SAFE_ENV = {"PATH": "/usr/bin:/bin", "TZ": "Europe/Moscow", "GOMAXPROCS": "2"}
LOCAL = threading.local()
CHILDREN = {}
LOCK = threading.Lock()


def command(program, *args):
    if sys.platform != "darwin":
        raise RuntimeError("This worker requires macOS sandbox-exec with network denied")
    return ["/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny network*)",
            str(BIN / program), *map(str, args)]


def _dispose(child, *, abort=False):
    with LOCK:
        if CHILDREN.pop(child, None) is None:
            return
    try:
        if abort and child.poll() is None:
            child.kill()
        try:
            child.stdin.close()
        except BrokenPipeError:
            pass
        try:
            child.wait(timeout=5)
        except subprocess.TimeoutExpired:
            child.kill()
            child.wait()
    finally:
        child.stdout.close()


@atexit.register
def close():
    # Only reclaim this thread's idle workers or workers of joined threads.
    # Another concurrent study may still be waiting for its reply.
    with LOCK:
        retired = [child for child, owner in CHILDREN.items()
                   if owner is threading.current_thread() or not owner.is_alive()]
    for child in retired:
        _dispose(child)
    LOCAL.workers = {}


@contextmanager
def replay_scope():
    try:
        yield
    finally:
        close()


def simulate(path, period, dividends, program="replay"):
    if not hasattr(LOCAL, "workers"):
        LOCAL.workers = {}
    child = LOCAL.workers.get(program)
    if child is None or child.poll() is not None:
        if child is not None:
            _dispose(child)
        child = subprocess.Popen(command(program, "-batch"), cwd=ROOT, env=SAFE_ENV,
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        LOCAL.workers[program] = child
        with LOCK:
            CHILDREN[child] = threading.current_thread()
    request = json.dumps({"Path": str(path), "Period": period, "Dividends": dividends})
    timeout = threading.Timer(240, child.kill)
    timeout.start()
    try:
        child.stdin.write((request + "\n").encode())
        child.stdin.flush()
        raw = child.stdout.readline()
        if not raw:
            raise RuntimeError("replay worker terminated or timed out")
        result = json.loads(raw)
    except BaseException:
        LOCAL.workers.pop(program, None)
        _dispose(child, abort=True)
        raise
    finally:
        timeout.cancel()
        timeout.join()
    if "error" in result:
        raise ValueError(result["error"])
    return result
