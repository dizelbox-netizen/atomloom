"""Резервные копии состояния и восстановление после сбоев.

В архив попадают задачи, навыки, знания, контекст, inbox и настройки.
Runtime/leases/логи не включаются: они временные и восстанавливаются sweep'ем.

Секреты settings.json (пароли email, токен telegram) в архив не попадают
(T504): файл кладётся в копию вычищенным, источник секретов — .env.
"""
from __future__ import annotations

import fcntl
import hashlib
import io
import json
import os
import tarfile
import tempfile
import threading
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import audit, config, data_layout, store

# Ключи настроек с секретными значениями (маскируются при бэкапе).
# api_key — ключи llm.* в настройках (assistant-014, аудит 12.11:
# оставались в бэкапе), token — универсальный секретный ключ
SECRET_KEYS = frozenset(("imap_pass", "smtp_pass", "bot_token", "password",
                         "api_key", "token"))

# Транзиентные sidecar-файлы SQLite (WAL/SHM/journal): живут доли секунды
# при чекпоинте и бессмысленны без основного .db. 19.11 (20:50 МСК) tasks.index.db-shm
# исчез посреди архивации — бэкап упал уже после записи tar и оставил
# осиротевший архив на ~920 МБ без манифеста на 6 ч (до следующего prune).
_SQLITE_SIDECAR_SUFFIXES = (".db-shm", ".db-wal", ".db-journal",
                            ".sqlite-shm", ".sqlite-wal", ".sqlite-journal",
                            ".sqlite3-shm", ".sqlite3-wal", ".sqlite3-journal")


def _skip_sqlite_sidecars(ti: tarfile.TarInfo):
    """Фильтр tar: не класть в архив транзиентные sidecar-файлы SQLite."""
    if ti.isfile() and ti.name.endswith(_SQLITE_SIDECAR_SUFFIXES):
        return None
    return ti


def _compose_filters(*filters):
    """Композиция tar-фильтров: первый вернувший None выигрывает."""
    def combined(ti):
        for f in filters:
            ti2 = f(ti)
            if ti2 is None:
                return None
            ti = ti2
        return ti
    return combined


def _mask_secrets(node) -> bool:
    """Рекурсивно вычищает секретные ключи; True — если что-то удалено."""
    changed = False
    if isinstance(node, dict):
        for k in list(node):
            if k in SECRET_KEYS and isinstance(node[k], str) and node[k]:
                node.pop(k)
                changed = True
            elif isinstance(node[k], (dict, list)):
                changed = _mask_secrets(node[k]) or changed
    elif isinstance(node, list):
        for item in node:
            changed = _mask_secrets(item) or changed
    return changed


def _sanitized_settings() -> bytes | None:
    """Содержимое settings.json для бэкапа без секретов (T504); None — файл
    отсутствует/битый/секретов не содержит (архивируем как есть)."""
    pth = config.SETTINGS_JSON
    if not pth.exists():
        return None
    try:
        data = json.loads(pth.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError, ValueError):
        return None
    if not _mask_secrets(data):
        return None
    return json.dumps(data, ensure_ascii=False, indent=2).encode("utf-8")

_LOCK = threading.RLock()


@contextmanager
def _cross_process_lock():
    """Межпроцессный лок записи бэкапов (T619): threading.Lock защищает от
    потоков одного процесса, но 08.11 два архива писались ОДНОВРЕМЕННО
    разными процессами (зомби-серверы/перезапуск) — flock на файле
    state/backups/.lock защищает и между процессами."""
    lock_path = backups_dir() / ".lock"
    with open(lock_path, "a+") as f:
        fcntl.flock(f.fileno(), fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f.fileno(), fcntl.LOCK_UN)


