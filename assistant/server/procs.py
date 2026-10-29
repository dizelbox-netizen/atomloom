"""Системные утилиты процессов: живость pid, базовое имя агента.

Раньше `_pid_alive` дублировался в agent.py и leases.py — версии уже
расходились (leases-версия не делала ранний return после kill -0), при
правках чинили одну, забывая вторую. Единая точка с 23.10.
"""
from __future__ import annotations

import os
import subprocess


def pid_alive(pid: int) -> bool:
    """Жив ли процесс. os.kill(pid, 0) к СВОЕМУ процессу не даёт
    PermissionError; если он возник (песочница режет сигналы чужих pid),
    проверяем прямым запуском kill -0 — иначе протухший лок с живым pid
    мог навсегда считаться мёртвым (или наоборот).
    ВАЖНО: EPERM на чужой процесс ≠ мёртвый процесс — процесс жив, раз
    отвечает «отказано», а не ProcessLookupError."""
    if pid <= 0:
        return False
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        try:
            subprocess.run(["kill", "-0", str(pid)],
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                           timeout=2, check=True)
            return True
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired, OSError):
            return False
    return True
