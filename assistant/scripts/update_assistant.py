"""Publish the checked local assistant on 8700. No changes to rules or task leases."""
from __future__ import annotations

import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time
from urllib.request import ProxyHandler, build_opener

APP = Path(__file__).resolve().parents[1]
RUNTIME = APP / "state/runtime"
DIST = APP / "web/dist"
URL = "http://127.0.0.1:8700"
BINARY = Path.home() / ".local/state/atomloom-dev/bin/atomloom-host"
STATIC = ("web/index.html", "web/vite.config.ts", "web/tsconfig.json", "web/package.json", "web/package-lock.json",
          "server/skills/oms-mr-approve/browser.js")


def digest(path: Path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def web_sources(base: Path):
    yield from (Path(name) for name in STATIC)
    for root in ("web/src", "web/public"):
        for directory, dirs, names in os.walk(base / root):
            dirs[:] = sorted(d for d in dirs if not d.startswith("."))
            for name in sorted(names):
                if not name.startswith("."):
                    path = Path(directory) / name
                    if path.is_symlink():
                        raise ValueError("Unexpected link in web sources")
                    yield path.relative_to(base)


def web_revision(root: Path):
    checksum = hashlib.sha256()
    for path in web_sources(root):
        checksum.update(str(path).encode() + b"\0" + digest(root / path).encode())
    return checksum.hexdigest()


def build_ui(target: Path) -> Path:
    """Build from an isolated copy, sharing only the installed dependencies."""
    root = target.parent
    for path in web_sources(APP):
        dest = root / path
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(APP / path, dest)
    revision = web_revision(root)
    (target / "node_modules").symlink_to(APP / "web/node_modules", target_is_directory=True)
    with tempfile.TemporaryDirectory(dir=root, prefix="npm-") as cache:
        subprocess.run(["npm", "run", "build"], cwd=target, check=True,
                       env={"PATH": os.environ["PATH"], "HOME": cache, "TMPDIR": cache,
                            "npm_config_offline": "true", "npm_config_update_notifier": "false"})
    if revision != web_revision(APP):
        raise RuntimeError("Во время сборки изменился интерфейс. Повторите обновление.")
    dist = root / "dist"
    (target / "dist").rename(dist)
    shutil.rmtree(target)
    shutil.rmtree(root / "server")
    index = dist / "index.html"
    index.write_text(index.read_text().replace("</head>", f'<meta name="assistant-build" content="{revision}"></head>'))
    return dist


@contextmanager
def service_lock(*, wait=0):
    lock = RUNTIME / "service.lock"
    lock.parent.mkdir(parents=True, exist_ok=True)
    deadline = time.monotonic() + wait
    while True:
        try:
            lock.mkdir()
            break
        except FileExistsError:
            left = deadline - time.monotonic()
            if left <= 0:
                raise
            time.sleep(min(0.2, left))
    owner = lock / "owner"
    try:
        owner.write_text(str(os.getpid()))
        yield
    finally:
        if owner.is_file() and owner.read_text() == str(os.getpid()):
            owner.unlink()
            lock.rmdir()


def has_local_speech():
    models = RUNTIME.parent / "models/speech"
    return any((models / f"ru_RU-{voice}-medium.onnx").is_file()
               and (models / f"ru_RU-{voice}-medium.onnx.json").is_file()
               for voice in ("dmitri", "irina", "denis"))


def piper_ready(venv: Path):
    python = venv / "bin/python"
    if not python.is_file() or not os.access(python, os.X_OK):
        return False
    # Match local-speech.py. A surviving interpreter or pip metadata alone
    # does not guarantee that the native ONNX library can be loaded.
    probe = ("from onnxruntime import InferenceSession, SessionOptions\n"
             "from piper_tts import PiperConfig, PiperVoice, SynthesisConfig")
    try:
        return subprocess.run([str(python), "-IB", "-c", probe], cwd=APP,
                              capture_output=True, timeout=20).returncode == 0
    except OSError:
        return False


def check_speech():
    if has_local_speech() and not piper_ready(RUNTIME / "tts-venv"):
        raise RuntimeError("Модели голоса найдены, но Piper недоступен. "
                           "Запустите обычное обновление для восстановления из локального кеша uv.")


def refresh_speech():
    if not has_local_speech():
        return
    target = RUNTIME / "tts-venv"
    with service_lock():
        if piper_ready(target):
            return
        if target.is_symlink() or (target.exists() and (not target.is_dir() or
                not (target / "pyvenv.cfg").is_file() and any(target.iterdir()))):
            raise RuntimeError("Проверьте путь к окружению Piper.")
        with tempfile.TemporaryDirectory(dir=RUNTIME, prefix=".speech-repair-") as tmp:
            env = dict(os.environ, ASSISTANT_STATE_DIR=tmp, ASSISTANT_NO_DOTENV="1",
                       UV_OFFLINE="1", UV_PYTHON_DOWNLOADS="never")
            subprocess.run(["bash", "scripts/install-speech.sh", "--offline-runtime"], cwd=APP,
                           env=env, capture_output=True, check=True, timeout=120)
            staged = Path(tmp) / "runtime/tts-venv"
            edge = "bin/edge-tts"
            if not piper_ready(staged) or ((target / edge).is_file() and not os.access(staged / edge, os.X_OK)):
                raise RuntimeError("Не удалось подготовить все установленные синтезаторы.")
            old = Path(tmp) / "previous"
            try:
                if target.exists():
                    target.rename(old)
                staged.rename(target)
                check_speech()
            except BaseException:
                if not staged.exists() and target.exists():
                    target.rename(staged)
                if old.exists():
                    old.rename(target)
                raise
    print("Piper восстановлен из локального кеша uv. Голоса и модели сохранены.")


def read(path):
    with build_opener(ProxyHandler({})).open(URL + path, timeout=10) as response:
        if response.geturl() != URL + path:
            raise RuntimeError("Сервер перенаправил запрос проверки")
        return response.read()


def check_web(dist: Path):
    html = (dist / "index.html").read_bytes()
    if html != read("/") or f'content="{web_revision(APP)}"'.encode() not in html:
        raise RuntimeError("На порту 8700 открывается другая сборка интерфейса")
    assets = re.findall(r'(?:href|src)="(/assets/[a-zA-Z0-9_.-]+)"', html.decode())
    if not any(name.endswith(".js") for name in assets):
        raise RuntimeError("В сборке нет точки входа")
    for asset in assets:
        if read(asset) != (dist / asset[1:]).read_bytes():
            raise RuntimeError("Версия файла на 8700 не совпала с локальной сборкой " + asset)
    print("Интерфейс на 8700 проверен", *assets, flush=True)


def publish(dist: Path):
    # Keep old content-addressed chunks for already open tabs. Switch HTML last.
    DIST.mkdir(exist_ok=True)
    index = DIST / "index.html"
    old = index.read_bytes() if index.is_file() else None
    with tempfile.TemporaryDirectory(dir=DIST.parent, prefix=".publish-") as tmp:
        stage = Path(tmp) / "next"
        shutil.copytree(dist, stage)
        for source in stage.rglob("*"):
            if source.is_file() and source != stage / "index.html":
                dest = DIST / source.relative_to(stage)
                dest.parent.mkdir(parents=True, exist_ok=True)
                if dest.is_file() and digest(dest) == digest(source):
                    continue
                if dest.is_file() and dest.parent == DIST / "assets":
                    raise RuntimeError("Конфликт версий ресурса " + dest.name)
                source.replace(dest)
        (stage / "index.html").replace(index)
        try:
            check_web(dist)
        except BaseException:
            if old is None:
                index.unlink()
            else:
                previous = stage / "previous"
                previous.write_bytes(old)
                previous.replace(index)
            raise


def managed():
    return ((APP / "state/atomloom/managed-host").is_file()
            and "ASSISTANT_ATOMLOOM" not in os.environ and "ASSISTANT_ATOMLOOM_SOCKET" not in os.environ)


def host_current(info):
    return (info.get("state") == "ready" and BINARY.is_file()
            and info.get("host_sha256") == digest(BINARY)
            and subprocess.run(["bash", "scripts/build-atomloom.sh", "--check"], cwd=APP).returncode == 0)


def check_server():
    health = json.loads(read("/api/health"))
    if (not health.get("ok") or health.get("sandboxed") is not False or not health.get("loop_alive")
            or health.get("code", {}).get("restart_needed") is not False):
        raise RuntimeError("Сервер не подтвердил актуальность кода и работу очереди")
    if managed():
        info = json.loads(read("/api/atomloom"))
        if not host_current(info):
            raise RuntimeError("Запущенный AtomLoom не соответствует текущим исходникам")
        catalog = json.loads(read("/api/atomloom/catalog"))
        print("AtomLoom", info["host_sha256"], len(catalog["atoms"]), "атомов,", len(catalog["operators"]), "операторов")
    print("Сервер и фоновые циклы работают", URL, health["code"]["proc_started"])


def refresh_server(wait: int):
    health = json.loads(read("/api/health"))
    if health.get("code", {}).get("restart_needed") is False:
        if not managed():
            return
        info = json.loads(read("/api/atomloom"))
        if host_current(info):
            return
        if info.get("host_reload"):
            # A library-only build can be switched without touching the
            # queue, server, or an in-flight HTTP operation.
            with tempfile.TemporaryDirectory(prefix="assistant-host-") as tmp:
                env = dict(os.environ, GOCACHE=tmp + "/cache", GOTMPDIR=tmp, GOTELEMETRY="off")
                subprocess.run(["bash", "scripts/build-atomloom.sh", "--if-changed"], check=True, cwd=APP, env=env)
            deadline = time.monotonic() + wait
            while time.monotonic() < deadline:
                if host_current(json.loads(read("/api/atomloom"))):
                    return
                time.sleep(1)
            raise RuntimeError("Не удалось переключить AtomLoom. Предыдущая сборка остаётся на порту 8700.")
    with tempfile.TemporaryDirectory(prefix="assistant-refresh-") as tmp:
        env = dict(os.environ, GOCACHE=tmp + "/cache", GOTMPDIR=tmp, GOTELEMETRY="off")
        subprocess.run(["bash", "scripts/restart-once.sh", "--wait", str(wait)], check=True, cwd=APP, env=env)


def refresh_web():
    try:
        check_web(DIST)
        return
    except (FileNotFoundError, RuntimeError):
        pass
    # The compiler works in an isolated directory. Holding the service lock
    # throughout compilation can starve a server waiting for an idle queue.
    with tempfile.TemporaryDirectory(prefix="assistant-web-") as tmp:
        candidate = build_ui(Path(tmp) / "web")
        # An idle check can briefly own this lock. Keep the compiled
        # candidate while it finishes and never remove another owner's lock.
        with service_lock(wait=10):
            # Another publisher or a source edit may have won the race.
            try:
                check_web(DIST)
                return
            except (FileNotFoundError, RuntimeError):
                pass
            if f'content="{web_revision(APP)}"'.encode() not in (candidate / "index.html").read_bytes():
                raise RuntimeError("Исходники интерфейса изменились перед установкой. Повторите обновление.")
            publish(candidate)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--check", action="store_true", help="Verify the running release without making changes")
    modes.add_argument("--web-only", action="store_true", help="Only rebuild and publish the interface")
    parser.add_argument("--wait", type=int, default=300, help="Seconds to wait for an idle queue")
    args = parser.parse_args()
    if not 1 <= args.wait <= 9999:
        parser.error("--wait must be between 1 and 9999")
    if args.check:
        check_web(DIST)
        check_server()
        check_speech()
        return
    if "ATOMLOOM_DEV" in os.environ and not args.web_only:
        parser.error("Remove the alternate build directory when updating the main assistant")
    refresh_web()
    if not args.web_only:
        refresh_server(args.wait)
        for attempt in range(30):
            try:
                check_server()
                break
            except (RuntimeError, OSError):
                if attempt == 29:
                    raise
                time.sleep(2)
        # An idle restart can take minutes. A newer interface may have
        # landed while the previous build was already serving open tabs.
        # Recheck and, if needed, publish it without a second restart.
        refresh_web()
        try:
            refresh_speech()
        except (OSError, RuntimeError, subprocess.SubprocessError) as exc:
            # Optional speech must not roll back a healthy release or trigger
            # another restart. A read-only --check still reports the problem.
            print(f"Не удалось восстановить Piper без сети ({exc}). "
                  "Проверьте локальный кеш uv и повторите обновление.", file=sys.stderr)


if __name__ == "__main__":
    main()
