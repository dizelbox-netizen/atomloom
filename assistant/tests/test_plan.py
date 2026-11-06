"""Разбиение больших задач на подзадачи и сборка результатов.

Большая задача при постановке разбивается на смысловые части; каждая часть —
отдельная задача (tags=[..., "subtask"], parent/children), ей назначается
исполнитель (роль из списка exec round-robin). По завершении ВСЕХ подзадач
результаты собираются в родителя (aggregate), при возможности — сводкой
модели-советника, иначе — конкатенацией.
"""
import pytest

from server import config, llm, plan, store


@pytest.fixture()
def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "_role_idx", {})
    return tmp_path


def _long_text(units: int = 30) -> str:
    return "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(units))


# --- decompose_text ----------------------------------------------------------

def test_decompose_short_text_single_part():
    assert plan.decompose_text("короткий запрос") == ["короткий запрос"]


def test_decompose_big_text_splits_without_losing_content(_prep):
    text = _long_text(30)
    parts = plan.decompose_text(text)
    assert 2 <= len(parts) <= plan.MAX_PARTS
    joined = "\n\n".join(parts)
    for i in range(30):
        assert f"Раздел {i}" in joined  # ни одна часть не потеряна
    assert parts[0].startswith("Раздел 0")     # порядок сохранён
    assert parts[-1].endswith("текст") or "Раздел 29" in parts[-1]


def test_decompose_keeps_units_whole(_prep):
    """Сплит режет ТОЛЬКО по границам абзацев — ни один абзац не разорван."""
    import re as _re
    text = _long_text(12)
    parts = plan.decompose_text(text)
    seen = set()
    for p in parts:
        for n in _re.findall(r"Раздел (\d+)", p):
            assert n not in seen, f"Раздел {n} разорван между частями"
            seen.add(n)


def test_decompose_respects_max_parts(_prep):
    text = _long_text(80)  # ~7000 символов
    parts = plan.decompose_text(text)
    assert len(parts) <= plan.MAX_PARTS


def test_decompose_handles_markdown_headers(_prep):
    text = "\n".join(f"## Раздел {i}\n\nсодержимое {i}" for i in range(50))
    parts = plan.decompose_text(text)
    assert len(parts) >= 2
    # заголовок «##» примыкает к своему содержимому, а не к чужому
    for p in parts:
        heads = [ln for ln in p.splitlines() if ln.startswith("## ")]
        for h in heads:
            assert h[3:] in p


def test_decompose_single_huge_paragraph(_prep):
    text = "слово " * 3000  # один гигантский абзац без границ
    parts = plan.decompose_text(text)
    assert len(parts) == 1  # делить некуда — отдаём целиком


# --- create_subtasks ---------------------------------------------------------

def test_create_subtasks_assigns_parent_and_executor(_prep):
    config.set_llm_roles("exec", [{"provider": "p1", "model": "m1"},
                                  {"provider": "p2", "model": "m2"}])
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    ids = plan.create_subtasks(parent, ["часть 1", "часть 2", "часть 3"])
    assert len(ids) == 3
    parent2 = store.read_task(parent["id"])
    assert parent2["children"] == ids
    for i, cid in enumerate(ids):
        c = store.read_task(cid)
        assert "subtask" in c["tags"]
        assert c["parent"] == parent["id"]
        assert c["part_index"] == i + 1
        # исполнитель распределён по ролям по кругу (p1, p2, p1…)
        assert c["executor"]["provider"] == ("p1" if i % 2 == 0 else "p2")


def test_create_subtasks_single_executor_default(_prep):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    ids = plan.create_subtasks(parent, ["часть 1"])
    c = store.read_task(ids[0])
    # без списка ролей подзадача получает одиночную роль из конфига (не пустую)
    assert c["executor"] == {"provider": config.LLM_EXEC_PROVIDER,
                             "model": config.LLM_EXEC_MODEL}


# --- aggregate ---------------------------------------------------------------

def _child(tmp_path, parent, text, status="done", result=None, part_index=1):
    t = store.create_task(text=text, allow_duplicate=True)
    store.update_task(t["id"], parent=parent["id"], part_index=part_index,
                      status=status, result=result or f"результат {text[:12]}")
    return t["id"]


