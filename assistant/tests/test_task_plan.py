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


def test_parse_plan_ignores_inline_marker_in_description(tmp_path, monkeypatch):
    """T489: inline-«## План - [x]…» внутри описания задачи (одной строкой,
    как пишет владелец с веба) не должен затенять настоящую секцию плана —
    маркер распознаётся только в начале строки."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(allow_duplicate=True, text=(
        "Составить таблицу. ## План - [x] пункт из описания - [x] ещё пункт"))
    store.set_plan(t["id"], [
        {"text": "этап 1", "done": True},
        {"text": "этап 2"},
    ])
    p = store.read_task(t["id"])
    plan_items = p.get("plan") or []
    texts = [n["text"] for n in plan_items]
    # план не схлопнулся в один пункт и не вобрал текст описания
    assert "Этап 1" in texts and "Этап 2" in texts
    assert len(texts) == 3  # этап 1, этап 2 + блок проверки
    assert not any("пункт из описания" in x for x in texts)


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
        assert got[0]["text"] == "Изучить контекст"
        assert got[0]["children"][1]["text"] == "Прочитать опыт"
        assert got[1]["children"][0]["children"][0]["text"] == "Тесты"
        assert got[2]["text"] == "Плоский строковый пункт"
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
        # уточнения дорасширяют план (T428): пункты уточнений в плане,
        # блок проверки (T425) — всегда в конце
        clar = [n["text"] for n in t["plan"]
                if n["text"].startswith("Уточнение владельца")]
        assert clar == ["Уточнение владельца: уточнение одно",
                        "Уточнение владельца: уточнение два"]
        assert any(n["text"] == "П1" and not n["done"] for n in t["plan"])
        assert t["plan"][-1]["text"].startswith("Проверка результата")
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
        assert t["plan"][0]["children"][0]["text"] == "Подшаг"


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


def test_plan_gets_verify_block(tmp_path, monkeypatch):
    """Поручение владельца 04.11 (T425): set_plan дополняет план блоком
    «Проверка результата» — критерии успеха и контрольная самопроверка."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        t = c.put(f"/api/tasks/{tid}/plan",
                  json={"plan": [{"text": "шаг 1"}]}).json()
        tail = t["plan"][-1]
        assert tail["text"].startswith("Проверка результата")
        texts = [ch["text"] for ch in tail["children"]]
        assert any("главный" in x.lower() for x in texts)
        assert any("требования" in x.lower() for x in texts)
        assert any("контрольная проверка" in x.lower() for x in texts)
        # блок виден и при перечитывании из файла
        assert store.read_task(tid)["plan"][-1] == tail


def test_plan_verify_block_idempotent(tmp_path, monkeypatch):
    """Повторный PUT плана, где агент сам написал блок проверки, не
    дублирует его; чужой пункт со словом «проверка» не считается блоком."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        plan = [{"text": "шаг"},
                {"text": "Проверка результата (обязательно перед release)",
                 "children": [{"text": "свой пункт"}]}]
        t = c.put(f"/api/tasks/{tid}/plan", json={"plan": plan}).json()
        assert len(t["plan"]) == 2
        assert t["plan"][1]["children"] == [{"text": "Свой пункт", "done": False, "children": []}]
        # пункт «сверка» (не «Проверка результата» с начала строки) не защита
        t = c.put(f"/api/tasks/{tid}/plan",
                  json={"plan": [{"text": "шаг"}, {"text": "сверка результата"}]}).json()
        assert t["plan"][-1]["text"].startswith("Проверка результата")
        assert len(t["plan"]) == 3


def test_delete_plan_stays_empty(tmp_path, monkeypatch):
    """Удаление плана не возвращает блок проверки — план пуст."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "шаг"}]})
        assert c.delete(f"/api/tasks/{tid}/plan").status_code == 200
        assert store.read_task(tid)["plan"] == []

