from contextlib import closing
import os
import sqlite3
import subprocess
import sys
from pathlib import Path

import pytest

from server import data_layout as layout


def test_consolidate_preserves_indexes_outputs_and_old_entrypoints(tmp_path):
    state = tmp_path / "state"
    (state / "meta").mkdir(parents=True)
    (tmp_path / "graphify-out").mkdir()
    (tmp_path / "graphify-out" / "graph.json").write_text("generated")
    (tmp_path / "attention-smoke-state").mkdir()
    (tmp_path / "output").mkdir()
    (tmp_path / "output" / "report.txt").write_text("report")
    (tmp_path / "scripts").mkdir()
    (tmp_path / "scripts" / "docindex.db").touch()
    (state / "meta" / "learning.json").write_text("weights")
    db = state / "meta" / "tasks.index.db"
    with closing(sqlite3.connect(db)) as live:
        live.execute("PRAGMA journal_mode=WAL")
        live.execute("CREATE TABLE tasks(title TEXT)")
        live.execute("INSERT INTO tasks VALUES ('live')")
        live.commit()
        before = db.stat().st_ino
        assert layout.migrate(tmp_path)
        assert not (tmp_path / "graphify-out").is_symlink()
        assert not (state / "indexes").exists()
        with pytest.raises(RuntimeError):
            layout.migrate(tmp_path, apply=True)
    assert layout.migrate(tmp_path, apply=True)
    assert not layout.migrate(tmp_path, apply=True)
    moved = state / "databases/assistant/tasks.index.db"
    assert moved.stat().st_ino == before
    assert not db.exists()
    with closing(sqlite3.connect(moved)) as another:
        assert another.execute("SELECT * FROM tasks").fetchall() == [("live",)]
        assert another.execute("PRAGMA quick_check").fetchone()[0] == "ok"
    assert (state / "models/learning.json").read_text() == "weights"
    assert (state / "indexes/graphify/graph.json").read_text() == "generated"
    assert (state / "archive/smoke/attention").is_dir()
    assert (state / "archive/empty/scripts/docindex.db").is_file()
    assert (tmp_path / "output/report.txt").read_text() == "report"
    assert not os.path.isabs(os.readlink(tmp_path / "graphify-out"))
    (tmp_path / "graphify-out/next").write_text("fresh")
    assert (state / "indexes/graphify/next").read_text() == "fresh"


def test_conflict_aborts_before_first_move_and_symlink_escape_is_rejected(tmp_path):
    state = tmp_path / "state"
    (state / "output").mkdir(parents=True)
    (tmp_path / "output").mkdir()
    (tmp_path / "graphify-out").mkdir()
    with pytest.raises(FileExistsError):
        layout.migrate(tmp_path, apply=True)
    assert not (tmp_path / "graphify-out").is_symlink()
    (state / "indexes").symlink_to(tmp_path)
    with pytest.raises(ValueError):
        layout.migrate(tmp_path, apply=True)
    assert not (tmp_path / "documents").exists()


def test_nonempty_stray_sqlite_never_archived(tmp_path):
    (tmp_path / "state").mkdir()
    db = tmp_path / "state/tasks.index.db"
    db.write_bytes(b"unknown")
    with pytest.raises(ValueError):
        layout.migrate(tmp_path, apply=True)
    assert db.read_bytes() == b"unknown"


def test_rollback_on_failure(tmp_path, monkeypatch):
    (tmp_path / "state").mkdir()
    (tmp_path / "graphify-out").mkdir()
    original = Path.symlink_to

    def fail(link, target, *args, **kwargs):
        if link.name == "graphify-out":
            raise OSError
        original(link, target, *args, **kwargs)
    monkeypatch.setattr(Path, "symlink_to", fail)
    with pytest.raises(OSError):
        layout.migrate(tmp_path, apply=True)
    assert not (tmp_path / "graphify-out").is_symlink()
    assert (tmp_path / "graphify-out").is_dir()


