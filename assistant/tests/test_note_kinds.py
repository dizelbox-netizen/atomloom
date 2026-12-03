# -*- coding: utf-8 -*-
"""assistant-002 (T744): типы сообщений владельца в чате задачи.

Приёмка из задачи:
- «Что там?» во время работы не порождает новый запуск и пункт плана;
- исправление одного требования не повторяет уже завершённые независимые
  шаги (выполненные пункты плана сохраняются);
- старое согласие (решение) маркируется и обрабатывается как уточнение;
- отмена подтверждается состоянием остановки (dropped).
"""
import pytest
from fastapi.testclient import TestClient

from server import config, main, note_kind, store


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.KNOWLEDGE, config.CONTEXT, config.SKILLS):
        d.mkdir(parents=True)
    return TestClient(main.app)


def _mk_task(client, text="тестовая задача", plan=None):
    r = client.post("/api/tasks", json={"text": text, "source": "web"})
    assert r.status_code == 200, r.text
    t = r.json()
    if plan is not None:
        client.put("/api/tasks/%s/plan" % t["id"], json={"plan": plan})
    return t["id"]


# --- авто-детект (note_kind.detect_kind) ---

def test_detect_status_questions():
    assert note_kind.detect_kind("Что там?") == "status"
    assert note_kind.detect_kind("как дела") == "status"
    assert note_kind.detect_kind("какой статус по задаче") == "status"
    assert note_kind.detect_kind("когда будет готово?") == "status"
    assert note_kind.detect_kind("есть ли новости") == "status"


def test_detect_cancel_explicit():
    assert note_kind.detect_kind("Отмени задачу") == "cancel"
    assert note_kind.detect_kind("закрой эту задачу") == "cancel"
    assert note_kind.detect_kind("прекрати") == "cancel"
    assert note_kind.detect_kind("стоп") == "cancel"
    assert note_kind.detect_kind("стоп!") == "cancel"


def test_detect_conservative_unknown():
    # неопознанное — уточнение (None): прежнее поведение
    assert note_kind.detect_kind("Поменяй пункт 3: делай через JSON") is None
    assert note_kind.detect_kind("не отменяй, доделай отчёт") is None
    assert note_kind.detect_kind("стоп, а ещё добавь пункт 4") is None
    assert note_kind.detect_kind("долго ещё? заодно поменяй приоритет "
                                 "и добавь проверку логов в план") is None
    assert note_kind.detect_kind("") is None


def test_tagged_markers():
    assert note_kind.tagged("текст", "clarify") == "текст"
    assert note_kind.tagged("текст", "chat") == "[обсуждение] текст"
    assert note_kind.tagged("текст", "cancel") == "[отмена] текст"


# --- поведение note_task по типам ---

def test_status_note_no_restart_no_plan(client):
    """«Что там?» во время работы: не пункт плана, не сброс попыток,
    не перезапуск (owner_notes не растёт), ответ из фактов появился."""
    tid = _mk_task(client, plan=[{"text": "Шаг 1", "done": True},
                                 {"text": "Шаг 2"}])
    client.patch("/api/tasks/%s" % tid, json={"status": "in_progress"})
    store.update_task(tid, attempts=2)
    n0 = client.get("/api/tasks/%s/notes-count" % tid).json()["owner_notes"]

    r = client.post("/api/tasks/%s/note" % tid, json={"text": "Что там?"})
    assert r.status_code == 200
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "in_progress"           # не реоупенилась
    assert t["attempts"] == 2                     # попытки не сброшены
    texts = " | ".join(p["text"] for p in t["plan"])
    assert "Уточнение владельца" not in texts     # план не вырос
    assert any(p["text"] == "Шаг 1" and p["done"] for p in t["plan"])
    assert client.get("/api/tasks/%s/notes-count" % tid).json()["owner_notes"] == n0
    # авто-ответ из фактов — заметкой агента
    assert any("[агент] 📊 Статус: in_progress" in n for n in t["notes"])


def test_auto_detect_status_without_kind(client):
    """Голос/старые клиенты без kind: «что там?» детектится как статус."""
    tid = _mk_task(client)
    client.patch("/api/tasks/%s" % tid, json={"status": "in_progress"})
    client.post("/api/tasks/%s/note" % tid, json={"text": "как дела?"})
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "in_progress"
    assert any("[статус] как дела?" in n for n in t["notes"])
    assert any("[агент] 📊" in n for n in t["notes"])