def test_aggregate_collects_when_all_done(_prep):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", result="р1", part_index=1)
    c2 = _child(_prep, parent, "часть 2", result="р2", part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    assert plan.aggregate(parent["id"]) is True
    p = store.read_task(parent["id"])
    assert p["status"] == "done"
    assert "### Часть 1" in p["result"] and "р1" in p["result"]
    assert "### Часть 2" in p["result"] and "р2" in p["result"]


def test_aggregate_publishes_result_to_parent_chat(_prep):
    """T489: итоговый ответ по задаче должен быть В ЧАТЕ основной задачи,
    а не только в поле result — владелец читает чат."""
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", result="р1", part_index=1)
    c2 = _child(_prep, parent, "часть 2", result="р2", part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    assert plan.aggregate(parent["id"]) is True
    p = store.read_task(parent["id"])
    notes = p.get("notes") or []
    assert notes, "в чате родителя нет итогового ответа"
    assert "р1" in notes[-1] and "р2" in notes[-1]
    # заметка агента не возобновляет задачу
    assert p["status"] == "done"


def test_aggregate_waits_for_unfinished(_prep):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", part_index=1)
    c2 = _child(_prep, parent, "часть 2", status="open", part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    assert plan.aggregate(parent["id"]) is False
    assert store.read_task(parent["id"])["status"] == "open"  # не тронули


def test_aggregate_partial_failure_blocks_parent(_prep):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", status="done", result="р1",
                part_index=1)
    c2 = _child(_prep, parent, "часть 2", status="blocked", result="не вышло",
                part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    assert plan.aggregate(parent["id"]) is True
    p = store.read_task(parent["id"])
    assert p["status"] == "blocked"
    assert "не вышло" in p["result"]


def test_aggregate_without_children_returns_false(_prep):
    parent = store.create_task(text="обычный запрос", allow_duplicate=True)
    assert plan.aggregate(parent["id"]) is False


def test_aggregate_falls_back_on_llm_failure(_prep, monkeypatch):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", result="р1", part_index=1)
    c2 = _child(_prep, parent, "часть 2", result="р2", part_index=2)
    store.update_task(parent["id"], children=[c1, c2])

    def boom(*a, **kw):
        raise ValueError("советник недоступен")

    monkeypatch.setattr(plan.llm, "chat", boom)
    assert plan.aggregate(parent["id"]) is True  # сводка не обязательна
    assert "р1" in store.read_task(parent["id"])["result"]


def test_aggregate_uses_adviser_summary(_prep, monkeypatch):
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", result="р1", part_index=1)
    c2 = _child(_prep, parent, "часть 2", result="р2", part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    config.set_llm_roles("adviser", [{"provider": "ollama", "model": "q3"}])
    seen = {}

    def fake(model, messages, *, provider=None, system=None, tools=None,
             temperature=None):
        seen["model"] = model
        seen["provider"] = provider
        return llm.LLMResponse(text="сводка советника")

    monkeypatch.setattr(plan.llm, "chat", fake)
    assert plan.aggregate(parent["id"]) is True
    assert seen["provider"] == "ollama"
    assert "сводка советника" in store.read_task(parent["id"])["result"]


# --- maybe_decompose_task ----------------------------------------------------

def test_maybe_decompose_ignores_small(_prep):
    t = store.create_task(text="маленький запрос", allow_duplicate=True)
    assert plan.maybe_decompose_task(t) is None
    assert not (store.read_task(t["id"]).get("children") or [])


def test_maybe_decompose_creates_children_and_guards_parent(_prep):
    config.set_llm_roles("exec", [{"provider": "p1", "model": "m1"}])
    t = store.create_task(text=_long_text(30), allow_duplicate=True)
    ids = plan.maybe_decompose_task(t)
    assert ids and len(ids) > 1
    p = store.read_task(t["id"])
    assert p["children"] == ids
    assert plan.is_parent(t["id"]) is True
    # родитель сам на исполнение не берётся
    for cid in ids:
        assert plan.is_parent(cid) is False