def test_set_plan_merges_and_preserves_done(tmp_path, monkeypatch):
    """Поручение владельца 04.11 (T428): повторный PUT дорасширяет план —
    выполненные пункты не сбрасываются, новые добавляются."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "шаг 1"}, {"text": "шаг 2"},
        ]})
        c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0], "done": True})
        # повторный PUT полного плана с нулевыми галочками (как делал агент)
        t = c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "шаг 1"}, {"text": "шаг 2"}, {"text": "шаг 3"},
        ]}).json()
        assert t["plan"][0]["done"] is True          # галочка сохранена
        assert t["plan"][1]["done"] is False
        assert t["plan"][2]["text"] == "Шаг 3"       # новый пункт добавлен
        # дельта-PUT (только новый пункт) — прежние сохраняются
        t = c.put(f"/api/tasks/{tid}/plan",
                  json={"plan": ["шаг 4"]}).json()
        texts = [n["text"] for n in t["plan"]]
        assert texts[:4] == ["Шаг 1", "Шаг 2", "Шаг 3", "Шаг 4"]
        assert t["plan"][0]["done"] is True


def test_set_plan_replace_drops_old(tmp_path, monkeypatch):
    """replace=true — полная замена; выполненность совпадающих текстов
    всё равно сохраняется."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "старый"}, {"text": "общий"},
        ]})
        c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [1], "done": True})
        t = c.put(f"/api/tasks/{tid}/plan", json={
            "replace": True,
            "plan": [{"text": "общий"}, {"text": "новый"}],
        }).json()
        texts = [n["text"] for n in t["plan"]]
        assert "Старый" not in texts
        assert texts[0] == "Общий" and texts[0 + 0] != "Старый"
        assert t["plan"][0]["done"] is True   # совпавший текст — done сохранён
        assert t["plan"][1]["text"] == "Новый"


def test_owner_note_appends_plan_item(tmp_path, monkeypatch):
    """Уточнение владельца дорасширяет план новым пунктом; заметка агента —
    нет; выполненные пункты не сбрасываются."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "шаг 1"}]})
        c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0], "done": True})
        c.post(f"/api/tasks/{tid}/note", json={"text": "переделай шапку"})
        t = store.read_task(tid)
        clar = [n for n in t["plan"] if n["text"].startswith("Уточнение владельца")]
        assert len(clar) == 1 and clar[0]["done"] is False
        assert clar[0]["text"].endswith("переделай шапку")
        assert t["plan"][0]["text"] == "Шаг 1" and t["plan"][0]["done"] is True
        # заметка агента пункт плана не добавляет
        c.post(f"/api/tasks/{tid}/note",
               json={"text": "отчёт агента", "actor": "agent"})
        t = store.read_task(tid)
        assert len([n for n in t["plan"]
                    if n["text"].startswith("Уточнение владельца")]) == 1

def test_release_done_blocked_by_unchecked_plan(tmp_path, monkeypatch):
    """Release done при невыполненных пунктах плана отклоняется (409, T428
    по уточнению на T427); после честной отметки пунктов release проходит."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "шаг 1"}, {"text": "шаг 2"}]})
        rid = c.post(f"/api/tasks/{tid}/claim",
                     json={"agent": "claude"}).json()["lease"]["run_id"]
        r = c.post(f"/api/tasks/{tid}/release",
                   json={"agent": "claude", "status": "done", "result": "готово",
                         "run_id": rid})
        assert r.status_code == 409
        assert "невыполненных" in r.json()["detail"]
        assert "Шаг 1" in r.json()["detail"]
        # задача не закрыта — агент может доработать план
        assert store.read_task(tid)["status"] == "in_progress"
        # честная отметка ВСЕХ пунктов (включая блок «Проверка результата»,
        # который set_plan добавляет автоматически)
        plan = c.get(f"/api/tasks/{tid}").json()["plan"]
        def all_paths(nodes, path=()):
            for i, n in enumerate(nodes):
                yield list(path) + [i]
                yield from all_paths(n.get("children") or [], list(path) + [i])
        for pth in all_paths(plan):
            c.post(f"/api/tasks/{tid}/plan/toggle",
                   json={"path": pth, "done": True})
        r = c.post(f"/api/tasks/{tid}/release",
                   json={"agent": "claude", "status": "done", "result": "готово",
                         "run_id": rid})
        assert r.status_code == 200
        assert store.read_task(tid)["status"] == "done"


