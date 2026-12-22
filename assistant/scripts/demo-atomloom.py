"""Run a disposable local UI demo. Keep the ordinary assistant completely separate."""
from __future__ import annotations

import os
import argparse
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time

import uvicorn

APP = Path(__file__).resolve().parents[1]
DEV = Path(os.environ.get("ATOMLOOM_DEV", Path.home() / ".local" / "state" / "atomloom-dev")).absolute()
SKILLS = frozenset({"letters", "inquiries"})
SKILL = "(?:letters|inquiries)"
READABLE = "(?:letters|inquiries|oms-mr-approve)"
NAME = r"[a-zA-Z][a-zA-Z0-9_-]{0,63}"
RUN = r"r[0-9a-f]{40}"
GET = (
    r"/", r"/index.html", r"/assets/[a-zA-Z0-9_.-]+", r"/assistant-mark.svg",
    r"/api/health", r"/api/tasks", r"/api/tasks/\d{4}-\d{2}-\d{2}-T\d+(?:/result|/log)?",
    r"/api/skills", rf"/api/skills/{READABLE}(?:/workflow|/versions)?",
    r"/api/inbox/triggers", r"/api/inbox/sources",
    r"/api/atomloom", r"/api/atomloom/catalog", r"/api/atomloom/blocks",
    r"/api/atomloom/templates/(?:new-open-items|oms-mr-approve-v[234])",
    rf"/api/atomloom/binding-options/{READABLE}", rf"/api/atomloom/definitions/{NAME}",
    rf"/api/atomloom/saved/skills/{READABLE}", rf"/api/atomloom/(?:saved/)?runs/{RUN}",
)
POST = (
    r"/api/atomloom/(?:validate|simulate|draft|version|bind|try-binding|detach|save-block)",
    rf"/api/skills/{SKILL}/run",
)


def allowed(method: str, path: str) -> bool:
    routes = GET if method in ("GET", "HEAD") else POST if method == "POST" else ()
    return any(re.fullmatch(route, path) for route in routes)


def setup_approval_demo(root: Path):
    from server import config, inbox_automation as inbox
    if not config.EVAL_REPLAY or config.STATE != root / "state" or config.DEMO_FORMULA_SKILLS != SKILLS:
        raise RuntimeError("Demo requires an isolated profile")
    inbox.install()


def build_host(root: Path) -> Path:
    """Never replace the host used by a running assistant."""
    dev = root / "isolated-host"
    dev.mkdir(mode=0o700)
    with tempfile.TemporaryDirectory(dir=root, prefix="build-") as work:
        env = dict(os.environ, ATOMLOOM_DEV=str(dev), GOCACHE=work + "/cache", GOTMPDIR=work,
                   GOTELEMETRY="off", GOPROXY="off")
        # A developer may have added an atom while the compiler was running.
        for attempt in range(3):
            result = subprocess.run(["bash", "scripts/build-atomloom.sh"], cwd=APP, env=env,
                                    stderr=subprocess.PIPE, text=True)
            if result.stderr:
                print(result.stderr, file=sys.stderr, flush=True)
            if not result.returncode:
                break
            if attempt == 2 or "AtomLoom changed during build" not in result.stderr:
                result.check_returncode()
    shutil.rmtree(dev / "bridge")
    return dev / "bin" / "atomloom-host"


def serve(root: Path, dist: Path, binary: Path):
    path = root / "loom.sock"
    # Only the demo process sees these settings. No model, pollers or delivery.
    os.environ.clear()
    os.environ.update(HOME=str(root), PATH="/usr/bin:/bin", ASSISTANT_EVAL_REPLAY="1",
                      ASSISTANT_STATE_DIR=str(root / "state"), ASSISTANT_NO_DOTENV="1",
                      ASSISTANT_ATOMLOOM="1", ASSISTANT_ATOMLOOM_SOCKET=str(path),
                      ASSISTANT_MCP_CONFIG=str(root / "no-mcp.json"), ASSISTANT_AUTO_LOGIN="0",
                      ASSISTANT_ATOMLOOM_MODEL="0")
    sys.path.insert(0, str(APP))
    from server import config
    if not config.EVAL_REPLAY or config.STATE != root / "state" or config.STATE.exists():
        raise RuntimeError("Expected isolated replay settings")
    # The socket check runs before the FastAPI lifespan creates the layout.
    config.STATE.mkdir(mode=0o700)
    for folder in (*config.STATE_DIRS, config.LOGS, config.AUDIT):
        if folder.is_relative_to(config.STATE):
            folder.mkdir(parents=True, exist_ok=True)
    config.WEB_DIST = dist
    from server import events, main, notify, store
    from server.loom_client import readiness
    from fastapi.responses import JSONResponse

    notify.on_task_event = lambda _: None
    events.on_event(main._loom_update)
    store.ensure_skill("letters", context="Убрать пробелы по краям строки и посчитать символы.")
    store.update_skill("letters", inputs=[dict(name="line", type="string", label="Входная строка",
                                               required=True)])
    store.ensure_skill("inquiries", context="Сравнить две таблицы и найти новые открытые обращения.")
    config.DEMO_FORMULA_SKILLS = SKILLS

    @main.app.middleware("http")
    async def demo_access(request, call_next):
        if (not allowed(request.method, request.url.path)
                or request.headers.get("host") != f"127.0.0.1:{port}"
                or request.headers.get("origin", origin) != origin):
            return JSONResponse({"detail": "В демо доступны только учебные формулы и запуски скилов."},
                                status_code=403)
        return await call_next(request)

    host = subprocess.Popen([binary, "-socket", path], cwd=root)
    try:
        for _ in range(200):
            if path.exists() and readiness() == "ready":
                break
            if host.poll() is not None:
                raise RuntimeError("Go service exited during startup")
            time.sleep(0.025)
        else:
            raise RuntimeError(f"Local socket is not ready ({readiness()})")
        if binary.parent.parent == root / "isolated-host":
            shutil.rmtree(root / "isolated-host")
        setup_approval_demo(root)
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
            origin = f"http://127.0.0.1:{port}"
            print(f"AtomLoom demo {origin}/?page=skills&skill=letters", flush=True)
            print(f"Second skill {origin}/?page=skills&skill=inquiries&tab=formula", flush=True)
            print(f"Connectors {origin}/?page=connectors", flush=True)
            print(f"Approval simulation {origin}/?page=skills&skill=oms-mr-approve&tab=formula", flush=True)
            server = uvicorn.Server(uvicorn.Config(main.app, log_level="warning"))
            server.run(sockets=[listener])
    finally:
        host.terminate()
        host.wait(timeout=10)


def main():
    sys.path.insert(0, str(APP))
    from scripts.update_assistant import build_ui
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build", action="store_true", help="Build a private, disposable host first.")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="al-demo-", dir="/tmp") as directory:
        root = Path(directory)
        binary = build_host(root) if args.build else DEV / "bin/atomloom-host"
        if not binary.is_file():
            raise SystemExit("Run this script with --build to compile an isolated host.")
        serve(root, build_ui(root / "web"), binary)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        pass
