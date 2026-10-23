"""План задачи (блок «План»): секция в теле задачи + API.

По поручению владельца 22.10: ИИ-агент сразу после взятия задачи составляет
полный план действий (вложенный чек-лист) и отмечает пункты выполненными по
ходу. План хранится в теле задачи (секция «## План») — пере-решающий агент
видит его в контексте; UI показывает план над историей выполнения."""

import pytest
from fastapi.testclient import TestClient

from server import config, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    from server import main
    return main


def test_set_and_parse_plan_roundtrip(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        t = c.post("/api/tasks", json={"text": "задача"}).json()
        tid = t["id"]
        plan = [
            {"text": "изучить контекст", "children": [
                {"text": "прочитать навык"},
                {"text": "прочитать опыт"},
            ]},
            {"text": "решить", "children": [
                {"text": "правки", "children": [{"text": "тесты"}]},
            ]},
            "плоский строковый пункт",
        ]
        r = c.put(f"/api/tasks/{tid}/plan", json={"plan": plan})
        assert r.status_code == 200
        got = r.json()["plan"]
        assert got[0]["text"] == "изучить контекст"
        assert got[0]["children"][1]["text"] == "прочитать опыт"
        assert got[1]["children"][0]["children"][0]["text"] == "тесты"
        assert got[2]["text"] == "плоский строковый пункт"
        # перечитали из файла — то же дерево
        assert store.read_task(tid)["plan"] == got


def test_toggle_plan_nested_path(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "а", "children": [{"text": "а1"}, {"text": "а2"}]},
            {"text": "б"},
        ]})
        # отметить «а2» ([0, 1]) выполненным
        r = c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0, 1]})
        assert r.status_code == 200
        node = r.json()["plan"][0]["children"][1]
        assert node["done"] is True
        # «а» и «а1» не задеты
        assert r.json()["plan"][0]["done"] is False
        assert r.json()["plan"][0]["children"][0]["done"] is False
        # явный done=false возвращает назад
        r = c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0, 1], "done": False})
        assert r.json()["plan"][0]["children"][1]["done"] is False


def test_toggle_plan_bad_path(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        assert c.post(f"/api/tasks/{tid}/plan/toggle",
                      json={"path": [5]}).status_code == 404
        assert c.post(f"/api/tasks/{tid}/plan/toggle",
                      json={"path": []}).status_code == 400
        assert c.post(f"/api/tasks/{tid}/plan/toggle",
                      json={"path": "x"}).status_code == 400
        assert c.put(f"/api/tasks/{tid}/plan",
                     json={"plan": "не список"}).status_code == 400


def test_delete_plan(tmp_path, monkeypatch):
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "шаг"}]})
        assert c.delete(f"/api/tasks/{tid}/plan").status_code == 200
        assert store.read_task(tid)["plan"] == []


def test_plan_keeps_notes_and_journal(tmp_path, monkeypatch):
    """План вставляется выше «Уточнений» и «Журнала», не ломая их."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.post(f"/api/tasks/{tid}/note", json={"text": "уточнение одно"})
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "п1"}]})
        c.post(f"/api/tasks/{tid}/note", json={"text": "уточнение два"})
        t = store.read_task(tid)
        assert t["notes"][-1].endswith("уточнение два")
        assert t["plan"] == [{"text": "п1", "done": False, "children": []}]
        raw = (config.TASKS.rglob(f"{tid}.md").__next__()).read_text(encoding="utf-8")
        # план всегда выше уточнений (уточнения дописываются после журнала —
        # существующее поведение append_note)
        assert raw.index("## План") < raw.index("## Уточнения")


def test_plan_survives_notes_rebuild(tmp_path, monkeypatch):
    """append_note пересобирает секции через _strip_notes — план не теряется."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "шаг", "done": True, "children": [{"text": "подшаг"}]},
        ]})
        c.post(f"/api/tasks/{tid}/note", json={"text": "ещё уточнение"})
        t = store.read_task(tid)
        assert t["plan"][0]["done"] is True
        assert t["plan"][0]["children"][0]["text"] == "подшаг"


def test_task_without_status_is_open(tmp_path, monkeypatch):
    """Задача без статуса в файле — активная (владелец 22.10): «без статуса»
    не бывает — она либо решается, либо ждёт деятельности."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        # убираем status из frontmatter вручную (легаси-файл)
        p = config.TASKS.rglob(f"{tid}.md").__next__()
        raw = p.read_text(encoding="utf-8")
        p.write_text("\n".join(
            l for l in raw.splitlines() if not l.startswith("status:")
        ) + "\n", encoding="utf-8")
        assert store.read_task(tid)["status"] == "open"
        # виден в списке открытых (фильтр по статусу находит)
        assert any(t["id"] == tid for t in store.list_tasks(status="open"))
