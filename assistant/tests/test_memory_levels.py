"""T518 (этап 06.4): четыре уровня памяти с изоляцией областей."""
import pytest

from server import memory


@pytest.fixture()
def mem_root(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "RUNTIME", "KNOWLEDGE", "CONTEXT",
                 "INBOX", "SKILLS"):
        monkeypatch.setattr(memory.config, attr, tmp_path / attr.lower())
        (tmp_path / attr.lower()).mkdir(parents=True, exist_ok=True)
    memory.config.RUNTIME.mkdir(parents=True, exist_ok=True)
    return tmp_path


def test_levels_validated():
    with pytest.raises(memory.MemoryError):
        memory.write("oops", scope="x", key="k", text="t")


def test_task_memory_scoped_and_isolated(mem_root):
    memory.write("task", scope="2026-11-06-T518", key="state",
                 text="изучаю context.py")
    memory.write("task", scope="другая-задача", key="state", text="чужое")
    mine = memory.read("task", scope="2026-11-06-T518")
    other = memory.read("task", scope="другая-задача")
    assert any("изучаю context.py" in i["line"] for i in mine)
    assert not any("изучаю context.py" in i["line"] for i in other)


def test_personal_memory_owner_only(mem_root):
    with pytest.raises(memory.MemoryError):
        memory.write("personal", scope="prefs", key="editor",
                     text="предпочитает vim", actor="agent")
    memory.write("personal", scope="prefs", key="editor",
                 text="предпочитает vim", actor="owner")
    # агент не читает personal без разрешения
    assert memory.read("personal", scope="prefs", actor="agent") == []
    owner_view = memory.read("personal", scope="prefs", actor="owner")
    assert owner_view and "vim" in owner_view[0]["body"]


def test_project_memory_scope_isolation(mem_root):
    memory.write("project", scope="oms", key="deploy",
                 text="OMS деплой через release-train", actor="agent")
    memory.write("project", scope="tradertip", key="deploy",
                 text="tradertip другой процесс", actor="agent")
    oms = memory.read("project", scope="oms", actor="agent")
    titles = [i["title"] for i in oms]
    assert any("deploy" in t.lower() for t in titles)
    # чужая область проекта не просачивается: только oms + global
    assert all("tradertip другой процесс" not in (i.get("body") or "")
               for i in oms)


def test_clear_runtime_only_task_skill(mem_root):
    memory.write("task", scope="t1", key="k", text="заметка")
    assert memory.clear_runtime("task", scope="t1") == 1
    assert memory.read("task", scope="t1") == []
    with pytest.raises(memory.MemoryError):
        memory.clear_runtime("project", scope="oms")


# --- assistant-003 (волна 1, 12.11): статусы согласованы во всех путях чтения ---
# rejected/superseded/archived не выдаются как факты ни в одном статусе;
# Видимые записи без первоисточника не становятся подтверждёнными фактами.
@pytest.mark.parametrize("decision,visible", [
    ("validate", True),
    ("reject", False),
    ("supersede", False),
    ("stale", True),
    ("archive", False),
])
def test_project_memory_all_statuses(mem_root, decision, visible):
    from server import knowledge
    e = memory.write("project", scope="oms", key="deploy",
                     text="OMS деплой через release-train", actor="agent")
    if decision != "proposed":
        knowledge.decide(e["id"], decision, by="owner")
    items = memory.read("project", scope="oms", actor="agent")
    got = [i for i in items if i.get("id") == e["id"]]
    assert bool(got) == visible, (decision, items)
    if visible:
        want = "proposed" if decision == "proposed" else (
            "stale" if decision == "stale" else "unverified")
        assert got[0]["confidence"] == want


def test_project_memory_rejected_stays_hidden_after_lifecycle(mem_root):
    from server import knowledge
    e = memory.write("project", scope="oms", key="cache",
                     text="кеш каталога в memcached", actor="agent")
    # валидировали, затем заместили (superseded_by новой практикой)
    knowledge.decide(e["id"], "validate", by="owner")
    knowledge.decide(e["id"], "supersede", by="owner",
                     comment="заменено практикой кеша в redis")
    items = memory.read("project", scope="oms", actor="agent")
    assert not any(i.get("id") == e["id"] for i in items)
