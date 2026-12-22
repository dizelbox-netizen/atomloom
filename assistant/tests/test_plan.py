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


def test_aggregate_keeps_parent_question_visible(_prep):
    parent = store.create_task(text="Согласовать результат", allow_duplicate=True)
    tid = parent["id"]
    child = _child(_prep, parent, "Подготовить материалы")
    store.update_task(tid, children=[child], status="waits_owner")
    store.append_note(tid, '[агент] ```clarify\n{"questions":[{"text":"Публикуем?"}]}\n```')

    assert plan.aggregate(tid) is False
    assert store.read_task(tid)["status"] == "waits_owner"
    assert store.has_pending_clarify(tid)

    store.append_note(tid, "1. Публикуем? — Да")
    assert plan.aggregate(tid) is True
    assert store.read_task(tid)["status"] == "done"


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
    assert f"[{c2}](?task={c2})" in p["result"]
    assert c1 not in p["result"]
    assert "р1" in p["notes"][-1]
    assert plan.aggregate(parent["id"]) is True
    assert len(store.read_task(parent["id"])["notes"]) == 1


def test_aggregate_waits_for_review_and_active_coordinator(_prep):
    parent = store.create_task(text="Согласование", allow_duplicate=True)
    tid = parent["id"]
    child = _child(_prep, parent, "Подготовка", status="review")
    store.update_task(tid, children=[child])
    assert plan.has_live_children(tid)
    assert plan.aggregate(tid) is False
    assert store.read_task(tid)["status"] == "open"

    store.update_task(child, status="done")
    store.update_task(tid, status="in_progress", assignee="claude")
    assert plan.aggregate(tid) is False
    assert store.read_task(tid)["status"] == "in_progress"


def test_aggregate_planning_without_stages_blocks_parent(_prep):
    """T499: подзадача-планирование отчиталась done, но этапы не создала —
    родитель не становится done без сделанной работы."""
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    kid = store.create_task(text="планирование распараллеливания",
                            tags=["subtask", "planning"],
                            allow_duplicate=True)
    store.update_task(kid["id"], parent=parent["id"], part_index=0,
                      status="done", result="отчиталась без этапов")
    store.update_task(parent["id"], children=[kid["id"]])
    assert plan.aggregate(parent["id"]) is True
    p = store.read_task(parent["id"])
    assert p["status"] == "blocked"
    assert "без создания этапов" in p["result"]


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
    monkeypatch.setattr(config, "LLM_DISABLED", set())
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


# --- classify_task (T516, Этап 04.1): режимы выполнения ----------------------

def test_classify_fast_path_simple_action():
    r = plan.classify_task("поправь опечатку в README")
    assert r["mode"] == "fast_path"


def test_classify_human_guided_on_owner_decision():
    r = plan.classify_task("согласуй со мной и только после моего "
                           "подтверждения выкатывай релиз")
    assert r["mode"] == "human_guided"


def test_classify_parallel_compute_many_independent_steps():
    text = ("1. выгрузи список всех шардов\n2. проверь диск каждого шарда\n"
            "3. сравни с ITC\n4. составь таблицу массово\n5. отправь отчёт")
    r = plan.classify_task(text)
    assert r["mode"] == "parallel_compute"
    assert r["steps"] >= 4


def test_classify_plan_execute_tooling_or_steps():
    r = plan.classify_task("1. собери метрики\n2. проверь в grafana")
    assert r["mode"] == "plan_execute"


def test_classify_multi_agent_research_roles():
    text = ("Разобраться, почему шарды отстают.\n"
            "1. исследовать трейсы каждого шарда\n"
            "2. изучить архитектурные схемы и документацию")
    r = plan.classify_task(text)
    assert r["mode"] in ("multi_agent", "plan_execute")
    assert "uncertainty" in r["features"] or "knowledge" in r["features"]


def test_classify_length_is_not_complexity():
    """Длинное поручение без признаков сложности — НЕ многоагентное."""
    long_simple = "\n\n".join(f"Раздел {i}: " + "текст " * 40
                              for i in range(40))
    r = plan.classify_task(long_simple)
    assert r["mode"] != "multi_agent"
    assert r["mode"] != "parallel_compute"


def test_classify_mode_is_from_fixed_set():
    for text in ("ок", "проверь гипотезу о причинах лагов и исследуй метрики",
                 "массово обнови диски всех шардов параллельно"):
        assert plan.classify_task(text)["mode"] in plan.EXECUTION_MODES


def test_execution_mode_explicit_overrides():
    assert plan.execution_mode({"text": "ок", "execution_mode":
                                "parallel_compute"}) == "parallel_compute"
    assert plan.execution_mode({"text": "массово и параллельно:\n"
                                      "1. a\n2. b\n3. c\n4. d"}) \
        == "parallel_compute"


