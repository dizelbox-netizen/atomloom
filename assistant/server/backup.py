"""Резервные копии состояния и восстановление после сбоев.

В архив попадают задачи, навыки, знания, контекст, inbox и настройки.
Runtime/leases/логи не включаются: они временные и восстанавливаются sweep'ем.
"""
from __future__ import annotations

import os
import tarfile
import threading
from datetime import datetime, timezone
from pathlib import Path

from server import audit, config, store

_LOCK = threading.RLock()
def _include() -> list[Path]:
    return [config.TASKS, config.SKILLS, config.KNOWLEDGE, config.CONTEXT,
            config.INBOX, config.META]


def backups_dir() -> Path:
    config.BACKUPS_DIR.mkdir(parents=True, exist_ok=True)
    return config.BACKUPS_DIR


def list_backups() -> list[dict]:
    root = backups_dir()
    out = []
    for p in sorted(root.glob("assistant-state-*.tar.gz"), reverse=True):
        try:
            st = p.stat()
            out.append({"file": p.name, "path": str(p), "size": st.st_size,
                        "mtime": store.fmt_dt(datetime.fromtimestamp(st.st_mtime,
                                                                 timezone.utc))})
        except OSError:
            continue
    return out


def create_backup(label: str = "manual") -> dict:
    with _LOCK:
        root = backups_dir()
        stamp = store.now_iso().replace(":", "").replace("-", "")
        name = f"assistant-state-{stamp}-{label}.tar.gz"
        path = root / name
        # Guard пустых бэкапов (T451/T436): процесс, стартовавший не из ROOT
        # (рестарт-шторм, cwd=web/), не видит папок состояния и пишет пустой
        # 61-байтовый tar.gz. Лучше упасть сразу с ясной причиной.
        if not any(f.exists() for f in _include()):
            raise RuntimeError(
                "backup: ни одной папки состояния не существует, ROOT=%s — "                "вероятен неверный cwd запуска; бэкап не создан" % config.ROOT)
        # Arcname относительно родителя STATE: в проде STATE.parent == ROOT
        # (state/tasks…), при изолированном state/ вне ROOT раньше падало
        # ValueError: relative_to(ROOT) несуществующ (E2E-набор, T455).
        archive_root = config.STATE.parent
        with tarfile.open(path, "w:gz", compresslevel=6) as tar:
            # errorlevel=0: файл, исчезнувший посреди архивации (ротация логов,
            # правка задач), даёт предупреждение, а не сносит весь бэкап
            # (гонка тиков 04.11 21:42 — FileNotFoundError на полпути).
            tar.errorlevel = 0
            for folder in _include():
                if not folder.exists():
                    continue
                try:
                    arcname = folder.relative_to(archive_root)
                except ValueError:
                    arcname = folder.relative_to(config.ROOT)
                tar.add(folder, arcname=arcname)
        for p in (path, root):
            try:
                os.chmod(p, 0o700 if p.is_dir() else 0o600)
            except OSError:
                pass
        prune()
        audit.record("backup.create", actor="system", resource=name)
        return {"file": name, "path": str(path), "size": path.stat().st_size}


def prune() -> int:
    keep = max(1, config.BACKUP_KEEP)
    files = list(backups_dir().glob("assistant-state-*.tar.gz"))
    removed = 0
    for p in sorted(files, reverse=True)[keep:]:
        try:
            p.unlink()
            removed += 1
        except OSError:
            pass
    return removed


def restore(name: str, *, confirm: bool = False) -> dict:
    """Восстановление только по явному подтверждению. Перед restore делает backup."""
    if not confirm:
        raise ValueError("restore requires confirm=true")
    safe = Path(name).name
    p = backups_dir() / safe
    if not p.is_file():
        raise FileNotFoundError(safe)
    safety = create_backup("before-restore")
    extract_root = config.STATE.parent
    with _LOCK, tarfile.open(p, "r:gz") as tar:
        for member in tar.getmembers():
            # защита от path traversal
            dest = (extract_root / member.name).resolve()
            if extract_root not in dest.parents and dest != extract_root:
                continue
            if not any(str(dest).startswith(str(folder)) for folder in _include()):
                continue
            tar.extract(member, path=extract_root)
    audit.record("backup.restore", actor="owner", resource=safe,
                 result="restored", safety_backup=safety["file"])
    return {"restored": safe, "safety_backup": safety["file"]}
