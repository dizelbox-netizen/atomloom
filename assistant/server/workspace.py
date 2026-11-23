"""Изоляция рабочих пространств для задач с кодом (T516, Этап 04.6).

Оркестратор должен знать, какие файлы и ресурсы заняты, и не запускать
конфликтующие изменения одновременно:
  - git worktree на задачу: независимая копия репозитория со своей веткой —
    правки кода не мешают параллельным задачам в основном рабочем каталоге;
  - реестр занятых ресурсов (state/runtime/workspace-registry.json): пути
    файлов/сервисов, заявленные задачами-этапами; этапы с пересекающимися
    путями не выдаются очереди одновременно (is_runnable).

Реестр — JSON-файл под общим замком; запись атомарная. Устаревшие записи
(задача завершена) вычищаются при каждой регистрации.
"""
from __future__ import annotations

import json
import re
import subprocess
import threading
from pathlib import Path

from server import config

_LOCK = threading.Lock()

WORKSPACES_DIRNAME = "workspaces"

# пути workspace-реестра относительно state
_REGISTRY_REL = Path("runtime") / "workspace-registry.json"


def _registry_path() -> Path:
    return config.STATE / _REGISTRY_REL


def _read_registry() -> dict:
    p = _registry_path()
    if not p.exists():
        return {}
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def _write_registry(reg: dict) -> None:
    p = _registry_path()
    p.parent.mkdir(parents=True, exist_ok=True)
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(reg, ensure_ascii=False, indent=1),
                   encoding="utf-8")
    tmp.replace(p)


def _norm_path(p: str) -> str:
    """Канонический вид заявленного пути (для сравнения пересечений)."""
    from pathlib import PurePosixPath
    pp = PurePosixPath(str(p or "").strip())
    return str(pp).lstrip("./") or "."


def register_paths(task_id: str, paths: list[str]) -> dict:
    """Заявить ресурсы (файлы/каталоги/сервисы) за задачей. Завершённые
    задачи из реестра вычищаются. Возвращает пересечения с ЧУЖИМИ живыми
    задачами: {"conflicts": {путь: [task_id, …]}}."""
    with _LOCK:
        reg = _read_registry()
        # вычистить записи завершённых задач
        from server import store
        for tid in list(reg):
            t = store.read_task(tid)
            if not t or t.get("status") in ("done", "blocked", "dropped",
                                            "archived"):
                del reg[tid]
        norm = sorted({_norm_path(x) for x in (paths or []) if str(x).strip()})
        conflicts: dict[str, list[str]] = {}
        for tid, entry in reg.items():
            if tid == task_id:
                continue
            overlap = set(entry.get("paths") or []) & set(norm)
            for o in overlap:
                conflicts.setdefault(o, []).append(tid)
        reg[task_id] = {"paths": norm}
        _write_registry(reg)
        return {"paths": norm, "conflicts": conflicts}


def release_paths(task_id: str) -> None:
    """Освободить заявленные задачей ресурсы (при release этапа)."""
    with _LOCK:
        reg = _read_registry()
        if task_id in reg:
            del reg[task_id]
            _write_registry(reg)


def path_conflicts(task: dict) -> list[str]:
    """Пересечения путей этапа с живыми этапами-конкурентами (is_runnable).
    Пути этапа — поле workspace_paths (список)."""
    paths = [str(x).strip() for x in (task.get("workspace_paths") or [])
             if str(x).strip()]
    if not paths:
        return []
    with _LOCK:
        reg = _read_registry()
    norm = {_norm_path(x) for x in paths}
    out: list[str] = []
    for tid, entry in reg.items():
        if tid == task.get("id"):
            continue
        for p in (entry.get("paths") or []):
            if p in norm:
                out.append(p)
    return sorted(set(out))


def prepare_worktree(task_id: str, repo: str | None = None,
                     branch: str | None = None) -> Path | None:
    """Независимое рабочее пространство для задачи с кодом: git worktree
    со своей веткой в state/workspaces/<task_id>. Возвращает путь или None
    (не git-репозиторий / ошибка git — задачу можно решать в общем каталоге,
    изоляция — лучшее усилие, а не жёсткое требование)."""
    repo = repo or "."
    try:
        inside = subprocess.run(
            ["git", "rev-parse", "--is-inside-work-tree"], cwd=repo,
            capture_output=True, text=True, timeout=15)
        if inside.returncode != 0 or inside.stdout.strip() != "true":
            return None
        base = Path(config.STATE) / WORKSPACES_DIRNAME / task_id
        if base.exists() and (base / ".git").exists():
            return base  # уже изолирован
        base.parent.mkdir(parents=True, exist_ok=True)
        head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo,
                              capture_output=True, text=True, timeout=15)
        if head.returncode != 0:
            return None
        branch = branch or ("assistant-task-" + re.sub(r"[^A-Za-z0-9_.-]",
                                                       "_", task_id))
        subprocess.run(["git", "worktree", "add", "-b", branch,
                        str(base), head.stdout.strip()],
                       cwd=repo, capture_output=True, text=True, timeout=60,
                       check=True)
        return base
    except (OSError, subprocess.SubprocessError, ValueError):
        return None


def remove_worktree(task_id: str, repo: str | None = None) -> bool:
    """Убрать worktree задачи (после завершения)."""
    repo = repo or "."
    base = Path(config.STATE) / WORKSPACES_DIRNAME / task_id
    if not base.exists():
        return False
    try:
        subprocess.run(["git", "worktree", "remove", "--force", str(base)],
                       cwd=repo, capture_output=True, text=True, timeout=60,
                       check=True)
        return True
    except (OSError, subprocess.SubprocessError):
        return False
