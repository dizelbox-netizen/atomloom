"""Run a foreground build with disposable working files and an isolated Go cache."""
from contextlib import contextmanager
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile


def build_environment(root, base):
    """Use inside a private TemporaryDirectory owned by the caller."""
    work = Path(tempfile.mkdtemp(prefix="build-", dir=root)).resolve()
    env = dict(base)
    env.pop("GOCACHEPROG", None)
    for name, child in (("GOCACHE", "cache"), ("GOTMPDIR", "go-tmp"), ("TMPDIR", "tmp")):
        path = work / child
        path.mkdir(mode=0o700)
        env[name] = str(path)
    env.update(TMP=env["TMPDIR"], TEMP=env["TMPDIR"], TT_BUILD_DIR=str(work))
    return env


@contextmanager
def workspace():
    with tempfile.TemporaryDirectory(prefix="tt-build-") as folder:
        root = Path(folder).resolve()
        yield build_environment(root, os.environ)
    if root.exists():
        raise RuntimeError(f"Build directory remains: {root}")


def run(argv):
    if not argv:
        raise ValueError("No build command")
    with workspace() as env:
        # Keep the child in its own group to stop the compiler and linker before
        # removing their scratch files on cancellation. Preserve the command status.
        child = subprocess.Popen(argv, env=env, start_new_session=True)
        def stop(signum, frame):
            try:
                os.killpg(child.pid, signum)
            except ProcessLookupError:
                pass

        handlers = {s: signal.signal(s, stop) for s in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT)}
        try:
            status = child.wait()
        finally:
            for sig, previous in handlers.items():
                signal.signal(sig, previous)
        return status if status >= 0 else 128 - status


if __name__ == "__main__":
    args = sys.argv[1:]
    if args[:1] == ["--"]:
        args = args[1:]
    if not args:
        sys.exit("Usage: python3.13 -IB tools/clean_build.py -- command [args...]")
    sys.exit(run(args))
