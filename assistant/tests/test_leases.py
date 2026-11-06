import subprocess
import time

import pytest

from server import config, leases, store


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


def _task(text="задача", **kw):
    return store.create_task(text=text, **kw)


def test_claim_is_atomic_and_marks_task(prep):
    t = _task()
    lease = leases.claim(t["id"], "opencode")
    assert lease["agent"] == "opencode"
    task = store.read_task(t["id"])
    assert task["status"] == "in_progress"
    assert task["assignee"] == "opencode"
    assert task["attempts"] == 1
    with pytest.raises(leases.LeaseHeld):
        leases.claim(t["id"], "claude")


def test_claim_rejects_in_progress_task_without_lease(prep):
    t = _task()
    store.update_task(t["id"], status="in_progress", assignee="old-agent")
    with pytest.raises(leases.LeaseHeld, match="in_progress без lease"):
        leases.claim(t["id"], "codex")


def test_heartbeat_extends_and_guards_owner(prep):
    t = _task()
    leases.claim(t["id"], "opencode", lease_s=1)
    before = leases.info(t["id"])["lease_until"]
    hb = leases.heartbeat(t["id"], "opencode", lease_s=600)
    assert hb["lease_until"] > before
    with pytest.raises(leases.LeaseHeld):
        leases.heartbeat(t["id"], "claude")
    store.read_task(t["id"])["lease_until"]


def test_release_only_by_owner(prep):
    t = _task()
    leases.claim(t["id"], "opencode")
    assert leases.release(t["id"], "claude") is False
    assert leases.info(t["id"])["agent"] == "opencode"
    assert leases.release(t["id"], "opencode") is True
    assert leases.info(t["id"]) is None
    task = store.read_task(t["id"])
    assert task["assignee"] == ""


def test_sweep_requeues_expired_lease(prep, monkeypatch):
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 5)
    t = _task()
    leases.claim(t["id"], "opencode", lease_s=1)
    # «прошло время»: lease_until в прошлом, живой pid не спасает
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    assert leases.stale(t["id"]) is True
    touched = leases.sweep()
    assert t["id"] in touched
    task = store.read_task(t["id"])
    assert task["status"] == "open"
    assert task["assignee"] == ""
    assert leases.info(t["id"]) is None


def test_sweep_blocks_after_too_many_attempts(prep, monkeypatch):
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 2)
    t = _task()
    store.update_task(t["id"], attempts=1)
    leases.claim(t["id"], "opencode", lease_s=1)  # attempts -> 2
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    touched = leases.sweep()
    assert t["id"] in touched
    assert store.read_task(t["id"])["status"] == "blocked"


def test_dead_pid_with_live_lease_keeps_task(prep):
    """Ghost-lease (T407/T408, 04.11): sweep НЕ сносит аренду по мёртвому pid,
    пока lease_until жив — pid мог принадлежать короткоживущему процессу-
    помощнику (file-fallback, одноразовый скрипт), а живой агент молчит в
    логе дольше окна активности (фоновые прогоны тестов). Задачу снимает
    только истёкший lease_until."""
    t = _task()
    proc = subprocess.Popen(["true"])
    proc.wait()  # pid уже мёртв
    leases.claim(t["id"], "opencode", lease_s=600, pid=proc.pid)
    assert leases.stale(t["id"]) is False
    touched = leases.sweep()
    assert t["id"] not in touched
    assert leases.info(t["id"]) is not None
    assert store.read_task(t["id"])["status"] == "in_progress"
    # lease_until истёк, лог молчит -> sweep снимает задачу
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    assert leases.stale(t["id"]) is True
    touched = leases.sweep()
    assert t["id"] in touched
    assert store.read_task(t["id"])["status"] == "open"