def _include() -> list[Path]:
    return [config.TASKS, config.SKILLS, config.KNOWLEDGE, config.CONTEXT,
            config.INBOX, config.META, config.STATE / "models",
            config.STATE / "logs/audit", config.STATE / "indexes/graph",
            config.STATE / "logs/chief-of-staff-backfill.log", config.STATE / "logs/duty-refine.log",
            config.STATE / "indexes/documents",
            *(config.STATE / "databases" / name for name in
              ("assistant", "confluence", "duty", "jira-oms"))]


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


def _sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _manifest_path(archive: Path) -> Path:
    return archive.with_name(archive.name + ".sha256")


def _write_manifest(archive: Path) -> None:
    digest = _sha256(archive)
    atomic = getattr(store, "atomic_write_text", None)
    body = f"{digest}  {archive.name}\n"
    if atomic is not None:
        atomic(_manifest_path(archive), body, fsync=False)
    else:
        _manifest_path(archive).write_text(body, encoding="utf-8")


def verify_backup(name: str) -> dict:
    """Целостность копии: sha256 файла сверяется с манифестом .sha256.
    ok=False — копия битая/подменённая или манифест отсутствует."""
    safe = Path(name).name
    archive = backups_dir() / safe
    mp = _manifest_path(archive)
    if not archive.is_file():
        return {"file": safe, "ok": False, "reason": "файл отсутствует"}
    if not mp.is_file():
        return {"file": safe, "ok": False, "reason": "манифест .sha256 отсутствует"}
    try:
        expected = mp.read_text(encoding="utf-8").split()[0]
    except (OSError, IndexError):
        return {"file": safe, "ok": False, "reason": "битый манифест"}
    actual = _sha256(archive)
    ok = actual == expected
    return {"file": safe, "ok": ok, "sha256": actual,
            **({} if ok else {"expected": expected})}


def drill(name: str) -> dict:
    """Тренировка восстановления (T514, 02.5): копия проверяется по sha256 и
    распаковывается ВО ВРЕМЕННЫЙ каталог (боевые файлы не трогаются).
    Проверяем: задачи (.md) читаются, frontmatter-заголовок на месте,
    settings.json — валидный JSON. Поднимает наверх любую поломку."""
    v = verify_backup(name)
    if not v.get("ok"):
        raise ValueError(f"копия не прошла проверку целостности: {v}")
    safe = Path(name).name
    archive = backups_dir() / safe
    stats = {"tasks": 0, "skills": 0, "knowledge": 0, "settings_json": False}
    with tempfile.TemporaryDirectory(prefix="assistant-drill-") as td, \
            tarfile.open(archive, "r:gz") as tar:
        for member in tar.getmembers():
            if not member.isfile():
                continue
            name_path = Path(member.name)
            parts = name_path.parts
            # filter="data" — только с Python 3.12; здесь свой набор: путь
            # из архива ВРЕЗАЕТСЯ в temp-каталог, боевые файлы не затрагиваются
            target = (Path(td) / member.name).resolve()
            if not str(target).startswith(str(Path(td).resolve())):
                raise ValueError(f"path traversal в копии: {member.name}")
            tar.extract(member, path=td)
            dest = Path(td) / member.name
            if len(parts) >= 2 and parts[0] == "state":
                if parts[1] == "tasks" and name_path.suffix == ".md":
                    text = dest.read_text(encoding="utf-8", errors="replace")
                    if not text.startswith("---"):
                        raise ValueError(f"задача без frontmatter: {member.name}")
                    stats["tasks"] += 1
                elif parts[1] == "skills" and name_path.name == "skill.md":
                    stats["skills"] += 1
                    dest.read_text(encoding="utf-8", errors="replace")
                elif parts[1] == "knowledge":
                    stats["knowledge"] += 1
                    dest.read_bytes()
                elif name_path.name == "settings.json":
                    json.loads(dest.read_text(encoding="utf-8"))
                    stats["settings_json"] = True
    return {"file": safe, **v, "restored_to": "temp", **stats}