def test_clarify_keeps_old_behavior(client):
    """Уточнение — прежнее поведение: пункт плана, сброс попыток, resume.
    Выполненные независимые шаги (галочки плана) НЕ сбрасываются."""
    tid = _mk_task(client, plan=[{"text": "Шаг 1", "done": True},
                                 {"text": "Шаг 2"}])
    client.patch("/api/tasks/%s" % tid, json={"status": "done"})
    store.update_task(tid, attempts=3)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "Пункт 3: делай через JSON, не через CSV"})
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "open"                  # реоупенилась
    assert t["attempts"] == 0                     # счётчик сброшен
    texts = [p["text"] for p in t["plan"]]
    assert any("Уточнение владельца" in x for x in texts)   # план вырос
    assert any(p["text"] == "Шаг 1" and p["done"] for p in t["plan"])


def test_decision_marked_and_resumes(client):
    """Решение владельца маркируется [решение] и применяется как уточнение."""
    tid = _mk_task(client)
    client.patch("/api/tasks/%s" % tid, json={"status": "blocked"})
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "да, делаем вариант Б", "kind": "decision"})
    assert r.status_code == 200
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "open"
    assert any("[решение] да, делаем вариант Б" in n for n in t["notes"])
    assert any("Уточнение владельца" in p["text"] for p in t["plan"])


def test_cancel_dropped_is_stop_state(client):
    """Отмена подтверждается состоянием остановки: dropped (из open и
    in_progress), история фиксирует отмену."""
    tid = _mk_task(client)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "отмени", "kind": "cancel"})
    assert client.get("/api/tasks/%s" % tid).json()["status"] == "dropped"

    tid2 = _mk_task(client, text="вторая задача")
    # T2870: cancel при живой аренде обязан снять её — иначе реоупен
    # уточнением оставляет задачу невидимой для next до lease_until
    from server import leases as leases_mod
    leases_mod.claim(tid2, "claude")  # open -> in_progress, аренда жива
    client.post("/api/tasks/%s/note" % tid2,
                json={"text": "закрой задачу", "kind": "cancel"})
    t2 = client.get("/api/tasks/%s" % tid2).json()
    assert t2["status"] == "dropped"
    assert leases_mod.info(tid2) is None
    assert t2["assignee"] == ""
    hist = client.get("/api/tasks/%s" % tid2).json()["history"]
    assert any("отмена" in h.get("reason", "") for h in hist)


def test_cancel_not_repeated_after_done(client):
    """Повторная отмена решённой задачи статус не меняет."""
    tid = _mk_task(client)
    client.patch("/api/tasks/%s" % tid, json={"status": "done"})
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "отмени", "kind": "cancel"})
    assert client.get("/api/tasks/%s" % tid).json()["status"] == "done"


def test_chat_does_not_resume(client):
    """Обсуждение не возобновляет задачу и уточнением не считается."""
    tid = _mk_task(client)
    client.patch("/api/tasks/%s" % tid, json={"status": "done"})
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "спасибо, было полезно", "kind": "chat"})
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "done"
    assert not any("Уточнение владельца" in p["text"] for p in t["plan"])
    nc = client.get("/api/tasks/%s/notes-count" % tid).json()
    assert nc["owner_notes"] == 0                 # [обсуждение] — не уточнение


def test_notes_count_excludes_markers(client):
    """[статус]/[обсуждение]/[отмена] не считаются уточнениями владельца —
    цикл решателя из-за них не перезапускается."""
    tid = _mk_task(client)
    client.post("/api/tasks/%s/note" % tid, json={"text": "вопрос 1"})
    client.post("/api/tasks/%s/note" % tid, json={"text": "а", "kind": "status"})
    client.post("/api/tasks/%s/note" % tid, json={"text": "б", "kind": "chat"})
    client.post("/api/tasks/%s/note" % tid, json={"text": "в", "kind": "cancel"})
    client.post("/api/tasks/%s/note" % tid, json={"text": "вопрос 2"})
    nc = client.get("/api/tasks/%s/notes-count" % tid).json()
    assert nc["notes"] == 6    # 5 заметок владельца + авто-ответ статуса
    assert nc["owner_notes"] == 2


def test_bad_kind_rejected(client):
    tid = _mk_task(client)
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "текст", "kind": "неизвестный"})
    assert r.status_code == 400


def test_agent_note_kind_ignored(client):
    """Заметка агента не типизируется и уточнением не считается."""
    tid = _mk_task(client)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "отчёт", "actor": "agent", "kind": "cancel"})
    t = client.get("/api/tasks/%s" % tid).json()
    assert t["status"] == "open"
    assert any("[агент] отчёт" in n for n in t["notes"])


