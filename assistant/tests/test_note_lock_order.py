# -*- coding: utf-8 -*-
"""ABBA-дедлок store._WRITE_LOCK <-> leases._LOCK на note-пути (T3241).

note_task/edit_note берут store._WRITE_LOCK и внутри (resume done/blocked
или kind=cancel) зовут leases.force_release -> leases._LOCK. claim/
heartbeat/release берут те же локи в обратном порядке (leases._LOCK ->
store._WRITE_LOCK). Инверсия введена фикс-ом ghost-аренд T2870 (ea278f0,
v44): 04.12.2026 уточнение к done-задаче T3241 зависло навсегда, все
записи в store (создание задач, уточнения) встали в очередь на WRITE.
Канонический порядок везде leases._LOCK -> store._WRITE_LOCK — note-ручки
обязаны его соблюдать."""
import threading
import time

import pytest

from server import config, leases, main, store


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


def _deadlock_scenario(prep, act):
    """Главный поток держит leases._LOCK (как heartbeat/claim), в соседнем
    потоке выполняется note-операция. Пока главный держит leases._LOCK,
    он пробует взять store._WRITE_LOCK с таймаутом: при инверсии порядка
    worker уже сидит на WRITE и ждёт leases._LOCK — дедлок."""
    t = store.create_task(text="задача")
    leases.claim(t["id"], "codex")
    store.update_task(t["id"], status="done")  # resume-ветка с force_release

    outcome = {}

    def worker():
        try:
            act(t["id"])
            outcome["ok"] = True
        except Exception as exc:  # pragma: no cover — диагностика падения
            outcome["err"] = exc

    with leases._LOCK:
        th = threading.Thread(target=worker, daemon=True)
        th.start()
        time.sleep(0.3)  # worker успевает дойти до первого захвата
        got = store._WRITE_LOCK.acquire(timeout=5)
        if got:
            store._WRITE_LOCK.release()
    th.join(timeout=10)
    assert got, "дедлок: note-путь держит store._WRITE_LOCK и ждёт leases._LOCK"
    assert outcome.get("ok"), outcome
    assert store.read_task(t["id"])["status"] == "open"


def test_note_takes_lease_lock_before_write_lock(prep):
    _deadlock_scenario(
        prep,
        lambda tid: main.note_task(tid, {"text": "переделай", "resume": True}))


def test_edit_note_takes_lease_lock_before_write_lock(prep):
    def act(tid):
        store.append_note(tid, "первое уточнение")
        main.edit_note(tid, 0, {"text": "переделай", "kind": "clarify"})

    _deadlock_scenario(prep, act)
