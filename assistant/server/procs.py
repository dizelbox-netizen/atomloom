"""Системные утилиты процессов: живость pid, базовое имя агента.

Раньше `_pid_alive` дублировался в agent.py и leases.py — версии уже
расходились (leases-версия не делала ранний return после kill -0), при
правках чинили одну, забывая вторую. Единая точка с 23.10.
"""
from __future__ import annotations

import os
import signal
import subprocess
import time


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


def child_pids(pid: int) -> list:
    """Живые дети процесса (pgrep -P); ошибка или пусто — пустой список."""
    out = ""
    for cmd in (["pgrep", "-P", str(pid)],
                ["ps", "-o", "pid=", "-ppid", str(pid)]):
        # pgrep падает в песочницах (sysmond недоступен), ps — второй шанс
        try:
            r = subprocess.run(cmd, capture_output=True, text=True,
                               timeout=5)
        except (OSError, subprocess.TimeoutExpired):
            continue
        if r.returncode == 0:
            out = r.stdout or ""
            break
    if not out:
        return []
    kids = []
    for tok in out.split():
        try:
            kids.append(int(tok))
        except ValueError:
            continue
    return kids


def kill_tree(pid: int, include_root: bool = True) -> list:
    """Гасит дерево процессов: сначала дети (рекурсивно), потом корень.

    include_root=False гасит ТОЛЬКО потомков — корень переживает остановку.
    Так «Остановить» в UI (T453) убивает CLI-агента и порождённые им
    скрипты (дети цикла agent-loop.sh), но сам цикл живёт и продолжает
    разбирать очередь: он увидит смерть ребёнка, вернёт задачу в очередь
    штатно (release open) и не потребует перезапуска супервизором.
    Возвращает список pid, которым сигнал был отправлен. Тем, кто не вышел
    за 2.5 с, отправляется SIGKILL вдогонку (CLI-агенты могут глотать
    SIGTERM во время длинного запроса к модели).
    """
    killed = []

    def walk(p: int) -> None:
        for kid in child_pids(p):
            walk(kid)
        try:
            os.kill(p, signal.SIGTERM)
            killed.append(p)
        except OSError:
            pass

    if include_root:
        walk(pid)
    else:
        for kid in child_pids(pid):
            walk(kid)
    if killed:
        time.sleep(2.5)
        for p in list(killed):
            if pid_alive(p):
                try:
                    os.kill(p, signal.SIGKILL)
                except OSError:
                    pass
    return killed