def test_docindex_respects_separate_state_root(tmp_path):
    script = Path(__file__).resolve().parents[1] / "scripts/docindex.py"
    root = tmp_path / "test data"
    env = dict(os.environ, ASSISTANT_STATE_DIR=str(root))
    subprocess.run([sys.executable, str(script), "stats"], cwd=tmp_path, env=env, check=True)
    assert (root / "databases/confluence/docindex.db").is_file()
    assert not (tmp_path / "state").exists()


def legacy_tree(state):
    for link, target in layout.LEGACY_LINKS.items():
        p = state / link
        p.parent.mkdir(parents=True, exist_ok=True)
        p.symlink_to(os.path.relpath(state / target, p.parent))
    for name in (*layout.DATABASES, "meta/learning.json", "meta/learning-events.jsonl",
                 "meta/model-registry.json", "runtime/speech-models/voice.onnx",
                 "skills/chief-of-staff/backfill/run.log", "skills/дежурство-oms-duty/.refine.log",
                 "runtime/server.log", "runtime/server.pid", "runtime/archive/old.log",
                 "runtime/loops.jsonl", "meta/traces.jsonl", "graph/edges.json",
                 "knowledge/docindex/_ingest-offsets.json", "knowledge/docindex/_ingest.err"):
        path = state / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(name)


def test_upgrade_removes_all_views_without_mixing_logs_and_runtime(tmp_path):
    state = tmp_path / "state"
    legacy_tree(state)
    with pytest.raises(ValueError):
        layout.ensure_directories(state)
    assert layout.plan(tmp_path)
    assert (state / "logs").is_symlink()
    layout.migrate(tmp_path, apply=True)
    layout.ensure_directories(state)
    assert not layout.plan(tmp_path)
    for old, dest in {**layout.DATABASES, "runtime/server.log": "logs/server.log",
                      "skills/chief-of-staff/backfill/run.log": "logs/chief-of-staff-backfill.log",
                      "skills/дежурство-oms-duty/.refine.log": "logs/duty-refine.log",
                      "runtime/loops.jsonl": "logs/loops.jsonl",
                      "meta/traces.jsonl": "logs/audit/traces.jsonl",
                      "runtime/archive/old.log": "logs/archive/old.log",
                      "runtime/speech-models/voice.onnx": "models/speech/voice.onnx",
                      "meta/learning.json": "models/learning.json",
                      "graph/edges.json": "indexes/graph/edges.json",
                      "knowledge/docindex/_ingest.err": "logs/docindex/_ingest.err",
                      "knowledge/docindex/_ingest-offsets.json": "indexes/documents/_ingest-offsets.json"}.items():
        assert (state / dest).read_text() == old
        assert not (state / old).exists()
    assert (state / "runtime/server.pid").is_file()
    assert not (state / "logs/server.pid").exists()
    assert not any(p.is_symlink() for p in state.rglob("*"))


def test_migration_rolls_back_links_and_databases(tmp_path, monkeypatch):
    state = tmp_path / "state"
    legacy_tree(state)
    def fail(_state):
        raise OSError("storage failure")
    monkeypatch.setattr(layout, "ensure_directories", fail)
    with pytest.raises(OSError, match="storage failure"):
        layout.migrate(tmp_path, apply=True)
    for link, target in layout.LEGACY_LINKS.items():
        assert (state / link).resolve() == state / target
    for src in layout.DATABASES:
        assert (state / src).read_text() == src


def test_conflicting_database_fails_before_removing_aliases(tmp_path):
    state = tmp_path / "state"
    legacy_tree(state)
    target = state / "databases/confluence/docindex.db"
    target.parent.mkdir()
    target.write_text("other")
    with pytest.raises(FileExistsError):
        layout.migrate(tmp_path, apply=True)
    assert target.read_text() == "other"
    assert (state / "databases/assistant").is_symlink()


def test_new_install_and_restart_create_real_directories(tmp_path):
    for _ in range(2):
        layout.ensure_directories(tmp_path)
    assert all((tmp_path / d).is_dir() for d in layout.DIRECTORIES)
    assert not any(p.is_symlink() for p in tmp_path.rglob("*"))
    assert not (tmp_path / "knowledge/docindex").exists()
