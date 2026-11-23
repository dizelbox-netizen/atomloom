"""T518 (этап 06.5): Experience ≠ Knowledge — типы записей опыта."""
import pytest

from server import store


@pytest.fixture()
def skill_root(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "RUNTIME", "KNOWLEDGE", "CONTEXT",
                 "INBOX", "SKILLS"):
        monkeypatch.setattr(store.config, attr, tmp_path / attr.lower())
        (tmp_path / attr.lower()).mkdir(parents=True, exist_ok=True)
    return tmp_path


def test_append_experience_kinds_and_parse(skill_root):
    store.append_experience("s1", "t1", "задача решена")
    store.append_experience("s1", "t2", "похоже кэш виноват", kind="observation")
    store.append_experience("s1", "t3", "делать так", kind="validated")
    store.append_experience("s1", "t4", "так не работает", kind="rejected")
    with pytest.raises(ValueError):
        store.append_experience("s1", "t5", "x", kind="выдумка")
    raw = (store._skill_dir("s1") / "experience.md").read_text("utf-8")
    entries = store.parse_experience_entries(raw)
    kinds = [e["kind"] for e in entries]
    assert kinds == ["fact", "observation", "validated", "rejected"]
    assert entries[1]["task_id"] == "t2"
    assert "похоже кэш виноват" in entries[1]["text"]


def test_parse_legacy_format(skill_root):
    entries = store.parse_experience_entries(
        "- 2026-11-06T10:00:00 (t9): старый формат записи\n")
    assert len(entries) == 1
    e = entries[0]
    assert e["task_id"] == "t9" and e["kind"] == "fact"
    assert "старый формат" in e["text"]


def test_distill_skips_non_knowledge_kinds(skill_root):
    store.append_experience("s2", "t1", "Факт 1. Хорошо")
    store.append_experience("s2", "t2", "Факт 2. Тоже", kind="fact")
    store.append_experience("s2", "t3", "Наблюдение без проверки",
                            kind="observation")
    store.append_experience("s2", "t4", "Ошибка, повторять нельзя",
                            kind="rejected")
    store.append_experience("s2", "t5", "Устарело после релиза", kind="stale")
    res = store.distill_experience("s2", min_runs=2)
    assert res.get("distilled")
    skill_md = (store._skill_dir("s2") / "skill.md").read_text("utf-8")
    assert "Факт 1" in skill_md and "Факт 2" in skill_md
    assert "Наблюдение без проверки" not in skill_md
    assert "Ошибка, повторять нельзя" not in skill_md
    assert "Устарело после релиза" not in skill_md