# --- maybe_decompose_task ----------------------------------------------------

def test_maybe_decompose_ignores_small(_prep):
    t = store.create_task(text="маленький запрос", allow_duplicate=True)
    assert plan.maybe_decompose_task(t) is None
    assert not (store.read_task(t["id"]).get("children") or [])


def test_maybe_decompose_ignores_simple_long_text(_prep):
    """T516: длина текста больше не триггер разбиения — простое длинное
    поручение (без признаков multi-agent/parallel) не дробится."""
    t = store.create_task(text=_long_text(30), allow_duplicate=True)
    assert plan.maybe_decompose_task(t) is None


def test_maybe_decompose_creates_children_and_guards_parent(_prep):
    config.set_llm_roles("exec", [{"provider": "p1", "model": "m1"}])
    t = store.create_task(text=_long_text(30), allow_duplicate=True)
    store.update_task(t["id"], execution_mode="multi_agent")
    ids = plan.maybe_decompose_task(store.read_task(t["id"]))
    assert ids and len(ids) > 1
    p = store.read_task(t["id"])
    assert p["children"] == ids
    assert plan.is_parent(t["id"]) is True
    # родитель сам на исполнение не берётся
    for cid in ids:
        assert plan.is_parent(cid) is False


def test_maybe_decompose_parallel_compute_mode(_prep):
    """Parallel Compute с независимыми шагами дробится без ручного флага."""
    config.set_llm_roles("exec", [{"provider": "p1", "model": "m1"}])
    text = ("\n\n".join(
        "Раздел %d: массово проверь диск шарда %d параллельно, "
        "выгрузка по всем хостам" % (i, i) + " текст " * 60
        for i in range(10)))
    t = store.create_task(text=text, allow_duplicate=True)
    ids = plan.maybe_decompose_task(store.read_task(t["id"]))
    assert ids and len(ids) > 1


def test_llm_merge_skipped_without_adviser(monkeypatch):
    # T496: доступных советников в настройках нет — LLM не вызывается,
    # свод собирает fallback (конкатенация).
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(exec=[], adviser=[]))

    def boom(model, messages, **kw):
        raise AssertionError("LLM не должен вызываться без советников")
    monkeypatch.setattr(plan.llm, "chat_with_fallback", boom)
    assert plan._llm_merge("часть 1\n\nчасть 2") is None

# --- Уточнения владельца к родителю (T529) --------------------------------------

def test_clarification_subtask_appends_child(_prep):
    parent = store.create_task(text="родительская задача", allow_duplicate=True)
    kid = store.create_task(text="этап", allow_duplicate=True)
    store.update_task(kid["id"], parent=parent["id"])
    store.update_task(parent["id"], children=[kid["id"]])
    cid = plan.clarification_subtask(parent["id"], "переделай свод тезисно")
    assert cid
    p = store.read_task(parent["id"])
    assert p["children"][-1] == cid
    c = store.read_task(cid)
    assert c["parent"] == parent["id"] and c["subtask"] is True
    assert "clarification" in c["tags"]
    assert plan.is_parent(p) is True


def test_clarification_subtask_without_children_returns_none(_prep):
    parent = store.create_task(text="простая задача", allow_duplicate=True)
    assert plan.clarification_subtask(parent["id"], "уточнение") is None


def test_unstrand_reopened_parents_creates_subtask(_prep):
    parent = store.create_task(text="родитель с хвостовым уточнением",
                               allow_duplicate=True)
    kid = store.create_task(text="этап", allow_duplicate=True)
    store.update_task(kid["id"], parent=parent["id"], status="done",
                      result="сделано")
    store.update_task(parent["id"], children=[kid["id"]], status="open")
    store.append_note(parent["id"], "тезисно в 30 тезисах")
    ids = plan.unstrand_reopened_parents()
    assert len(ids) == 1
    c = store.read_task(ids[0])
    assert "тезисно в 30 тезисах" in c["text"]
    # штамп времени уточнения срезан: текст подзадачи начинается с содержимого
    import re as _re
    assert not _re.match(r"\d{4}-\d{2}-\d{2}T", c["text"])
    # идемпотентность: подзадача-уточнение уже есть — новая не создаётся
    assert plan.unstrand_reopened_parents() == []


def test_unstrand_ignores_parent_without_notes(_prep):
    parent = store.create_task(text="родитель без заметок", allow_duplicate=True)
    kid = store.create_task(text="этап", allow_duplicate=True)
    store.update_task(kid["id"], parent=parent["id"], status="done", result="ок")
    store.update_task(parent["id"], children=[kid["id"]], status="open")
    assert plan.unstrand_reopened_parents() == []


