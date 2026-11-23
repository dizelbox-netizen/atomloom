"""Serialize changes to the owner of a local agent slot."""
from __future__ import annotations

import fcntl
import os
from pathlib import Path
import subprocess
import sys


def current_owner(path: Path) -> int:
    try:
        return int(path.read_text())
    except (FileNotFoundError, ValueError):
        return 0


def live_loop(pid: int, agent: str) -> bool:
    if pid <= 0:
        return False
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    try:
        command = subprocess.run(
            ["ps", "-p", str(pid), "-o", "command="],
            capture_output=True, text=True, timeout=2,
        ).stdout.split()
    except (OSError, subprocess.TimeoutExpired):
        return True
    return not command or any(
        Path(arg).name == "agent-loop.sh" and name == agent
        for arg, name in zip(command, command[1:])
    )


def update_lock(action: str, directory: Path, pid: int, agent: str) -> bool:
    # Короткая блокировка охватывает чтение, проверку и запись владельца.
    # Пустой каталог не виден второму запуску как свободный.
    guard_path = directory.with_name(directory.name + ".guard")
    with guard_path.open("a") as guard:
        fcntl.flock(guard, fcntl.LOCK_EX)
        owner_path = directory / "pid"
        owner = current_owner(owner_path)
        if action == "claim":
            if live_loop(owner, agent):
                return False
            directory.mkdir(exist_ok=True)
            temporary = directory / "pid.next"
            temporary.write_text(f"{pid}\n")
            temporary.replace(owner_path)
            return True
        if owner == pid:
            owner_path.unlink()
        return True


if __name__ == "__main__":
    action, directory, pid, agent = sys.argv[1:]
    if action not in ("claim", "release"):
        raise SystemExit("expected claim or release")
    try:
        result = update_lock(action, Path(directory), int(pid), agent)
    except (OSError, ValueError) as error:
        print(f"slot lock: {error}", file=sys.stderr)
        raise SystemExit(2)
    raise SystemExit(0 if result else 1)