def test_release_done_confirm_unchecked_plan(tmp_path, monkeypatch):
    """Явный confirm_unchecked_plan=true — осознанный обход защиты:
    release done проходит с невыполненным планом."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "не требуется"}]})
        rid = c.post(f"/api/tasks/{tid}/claim",
                     json={"agent": "claude"}).json()["lease"]["run_id"]
        r = c.post(f"/api/tasks/{tid}/release",
                   json={"agent": "claude", "status": "done",
                         "confirm_unchecked_plan": True,
                         "result": "пункт оказался не нужен", "run_id": rid})
        assert r.status_code == 200
        assert store.read_task(tid)["status"] == "done"

def _plan_texts(items, acc=None):
    acc = acc if acc is not None else []
    for n in items:
        acc.append(n["text"])
        _plan_texts(n.get("children") or [], acc)
    return acc


def test_plan_items_start_with_capital(tmp_path, monkeypatch):
    """Поручение владельца 04.11 (T425): каждый пункт плана начинается
    с заглавной буквы — сервер нормализует на входе (_normalize_plan)
    и при чтении (_parse_plan_entries), включая блок проверки."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [
            {"text": "проанализировать код"},
            {"text": "внедрить правку", "children": [
                {"text": "1. добавить тесты"},
                {"text": "«цитата» в начале"},
                {"text": "123 без букв"},
            ]},
        ]})
        texts = _plan_texts(store.read_task(tid)["plan"])
        # первый буквенный символ — заглавный, где буква есть
        for t in texts:
            first_alpha = next((ch for ch in t if ch.isalpha()), None)
            if first_alpha:
                assert first_alpha == first_alpha.upper(), t
        assert "Проанализировать код" in texts
        assert "1. Добавить тесты" in texts
        assert "«Цитата» в начале" in texts


def test_plan_capital_idempotent_put(tmp_path, monkeypatch):
    """Повторный PUT с теми же пунктами в нижнем регистре не создаёт
    дублей: нормализация делает тексты каноничными, done сохраняется."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "задача"}).json()["id"]
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "шаг один"}]})
        # отметим выполненным
        c.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0], "done": True})
        # повторный PUT — тот же пункт в нижнем регистре
        c.put(f"/api/tasks/{tid}/plan", json={"plan": [{"text": "шаг один"}]})
        texts = _plan_texts(store.read_task(tid)["plan"])
        assert texts.count("Шаг один") == 1
        assert texts.count("шаг один") == 0
        top = store.read_task(tid)["plan"]
        assert top[0]["done"] is True

def test_plan_verify_block_includes_intent_requirements(tmp_path, monkeypatch):
    """assistant-001 (12.11): блок проверки получает по пункту на каждое
    обязательное требование intent-карточки; повторный PUT плана
    дубликатов требований не плодит; у задачи без intent — базовый блок."""
    main = _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json=dict(text="большая задача")).json()["id"]
        c.patch(f"/api/tasks/{tid}", json=dict(intent=dict(
            mode="research", goal="анализ",
            requirements=["не коммитить", "свести таблицу"])))
        t = c.put(f"/api/tasks/{tid}/plan",
                  json=dict(plan=[dict(text="шаг 1")])).json()
        texts = [ch["text"] for ch in t["plan"][-1]["children"]]
        assert any("не коммитить" in x for x in texts)
        assert any("свести таблицу" in x for x in texts)
        # повторный PUT — требование не дублируется
        c.put(f"/api/tasks/{tid}/plan", json=dict(plan=[dict(text="шаг 2")]))
        texts = [ch["text"] for ch in
                 store.read_task(tid)["plan"][-1]["children"]]
        assert sum("не коммитить" in x for x in texts) == 1
        # задача без intent — без пунктов «Требование:»
        tid2 = c.post("/api/tasks", json=dict(text="обычная")).json()["id"]
        t2 = c.put(f"/api/tasks/{tid2}/plan",
                   json=dict(plan=[dict(text="шаг")])).json()
        texts2 = [ch["text"] for ch in t2["plan"][-1]["children"]]
        assert not any(x.startswith("Требование:") for x in texts2)