def create_backup(label: str = "manual") -> dict:
    with _cross_process_lock(), _LOCK:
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
        # Уборка при сбое (T1273): упавший посреди архивации бэкап оставлял
        # осиротевший tar.gz без манифеста (922 МБ 19.11) на часы — до
        # следующего prune. Частичный архив удаляем сразу.
        try:
            with tarfile.open(path, "w:gz", compresslevel=6) as tar:
                # errorlevel=0: файл, исчезнувший посреди архивации (ротация
                # логов, правка задач), даёт предупреждение, а не сносит весь
                # бэкап (гонка тиков 04.11 21:42 — FileNotFoundError на полпути).
                tar.errorlevel = 0
                # settings.json кладём вычищенным от секретов (T504): member
                # с этим именем пропускается в tar.add и добавляется отдельно.
                sanitized = _sanitized_settings()
                for folder in _include():
                    if not folder.exists():
                        continue
                    try:
                        arcname = folder.relative_to(archive_root)
                    except ValueError:
                        arcname = folder.relative_to(config.ROOT)
                    skip = None
                    if sanitized is not None \
                            and config.SETTINGS_JSON.parent == folder:
                        skip = str(arcname / config.SETTINGS_JSON.name)
                        tar.add(folder, arcname=arcname,
                                filter=_compose_filters(
                                    lambda ti, _skip=skip:
                                    None if ti.name == _skip else ti,
                                    _skip_sqlite_sidecars))
                        info = tarfile.TarInfo(name=skip)
                        info.size = len(sanitized)
                        info.mode = 0o600
                        tar.addfile(info, io.BytesIO(sanitized))
                    else:
                        tar.add(folder, arcname=arcname,
                                filter=_skip_sqlite_sidecars)
                # T504: settings.json лежит в корне state/ (не во включённых
                # папках) — без этого бэкап терял все настройки. В копию идёт
                # ВЫЧИЩЕННАЯ версия: пароли email/telegram в архив не попадают,
                # источник секретов — .env (восстановленный файл подхватит env).
                if config.SETTINGS_JSON.exists() and not any(
                        config.SETTINGS_JSON.is_relative_to(f)
                        for f in _include() if f.exists()):
                    try:
                        sname = config.SETTINGS_JSON.relative_to(archive_root)
                    except ValueError:
                        sname = config.SETTINGS_JSON.relative_to(config.ROOT)
                    body = sanitized
                    if body is None:  # секретов нет — копируем файл как есть
                        body = config.SETTINGS_JSON.read_bytes()
                    info = tarfile.TarInfo(name=str(sname))
                    info.size = len(body)
                    info.mode = 0o600
                    tar.addfile(info, io.BytesIO(body))
            _write_manifest(path)
            _reject_empty_archive(path, name)
        except BaseException:
            path.unlink(missing_ok=True)
            raise
        for p in (path, root):
            try:
                os.chmod(p, 0o700 if p.is_dir() else 0o600)
            except OSError:
                pass
        prune()
        audit.record("backup.create", actor="system", resource=name)
        return {"file": name, "path": str(path), "size": path.stat().st_size}


def _reject_empty_archive(path: Path, name: str) -> None:
    """Size-guard (T619): «пустой» архив — 61-байтовый tar.gz без содержимого
    (процесс без состояния/гонка писателей — 08.11 70 шт за 37 мин). Guard по
    существованию папок не ловит все случаи (папки есть, tar всё равно
    пустой), поэтому проверяем результат: пустым считается архив меньше
    BACKUP_MIN_BYTES ИЛИ без членов tar. Битую копию в хранилище не кладём —
    удаляем и падаем с внятной причиной."""
    size = path.stat().st_size
    with tarfile.open(path, "r:gz") as chk:
        members = len(chk.getmembers())
    if size < max(1, config.BACKUP_MIN_BYTES) or members == 0:
        _manifest_path(path).unlink(missing_ok=True)
        path.unlink(missing_ok=True)
        raise RuntimeError(
            "backup: архив %s пустой (%d байт, %d членов tar) — состояние "
            "не заархивировалось, копия удалена" % (name, size, members))


