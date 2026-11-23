"""Тесты Фазы 2 (T384): этапы workflow с зависимостями.

Проверяются: deps_satisfied (all/any), фильтр очереди (is_runnable,
невыполненные deps не выдаются), хук on_step_done (готовность зависимых
этапов + агрегация родителя после всех этапов), create_stages (валидация
имён/зависимостей), обзор графа (overview).
"""
from server import config, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES):
        d.mkdir(parents=True)


def _mk_stages(tmp_path, monkeypatch, specs):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Большая задача: собрать платформу")
    ids = workflow.create_stages(parent["id"], specs)
    return parent, ids


def test_subtask_inherits_intent_constraints(tmp_path, monkeypatch):
    """assistant-006: запреты intent.constraints родителя переносятся
    в подзадачи дословно — запрет «не пушить» переживает передачу этапу."""
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Большая задача: обновить сервис")
    store.update_task(parent["id"], intent={
        "mode": "execute", "goal": "обновить код",
        "constraints": ["не коммитить и не пушить"]})
    ids = workflow.create_stages(parent["id"], [
        {"name": "правка", "text": "Правка кода"},
    ])
    child = store.read_task(ids[0])
    assert child["intent"]["constraints"] == ["не коммитить и не пушить"]
    assert "унаследовано" in (child["intent"]["changes"] or "")


def test_subtask_without_constraints_has_no_intent(tmp_path, monkeypatch):
    """Без intent/без constraints у родителя подзадача не получает пустую
    карточку."""
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Большая задача без запретов")
    ids = workflow.create_stages(parent["id"], [
        {"name": "анализ", "text": "Анализ"},
    ])
    child = store.read_task(ids[0])
    assert not (child.get("intent") or {}).get("constraints")


def test_create_stages_and_overview(tmp_path, monkeypatch):
    parent, ids = _mk_stages(tmp_path, monkeypatch, [
        {"name": "анализ", "text": "Анализ требований"},
        {"name": "реализация", "text": "Разработка", "deps": ["анализ"]},
    ])
    assert len(ids) == 2
    parent = store.read_task(parent["id"])
    assert parent["children"] == ids
    ov = workflow.overview(parent["id"])
    assert [s["name"] for s in ov] == ["анализ", "реализация"]
    # этап 1 готов, этап 2 — заблокирован зависимостью
    assert ov[0]["ready"] is True
    assert ov[1]["ready"] is False
    assert ov[1]["deps"] == ["анализ"]
    # T508: обзор отдаёт текст этапа — по UI видно, что конкретно делает
    # исполнитель, а не только «4/5 готово»
    # T618 (мера 5): «Готово, когда» дописана к этапам без неё
    assert ov[0]["text"].startswith("Анализ требований")
    assert "Готово, когда" in ov[0]["text"]
    assert ov[1]["text"].startswith("Разработка")


def test_stage_gets_checklist_plan_from_text(tmp_path, monkeypatch):
    """T508 (уточнение владельца): в каждой подзадаче — детальный план.
    Нумерованные/маркированные шаги из текста этапа становятся чек-листом
    (планом) задачи-этапа; текст без шагов — план не создаётся."""
    parent, ids = _mk_stages(tmp_path, monkeypatch, [
        {"name": "переработка-админки",
         "text": "Переработать админку.\n"
                 "1. Разобрать текущую структуру маршрутов\n"
                 "2. Переписать авторизацию на OzonID\n"
                 "3. Прогнать интеграционные тесты"},
        {"name": "без-плана", "text": "Простая задача одним абзацем"},
    ])
    with_plan = store.read_task(ids[0])
    items = with_plan.get("plan") or []
    # 3 шага из текста + сервер добавляет блок «Проверка результата»
    assert len(items) == 4
    assert "разобрать текущую структуру" in items[0]["text"].lower()
    assert "переписать авторизацию" in items[1]["text"].lower()
    assert all(not it.get("done") for it in items[:3])
    # текст без шагов — план не создаётся (шум не генерируем)
    no_plan = store.read_task(ids[1])
    assert not (no_plan.get("plan") or [])


def test_create_stages_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Родитель")
    import pytest
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [])  # пусто
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [{"name": "a"}, {"name": "a"}])  # дубли
    with pytest.raises(ValueError):
        # ссылка на несуществующий этап
        workflow.create_stages(parent["id"], [{"name": "a"},
                                              {"name": "b", "deps": ["x"]}])
    with pytest.raises(ValueError):
        # самореференсная зависимость — вечный блок, запрещена
        workflow.create_stages(parent["id"], [{"name": "a", "deps": ["a"]}])
    # повторное создание поверх существующих детей запрещено
    workflow.create_stages(parent["id"], [{"name": "a"}])
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [{"name": "b"}])


def test_create_stages_replaces_planning_subtask(tmp_path, monkeypatch):
    """T499: подзадача-планирование («этапы составит агент») заменяется
    графом этапов; прочие дети по-прежнему запрещены."""
    import pytest
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Родитель")
    kid = store.create_task(text="Планирование для " + parent["id"],
                            tags=["subtask", "planning"],
                            allow_duplicate=True)
    store.update_task(parent["id"], children=[kid["id"]])
    ids = workflow.create_stages(parent["id"], [
        dict(name="анализ", text="Анализ"),
        dict(name="сводка", text="Свод", deps=["анализ"]),
    ])
    parent = store.read_task(parent["id"])
    assert parent["children"] == ids  # планирование заменено этапами
    # а вот обычная подзадача — конфликт двух графов, как и раньше
    other = store.create_task(text="обычный ребёнок", allow_duplicate=True)
    store.update_task(parent["id"], children=[ids[0], other["id"]])
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [dict(name="x", text="X")])