@pytest.mark.parametrize("text", [
    "Отмени только отправку, продолжи анализ",
    "Останови публикацию, но подготовь черновик",
    "Отмена заказов: проверь обработку",
    "Отменить отправку письма",
    "Закрой вкладку и продолжи проверку",
    "Отмени задачу? Я пока обсуждаю варианты",
])
def test_partial_or_discussed_cancel_is_not_a_task_cancellation(text):
    assert note_kind.detect_kind(text) is None


@pytest.mark.parametrize("text", ["Отмени всю задачу, пожалуйста", "Пожалуйста, останови задачу",
                                  "остановите выполнение задачи", "отмена!"])
def test_clear_whole_task_cancellation_is_recognized(text):
    assert note_kind.detect_kind(text) == "cancel"


@pytest.mark.parametrize("text", ["Статус", "Прогресс?", "Как дела с проверкой?",
                                  "Что по статусу отменённого заказа?"])
def test_status_nouns_do_not_look_like_new_commands(text):
    assert note_kind.detect_kind(text) == "status"


@pytest.mark.parametrize("text", ["Что там? Не отправляй письмо", "Как дела? Без публикации",
                                  "Когда будет готово? Сохрани только черновик",
                                  "Что там? Не перезапускай работу", "Как дела? Не меняй исходники",
                                  "Как дела? Начни следующий этап"])
def test_status_with_new_constraint_remains_a_clarification(text):
    assert note_kind.detect_kind(text) is None


def _task(client, tid):
    return client.get("/api/tasks/%s" % tid).json()


def _flat_plan(items):
    out = []
    for item in items:
        out.append(item)
        out.extend(_flat_plan(item.get("children") or []))
    return out


@pytest.mark.parametrize("text", ["отмени задачу", "Как дела?", "стоп"])
def test_agent_report_cannot_become_owner_control(client, text):
    tid = _mk_task(client, plan=[{"text": "Готовый шаг", "done": True}])
    intent = {"goal": "Исследовать", "mode": "research", "constraints": ["Не публиковать"]}
    store.update_task(tid, status="in_progress", attempts=2, run_id="same-run", intent=intent)
    before = _task(client, tid)
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": text, "actor": "agent", "kind": "cancel",
                          "intent": {"mode": "execute", "constraints": []}})
    assert r.status_code == 200
    task = _task(client, tid)
    assert task["status"] == "in_progress"
    assert task["attempts"] == 2 and task["run_id"] == "same-run"
    assert task["intent"] == intent
    assert task["plan"] == before["plan"]
    assert client.get("/api/tasks/%s/notes-count" % tid).json()["owner_notes"] == 0


def test_partial_cancel_is_an_active_requirement_not_a_stopped_task(client):
    tid = _mk_task(client, plan=[{"text": "Исследование готово", "done": True}])
    original = {"goal": "Подготовить отчёт", "constraints": ["Не изменять production"]}
    store.update_task(tid, status="in_progress", intent=original, run_id="same-run")
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "Отмени только отправку, продолжи анализ"})
    assert r.status_code == 200
    task = _task(client, tid)
    assert task["status"] == "in_progress" and task["run_id"] == "same-run"
    assert task["intent"]["constraints"] == original["constraints"]
    assert any("Отмени только отправку" in r for r in task["intent"]["requirements"])
    assert any(p["text"] == "Исследование готово" and p["done"] for p in task["plan"])


@pytest.mark.parametrize("kind", ["status", "chat"])
def test_edit_non_action_note_preserves_kind_goal_and_progress(client, kind):
    tid = _mk_task(client, plan=[{"text": "Готовый шаг", "done": True}])
    client.post("/api/tasks/%s/note" % tid, json={"text": "первое сообщение", "kind": kind})
    intent = {"goal": "Исходная цель", "constraints": ["Не отправлять"]}
    store.update_task(tid, status="done", attempts=3, intent=intent, run_id="same-run")
    before = _task(client, tid)
    r = client.patch("/api/tasks/%s/note/0" % tid, json={"text": "уточнённый текст обсуждения"})
    assert r.status_code == 200
    task = _task(client, tid)
    assert task["status"] == "done"
    assert task["attempts"] == 3 and task["run_id"] == "same-run"
    assert task["intent"] == intent and task["plan"] == before["plan"]
    assert note_kind.stored_kind(task["notes"][0]) == kind
    assert client.get("/api/tasks/%s/notes-count" % tid).json()["owner_notes"] == 0


