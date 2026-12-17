"""Inventory of persistent data. Never move an open SQLite database."""
from __future__ import annotations

import os
import subprocess
from pathlib import Path

# Only these exact relative links may be removed during the offline upgrade.
LEGACY_LINKS = {
    "indexes/documents": "knowledge/docindex",
    "indexes/tasks": "meta",
    "indexes/graph": "graph",
    "databases/assistant": "meta",
    "databases/experiments": "indexes/research",
    "models/speech": "runtime/speech-models",
    "models/learning.json": "meta/learning.json",
    "models/learning-events.jsonl": "meta/learning-events.jsonl",
    "models/model-registry.json": "meta/model-registry.json",
    "logs": "runtime",
}
# Generated output outside the data root. Keep directory entry points for old tools.
OUTPUT = {
    "graphify-out": "indexes/graphify",
    "output": "output",
    ".playwright-mcp": "output/playwright-mcp",
}
ARCHIVE = {
    "state/exp-t521": "archive/legacy/exp-t521",
    "state/opencode-headless": "archive/legacy/opencode-headless",
    "attention-smoke-state": "archive/smoke/attention",
    "commitments-smoke-state": "archive/smoke/commitments",
    "assistant/state": "archive/nested-state",
    "screenagent/.install.log": "archive/legacy/screenagent-install.log",
    **{name: "archive/legacy/" + name for name in (
        "-o", "2026-12-13-T3685-bridgecmd.json", "intent.json", "o.json", "plan.json",
        "release-t1512.json", "t3938-release.json", "uk.m3u8", "board-1038.png",
        "card-t1038.png", "group1035-view.png", "hdr_hi.png", "narrow-full.png",
        "row_hi.png", "t328-logging.png")},
}
EMPTY = ("scripts/docindex.db", "state/tasks.index.db", "state/meta/docindex.db")


DATABASES = {
    **{"meta/" + name: "databases/assistant/" + name for name in (
        "cache.db", "board-v1.db", "board-v2.db", "chief-of-staff.sqlite3", "tasks.index.db")},
    "knowledge/docindex/docindex.db": "databases/confluence/docindex.db",
    "skills/дежурство-oms-duty/qa-fts.db": "databases/duty/qa-fts.db",
    "skills/jira-oms-знания/scripts/data/registry.db": "databases/jira-oms/registry.db",
    "indexes/research/experiments.sqlite3": "databases/experiments/experiments.sqlite3",
}
SIDECARS = ("-wal", "-shm", "-journal")
AUDIT_FILES = ("actions-audit.jsonl", "bridge-audit.jsonl", "llm-metrics.jsonl",
               "orchestrator-events.jsonl", "router-shadow.jsonl", "traces.jsonl")
FILES = {
    **DATABASES,
    **{"meta/" + name: "logs/audit/" + name for name in AUDIT_FILES},
    **{"meta/" + name: "models/" + name for name in (
        "learning.json", "learning-events.jsonl", "model-registry.json")},
    "skills/chief-of-staff/backfill/run.log": "logs/chief-of-staff-backfill.log",
    "skills/дежурство-oms-duty/.refine.log": "logs/duty-refine.log",
    "runtime/speech-models": "models/speech",
    "runtime/archive": "logs/archive",
    "graph": "indexes/graph",
    "knowledge/docindex": "indexes/documents",
}
DIRECTORIES = ("logs/audit", "logs/docindex", "models/speech", "models/research",
               "indexes/documents", "indexes/graph",
               *sorted({str(Path(d).parent) for d in DATABASES.values()}))


def _check(root: Path, path: Path, removed=()):
    """Reject even internal symlinks in parents. Never follow a retired alias."""
    parent = root
    for part in path.relative_to(root).parts:
        parent /= part
        if parent in removed:
            return
        if parent.is_symlink():
            raise ValueError(f"Неожиданная ссылка {parent}")


def ensure_directories(state: Path):
    """Startup never migrates a live database or silently starts a second one."""
    for name in (*LEGACY_LINKS, *FILES, *DIRECTORIES):
        _check(state, state / name)
    for name in FILES:
        if (state / name).exists() and not name.endswith(".log"):
            raise RuntimeError(f"Остановите службы и выполните scripts/data-layout.py --apply ({name})")
    for name in DIRECTORIES:
        (state / name).mkdir(parents=True, exist_ok=True)


