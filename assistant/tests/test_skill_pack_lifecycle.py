"""Тесты экспорта/импорта и жизненного цикла навыков (§7, T409)."""
import copy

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


def test_export_pack_contains_files_and_sha256(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("экспортный", context="тело шаблона")
    (config.SKILLS / "экспортный" / "scripts" / "run.sh").write_text(
        "echo hi", encoding="utf-8")
    pack = store.export_skill("экспортный")
    assert pack is not None
    assert pack["format"] == "assistant-skill-pack"
    assert pack["manifest"]["name"] == "экспортный"
    assert "skill.md" in pack["files"]
    assert "scripts/run.sh" in pack["files"]
    import hashlib
    for rel, content in pack["files"].items():
        assert pack["sha256"][rel] == hashlib.sha256(
            content.encode("utf-8")).hexdigest()


def test_import_roundtrip_restores_catalog(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("круговорот", context="тело")
    store.update_skill("круговорот", text="обновлённое тело")
    pack = store.export_skill("круговорот")

    # импорт под другим именем (manifest правим как клиент при копировании)
    pack2 = copy.deepcopy(pack)
    pack2["manifest"]["name"] = "круговорот-2"
    sk = store.import_skill(pack2)
    assert sk["name"] == "круговорот-2"
    assert sk["text"] == "обновлённое тело"
    assert (config.SKILLS / "круговорот-2" / "skill.md").exists()
    # исходный навык не тронут
    assert (config.SKILLS / "круговорот" / "skill.md").exists()


def test_import_rejects_corrupted_pack(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("целый", context="тело")
    pack = store.export_skill("целый")
    bad = copy.deepcopy(pack)
    bad["files"]["skill.md"] = bad["files"]["skill.md"] + "\nвставка"
    with pytest.raises(ValueError, match="sha256"):
        store.import_skill(bad)
    # битый пакет не создаёт каталог
    assert not (config.SKILLS / "целый2").exists()


def test_import_rejects_unsafe_paths_and_duplicate(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("дубль", context="тело")
    pack = store.export_skill("дубль")
    # повторный импорт без replace — ошибка
    with pytest.raises(ValueError, match="уже существует"):
        store.import_skill(copy.deepcopy(pack))
    # с replace=True — перезапись
    sk = store.import_skill(copy.deepcopy(pack), replace=True)
    assert sk["name"] == "дубль"
    # небезопасный путь в файлах
    evil = copy.deepcopy(pack)
    evil["files"]["../escape.txt"] = "x"
    evil["sha256"]["../escape.txt"] = (
        __import__("hashlib").sha256(b"x").hexdigest())
    with pytest.raises(ValueError, match="небезопасн"):
        store.import_skill(evil)


def test_lifecycle_default_and_transitions(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("цикл", context="тело")
    # новый навык — draft
    assert store.read_skill("цикл")["lifecycle"] == "draft"
    # публикация переводит в published
    store.publish_skill_version("цикл")
    assert store.read_skill("цикл")["lifecycle"] == "published"
    # ручные переходы
    sk = store.update_skill("цикл", lifecycle="deprecated")
    assert sk["lifecycle"] == "deprecated"
    sk = store.update_skill("цикл", lifecycle="archived")
    assert sk["lifecycle"] == "archived"
    # недопустимый статус — ошибка
    with pytest.raises(ValueError, match="lifecycle"):
        store.update_skill("цикл", lifecycle="deleted")