def test_edit_scope_replaces_linked_intent_requirement_and_plan(client):
    tid = _mk_task(client, plan=[{"text": "Собрать источники", "done": True}])
    original = {"goal": "Отчёт", "requirements": ["Указать источники"],
                "constraints": ["Не публиковать", "Не менять исходники"], "changes": ["Постановка"]}
    store.update_task(tid, intent=original)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "Подготовь таблицу CSV", "kind": "scope"})
    r = client.patch("/api/tasks/%s/note/0" % tid, json={"text": "Подготовь таблицу JSON"})
    assert r.status_code == 200
    task = _task(client, tid)
    assert task["intent"]["goal"] == "Отчёт"
    assert task["intent"]["constraints"] == original["constraints"]
    assert "CSV" not in str(task["intent"])
    assert any("JSON" in requirement for requirement in task["intent"]["requirements"])
    assert "Постановка" in task["intent"]["changes"]
    flattened = _flat_plan(task["plan"])
    assert not any("CSV" in p["text"] for p in flattened)
    assert any(p["text"] == "Собрать источники" and p["done"] for p in flattened)
    assert len([p for p in flattened if p["text"].startswith("Уточнение владельца")]) == 1
    client.patch("/api/tasks/%s/note/0" % tid, json={"text": "Подготовь таблицу HTML"})
    after = _task(client, tid)
    assert "JSON" not in str(after["intent"])
    assert not any("JSON" in p["text"] for p in _flat_plan(after["plan"]))


def test_edit_one_of_duplicate_requirements_keeps_the_other_source(client):
    tid = _mk_task(client)
    for _ in range(2):
        client.post("/api/tasks/%s/note" % tid, json={"text": "Нужен CSV", "kind": "scope"})
    client.patch("/api/tasks/%s/note/0" % tid, json={"text": "Нужен JSON"})
    requirements = _task(client, tid)["intent"]["requirements"]
    assert any("CSV" in r for r in requirements)
    assert any("JSON" in r for r in requirements)


def test_explicit_intent_changes_goal_but_retains_original_constraints(client):
    tid = _mk_task(client)
    store.update_task(tid, intent={"goal": "Исследование", "scope": "API", "mode": "research",
                                   "requirements": ["CSV"], "constraints": ["Не публиковать"]})
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "Нужен отчёт JSON", "kind": "scope",
                          "intent": {"goal": "Отчёт", "scope": "Локальные данные",
                                     "requirements": ["JSON"], "constraints": ["Не менять БД"]}})
    assert r.status_code == 200
    intent = _task(client, tid)["intent"]
    assert intent["goal"] == "Отчёт" and intent["scope"] == "Локальные данные"
    assert intent["mode"] == "research"
    assert intent["constraints"] == ["Не публиковать", "Не менять БД"]
    assert "CSV" not in intent["requirements"] and "JSON" in intent["requirements"]


def test_decision_does_not_remove_constraints_or_expand_execution_mode(client):
    tid = _mk_task(client)
    store.update_task(tid, status="blocked", intent={"goal": "Черновик", "mode": "research",
                                                    "constraints": ["Ничего не отправлять"]})
    client.post("/api/tasks/%s/note" % tid, json={"text": "Да, вариант Б", "kind": "decision"})
    task = _task(client, tid)
    assert task["status"] == "open"
    assert task["intent"]["mode"] == "research"
    assert task["intent"]["constraints"] == ["Ничего не отправлять"]


def test_explicit_ui_kind_still_overrides_text_detection(client):
    tid = _mk_task(client)
    store.update_task(tid, status="done", attempts=4)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "Добавь проверку", "kind": "status"})
    task = _task(client, tid)
    assert task["status"] == "done" and task["attempts"] == 4
    assert not task.get("intent")
    client.post("/api/tasks/%s/note" % tid, json={"text": "Что там?", "kind": "clarify"})
    assert any(r.endswith("Что там?") for r in _task(client, tid)["intent"]["requirements"])


def test_invalid_intent_is_rejected_before_note_or_progress_is_changed(client):
    tid = _mk_task(client)
    before = _task(client, tid)
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "Нужен JSON", "intent": {"requirements": "JSON"}})
    assert r.status_code == 400
    after = _task(client, tid)
    assert after["notes"] == before["notes"] and after["rev"] == before["rev"]


def test_owner_literal_agent_marker_is_not_an_agent_note(client):
    tid = _mk_task(client)
    client.post("/api/tasks/%s/note" % tid,
                json={"text": "В отчёте не должно быть маркера [агент]", "kind": "clarify"})
    r = client.patch("/api/tasks/%s/note/0" % tid, json={"text": "Нужен чистый отчёт"})
    assert r.status_code == 200


