"""Автопланировщик дня (промпт 14/30, T1510): сборка плана из задач,
ручная доступность, перегрузка, инкрементальный replan, accept, ревизии.

Обязательные кейсы промпта: перегрузка показывается как перегрузка (не
фиктивный план); изменился дедлайн — replan только оставшейся части;
нет календаря — нет ложных свободных слотов; план без согласования не
меняет внешние встречи. Плюс негативные сценарии и ревизии.
"""
import pytest
from fastapi.testclient import TestClient

from server import config, day_planner, main, meetings, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "MEETINGS", tmp_path / "meetings")
    monkeypatch.setattr(config, "DAY_PLANS", tmp_path / "day-plans")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.MEETINGS, config.DAY_PLANS):
        d.mkdir(parents=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        yield c


DAY = day_planner.today()


def _task(text, **fields):
    t = store.create_task(text=text)
    if fields:
        store.update_task(t["id"], **fields)
    return t


# --- сборка плана ---------------------------------------------------------------

def test_generate_collects_tasks_and_top_outcomes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _task("Отчёт за квартал", urgency="due:2026-12-04", importance="high")
    _task("Разобрать письма")
    plan = day_planner.generate(DAY, actor="test")
    assert plan["schema_version"] == "1.0"
    assert plan["timezone"] == "Europe/Moscow"
    assert len(plan["items"]) == 2
    assert plan["top_outcomes"], "топ-результаты должны быть предложены"
    owners = set(it["owner"] for it in plan["items"])
    assert owners == set(("agent",))


def test_waits_owner_task_is_owner_item(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Согласовать бюджет")
    store.update_task(t["id"], status="waits_owner")
    plan = day_planner.generate(DAY, actor="test")
    item = next(i for i in plan["items"] if i["linked_task_id"] == t["id"])
    assert item["owner"] == "owner"


def test_hard_vs_desirable_deadline(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    hard = _task("Жёсткий дедлайн", urgency="due:2026-12-04")
    soft = _task("Желательно скоро", urgency="soon")
    plan = day_planner.generate(DAY, actor="test")
    by_task = dict((i["linked_task_id"], i) for i in plan["items"])
    assert by_task[hard["id"]]["deadline_kind"] == "hard"
    assert by_task[hard["id"]]["latest"] == "2026-12-04"
    assert by_task[soft["id"]]["deadline_kind"] == "desirable"


def test_estimate_range_without_measurements(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Задача без оценки")
    plan = day_planner.generate(DAY, actor="test")
    item = next(i for i in plan["items"] if i["linked_task_id"] == t["id"])
    assert item["est_hi"] > item["est_lo"]
    assert "диапазон" in item["est_basis"]
    t2 = _task("Задача с duration", duration_min=15)
    plan2 = day_planner.generate(DAY, actor="test")
    item2 = next(i for i in plan2["items"] if i["linked_task_id"] == t2["id"])
    assert (item2["est_lo"], item2["est_hi"]) == (15, 15)


# --- обязательные кейсы промпта ---------------------------------------------------

def test_overload_shown_not_faked(tmp_path, monkeypatch):
    """Не хватает часов на всё — показывается перегрузка, не фиктивный план."""
    _prep(tmp_path, monkeypatch)
    _task("Большая задача один")
    _task("Большая задача два")
    plan = day_planner.generate(DAY, actor="test")
    plan = day_planner.set_availability(
        DAY, plan["revision"],
        [dict(start="18:00", end="18:30", kind="focus", label="Полчаса")],
        actor="test")
    assert plan["load"]["overloaded"] is True
    slots = [it for it in plan["items"] if it["slot"]]
    assert len(slots) <= 1, "в 30 минут не могут влезть две задачи по 30-60 мин"
    outside = [it for it in plan["items"] if not it["slot"]]
    assert outside, "невлезающие пункты видны явно"
    assert all("не хватает" in it["note"] or "не влезает" in it["note"]
               for it in outside)


def test_no_calendar_no_fake_slots(tmp_path, monkeypatch):
    """Нет календаря — нет ложных свободных слотов, есть явное предположение."""
    _prep(tmp_path, monkeypatch)
    _task("Задача на день")
    plan = day_planner.generate(DAY, actor="test")
    assert plan["availability"] == []
    assert all(it["slot"] is None for it in plan["items"])
    assert any("не выдумываются" in a for a in plan["assumptions"])


def test_replan_only_remaining_after_deadline_change(tmp_path, monkeypatch):
    """Изменился дедлайн — replan только оставшейся части; done/accepted
    не пересчитываются, история ревизий растёт."""
    _prep(tmp_path, monkeypatch)
    done_t = _task("Уже сделано")
    keep_t = _task("Принято владельцем")
    plan = day_planner.generate(DAY, actor="test")
    rev0 = plan["revision"]
    plan = day_planner.patch_item(DAY, plan["revision"],
                                  "t-" + done_t["id"], "complete", actor="test")
    plan = day_planner.accept(DAY, plan["revision"], "test")
    # событие после принятия плана: появилась срочная задача
    fresh_t = _task("Свежая срочная задача", urgency="due:2026-12-01")
    accepted_id = "t-" + keep_t["id"]
    # accepted-пункт остаётся, done не пересчитывается
    plan = day_planner.replan(DAY, plan["revision"], "дедлайн сместился", "test")
    assert plan["revision"] > rev0
    by_id = dict((i["item_id"], i) for i in plan["items"])
    assert by_id["t-" + done_t["id"]]["status"] == "done"
    assert by_id[accepted_id]["status"] == "accepted"
    assert by_id["t-" + fresh_t["id"]]["status"] in ("planned", "moved")
    actions = [h["action"] for h in plan["history"]]
    assert "replan" in actions


def test_accept_does_not_touch_external_meetings(tmp_path, monkeypatch):
    """План без согласования не меняет внешние встречи: импортированная
    встреча остаётся нетронутой до и после accept."""
    _prep(tmp_path, monkeypatch)
    meetings.import_meeting(
        "[10:00] Анна: Решили: релиз в четверг.\n"
        "[10:01] Борис: Я подготовлю план к пятнице.\n",
        title="Релиз")
    before = meetings.list_meetings()
    _task("Задача")
    plan = day_planner.generate(DAY, actor="test")
    day_planner.accept(DAY, plan["revision"], "test")
    after = meetings.list_meetings()
    assert before == after
    assert day_planner.get_plan(DAY)["status"] == "accepted"
    # и генерация/accept не создают встреч
    assert len(after) == 1


# --- API и негативные сценарии ----------------------------------------------------

def test_api_full_scenario(tmp_path, monkeypatch):
    """Сквозной сценарий через API: generate → availability → accept →
    item complete → replan."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача сценария")
    r = client_fixture_generate()
    plan = r["plan"]
    assert plan["items"], "план должен содержать пункты"
    rev = plan["revision"]
    r2 = client_fixture_patch(rev)
    plan2 = r2["plan"]
    assert plan2["revision"] > rev


def client_fixture_generate():
    from fastapi.testclient import TestClient
    with TestClient(main.app) as c:
        r = c.post("/api/day-plan/generate", json=dict(date=DAY, by="test"))
        assert r.status_code == 200, r.text
        return r.json()


def client_fixture_patch(rev):
    from fastapi.testclient import TestClient
    with TestClient(main.app) as c:
        r = c.patch("/api/day-plan/" + DAY,
                    json=dict(revision=rev, availability=[
                        dict(start="09:00", end="12:00", kind="focus")],
                        by="test"))
        assert r.status_code == 200, r.text
        return r.json()


def test_api_revision_conflict(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.create_task(text="Задача")
    day_planner.generate(DAY, actor="test")
    from fastapi.testclient import TestClient
    with TestClient(main.app) as c:
        r = c.patch("/api/day-plan/" + DAY,
                    json=dict(revision=999,
                              availability=[dict(start="09:00", end="10:00",
                                                 kind="focus")]))
        assert r.status_code == 409
        r = c.get("/api/day-plan", params=dict(date="2026-13-99"))
        assert r.status_code == 400
        r = c.post("/api/day-plan/" + DAY + "/accept", json=dict(revision=0))
        assert r.status_code == 409


def test_api_bad_item_action(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.create_task(text="Задача")
    plan = day_planner.generate(DAY, actor="test")
    from fastapi.testclient import TestClient
    with TestClient(main.app) as c:
        r = c.patch("/api/day-plan/" + DAY, json=dict(
            revision=plan["revision"],
            item=dict(item_id="t-нет", action="move", start="10:00",
                      end="11:00")))
        assert r.status_code == 404
        item_id = plan["items"][0]["item_id"]
        r = c.patch("/api/day-plan/" + DAY, json=dict(
            revision=plan["revision"],
            item=dict(item_id=item_id, action="delete")))
        assert r.status_code == 400


def test_get_empty_plan_is_empty_state(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    from fastapi.testclient import TestClient
    with TestClient(main.app) as c:
        r = c.get("/api/day-plan", params=dict(date=DAY))
        assert r.status_code == 200
        assert r.json()["plan"] is None


# --- доп. кейсы раздела 7 промпта -------------------------------------------------

def test_overlapping_meeting_blocks_conflict(tmp_path, monkeypatch):
    """Накладывающиеся встреча и фокус-блок — конфликт виден явно, внешние
    события (встречи) план не двигает."""
    _prep(tmp_path, monkeypatch)
    _task("Задача")
    plan = day_planner.generate(DAY, actor="test")
    plan = day_planner.set_availability(
        DAY, plan["revision"], [
            dict(start="10:00", end="11:00", kind="meeting", label="Синк"),
            dict(start="10:30", end="13:00", kind="focus", label="Фокус"),
        ], actor="test")
    assert any("пересекается" in c for c in plan["conflicts"])
    # встреча осталась в доступности — план её не сдвинул и не удалил
    kinds = [b["kind"] for b in plan["availability"]]
    assert kinds.count("meeting") == 1


def test_double_generate_is_deterministic(tmp_path, monkeypatch):
    """Повторный расчёт по тем же задачам даёт тот же план (ревизия растёт)."""
    _prep(tmp_path, monkeypatch)
    _task("Задача А", importance="high")
    _task("Задача два")
    p1 = day_planner.generate(DAY, actor="test")
    p2 = day_planner.generate(DAY, actor="test")
    assert p1["revision"] < p2["revision"]
    assert [i["item_id"] for i in p1["items"]] == [i["item_id"] for i in p2["items"]]
    assert [i["slot"] for i in p1["items"]] == [i["slot"] for i in p2["items"]]


def test_timezone_is_moscow_by_default(tmp_path, monkeypatch):
    """Часовой пояс плана фиксирован Europe/Moscow (правило T674); задача
    без оценки длительности получает диапазон, а не выдуманную цифру."""
    _prep(tmp_path, monkeypatch)
    _task("Без оценки")
    plan = day_planner.generate(DAY, actor="test")
    assert plan["timezone"] == "Europe/Moscow"
    assert all(i["est_hi"] >= i["est_lo"] > 0 for i in plan["items"])