def test_dead_pid_with_live_log_keeps_lease(prep, monkeypatch):
    """Ghost-lease (T407/T408, 04.11): file-fallback записал owner.json с pid
    короткоживущего процесса-помощника; живой агент продолжает решать и пишет
    свежий runtime-лог. sweep НЕ должен сносить такую аренду, пока lease_until
    не истёк, а при истечении срока — продлить её по живому логу."""
    t = _task()
    proc = subprocess.Popen(["true"])
    proc.wait()  # pid уже мёртв
    leases.claim(t["id"], "opencode", lease_s=600, pid=proc.pid)
    # живой агент пишет в runtime-лог прямо сейчас
    log = config.RUNTIME / f"{t['id']}.log"
    log.write_text("работа идёт", encoding="utf-8")
    assert leases.stale(t["id"]) is False
    touched = leases.sweep()
    assert t["id"] not in touched
    assert leases.info(t["id"]) is not None
    assert store.read_task(t["id"])["status"] == "in_progress"
    # лог замолчал дольше окна активности + lease_until истёк -> sweep снимает
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    import os
    old = time.time() - (config.LEASE_ACTIVITY_S + 10)
    os.utime(log, (old, old))
    assert leases.stale(t["id"]) is True
    touched = leases.sweep()
    assert t["id"] in touched
    assert store.read_task(t["id"])["status"] == "open"


def test_claim_skips_fresh_steal_after_sweep(prep):
    t = _task()
    leases.claim(t["id"], "opencode", lease_s=600)
    # второй агент не может снести свежую аренду и захватить задачу
    with pytest.raises(leases.LeaseHeld):
        leases.claim(t["id"], "codex")


def test_eligible_routing():
    base = {"runner": "", "needs": ""}
    assert leases.eligible(base, "opencode", ["bash", "web"]) is True
    assert leases.eligible({**base, "runner": "claude"}, "opencode", []) is False
    assert leases.eligible({**base, "runner": "claude"}, "claude", []) is True
    assert leases.eligible({**base, "runner": "any"}, "codex", []) is True
    assert leases.eligible({**base, "needs": "mcp"}, "opencode",
                           ["bash", "web"]) is False
    assert leases.eligible({**base, "needs": "mcp"}, "claude",
                           ["mcp"]) is True
    assert leases.eligible({**base, "needs": ["mcp", "bash"]}, "engine",
                           ["bash", "web", "files", "mcp"]) is True


def test_claim_respects_too_many_attempts(prep, monkeypatch):
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 3)
    t = _task()
    store.update_task(t["id"], attempts=3)
    with pytest.raises(leases.TooManyAttempts):
        leases.claim(t["id"], "opencode")
    # краш-цикл: задача честно блокируется, не висит открытой
    assert store.read_task(t["id"])["status"] == "blocked"


# --- Гонки: параллельные claim/heartbeat/sweep ------------------------------