def prune() -> int:
    """Ярусное хранение (T514, 02.5): краткосрочный ярус — последние
    BACKUP_KEEP копий (частые, ~6 ч); долгосрочный — по одной (самой свежей)
    копии за каждый из последних BACKUP_KEEP_DAILY дней. Остальное удаляется:
    история восстановления расширяется до ~2 недель, хранилище растёт слабо."""
    files = sorted(backups_dir().glob("assistant-state-*.tar.gz"), reverse=True)
    # Незавершённые копии (T687): валидная копия всегда имеет манифест .sha256
    # (пишется сразу после tar). Архив без манифеста — процесс бэкапа убит на
    # полпути (рестарт 11.11 19:50 оставил усечённый 24 МБ tar.gz): удаляем,
    # иначе битая копия занимает ярусы и может быть «восстановлена».
    for orphan in [p for p in files if not _manifest_path(p).is_file()]:
        try:
            orphan.unlink()
        except OSError:
            pass
    files = [p for p in files if _manifest_path(p).is_file()]
    keep = {p.name for p in files[:max(1, config.BACKUP_KEEP)]}
    daily = max(0, config.BACKUP_KEEP_DAILY)
    if daily:
        seen_days: set[str] = set()
        oldest = (datetime.now(timezone.utc) - timedelta(days=daily)).date()
        for p in files:
            day = p.name.removeprefix("assistant-state-")[:8]
            try:
                if datetime.strptime(day, "%Y%m%d").date() < oldest:
                    continue
            except ValueError:
                continue
            if day not in seen_days:
                seen_days.add(day)
                keep.add(p.name)
    # Потолок суммарного размера (T619): 08.11 каталог вырос до 4,6 ГБ/87
    # архивов. Сверх ярусов KEEP/KEEP_DAILY удаляем самые старые копии, пока
    # суммарный объём не уложится в BACKUP_MAX_TOTAL_GB (самая свежая копия
    # сохраняется всегда).
    drop: set[str] = set()
    cap_bytes = max(0.0, config.BACKUP_MAX_TOTAL_GB) * (1 << 30)
    if cap_bytes > 0 and len(files) > 1:
        total = sum((p.stat().st_size for p in files if p.exists()), 0)
        for p in reversed(files):
            if total <= cap_bytes:
                break
            if p is files[0]:
                continue
            try:
                total -= p.stat().st_size
            except OSError:
                continue
            drop.add(p.name)
    removed = 0
    for p in files:
        if p.name in keep and p.name not in drop:
            continue
        _manifest_path(p).unlink(missing_ok=True)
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
    # Целостность (T514): копия с манифестом, не совпавшим с содержимым,
    # восстанавливать нельзя — вернём систему в состояние битого архива.
    v = verify_backup(safe)
    if not v.get("ok"):
        raise ValueError(f"копия повреждена ({v.get('reason')}): {safe}")
    safety = create_backup("before-restore")
    extract_root = config.STATE.parent
    with _LOCK, tarfile.open(p, "r:gz") as tar:
        for member in tar.getmembers():
            # защита от path traversal
            dest = (extract_root / member.name).resolve()
            if extract_root not in dest.parents and dest != extract_root:
                continue
            if not member.isfile() or not dest.is_relative_to(config.STATE):
                continue
            # Старые архивы содержат БД в meta/ и skills/. Сначала точные
            # имена, затем перенос каталога с остальными файлами индекса.
            rel = dest.relative_to(config.STATE)
            for old, new in data_layout.FILES.items():
                if rel.is_relative_to(old):
                    dest = config.STATE / new / rel.relative_to(old)
                    member.name = str(dest.relative_to(extract_root))
                    break
            if dest != config.SETTINGS_JSON and not any(
                    dest.resolve().is_relative_to(folder) for folder in _include()):
                continue
            tar.extract(member, path=extract_root)
    audit.record("backup.restore", actor="owner", resource=safe,
                 result="restored", safety_backup=safety["file"])
    return {"restored": safe, "safety_backup": safety["file"]}
