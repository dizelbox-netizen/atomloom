"""Compute Worker (этап 09, T521) — первый воркер вычислительного кластера.

Кроссплатформенный (Windows/Linux/macOS), только стандартная библиотека.
Регистрируется на центральном сервере ассистента, long-poll'ит очередь
/api/compute/jobs/next, выполняет задания разрешённых типов и отчитывается
результатом и артефактами.

Запуск (Windows):
    python compute_worker.py --server http://<центральный-сервер>:8700 \
        --name win-box-1 --work-types calc,data,files,inference

Разрешённые типы работы (этап 09.2, hardening S2 — аудит T2212):
  calc/data   — python-сниппет из payload["code"] в отдельном процессе,
                ТОЛЬКО по --allow-code (сырой код запрещён по умолчанию;
                whitelisted-операции math.calculate/statistics.summary
                работают всегда)
  files       — обработка файлов: hash/write_text/read_text/list (workdir)
  inference   — локальный inference (ollama HTTP)
  build_test  — сборка/тесты: shell-команда, только с --allow-shell
  browser     — контролируемая браузерная автоматизация, только с
                --allow-browser (прототип: задание отклоняется явно)
"""
from __future__ import annotations

import argparse
import ast
import base64
import hashlib
import json
import math
import os
import platform
import shutil
import socket
import statistics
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
    def __init__(self, server: str, token: str = ""):
        self.base = server.rstrip("/")
        self.token = token

    def post(self, path: str, payload: dict, timeout: float = 60) -> dict:
        headers = {"Content-Type": "application/json"}
        if self.token:
            headers["X-Worker-Token"] = self.token
        req = urllib.request.Request(
            self.base + path,
            data=json.dumps(payload).encode("utf-8"),
            headers=headers,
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


# S2/S3 (аудит T2212): код задания не должен видеть секреты воркера
# (токены, DSN, ключи) — передаём минимальное окружение по allowlist.
_MIN_ENV_KEYS = ("PATH", "SYSTEMROOT", "SYSTEMDRIVE", "COMSPEC", "PATHEXT",
                 "WINDIR", "TEMP", "TMP", "TMPDIR", "LANG", "LC_ALL",
                 "PYTHONUTF8", "PYTHONIOENCODING")


def job_env() -> dict:
    """Минимальное окружение процесса задания (allowlist, не os.environ)."""
    env = {k: os.environ[k] for k in _MIN_ENV_KEYS if k in os.environ}
    env["PYTHONDONTWRITEBYTECODE"] = "1"
    return env


def run_python(code: str, workdir: str, timeout_s: int) -> dict:
    """calc/data: python-сниппет в отдельном процессе с таймаутом.

    Изоляция: python -I (без user site/окружения), минимальный env
    (job_env), cwd=workdir — секреты воркера коду задания недоступны."""
    script = os.path.join(workdir, "job_script.py")
    with open(script, "w", encoding="utf-8") as f:
        f.write(code)
    try:
        p = subprocess.run(
            [sys.executable, "-I", script], cwd=workdir, env=job_env(),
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


def _pow_overflows(l, r) -> bool:
    a = abs(l)
    if a <= 1:
        if r >= 0 or a == 0 or a == 1:
            return False
        a, r = 1 / a, -r
    elif r <= 0:
        return False
    try:
        return r * math.log10(a) > 308.25
    except (ValueError, OverflowError):
        return True


def op_math_calculate(payload: dict) -> dict:
    """math.calculate (фича 24): безопасная арифметика, AST без exec."""
    expr = str(payload.get("expression") or "")
    try:
        tree = ast.parse(expr, mode="eval")
    except SyntaxError as e:
        return {"error": f"syntax error: {e.msg}"}

    def ev(n):
        if isinstance(n, ast.Constant) and isinstance(n.value, (int, float)):
            return n.value
        if isinstance(n, ast.BinOp):
            l, r = ev(n.left), ev(n.right)
            if isinstance(n.op, ast.Add):
                return l + r
            if isinstance(n.op, ast.Sub):
                return l - r
            if isinstance(n.op, ast.Mult):
                return l * r
            if isinstance(n.op, ast.Div):
                return l / r
            if isinstance(n.op, ast.FloorDiv):
                return l // r
            if isinstance(n.op, ast.Mod):
                return l % r
            if isinstance(n.op, ast.Pow):
                if _pow_overflows(l, r):
                    raise ValueError("overflow")
                return l ** r
        if isinstance(n, ast.UnaryOp):
            v = ev(n.operand)
            return -v if isinstance(n.op, ast.USub) else v
        raise ValueError(f"unsupported node: {type(n).__name__}")

    try:
        res = ev(tree.body)
    except (ValueError, ZeroDivisionError, OverflowError) as e:
        return {"error": str(e)}
    if not math.isfinite(res):
        return {"error": "result is not finite"}
    return {"expression": expr, "value": res}


def op_statistics_summary(payload: dict) -> dict:
    """statistics.summary (фича 24): описательная статистика по числам."""
    nums = payload.get("numbers")
    if not isinstance(nums, list) or not nums or not all(
            isinstance(x, (int, float)) and not isinstance(x, bool)
            for x in nums):
        return {"error": "numbers must be a non-empty numeric list"}
    out = {
        "count": len(nums),
        "sum": math.fsum(nums),
        "min": min(nums),
        "max": max(nums),
        "mean": statistics.fmean(nums),
        "median": statistics.median(nums),
    }
    if len(nums) >= 2:
        out["stdev"] = statistics.stdev(nums)
    return out


def execute(job: dict, workdir: str, *, allow_shell: bool,
            allow_browser: bool, allow_code: bool = False) \
        -> tuple[bool, object, str, list]:
    """Выполнить задание. Возвращает (ok, result, error, artifacts).

    artifacts — [(имя, bytes)] файлы из workdir, созданные заданием.
    Whitelisted-операции (фича 24) исполняются предустановленными
    обработчиками — произвольный код от LLM не запускается.
    """
    jt = job["type"]
    payload = job.get("payload") or {}
    op = job.get("operation")
    if op == "math.calculate":
        res = op_math_calculate(payload)
        ok = "error" not in res
        return ok, res, None if ok else res["error"], []
    if op == "statistics.summary":
        res = op_statistics_summary(payload)
        ok = "error" not in res
        return ok, res, None if ok else res["error"], []
    if op == "files.process":
        res = op_files(payload, workdir)
        ok = "error" not in res
        return ok, res, None if ok else res["error"], []
    if op is not None:
        return False, None, f"unknown operation: {op}", []
    if jt in ("calc", "data"):
        # S2 (аудит T2212): сырой код — только по явному --allow-code владельца
        # воркера; whitelisted-операции обработаны выше и не проходят здесь.
        if not allow_code:
            return False, None, ("worker запущен без --allow-code: "
                                 "произвольный код не разрешён владельцем "
                                 "(используйте whitelisted-операции)"), []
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
    ap.add_argument("--allow-code", action="store_true",
                    help="разрешить сырой код calc/data (изолированный "
                         "процесс; без флага принимаются только "
                         "whitelisted-операции)")
    ap.add_argument("--allow-browser", action="store_true",
                    help="разрешить browser (контролируемая автоматизация)")
    ap.add_argument("--token", default=os.environ.get("ASSISTANT_COMPUTE_WORKER_TOKEN", ""),
                    help="общий секрет воркеров, если задан на сервере")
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
    if args.allow_code:
        caps.append("code")
    client = Client(args.server, token=args.token)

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
            print(f"[{worker_id}] задание {job['id']} ({job.get('operation') or job['type']})")
            t0 = time.time()
            workdir = tempfile.mkdtemp(prefix=f"job-{job['id']}-")
            try:
                ok, result, error, _ = execute(
                    job, workdir, allow_shell=args.allow_shell,
                    allow_browser=args.allow_browser,
                    allow_code=args.allow_code)
                for name, data in collect_artifacts(workdir):
                    up = dict(worker_id=worker_id, name=name,
                              data_b64=base64.b64encode(data).decode("ascii"))
                    client.post(f"/api/compute/jobs/{job['id']}/artifacts", up)
            finally:
                shutil.rmtree(workdir, ignore_errors=True)
            dt = time.time() - t0
            done = dict(worker_id=worker_id, ok=ok, result=result,
                        error=error, attempt_token=job.get("attempt_token"))
            client.post(f"/api/compute/jobs/{job['id']}/result", done)
            print(f"[{worker_id}] {job['id']}: "
                  f"{'ok' if ok else 'ошибка: ' + str(error)} за {dt:.2f} с")
            if args.once:
                return
    finally:
        stop.set()


if __name__ == "__main__":
    main()
