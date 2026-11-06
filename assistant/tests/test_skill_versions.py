"""Тесты версионирования навыков (T384, фаза 1): снапшоты с индексом,
публикация версии, фиксация версии в экземпляре, откат."""
import pytest
from server import config, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS):
        d.mkdir(parents=True)


def test_version_skill_appends_monotonic_index(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("тест-версий", context="шаг 1")
    store.update_skill("тест-версий", text="шаг 2")
    store.update_skill("тест-версий", text="шаг 3")
    store.update_skill("тест-версий", text="шаг 4")
    # снапшот пишется ПЕРЕД правкой: 3 правки = 3 версии
    items = store.skill_versions("тест-версий")
    assert items is not None
    assert [i["v"] for i in items] == [1, 2, 3]
    assert all(i["file"].startswith("v") and i["file"].endswith("-skill.md")
               for i in items)
    for i in items:
        assert (config.SKILLS / "тест-версий" / "versions" / i["file"]).exists()


def test_legacy_snapshots_migrate_to_index(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    d = store.ensure_skill("легаси", context="тело")
    vd = config.SKILLS / "легаси" / "versions"
    vd.mkdir(parents=True, exist_ok=True)
    (vd / "20260101T000000-skill.md").write_text("старый снапшот",
                                                 encoding="utf-8")
    store.update_skill("легаси", text="новое тело")
    items = store.skill_versions("легаси")
    assert [i["v"] for i in items] == [1, 2]
    assert items[0]["file"].endswith("20260101T000000-skill.md")
    snap = store.read_skill_version("легаси", 1)
    assert snap and snap["text"] == "старый снапшот"


def test_publish_fixes_version_and_run_stamps_it(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("публ", context="версия для публикации")
    sk = store.publish_skill_version("публ", comment="первая публикация")
    assert sk["published_version"] == 1
    assert sk["version_count"] == 1
    store.update_skill("публ", text="изменённый шаблон")
    sk = store.publish_skill_version("публ", comment="вторая")
    assert sk["published_version"] == 3  # снапшот перед правкой + публикация
    t = store.run_skill("публ")
    assert t is not None
    fresh = store.read_task(t["id"])
    assert fresh["skill_version"] == sk["published_version"]
    assert fresh["skill_sha256"]


def test_publish_does_not_change_draft_edits_after(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("черновик", context="draft body")
    sk = store.publish_skill_version("черновик")
    assert sk["published_version"] == 1
    sk2 = store.update_skill("черновик", text="новый черновик")
    assert sk2["published_version"] == 1
    assert sk2["version_count"] == 2


def test_rollback_restores_content_and_snapshots_current(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("откат", context="исходное тело")
    store.update_skill("откат", text="вторая правка")
    items = store.skill_versions("откат")
    first = items[0]
    snap1 = store.read_skill_version("откат", first["v"])
    assert "исходное тело" in snap1["text"]
    sk = store.rollback_skill_version("откат", first["v"])
    fresh = store.read_skill("откат")
    assert "исходное тело" in fresh["text"]
    last = store.skill_versions("откат")[-1]
    assert last["comment"].startswith("auto: перед откатом")
    with pytest.raises(ValueError):
        store.rollback_skill_version("откат", 999)


def test_read_skill_version_returns_snapshot_text(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("чтение", context="тело A")
    store.update_skill("чтение", text="тело B")
    snap = store.read_skill_version("чтение", 1)
    assert snap["version"] == 1
    assert "тело A" in snap["text"]
    assert store.read_skill_version("чтение", 42) is None
    assert store.skill_versions("нет-такого") is None