def test_structured_intent_preserves_change_sources(client):
    tid = _mk_task(client)
    store.update_task(tid, intent={"goal": "Отчёт", "changes": ["Постановка владельца"]})
    r = client.post("/api/tasks/%s/note" % tid,
                    json={"text": "Нужна сводная таблица", "kind": "scope",
                          "intent": {"changes": ["Новое решение владельца"]}})
    assert r.status_code == 200
    changes = _task(client, tid)["intent"]["changes"]
    assert "Постановка владельца" in changes
    assert "Новое решение владельца" in changes
    assert any("scope" in c and "Нужна сводная таблица" in c for c in changes)


def test_owner_updates_uses_current_version_and_excludes_non_action_notes():
    task = {"notes": [
        "2026-11-17T12:00:00: [агент] Отмени задачу",
        "2026-11-17T12:00:01: [статус] Что там?",
        "2026-11-17T12:00:02: [обсуждение] Спасибо",
        "2026-11-17T12:00:03: [отмена] Стоп",
        "2026-11-17T12:00:04: [registry:report] Отчёт",
        "2026-11-17T12:00:05: [объём] Нужен JSON (изменено 2026-11-17T12:01:00)",
        "2026-11-17T12:00:06: Что там?",
    ]}
    updates = note_kind.owner_updates(task)
    assert updates == [
        {"index": 5, "kind": "scope", "text": "Нужен JSON", "at": "2026-11-17T12:01:00"},
        {"index": 6, "kind": "clarify", "text": "Что там?", "at": "2026-11-17T12:00:06"},
    ]


def test_deleting_clarification_removes_only_linked_requirement_and_plan(client):
    tid = _mk_task(client, plan=[{"text": "Независимый шаг", "done": True}])
    store.update_task(tid, intent={"goal": "Отчёт", "constraints": ["Не публиковать"]})
    client.post("/api/tasks/%s/note" % tid, json={"text": "Нужен CSV", "kind": "scope"})
    store.update_task(tid, status="in_progress", attempts=2, run_id="same-run")
    r = client.delete("/api/tasks/%s/note/0" % tid)
    assert r.status_code == 200
    task = _task(client, tid)
    assert task["intent"]["constraints"] == ["Не публиковать"]
    assert "CSV" not in str(task["intent"])
    assert not any("CSV" in item["text"] for item in _flat_plan(task["plan"]))
    assert any(item["text"] == "Независимый шаг" and item["done"] for item in task["plan"])
    assert task["status"] == "in_progress" and task["run_id"] == "same-run"
    assert task["attempts"] == 2


def test_sequential_edits_and_deletes_track_shifted_note_indexes(client):
    tid = _mk_task(client)
    store.update_task(tid, intent={"goal": "Отчёт", "constraints": ["Не менять исходники"]})
    for text in ["Первый формат CSV", "Второй формат JSON"]:
        client.post("/api/tasks/%s/note" % tid, json={"text": text, "kind": "scope"})
    client.patch("/api/tasks/%s/note/1" % tid, json={"text": "Второй формат HTML"})
    client.delete("/api/tasks/%s/note/0" % tid)
    client.patch("/api/tasks/%s/note/0" % tid, json={"text": "Окончательный формат PDF"})
    task = _task(client, tid)
    assert len(task["notes"]) == 1
    assert task["intent"]["constraints"] == ["Не менять исходники"]
    assert not any(old in str(task["intent"]) for old in ["CSV", "JSON", "HTML"])
    assert any("PDF" in r for r in task["intent"]["requirements"])
    assert note_kind.owner_updates(task)[0]["index"] == 0
    assert not any(old in str(task["plan"]) for old in ["CSV", "JSON", "HTML"])
    client.delete("/api/tasks/%s/note/0" % tid)
    final = _task(client, tid)
    assert final["intent"]["requirements"] == []
    assert final["intent"]["constraints"] == ["Не менять исходники"]


def test_deleting_one_duplicate_keeps_remaining_requirement_and_plan(client):
    tid = _mk_task(client)
    for _ in range(2):
        client.post("/api/tasks/%s/note" % tid, json={"text": "Нужен CSV", "kind": "scope"})
    client.delete("/api/tasks/%s/note/0" % tid)
    task = _task(client, tid)
    assert any("CSV" in r for r in task["intent"]["requirements"])
    assert any("CSV" in p["text"] for p in _flat_plan(task["plan"]))


def test_deleting_discussion_does_not_create_an_intent_card(client):
    tid = _mk_task(client)
    client.post("/api/tasks/%s/note" % tid, json={"text": "Спасибо", "kind": "chat"})
    client.delete("/api/tasks/%s/note/0" % tid)
    assert not _task(client, tid).get("intent")
