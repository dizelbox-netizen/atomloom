"""Compute-кластер (этап 09, T521): Universal Tool Registry, Compute
Coordinator, Worker Registry, Capability Routing, очередь вычислительных
заданий и Artifact Exchange.

Прототип «первый компьютер»: центральный сервер (этот FastAPI) раздаёт
вычислительные задания воркерам (первый — один Windows-компьютер,
worker/compute_worker.py). Каждый инструмент и тип работы описан
универсальной спецификацией (версия, схемы, capabilities, безопасность,
лимиты, побочные эффекты, идемпотентность) — новые возможности добавляются
без переделки runner.py.

Состояние — файлы в state/compute/: workers.json (реестр воркеров),
jobs/<id>.json (очередь заданий), artifacts/<job_id>/ (артефакты).
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
import time
import uuid
from dataclasses import asdict, dataclass, field

from server import config

COMPUTE_DIR = config.STATE / "compute"
JOBS_DIR = COMPUTE_DIR / "jobs"
WORKERS_FILE = COMPUTE_DIR / "workers.json"
ARTIFACTS_DIR = COMPUTE_DIR / "artifacts"

WORK_TYPES = ("calc", "data", "build_test", "browser", "inference", "files")

PAYLOAD_MAX_BYTES = 1 << 20          # 1 МБ — лимит payload задания
ARTIFACT_MAX_BYTES = 8 << 20         # 8 МБ — лимит одного артефакта
JOBS_PER_WORKER = 4                  # Resource Limits: активных заданий на воркера
JOB_TIMEOUT_S = 600                  # дефолтный таймаут задания
WORKER_STALE_S = 90                  # воркер без heartbeat дольше — протух
JOB_MAX_ATTEMPTS = 2                 # retry после протухшей аренды задания

# Оверхед обмена заданием (выдача+результат): мелкие задачи выгоднее делать
# локально — стратегия Planner учитывает его и скорость передачи payload.
ROUNDTRIP_OVERHEAD_S = 0.5
PAYLOAD_OVERHEAD_BPS = 1_000_000.0 / 10  # ~10 МБ/с — условная передача

_LOCK = threading.Lock()


# --- Universal Tool Registry -------------------------------------------------


@dataclass
class ToolSpec:
    """Универсальная спецификация инструмента (этап 09.1)."""
    name: str
    version: str
    summary: str
    input_schema: dict            # JSON-Schema-подобная схема входов
    output_schema: dict
    capabilities: list[str]       # что умеет: net, files, db, browser, llm…
    security: str                 # read | modify | external | high_risk
    limits: dict                  # timeout_s, max_bytes, rate…
    side_effects: str             # none | local_fs | external | destructive
    idempotent: bool
    transport: str = "engine"     # engine | bridge | mcp


def _tool_security(name: str) -> str:
    """Класс безопасности по Policy Engine (server/tools/registry.tool_class)."""
    from server.tools import registry
    return registry.tool_class(name, {})


def _infer_caps(name: str) -> list[str]:
    table = {
        "bash": ["shell", "files", "net"], "write_file": ["files"],
        "read_file": ["files"], "list_dir": ["files"],
        "fetch_url": ["net"], "db_query": ["db"],
        "ask": ["owner"], "finish": [], "log": [],
    }
    caps = table.get(name)
    if caps is not None:
        return caps
    if name.startswith("plugin_") or name in ("exec", "fetch"):
        return ["net", "shell"]
    return []


def _engine_tool_specs() -> list[ToolSpec]:
    """Универсальные спецификации инструментов движка — выводятся из базового
    реестра (server/tools/registry), новые инструменты подхватываются сами."""
    from server.tools import registry
    side_map = {"read": "none", "modify": "local_fs", "external": "external",
                "high_risk": "destructive"}
    specs = []
    for t in registry.TOOLS.values():
        sec = _tool_security(t.name)
        specs.append(ToolSpec(
            name=t.name, version="1.0.0", summary=t.description,
            input_schema={"type": "object",
                          "properties": t.parameters,
                          "required": t.required},
            output_schema={"type": "object",
                           "properties": {"ok": {"type": "boolean"},
                                          "result": {},
                                          "error": {"type": ["string", "null"]}}},
            capabilities=_infer_caps(t.name),
            security=sec,
            limits={"timeout_s": 120 if t.name == "bash" else 60,
                    "max_bytes": 65536},
            side_effects=side_map.get(sec, "none"),
            idempotent=sec == "read",
            transport="engine"))
    return specs


# (имя, версия, описание, входы, выходы, caps, security, side_effects,
#  идемпотентность, лимиты)
_BRIDGE_TOOLS = [
    ("exec", "1.1.0", "shell-команда от имени сервера (реальная сеть)",
     {"cmd": "string", "timeout_s": "integer"},
     {"stdout": "string", "exit_code": "integer"},
     ["shell", "files", "net"], "high_risk", "destructive", False,
     {"timeout_s": 600, "max_bytes": 262144}),
    ("fetch", "1.1.0", "HTTP-прокси сервера (GET/POST)",
     {"url": "string", "method": "string"},
     {"status": "integer", "body": "string"},
     ["net"], "external", "external", True,
     {"timeout_s": 30, "max_bytes": 1048576}),
    ("db", "1.0.0", "SQL к PostgreSQL (read-only по умолчанию)",
     {"conn": "string", "sql": "string", "write": "boolean"},
     {"rows": "array"},
     ["db"], "read", "none", True,
     {"timeout_s": 30, "max_rows": 500}),
    ("mcp", "1.2.0", "вызов инструмента MCP-сервера o3 (jira, chatzone…)",
     {"server": "string", "tool": "string", "arguments": "object"},
     {"result": "object"},
     ["mcp"], "external", "external", False,
     {"timeout_s": 120}),
    ("llm", "1.0.0", "внешняя модель как подмастерье",
     {"messages": "array", "model": "string"},
     {"text": "string"},
     ["llm"], "read", "none", True,
     {"timeout_s": 120}),
    ("tts", "1.0.0", "озвучить текст голосом macOS (say)",
     {"text": "string", "voice": "string"},
     {"ok": "boolean"},
     ["audio"], "external", "external", False,
     {"timeout_s": 60}),
]


def bridge_tool_specs() -> list[ToolSpec]:
    specs = []
    for (name, ver, summary, inp, out, caps, sec, se, idem, limits) in _BRIDGE_TOOLS:
        specs.append(ToolSpec(
            name=f"bridge.{name}", version=ver, summary=summary,
            input_schema={"type": "object",
                          "properties": {k: {"type": v} for k, v in inp.items()}},
            output_schema={"type": "object",
                           "properties": {k: {"type": v} for k, v in out.items()}},
            capabilities=caps, security=sec, limits=limits, side_effects=se,
            idempotent=idem, transport="bridge"))
    return specs


def universal_catalog() -> list[dict]:
    """Полный каталог инструментов: engine + bridge."""
    specs = _engine_tool_specs() + bridge_tool_specs()
    return [asdict(s) for s in specs]


# --- Worker Registry ---------------------------------------------------------


@dataclass
class Worker:
    id: str
    host: str
    os_name: str
    work_types: list[str]
    caps: list[str] = field(default_factory=list)
    max_jobs: int = 1
    active: int = 0
    last_seen: float = 0.0
    registered: float = 0.0


def _load_workers() -> dict[str, Worker]:
    try:
        raw = json.loads(WORKERS_FILE.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    out = {}
    for wid, w in raw.items():
        try:
            out[wid] = Worker(**w)
        except TypeError:
            continue
    return out


def _save_workers(workers: dict[str, Worker]) -> None:
    COMPUTE_DIR.mkdir(parents=True, exist_ok=True)
    WORKERS_FILE.write_text(
        json.dumps({k: asdict(v) for k, v in workers.items()}, ensure_ascii=False,
                   indent=1), encoding="utf-8")


def _workers_online(workers: dict[str, Worker], now: float) -> dict[str, Worker]:
    return {wid: w for wid, w in workers.items()
            if now - w.last_seen <= WORKER_STALE_S}


def register_worker(worker_id: str, *, host: str = "", os_name: str = "",
                    work_types: list[str] | None = None,
                    caps: list[str] | None = None,
                    max_jobs: int = 1) -> dict:
    wt = [t for t in (work_types or ["calc", "data", "files"]) if t in WORK_TYPES]
    now = time.time()
    with _LOCK:
        workers = _load_workers()
        old = workers.get(worker_id)
        workers[worker_id] = Worker(
            id=worker_id, host=host or worker_id, os_name=os_name,
            work_types=wt, caps=list(caps or []), max_jobs=max(1, int(max_jobs)),
            active=old.active if old else 0, last_seen=now,
            registered=old.registered if old else now)
        _save_workers(workers)
    return {"ok": True, "worker_id": worker_id, "work_types": wt}


def worker_heartbeat(worker_id: str) -> dict:
    with _LOCK:
        workers = _load_workers()
        w = workers.get(worker_id)
        if w is None:
            return {"ok": False, "error": "unknown_worker"}
        w.last_seen = time.time()
        _save_workers(workers)
    return {"ok": True, "active": w.active, "max_jobs": w.max_jobs}


def drop_worker(worker_id: str) -> dict:
    with _LOCK:
        workers = _load_workers()
        if worker_id not in workers:
            return {"ok": False, "error": "unknown_worker"}
        del workers[worker_id]
        _save_workers(workers)
    return {"ok": True}


def list_workers() -> list[dict]:
    now = time.time()
    workers = _workers_online(_load_workers(), now)
    return [dict(asdict(w), online=True) for w in workers.values()]


# --- Очередь заданий (Compute Coordinator) -----------------------------------


def _job_path(job_id: str):
    return JOBS_DIR / f"{job_id}.json"


def _save_job(job: dict) -> None:
    JOBS_DIR.mkdir(parents=True, exist_ok=True)
    _job_path(job["id"]).write_text(
        json.dumps(job, ensure_ascii=False, indent=1), encoding="utf-8")


def _load_job(job_id: str) -> dict | None:
    try:
        return json.loads(_job_path(job_id).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def submit_job(work_type: str, payload: dict, *, priority: float = 0.5,
               timeout_s: int = JOB_TIMEOUT_S,
               max_attempts: int = JOB_MAX_ATTEMPTS,
               required_caps: list[str] | None = None,
               submitter: str = "owner") -> dict:
    """Поставить вычислительное задание в очередь (Compute Coordinator)."""
    if work_type not in WORK_TYPES:
        return {"ok": False, "error": f"unknown work_type: {work_type}",
                "allowed": list(WORK_TYPES)}
    if not isinstance(payload, dict) or not payload:
        return {"ok": False, "error": "payload must be non-empty object"}
    size = len(json.dumps(payload, ensure_ascii=False).encode("utf-8"))
    if size > PAYLOAD_MAX_BYTES:
        return {"ok": False,
                "error": f"payload too large: {size} > {PAYLOAD_MAX_BYTES}"}
    job = {
        "id": f"job-{uuid.uuid4().hex[:10]}",
        "type": work_type,
        "payload": payload,
        "requirements": {"caps": list(required_caps or [])},
        "priority": max(0.0, min(1.0, float(priority))),
        "timeout_s": max(5, int(timeout_s)),
        "max_attempts": max(1, int(max_attempts)),
        "status": "queued",
        "worker": None,
        "attempts": 0,
        "created": time.time(),
        "started": None,
        "finished": None,
        "result": None,
        "error": None,
        "artifacts": [],
        "submitter": submitter,
    }
    _save_job(job)
    return {"ok": True, "job": job}


def _job_matches_worker(job: dict, w: Worker, now: float) -> bool:
    """Capability Routing: тип работы и caps воркера покрывают требования."""
    if job["type"] not in w.work_types:
        return False
    if job["type"] == "browser" and "browser" not in (w.caps or []):
        return False  # браузерная автоматизация — только явно разрешённым
    if job["type"] == "build_test" and "shell" not in (w.caps or []):
        return False  # shell — только воркерам с явным разрешением
    need = set(job["requirements"].get("caps") or [])
    if not need.issubset(set(w.caps or [])):
        return False
    if w.active >= w.max_jobs:
        return False
    return now - w.last_seen <= WORKER_STALE_S


def next_job(worker_id: str, work_types: list[str] | None = None,
             wait_s: float = 0.0) -> dict:
    """Атомарная выдача следующего подходящего задания воркеру (long-poll)."""
    deadline = time.time() + max(0.0, wait_s)
    while True:
        with _LOCK:
            workers = _load_workers()
            w = workers.get(worker_id)
            if w is None:
                return {"ok": False, "error": "unknown_worker"}
            w.last_seen = time.time()
            if work_types:
                w.work_types = [t for t in work_types if t in WORK_TYPES]
            now = w.last_seen
            jobs = []
            for p in JOBS_DIR.glob("*.json"):
                j = _load_job(p.stem)
                if j:
                    jobs.append(j)
            candidates = [j for j in jobs
                          if j["status"] == "queued"
                          and _job_matches_worker(j, w, now)]
            candidates.sort(key=lambda j: (-j["priority"], j["created"]))
            if candidates:
                j = candidates[0]
                j["status"] = "running"
                j["worker"] = worker_id
                j["attempts"] += 1
                j["started"] = now
                w.active += 1
                _save_workers(workers)
                _save_job(j)
                return {"ok": True, "job": j}
            _save_workers(workers)
        if time.time() >= deadline:
            return {"ok": False, "error": "no_jobs"}
        time.sleep(0.3)


def complete_job(job_id: str, worker_id: str, *, ok: bool, result=None,
                 error: str | None = None) -> dict:
    """Воркер отчитался о выполнении (или ошибке) — снимаем счётчик, пишем итог."""
    with _LOCK:
        workers = _load_workers()
        w = workers.get(worker_id)
        job = _load_job(job_id)
        if job is None:
            return {"ok": False, "error": "unknown_job"}
        if job.get("worker") != worker_id:
            return {"ok": False, "error": "job_not_yours"}
        if w is not None and w.active > 0:
            w.active -= 1
            w.last_seen = time.time()
            _save_workers(workers)
        job["finished"] = time.time()
        if ok:
            job["status"] = "done"
            job["result"] = result
        else:
            # временная ошибка воркера — вернуть в очередь, пока есть попытки
            if job["attempts"] < job["max_attempts"]:
                job["status"] = "queued"
                job["worker"] = None
                job["error"] = error or "worker failed"
                _save_job(job)
                return {"ok": True, "requeued": True, "job_id": job_id}
            job["status"] = "failed"
            job["error"] = error or "worker failed"
        _save_job(job)
        return {"ok": True, "job_id": job_id, "status": job["status"]}


def list_jobs(status: str | None = None, limit: int = 50) -> list[dict]:
    jobs = []
    for p in JOBS_DIR.glob("*.json"):
        j = _load_job(p.stem)
        if j and (status is None or j["status"] == status):
            jobs.append(j)
    jobs.sort(key=lambda j: j["created"], reverse=True)
    return jobs[:max(1, limit)]


def job_status(job_id: str) -> dict | None:
    return _load_job(job_id)


def sweep_jobs() -> list[str]:
    """Протухшие running-задания (воркер умер без heartbeat) — retry/fail."""
    now = time.time()
    moved = []
    with _LOCK:
        for p in JOBS_DIR.glob("*.json"):
            j = _load_job(p.stem)
            if not j or j["status"] != "running":
                continue
            workers = _load_workers()
            w = workers.get(j.get("worker") or "")
            if w is not None and now - w.last_seen <= WORKER_STALE_S:
                continue
            if j["attempts"] < j["max_attempts"]:
                j["status"] = "queued"
                j["worker"] = None
                j["error"] = "worker lease expired"
            else:
                j["status"] = "failed"
                j["finished"] = now
                j["error"] = "worker lease expired, attempts exhausted"
            if w is not None and w.active > 0:
                w.active -= 1
            _save_workers(workers)
            _save_job(j)
            moved.append(j["id"])
    return moved


# --- Artifact Exchange -------------------------------------------------------

_NAME_RE = re.compile(r"^[\w.\- ]{1,80}$")


def put_artifact(job_id: str, name: str, data: bytes) -> dict:
    """Сохранить артефакт задания (Artifact Exchange) + sha256."""
    if not _NAME_RE.match(name or ""):
        return {"ok": False, "error": "bad artifact name"}
    if len(data) > ARTIFACT_MAX_BYTES:
        return {"ok": False,
                "error": f"artifact too large: {len(data)} > {ARTIFACT_MAX_BYTES}"}
    d = ARTIFACTS_DIR / job_id
    d.mkdir(parents=True, exist_ok=True)
    (d / name).write_bytes(data)
    meta = {"name": name, "size": len(data),
            "sha256": hashlib.sha256(data).hexdigest(),
            "created": time.time()}
    job = _load_job(job_id)
    if job is not None:
        job["artifacts"] = [a for a in job["artifacts"] if a["name"] != name]
        job["artifacts"].append(meta)
        _save_job(job)
    return {"ok": True, **meta}


def artifact_path(job_id: str, name: str):
    if not _NAME_RE.match(name or ""):
        return None
    p = ARTIFACTS_DIR / job_id / name
    return p if p.is_file() else None


# --- Вычислительная стратегия Planner (этап 09.4) ----------------------------

STRATEGIES = ("local", "tool", "delegate_agent", "compute_worker",
              "parallel_split")


def workers_online_count() -> int:
    return len(_workers_online(_load_workers(), time.time()))


def hint_for_plan(mode: str, features: dict) -> dict:
    """Короткая подсказка Planner'у (plan.classify_task → поле compute):
    есть ли compute-воркеры и что сулит кластер для этого класса задач."""
    n = workers_online_count()
    suggestion = None
    if n and mode == "parallel_compute":
        suggestion = "parallel_split"
    elif n and mode in ("plan_execute", "single_agent") and (
            "data_volume" in features or "parallel" in features):
        suggestion = "compute_worker"
    return {"workers_online": n, "suggestion": suggestion}


def strategy(task_text: str = "", *, features: dict | None = None,
             mode: str = "", payload_bytes: int = 0,
             simple_tool: bool = False) -> dict:
    """Выбор вычислительной стратегии (этап 09.4).

    local — на машине сервера; tool — вызов обычного инструмента;
    delegate_agent — другой ИИ-агент очереди; compute_worker — Compute
    Worker; parallel_split — разбиение на параллельные вычисления.
    Учитывает накладные расходы (передача payload + roundtrip) и доступность
    ресурсов: без онлайн-воркеров кластер не предлагается никогда.
    """
    from server import plan as _plan
    a = features
    if a is None or not mode:
        c = _plan.classify_task(task_text)
        a = a or c["features"]
        mode = mode or c["mode"]
    n = workers_online_count()
    overhead = ROUNDTRIP_OVERHEAD_S + payload_bytes / PAYLOAD_OVERHEAD_BPS

    if simple_tool:
        return {"strategy": "tool",
                "reason": "задача решается вызовом обычного инструмента — "
                          "оверхед кластера не оправдан",
                "workers_online": n, "est_overhead_s": 0}
    if n == 0:
        return {"strategy": "local",
                "reason": "compute-воркеров онлайн нет — выполняем локально "
                          "(кластер не предлагается без доступных ресурсов)",
                "workers_online": 0, "est_overhead_s": 0}
    if mode == "parallel_compute" and n >= 2:
        return {"strategy": "parallel_split",
                "reason": f"много независимых шагов и {n} воркеров онлайн — "
                          "разбиваем на параллельные вычисления",
                "workers_online": n, "est_overhead_s": round(overhead, 2)}
    if payload_bytes > PAYLOAD_MAX_BYTES / 2:
        return {"strategy": "local",
                "reason": "payload велик — передача дороже выгоды "
                          f"({round(overhead, 1)} с оверхеда)",
                "workers_online": n, "est_overhead_s": round(overhead, 2)}
    if mode in ("plan_execute", "single_agent", "parallel_compute") and (
            "data_volume" in a or "parallel" in a or "cost" in a):
        return {"strategy": "compute_worker",
                "reason": f"вычислительная работа, {n} воркер(ов) онлайн — "
                          f"оверхед {round(overhead, 2)} с окупается "
                          "освобождением сервера",
                "workers_online": n, "est_overhead_s": round(overhead, 2)}
    if "human_decision" in a or "uncertainty" in a:
        return {"strategy": "delegate_agent",
                "reason": "нужны рассуждения/решения владельца — делегируем "
                          "ИИ-агенту, не воркеру",
                "workers_online": n, "est_overhead_s": 0}
    return {"strategy": "local",
            "reason": f"простая задача — оверхед {round(overhead, 2)} с не "
                      "оправдан",
            "workers_online": n, "est_overhead_s": round(overhead, 2)}


def cluster_status() -> dict:
    """Сводка для /api/compute/status: воркеры, очередь, лимиты."""
    jobs = list_jobs(limit=500)
    by_status: dict[str, int] = {}
    for j in jobs:
        by_status[j["status"]] = by_status.get(j["status"], 0) + 1
    return {"workers": list_workers(), "jobs_by_status": by_status,
            "jobs_total": len(jobs),
            "limits": {"jobs_per_worker": JOBS_PER_WORKER,
                       "payload_max_bytes": PAYLOAD_MAX_BYTES,
                       "artifact_max_bytes": ARTIFACT_MAX_BYTES,
                       "worker_stale_s": WORKER_STALE_S},
            "work_types": list(WORK_TYPES)}