def test_deps_all_and_any(tmp_path, monkeypatch):
    parent, ids = _mk_stages(tmp_path, monkeypatch, [
        {"name": "sec"}, {"name": "tests"},
        {"name": "all", "deps": ["sec", "tests"]},
        {"name": "any", "deps": ["sec", "tests"], "join": "any"},
    ])
    by_name = workflow._name_index(workflow.stages(parent["id"]))
    stage_all = store.read_task(ids[2])
    stage_any = store.read_task(ids[3])
    assert not workflow.deps_satisfied(stage_all, by_name)
    assert not workflow.deps_satisfied(stage_any, by_name)
    store.update_task(ids[0], status="done")  # sec готов
    by_name = workflow._name_index(workflow.stages(parent["id"]))
    assert not workflow.deps_satisfied(stage_all, by_name)   # all ждёт tests
    assert workflow.deps_satisfied(stage_any, by_name)       # any достаточно
    store.update_task(ids[1], status="done")
    by_name = workflow._name_index(workflow.stages(parent["id"]))
    assert workflow.deps_satisfied(stage_all, by_name)


def test_is_runnable_filters_blocked_stage(tmp_path, monkeypatch):
    from server import queue_service
    parent, ids = _mk_stages(tmp_path, monkeypatch, [
        {"name": "первый", "text": "Шаг 1"},
        {"name": "второй", "text": "Шаг 2", "deps": ["первый"]},
    ])
    open_ids = [t["id"] for t in queue_service.open_tasks()]
    assert ids[0] in open_ids
    assert ids[1] not in open_ids          # BLOCKED: deps не выполнены
    assert ids[0] in [t["id"] for t in queue_service.ready_tasks()]
    assert ids[1] not in [t["id"] for t in queue_service.ready_tasks()]
    store.update_task(ids[0], status="done")
    open_ids = [t["id"] for t in queue_service.open_tasks()]
    assert ids[1] in open_ids              # READY: deps выполнены


def test_on_step_done_aggregates_parent(tmp_path, monkeypatch):
    parent, ids = _mk_stages(tmp_path, monkeypatch, [
        {"name": "анализ", "text": "Анализ"},
        {"name": "реализация", "text": "Разработка", "deps": ["анализ"]},
    ])
    # завершение первого этапа (release ставит статус ДО хука):
    # родитель ещё не собирается (второй открыт)
    store.update_task(ids[0], status="done", result="Проанализировано")
    res = workflow.on_step_done(ids[0])
    assert res["aggregated"] is False
    assert store.read_task(parent["id"]).get("status") == "open"
    # завершение второго: все этапы done -> агрегация родителя
    store.update_task(ids[1], status="done", result="Разработано")
    res = workflow.on_step_done(ids[1])
    assert res["aggregated"] is True
    p = store.read_task(parent["id"])
    assert p["status"] == "done"
    assert "Разработано" in (p.get("result") or "")


def test_missing_dep_stage_never_ready(tmp_path, monkeypatch):
    # этап со ссылкой на несуществующее имя не выдаётся никогда
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Родитель с битым dep")
    ids = workflow.create_stages(parent["id"], [{"name": "a"}])
    store.update_task(ids[0], stage_deps=["нет-такого"])
    t = store.read_task(ids[0])
    assert workflow.is_runnable(t) is False
    ov = workflow.overview(parent["id"])
    assert ov[0]["ready"] is False


def test_task_without_stages_unaffected(tmp_path, monkeypatch):
    # обычные задачи и подзадачи без stage_deps работают как раньше
    from server import queue_service
    from server import plan
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Обычная задача")
    assert workflow.is_runnable(t) is True
    assert t["id"] in [x["id"] for x in queue_service.open_tasks()]
    parent = store.create_task(text="Родитель обычный")
    cid = plan.create_subtasks(parent, ["часть 1", "часть 2"])
    assert len(cid) == 2
    assert all(workflow.is_runnable(store.read_task(c)) for c in cid)


def test_stages_api_rebuilds_parent_plan(tmp_path, monkeypatch):
    """T508 (уточнение владельца): при создании этапов через POST /stages
    план родителя перестраивается — «Этап „имя“» + суть + deps, иначе по
    плану после перепланирования не видно, какие этапы реально созданы."""
    from fastapi.testclient import TestClient
    from server import main

    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Родитель для этапов")
    with TestClient(main.app) as c:
        r = c.post("/api/tasks/%s/stages" % parent["id"], json={"stages": [
            {"name": "анализ", "text": "Анализ требований"},
            {"name": "реализация", "text": "Разработка", "deps": ["анализ"]},
        ]})
    assert r.status_code == 200
    ids = r.json()["stage_ids"]
    assert len(ids) == 2
    parent = store.read_task(parent["id"])
    texts = [i["text"] for i in (parent.get("plan") or [])]
    assert any("Этап «анализ»" in t for t in texts)
    assert any("Этап «реализация»" in t for t in texts)
    # суть этапа — в под-пункте плана
    sub = " ".join(ch["text"] for i in (parent.get("plan") or [])
                   for ch in (i.get("children") or []))
    assert "Анализ требований" in sub
