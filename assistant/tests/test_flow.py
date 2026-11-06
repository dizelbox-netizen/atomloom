"""«Распараллелить» (T479): промт -> план -> флоу этапов -> задачи.

Советник строит граф этапов (последовательные/параллельные блоки через deps);
невалидный ответ LLM и недоступность советника — фолбэк на текстовое
разбиение plan.decompose_text; короткий текст без LLM — задача возвращается
в очередь одиночной."""

import json

import pytest
from fastapi.testclient import TestClient

from server import config, flow, store


@pytest.fixture()
def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "_role_idx", {})
    from server import main
    return main


def _llm_json(payload: dict):
    class R:
        text = json.dumps(payload, ensure_ascii=False)
    def fake(model, messages, **kw):
        return R()
    return fake


GOOD_NODES = [
    {"name": "сбор-данных", "text": "Собрать данные A и вернуть списком",
     "deps": []},
    {"name": "сбор-данных-2", "text": "Собрать данные B и вернуть списком",
     "deps": []},
    {"name": "сводка", "text": "Объединить списки A и B в таблицу",
     "deps": ["сбор-данных", "сбор-данных-2"]},
]


# --- analyze_prompt -----------------------------------------------------------

def test_analyze_prompt_valid_flow(_prep, monkeypatch):
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "два сбора и сводка",
                                   "nodes": GOOD_NODES}))
    defn = flow.analyze_prompt("большой запрос")
    assert defn is not None
    assert [n["name"] for n in defn["nodes"]] ==         ["сбор-данных", "сбор-данных-2", "сводка"]
    # параллельные блоки: первые два без deps, сводка — после обоих
    assert defn["nodes"][0]["deps"] == []
    assert set(defn["nodes"][2]["deps"]) == {"сбор-данных", "сбор-данных-2"}
    # LLM не создаёт служебные типы этапов
    assert all(n.get("type") == "agent" for n in defn["nodes"])


def test_analyze_prompt_rejects_cycle(_prep, monkeypatch):
    nodes = [
        {"name": "a", "text": "A", "deps": ["b"]},
        {"name": "b", "text": "B", "deps": ["a"]},
    ]
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "цикл", "nodes": nodes}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_rejects_bad_deps(_prep, monkeypatch):
    nodes = [
        {"name": "a", "text": "A", "deps": ["несуществующий"]},
        {"name": "b", "text": "B", "deps": []},
    ]
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"nodes": nodes}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_rejects_too_few(_prep, monkeypatch):
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"nodes": [{"name": "a", "text": "A",
                                              "deps": []}]}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_llm_down_returns_none(_prep, monkeypatch):
    def boom(model, messages, **kw):
        raise ValueError("нет доступных LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_garbage_answer(_prep, monkeypatch):
    class R:
        text = "не JSON вообще"
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda m, ms, **kw: R())
    assert flow.analyze_prompt("запрос") is None


# --- parallelize_task ----------------------------------------------------------

