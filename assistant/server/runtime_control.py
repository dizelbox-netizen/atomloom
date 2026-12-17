"""Host pressure affects optional parallelism only. Running agents keep their leases."""
import os
import platform
import re
import subprocess
import time
from pathlib import Path

_last = (0., {})


def pressure():
    global _last
    stamp = time.monotonic()
    if stamp - _last[0] < 15 and _last[1]:
        return _last[1]
    try:
        cores = os.cpu_count() or 1
        load = os.getloadavg()[0] / cores
    except (AttributeError, OSError):
        load = 0.
    free = None
    try:
        if platform.system() == "Darwin":
            data = subprocess.check_output(["/usr/bin/vm_stat"], text=True, timeout=1)
            page = int(re.search(r"page size of (\d+)", data)[1])
            counts = [int(v) for v in re.findall(r"Pages (?:free|inactive|speculative):\s+(\d+)", data)]
            if counts:
                free = sum(counts) * page // 1048576
        elif platform.system() == "Linux":
            free = int(re.search(r"MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1]) // 1024
    except (OSError, TypeError, ValueError, subprocess.SubprocessError):
        pass
    reasons = []
    if load > 1.5:
        reasons.append("высокая нагрузка на процессор")
    if free is not None and free < 768:
        reasons.append("мало доступной памяти")
    value = dict(load_per_cpu=round(load, 2), available_mb=free, reasons=reasons, limited=bool(reasons))
    _last = (stamp, value)
    return value


def slow_routes(snapshot):
    limits = {"/api/health": 50, "/api/tasks": 150, "/api/context/search": 500,
              "/api/tasks/{task_id}/claim": 500}
    return [dict(route=r["route"], target_ms=limits[r["route"]], p95_ms=r["p95_ms"],
                 count=r["count"]) for r in snapshot["routes"] if r["route"] in limits
            and r["count"] >= 3 and r["p95_ms"] > limits[r["route"]]]