def test_concurrent_claim_only_one_wins(prep):
    """N агентов одновременно захватывают одну задачу — ровно один успех."""
    import concurrent.futures

    t = _task()
    agents = [f"agent{i}" for i in range(8)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
        results = list(ex.map(
            lambda a: (a, _claim_result(t["id"], a)), agents))
    winners = [a for a, ok in results if ok]
    assert len(winners) == 1
    assert store.read_task(t["id"])["assignee"] == winners[0]
    assert store.read_task(t["id"])["attempts"] == 1


def _claim_result(task_id: str, agent: str) -> bool:
    try:
        leases.claim(task_id, agent)
        return True
    except leases.LeaseHeld:
        return False


def test_concurrent_claims_different_tasks_all_win(prep):
    """N агентов на N разных задач — все захватывают без потерь."""
    import concurrent.futures

    ids = [_task(text=f"задача {i}")["id"] for i in range(8)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
        ok = list(ex.map(lambda tid: _claim_result(tid, "opencode"), ids))
    assert all(ok)
    assert len(leases.active()) == 8


def test_concurrent_updates_no_lost_fields(prep):
    """Параллельные update_task по одной задаче не теряют поля (write-lock)."""
    import concurrent.futures

    t = _task()
    def set_field(i: int) -> None:
        store.update_task(t["id"], **{f"f{i}": i})
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
        list(ex.map(set_field, range(8)))
    task = store.read_task(t["id"])
    for i in range(8):
        assert task[f"f{i}"] == i


def test_sweep_does_not_steal_fresh_reclaim(prep, monkeypatch):
    """Sweep снёс протухшую аренду, а агент в этот момент захватил заново —
    sweep обязан увидеть новый owner.json и НЕ трогать статус."""
    t = _task()
    leases.claim(t["id"], "old", lease_s=600)

    def fake_rmtree(path, *a, **kw):
        # имитация: в окне между rmtree и re-check новый агент перезахватил
        from pathlib import Path
        owner = Path(path) / "owner.json"
        owner.write_text('{"agent": "new", "pid": 1, "host": "h", '
                         '"lease_until": "2099-01-01T00:00:00"}', encoding="utf-8")

    monkeypatch.setattr("shutil.rmtree", fake_rmtree)
    monkeypatch.setattr(leases, "stale", lambda tid: True)
    touched = leases.sweep()
    assert touched == []
    task = store.read_task(t["id"])
    assert task["status"] == "in_progress"
    assert leases.info(t["id"])["agent"] == "new"


def test_queue_sweep_requeues_ghost_lease(prep):
    """Призрачная аренда (T044 от 18.10): задача в in_progress с истёкшим
    lease_until, но каталог аренды исчез — leases.sweep() её не видит.
    queue_service.sweep() обязан вернуть задачу в очередь."""
    from server import queue_service
    t = _task()
    leases.claim(t["id"], "opencode", lease_s=600)
    # владелец умер, не оставив lease-каталог: сносим каталог, статус остаётся
    # in_progress с lease_until в прошлом (честная поломка release)
    leases.release(t["id"], "opencode")          # каталог аренды исчез
    store.update_task(t["id"], status="in_progress", assignee="opencode",
                      lease_until="2000-01-01T00:00:00")
    touched = queue_service.sweep()
    assert t["id"] in touched
    task = store.read_task(t["id"])
    assert task["status"] == "open"
    assert task["assignee"] == ""


def test_queue_sweep_ignores_fresh_ghost(prep):
    """Свежая задача без lease-каталога (гонка claim: mkdir ещё не отработал,
    статус уже in_progress) — sweep её НЕ трогает."""
    from server import queue_service
    t = _task()
    store.update_task(t["id"], status="in_progress", assignee="claude",
                      lease_until=store.fmt_dt(__import__("datetime")
                                               .datetime.now(__import__("datetime")
                                                            .timezone.utc)))
    touched = queue_service.sweep()
    assert t["id"] not in touched
    assert store.read_task(t["id"])["status"] == "in_progress"


def test_agent_fail_cooldown_skips_recently_failed(prep, monkeypatch):
    """Анти-дребезг: агент, вернувший задачу open, не получает её снова
    AGENT_FAIL_COOLDOWN_S секунд — задачу возьмёт другой агент (T004)."""
    from server import queue_service
    
    t = store.create_task(text="задача с cooldown")
    leases.claim(t["id"], "opencode")
    queue_service.append_history(t["id"], from_status="open",
                                 to_status="in_progress", actor="opencode",
                                 reason="claim")
    # release open фиксирует неудачу (как роут /release)
    fails = dict(store.read_task(t["id"]).get("agent_fail_at") or {})
    fails["opencode"] = store.now_iso()
    store.update_task(t["id"], status="open", released_open_at=store.now_iso(),
                      agent_fail_at=fails)
    leases.release(t["id"], "opencode")
    # opencode задачу больше не отдают, claude — берёт
    assert queue_service.next_for("opencode", {"bash", "web"}) is None
    got = queue_service.next_for("claude", {"bash", "web"})
    assert got and got["id"] == t["id"]
