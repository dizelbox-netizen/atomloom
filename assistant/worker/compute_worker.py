"""Compute Worker (этап 09, T521) — первый воркер вычислительного кластера.

Кроссплатформенный (Windows/Linux/macOS), только стандартная библиотека.
Регистрируется на центральном сервере ассистента, long-poll'ит очередь
/api/compute/jobs/next, выполняет задания разрешённых типов и отчитывается
результатом и артефактами.

Запуск (Windows):
    python compute_worker.py --server http://<центральный-сервер>:8700 \
        --name win-box-1 --work-types calc,data,files,inference

Разрешённые типы работы (этап 09.2):
  calc/data   — python-сниппет из payload["code"] в отдельном процессе
  files       — обработка файлов: hash/write_text/read_text/list (workdir)
  inference   — локальный inference (ollama HTTP)
  build_test  — сборка/тесты: shell-команда, только с --allow-shell
  browser     — контролируемая браузерная автоматизация, только с
                --allow-browser (прототип: задание отклоняется явно)
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import platform
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
import urllib.error

HEARTBEAT_S = 30
POLL_WAIT_S = 25
EXEC_TIMEOUT_S = 600
MAX_OUTPUT_BYTES = 262144


class Client:
    def __init__(self, server: str):
        self.base = server.rstrip("/")

    def post(self, path: str, payload: dict, timeout: float = 60) -> dict:
        req = urllib.request.Request(
            self.base + path,
            data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST")
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return json.load(r)
        except urllib.error.HTTPError as e:
            try:
                return json.loads(e.read().decode("utf-8"))
            except Exception:
                return {"ok": False, "error": f"HTTP {e.code}"}
        except Exception as e:
            return {"ok": False, "error": f"{type(e).__name__}: {e}"}


def run_python(code: str, workdir: str, timeout_s: int) -> dict:
    """calc/data: python-сниппет в отдельном процессе с таймаутом."""
    script = os.path.join(workdir, "job_script.py")
    with open(script, "w", encoding="utf-8") as f:
        f.write(code)
    try:
        p = subprocess.run(
            [sys.executable, "-I", script], cwd=workdir,
            capture_output=True, timeout=min(timeout_s, EXEC_TIMEOUT_S))
        return {"exit_code": p.returncode,
                "stdout": p.stdout.decode("utf-8", "replace")[:MAX_OUTPUT_BYTES],
                "stderr": p.stderr.decode("utf-8", "replace")[:MAX_OUTPUT_BYTES]}
    except subprocess.TimeoutExpired:
        return {"exit_code": -1, "error": f"timeout after {timeout_s}s"}


def run_shell(cmd: str, workdir: str, timeout_s: int) -> dict:
    """build_test: shell-команда (только по --allow-shell на воркере)."""
    try:
        p = subprocess.run(
            cmd, shell=True, cwd=workdir, capture_output=True,
            timeout=min(timeout_s, EXEC_TIMEOUT_S))
        return {"exit_code": p.returncode,
                "stdout": p.stdout.decode("utf-8", "replace")[:MAX_OUTPUT_BYTES],
                "stderr": p.stderr.decode("utf-8", "replace")[:MAX_OUTPUT_BYTES]}
    except subprocess.TimeoutExpired:
        return {"exit_code": -1, "error": f"timeout after {timeout_s}s"}


def op_files(payload: dict, workdir: str) -> dict:
    """files: hash/write_text/read_text/list в пределах рабочего каталога."""
    op = payload.get("op")
    name = os.path.basename(str(payload.get("name") or ""))
    if op == "hash":
        with open(os.path.join(workdir, name), "rb") as f:
            data = f.read()
        return {"sha256": hashlib.sha256(data).hexdigest(), "size": len(data)}
    if op == "write_text":
        text = str(payload.get("text") or "")
        with open(os.path.join(workdir, name), "w", encoding="utf-8") as f:
            f.write(text)
        return {"written": name, "size": len(text)}
    if op == "read_text":
        with open(os.path.join(workdir, name), "r", encoding="utf-8") as f:
            return {"text": f.read()[:MAX_OUTPUT_BYTES]}
    if op == "list":
        return {"files": sorted(os.listdir(workdir))}
    return {"error": f"unknown files op: {op}"}


def op_inference(payload: dict) -> dict:
    """inference: локальная модель (ollama HTTP API)."""
    base = str(payload.get("base_url") or "http://127.0.0.1:11434")
    req = urllib.request.Request(
        base.rstrip("/") + "/api/generate",
        data=json.dumps({"model": payload.get("model") or "qwen2.5:7b",
                         "prompt": payload.get("prompt") or "",
                         "stream": False}).encode("utf-8"),
        headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=min(
            int(payload.get("timeout_s") or 120), EXEC_TIMEOUT_S)) as r:
        d = json.load(r)
    return {"response": d.get("response", ""), "model": d.get("model")}


def execute(job: dict, workdir: str, *, allow_shell: bool,
            allow_browser: bool) -> tuple[bool, object, str, list]:
    """Выполнить задание. Возвращает (ok, result, error, artifacts).

    artifacts — [(имя, bytes)] файлы из workdir, созданные заданием.
    """
    jt = job["type"]
    payload = job.get("payload") or {}
    if jt in ("calc", "data"):
        code = str(payload.get("code") or "")
        if not code:
            return False, None, "payload.code is empty", []
        res = run_python(code, workdir, int(job.get("timeout_s") or 300))
        ok = res.get("exit_code") == 0
        return ok, res, None if ok else str(res.get("stderr", ""))[:500], []
    if jt == "files":
        res = op_files(payload, workdir)
        ok = "error" not in res
        return ok, res, None if ok else res["error"], []
    if jt == "inference":
        try:
            res = op_inference(payload)
            return True, res, None, []
        except Exception as e:
            return False, None, f"{type(e).__name__}: {e}", []
    if jt == "build_test":
        if not allow_shell:
            return False, None, ("worker запущен без --allow-shell: "
                                 "сборка/тесты не разрешены владельцем"), []
        res = run_shell(str(payload.get("cmd") or ""), workdir,
                        int(job.get("timeout_s") or 300))
        ok = res.get("exit_code") == 0
        return ok, res, None if ok else str(res.get("stderr", ""))[:500], []
    if jt == "browser":
        if not allow_browser:
            return False, None, ("worker запущен без --allow-browser: "
                                 "браузерная автоматизация не разрешена"), []
        return False, None, "browser automation not implemented in prototype", []
    return False, None, f"unknown work type: {jt}", []


def collect_artifacts(workdir: str) -> list:
    out = []
    for fn in sorted(os.listdir(workdir)):
        p = os.path.join(workdir, fn)
        if os.path.isfile(p) and fn != "job_script.py":
            with open(p, "rb") as f:
                out.append((fn, f.read()))
    return out


def heartbeat_loop(client: Client, worker_id: str, stop: threading.Event):
    while not stop.wait(HEARTBEAT_S):
        client.post(f"/api/compute/workers/{worker_id}/heartbeat", dict(),
                    timeout=15)


def main():
    ap = argparse.ArgumentParser(description="Compute Worker ассистента")
    ap.add_argument("--server", required=True,
                    help="URL центрального сервера, напр. http://192.168.1.10:8700")
    ap.add_argument("--name", default=None,
                    help="имя воркера (по умолчанию hostname)")
    ap.add_argument("--work-types",
                    default="calc,data,files,inference",
                    help="разрешённые типы работы через запятую")
    ap.add_argument("--max-jobs", type=int, default=1)
    ap.add_argument("--allow-shell", action="store_true",
                    help="разрешить build_test (shell-команды)")
    ap.add_argument("--allow-browser", action="store_true",
                    help="разрешить browser (контролируемая автоматизация)")
    ap.add_argument("--once", action="store_true",
                    help="выполнить одно задание и выйти (для экспериментов)")
    args = ap.parse_args()

    worker_id = args.name or socket.gethostname()
    work_types = [t.strip() for t in args.work_types.split(",") if t.strip()]
    caps = list()
    if args.allow_shell:
        caps.append("shell")
    if args.allow_browser:
        caps.append("browser")
    client = Client(args.server)

    reg = client.post("/api/compute/workers", dict(
        worker_id=worker_id, host=socket.gethostname(),
        os=platform.system() + " " + platform.release(),
        work_types=work_types, caps=caps, max_jobs=args.max_jobs))
    if not reg.get("ok"):
        print("регистрация не удалась:", reg, file=sys.stderr)
        sys.exit(1)
    print(f"[{worker_id}] зарегистрирован на {args.server}; "
          f"типы: {reg.get('work_types') or work_types}")

    stop = threading.Event()
    if not args.once:
        threading.Thread(target=heartbeat_loop,
                         args=(client, worker_id, stop), daemon=True).start()

    idle_sleep = 5
    try:
        while True:
            poll = dict(worker_id=worker_id, wait_s=POLL_WAIT_S)
            r = client.post("/api/compute/jobs/next", poll,
                            timeout=POLL_WAIT_S + 30)
            if not r.get("ok"):
                if args.once:
                    print("заданий нет — выходим (--once)")
                    return
                time.sleep(idle_sleep)
                continue
            job = r["job"]
            print(f"[{worker_id}] задание {job['id']} ({job['type']})")
            t0 = time.time()
            workdir = tempfile.mkdtemp(prefix=f"job-{job['id']}-")
            try:
                ok, result, error, _ = execute(
                    job, workdir, allow_shell=args.allow_shell,
                    allow_browser=args.allow_browser)
                for name, data in collect_artifacts(workdir):
                    up = dict(worker_id=worker_id, name=name,
                              data_b64=base64.b64encode(data).decode("ascii"))
                    client.post(f"/api/compute/jobs/{job['id']}/artifacts", up)
            finally:
                shutil.rmtree(workdir, ignore_errors=True)
            dt = time.time() - t0
            done = dict(worker_id=worker_id, ok=ok, result=result,
                        error=error)
            client.post(f"/api/compute/jobs/{job['id']}/result", done)
            print(f"[{worker_id}] {job['id']}: "
                  f"{'ok' if ok else 'ошибка: ' + str(error)} за {dt:.2f} с")
            if args.once:
                return
    finally:
        stop.set()


if __name__ == "__main__":
    main()