def test_aggregate_ticks_parent_plan_items(_prep):
    parent = store.create_task(text="большая задача", allow_duplicate=True)
    kid = store.create_task(text="этап", allow_duplicate=True)
    store.update_task(kid["id"], parent=parent["id"], part_index=1,
                      status="done", result="сделано",
                      stage_name="Этап 00: Аудит")
    store.update_task(parent["id"], children=[kid["id"]])
    store.set_plan(parent["id"], [
        dict(text="Этап «Этап 00: Аудит»", done=False),
        dict(text="Этап «Этап 01: Безопасность»", done=False),
    ])
    assert plan.aggregate(parent["id"]) is True
    items = store.read_task(parent["id"]).get("plan") or []
    by_text = dict((n.get("text"), n.get("done")) for n in items)
    assert by_text.get("Этап «Этап 00: Аудит»") is True
    assert by_text.get("Этап «Этап 01: Безопасность»") is False


def test_aggregate_ticks_clarification_plan_item(_prep):
    parent = store.create_task(text="родитель", allow_duplicate=True)
    kid = store.create_task(text="тезисно в 30 тезисах", allow_duplicate=True,
                            tags=["subtask", "clarification"])
    store.update_task(kid["id"], parent=parent["id"], status="done",
                      result="тезисы готовы")
    store.update_task(parent["id"], children=[kid["id"]])
    store.set_plan(parent["id"], [
        dict(text="Уточнение владельца: тезисно в 30 тезисах", done=False),
    ])
    assert plan.aggregate(parent["id"]) is True
    items = store.read_task(parent["id"]).get("plan") or []
    assert items and items[0].get("done") is True


# --- superseed_children (T622: каскадное закрытие при закрытии родителя) ---

def _mk_parent_with_subtasks(statuses):
    pid = store.create_task(text="родитель: большая задача с частями",
                            allow_duplicate=True)["id"]
    ids = plan.create_subtasks(store.read_task(pid),
                               ["часть %d" % i for i in range(len(statuses))])
    for cid, st in zip(ids, statuses):
        if st != "open":
            store.update_task(cid, status=st)
    return pid, ids


def test_superseed_cascades_open_children(_prep):
    pid, ids = _mk_parent_with_subtasks(["open", "done", "open"])
    closed = plan.superseed_children(pid, actor="claude",
                                     reason="родитель закрыт (blocked)")
    assert sorted(closed) == sorted([ids[0], ids[2]])
    assert store.read_task(ids[0])["status"] == "dropped"
    assert "родитель закрыт" in store.read_task(ids[0])["result"]
    # завершённая подзадача не трогается — результат остаётся в истории
    assert store.read_task(ids[1])["status"] == "done"


def test_superseed_skips_in_progress(_prep):
    """in_progress с живой арендой агент дорешает сам — каскад его не трогает."""
    pid, ids = _mk_parent_with_subtasks(["in_progress", "open"])
    closed = plan.superseed_children(pid)
    assert closed == [ids[1]]
    assert store.read_task(ids[0])["status"] == "in_progress"


def test_superseed_closes_grandchildren(_prep):
    pid, ids = _mk_parent_with_subtasks(["open"])
    gids = plan.create_subtasks(store.read_task(ids[0]), ["внук 1", "внук 2"])
    closed = plan.superseed_children(pid)
    assert sorted(closed) == sorted([ids[0]] + gids)
    for gid in gids:
        assert store.read_task(gid)["status"] == "dropped"


def test_superseed_without_children_noop(_prep):
    t = store.create_task(text="обычная задача без детей", allow_duplicate=True)
    assert plan.superseed_children(t["id"]) == []


def test_superseed_history_and_parent_log(_prep):
    pid, ids = _mk_parent_with_subtasks(["open"])
    plan.superseed_children(pid, actor="claude", reason="родитель закрыт (done)")
    k = store.read_task(ids[0])
    assert any(h.get("to") == "dropped" for h in (k.get("history") or []))
    log = store.read_log(pid)
    assert "каскадом" in log


def test_aggregate_dropped_children_do_not_block(_prep):
    """T3956/T4272: dropped-подзадача — снятая с работы, а не блокер.
    Агрегатор не ставит родителя в blocked из-за dropped-детей (инцидент
    22.12: родитель дежурства завис в blocked на трёх dropped-черновиках)."""
    parent = store.create_task(text="большой запрос", allow_duplicate=True)
    c1 = _child(_prep, parent, "часть 1", status="done", result="р1",
                part_index=1)
    c2 = _child(_prep, parent, "часть 2", status="dropped", result="снята",
                part_index=2)
    store.update_task(parent["id"], children=[c1, c2])
    assert plan.aggregate(parent["id"]) is True
    p = store.read_task(parent["id"])
    assert p["status"] == "done"
    assert "р1" in p["result"]