def test_parallelize_creates_stages_and_plan(_prep, monkeypatch):
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "план", "nodes": GOOD_NODES}))
    t = store.create_task(text="большой запрос", allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is True and len(out["stages"]) == 3
    parent = store.read_task(t["id"])
    assert len(parent["children"]) == 3
    assert "workflow" in parent["tags"] and "parent" in parent["tags"]
    # план записан: этапы видны владельцу в UI над историей
    assert parent["plan"], "план флоу должен быть записан"
    assert any("сводка" in str(i.get("text")) for i in parent["plan"])
    # родитель открыт (у него дети — очередь его не выдаёт)
    assert parent["status"] == "open" and not parent["assignee"]
    # этапы — задачи с deps; очередь не выдаёт зависимый этап раньше срока
    stage2 = store.read_task(out["stages"][2])
    assert stage2["stage_deps"] == ["сбор-данных", "сбор-данных-2"]
    from server import queue_service
    open_ids = {x["id"] for x in queue_service.open_tasks()}
    assert out["stages"][0] in open_ids and out["stages"][1] in open_ids
    assert out["stages"][2] not in open_ids  # ждёт первых двух


def test_parallelize_no_paragraph_split_without_llm(_prep, monkeypatch):
    # T496: фолбэк «резать по абзацам» убран — большой вставленный документ
    # без советника и без явного перечисления НЕ нарезается на фейковые
    # подзадачи, а честно возвращается в очередь одиночкой.
    def boom(model, messages, **kw):
        raise ValueError("нет LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    text = "\n\n".join("Раздел %d: " % i + "текст " * 40 for i in range(30))
    t = store.create_task(text=text, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is False
    parent = store.read_task(t["id"])
    assert not parent.get("children")
    assert parent["status"] == "open" and not parent["assignee"]


def test_parallelize_no_split_returns_task_to_queue(_prep, monkeypatch):
    def boom(model, messages, **kw):
        raise ValueError("нет LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    t = store.create_task(text="короткий запрос", allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is False
    parent = store.read_task(t["id"])
    # честный возврат: задача одиночная, снова в очереди
    assert parent["status"] == "open" and not parent.get("children")


# --- API: галка «Распараллелить» ------------------------------------------------

def test_api_parallelize_flag_plans_in_background(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background",
                        lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "большая задача",
                                       "parallelize": True})
        assert r.status_code == 200
        tid = r.json()["id"]
        assert calls == [tid]
        # родитель синхронно изъят из очереди до окончания планирования
        t = store.read_task(tid)
        assert t["status"] == "in_progress"
        assert t["assignee"] == flow.PLANNER


def test_api_no_parallelize_by_default(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background", lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "обычная задача"})
        assert r.status_code == 200
        assert calls == []
        assert r.json()["status"] == "open"


def test_api_parallelize_skips_scheduled(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background", lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "по расписанию",
                                       "schedule": "0 10 * * *",
                                       "parallelize": True})
        assert r.status_code == 200
        assert calls == []
        assert r.json()["status"] == "scheduled"

# --- фолбэк без LLM: явное перечисление/список (уточнение T479, кейс T480) ----

T480_TEXT = ("Нужно составить почасовую погоду в табличном виде на завтра "
             "в городах: Москва, Киров, Адлер. Составить общую "
             "сравнительную таблицу.")


def test_fallback_enumeration_builds_flow():
    """Текст T480: этапы-города параллельно + итог-таблица со deps."""
    defn = flow._split_enumeration(T480_TEXT)
    assert defn is not None
    names = [n["name"] for n in defn["nodes"]]
    assert names[:3] == ["Москва", "Киров", "Адлер"]
    # города — параллельные этапы
    assert all(n["deps"] == [] for n in defn["nodes"][:3])
    # каждый этап самодостаточен
    assert "в городах: Москва" in defn["nodes"][0]["text"]
    assert "Т480" not in defn["nodes"][0]["text"]
    # предложение-обобщение не попало в этапы-элементы
    assert all("сравнительную" not in n["text"] for n in defn["nodes"][:3])
    # итоговый этап зависит от всех
    tail = defn["nodes"][3]
    assert tail["name"] == "итог-обобщение"
    assert set(tail["deps"]) == set(names[:3])


def test_fallback_bullets_build_flow():
    text = ("Проверить сервисы:\n- gitlab api\n- confluence поиск\n"
            "- jira задачи\nСвести общий статус в таблицу.")
    defn = flow._split_bullets(text)
    assert defn is not None
    names = [n["name"] for n in defn["nodes"]]
    assert names[:3] == ["gitlab-api", "confluence-поиск", "jira-задачи"]
    assert defn["nodes"][3]["deps"] == names[:3]


def test_fallback_no_false_positive():
    # «например:» — не перечисление; короткий текст без списков — не режется
    assert flow._split_enumeration(
        "Сделай отчёт, например: красиво и быстро") is None
    assert flow._split_enumeration("Проверить в городах: Одинцово.") is None
    assert flow._fallback_flow({"text": "просто короткий текст"}) is None
    assert flow._fallback_flow({"text": T480_TEXT}) is not None


def test_parallelize_uses_enumeration_flow_without_llm(_prep, monkeypatch):
    """Без советника текст с перечислением превращается в флоу с deps."""
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda *a, **kw: (_ for _ in ()).throw(
                            RuntimeError("adviser down")))
    t = store.create_task(text=T480_TEXT, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    res = flow.parallelize_task(t["id"])
    assert res["ok"] is True
    parent = store.read_task(t["id"])
    assert len(parent.get("children") or []) == 4
    assert parent["status"] == "open"
    # этапы-города выданы очереди, итоговый ждёт deps (workflow-механика)
    assert parent["plan"] and any("итог-обобщение" in str(i)
                                  for i in parent["plan"])