def _state_moves(state: Path):
    # Extract the database and logs before renaming the remaining corpus directory.
    for name, target in FILES.items():
        if name == "knowledge/docindex":
            for path in sorted((state / name).glob("[!.]*")):
                if path.suffix in (".log", ".out", ".err"):
                    yield path, state / "logs/docindex" / path.name
        src, dst = state / name, state / target
        yield src, dst
        if name in DATABASES:
            for suffix in SIDECARS:
                side = src.with_name(src.name + suffix)
                if side.exists() and not src.is_file():
                    raise ValueError(f"Нет основной базы для {side}")
                yield side, dst.with_name(dst.name + suffix)
    for folder in (state / "runtime", state):
        for path in sorted(folder.glob("[!.]*")):
            if path.suffix == ".log" or (folder != state and (
                    path.name == "loops.jsonl" or path.suffix in (".err", ".out"))):
                yield path, state / "logs" / path.name


def plan(root: Path):
    state = root / "state"
    actions = []
    removed = set()
    for name, value in LEGACY_LINKS.items():
        link, target = state / name, state / value
        _check(state, link.parent)
        _check(state, target)
        if link.is_symlink():
            if os.readlink(link) != os.path.relpath(target, link.parent):
                raise FileExistsError(f"Ссылка указывает в другое место {link}")
            actions.append(("unlink", link, target))
            removed.add(link)
    for name in DIRECTORIES:
        _check(state, state / name, removed)
    occupied = set()

    def move(src, dst):
        _check(state, dst, removed)
        if not src.exists():
            return
        if dst in occupied or (not any(p == dst or p in dst.parents for p in removed)
                               and dst.exists()):
            raise FileExistsError(f"Два источника данных {src} и {dst}")
        if src.stat().st_dev != (state if state.exists() else root).stat().st_dev:
            raise ValueError(f"Перенос между дисками требует отдельной копии {src}")
        occupied.add(dst)
        actions.append(("move", src, dst))

    for name in (*FILES, "runtime"):
        _check(state, state / name)
    for src, dst in _state_moves(state):
        _check(state, src)
        move(src, dst)
    if (root / "output").is_dir() and not (root / "output").is_symlink() and (
            root / "output" / "playwright-mcp").exists():
        raise FileExistsError("Отдельно проверьте output/playwright-mcp")
    for name, dest in {**OUTPUT, **ARCHIVE, **{s: "archive/empty/" + s for s in EMPTY}}.items():
        src, dst = root / name, state / dest
        _check(state, dst)
        _check(root, src.parent)
        if src.is_symlink():
            if name not in OUTPUT or os.readlink(src) != os.path.relpath(dst, src.parent):
                raise FileExistsError(f"Неожиданная ссылка {src}")
            if not dst.is_dir():
                raise FileNotFoundError(dst)
            continue
        if name in EMPTY and src.exists() and (not src.is_file() or src.stat().st_size):
            raise ValueError(f"Непустую базу нужно проверить отдельно {src}")
        move(src, dst)
        if name in OUTPUT:
            actions.append(("link", src, dst))
    return actions


def _check_closed(paths):
    if not paths:
        return
    result = subprocess.run(["lsof", "-nP", "-t", "--", *paths],
                            capture_output=True, text=True, timeout=30)
    if result.stdout or result.stderr or result.returncode != 1:
        raise RuntimeError("Проверьте открытые базы и остановите службы перед переносом. "
                           + (result.stdout or result.stderr).strip())


def migrate(root: Path, *, apply=False):
    """Preflight all paths. Roll back renames, created directories and links in reverse order."""
    actions = plan(root)
    if not apply:
        return actions
    state = root / "state"
    databases = [src for op, src, _ in actions if op == "move" and
                 src.suffix in (".db", ".sqlite3") and src.stat().st_size]
    legacy = state / "opencode-headless/opencode/opencode.db"
    _check(state, legacy)
    if legacy.is_file():
        databases.append(legacy)
    _check_closed(databases)
    done = []

    def mkdir(path):
        if not path.exists():
            mkdir(path.parent)
            path.mkdir()
            done.append(("mkdir", path, None))

    try:
        for op, src, dst in actions:
            if op == "unlink":
                if os.readlink(src) != os.path.relpath(dst, src.parent):
                    raise FileExistsError(src)
                src.unlink()
            elif op == "move":
                mkdir(dst.parent)
                if os.path.lexists(dst):
                    raise FileExistsError(dst)
                src.rename(dst)
            else:
                mkdir(dst)
                src.symlink_to(os.path.relpath(dst, src.parent))
            done.append((op, src, dst))
        for name in DIRECTORIES:
            mkdir(state / name)
        ensure_directories(state)
    except BaseException:
        for op, src, dst in reversed(done):
            if op == "mkdir":
                src.rmdir()
            elif op == "link":
                src.unlink()
            elif op == "move":
                dst.rename(src)
            else:
                src.symlink_to(os.path.relpath(dst, src.parent))
        raise
    return actions
