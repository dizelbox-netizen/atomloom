import subprocess
import time
import os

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


def test_update_drains_new_loop_claims_but_keeps_existing_lease(prep):
    running, queued = _task("Уже выполняется"), _task("Ожидает выдачи")
    active = leases.claim(running["id"], "claude", managed_loop=True, pid=os.getpid())
    marker = config.RUNTIME / "service-restart.pending"
    marker.write_text(f"{os.getpid()} {int(time.time())+60}\n")
    with pytest.raises(leases.LeaseHeld, match="Обновление"):
        leases.claim(queued["id"], "codex", managed_loop=True, pid=os.getpid())
    assert store.read_task(queued["id"])["status"] == "open"
    leases.heartbeat(running["id"], "claude", run_id=active["run_id"])
    leases.release(running["id"], "claude", run_id=active["run_id"])
    for stale in ("", "bad marker", f"{os.getpid()} 1", f"0 {int(time.time())+60}"):
        marker.write_text(stale)
        assert not leases.restart_waiting()
    assert leases.claim(queued["id"], "codex", managed_loop=True, pid=os.getpid())["agent"] == "codex"


def test_claim_reports_pre_claim_status(prep):
    """T639: claim возвращает from_status, зафиксированный до перезаписи
    статуса — иначе история всегда показывает «from: in_progress», даже
    когда задачу взяли из open (reopen через PATCH выглядел беспричинным)."""
    t = _task()
    lease = leases.claim(t["id"], "opencode")
    assert lease["from_status"] == "open"
    leases.release(t["id"], "opencode", run_id=lease["run_id"])
    store.update_task(t["id"], status="open")
    lease2 = leases.claim(t["id"], "claude")
    # reopen вернул задачу в open — claim обязан показать именно open,
    # а не уже перезаписанный in_progress (прежний баг T639)
    assert lease2["from_status"] == "open"


def test_claim_rejects_in_progress_task_without_lease(prep):
    t = _task()
    store.update_task(t["id"], status="in_progress", assignee="old-agent")
    with pytest.raises(leases.LeaseHeld, match="in_progress без lease"):
        leases.claim(t["id"], "codex")


def test_heartbeat_extends_and_guards_owner(prep):
    t = _task()
    lease = leases.claim(t["id"], "opencode", lease_s=1)
    before = leases.info(t["id"])["lease_until"]
    hb = leases.heartbeat(t["id"], "opencode", lease_s=600,
                          run_id=lease["run_id"])
    assert hb["lease_until"] > before
    with pytest.raises(leases.LeaseHeld):
        leases.heartbeat(t["id"], "claude")
    store.read_task(t["id"])["lease_until"]


def test_heartbeat_release_accept_base_agent_name(prep):
    """T592: цикл держит аренду с суффиксом слота (opencode#1), а ручные
    вызовы агента идут с базовым именем (agent=opencode) - они не должны
    отбиваться 409 и порождать ложные зомби-алерты владельцу."""
    t = _task()
    lease = leases.claim(t["id"], "opencode#1", lease_s=1)
    before = leases.info(t["id"])["lease_until"]
    hb = leases.heartbeat(t["id"], "opencode", lease_s=600,
                          run_id=lease["run_id"])
    assert hb["lease_until"] > before
    assert leases.info(t["id"])["agent"] == "opencode#1"
    # чужой агент по-прежнему отвергается
    with pytest.raises(leases.LeaseHeld):
        leases.heartbeat(t["id"], "claude")
    with pytest.raises(leases.LeaseHeld):
        leases.heartbeat(t["id"], "opencode#2")
    # release с базовым именем снимает аренду слота
    assert leases.release(t["id"], "opencode",
                          run_id=lease["run_id"]) is True
    assert leases.info(t["id"]) is None


def test_release_only_by_owner(prep):
    t = _task()
    leases.claim(t["id"], "opencode")
    rid = leases.info(t["id"])["run_id"]
    assert leases.release(t["id"], "claude") is False
    assert leases.info(t["id"])["agent"] == "opencode"
    assert leases.release(t["id"], "opencode", run_id=rid) is True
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


def test_sweep_recovers_dead_local_loop_without_interrupting_live_worker(prep, monkeypatch):
    tid = _task()["id"]
    lease = leases.claim(tid, "opencode", pid=9001, lease_s=1800, managed_loop=True)
    rid = lease["run_id"]
    owner = leases._read_owner(tid)
    owner["started"] = "2000-01-01T00:00:00"
    leases._write_owner(tid, owner)
    alive = set()
    monkeypatch.setattr(leases.procs, "pid_alive", lambda pid: pid in alive)
    assert not leases.stale(tid)  # PID исполнителя ещё не известен
    leases.heartbeat(tid, "opencode", run_id=rid, worker_pid=9002)
    alive.add(9002)
    store.append_log(tid, "Последняя запись исполнителя")
    assert not leases.stale(tid)
    assert leases.sweep() == []
    alive.clear()
    assert leases.stale(tid)
    assert leases.sweep() == [tid]
    assert store.read_task(tid)["status"] == "open"
    assert leases.info(tid) is None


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
    log = config.LOGS / f"{t['id']}.log"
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


# --- Снятие runner при probe-простое (решение владельца 17.11, T1058) -------

def _set_probe_stall(streak_s: float, gap_s: int = 600,
                     agent: str = "claude#1", base: str = "claude",
                     ok_ago: float | None = None,
                     in_backoff: bool = True, now: float | None = None) -> float:
    """Рисует артефакты цикла agent-loop.sh в config.RUNTIME: полосу
    probe-сбоев длиной streak_s в журнале сбоев, активный бэкофф
    (probe-until) и опционально свежий успех (ok-until возрастом ok_ago)."""
    now = time.time() if now is None else now
    lines = []
    t = now - streak_s
    while t <= now:
        lines.append(time.strftime("%Y-%m-%dT%H:%M:%S%z", time.localtime(t))
                     + f" {agent} Error: Unexpected error")
        t += gap_s
    (config.LOGS / "agent-loop-probe-fails.log").write_text(
        "\n".join(lines) + "\n", encoding="utf-8")
    if in_backoff:
        (config.RUNTIME / f"agent-loop-{base}.probe-until").write_text(
            str(now + 600), encoding="utf-8")
    if ok_ago is not None:
        okf = config.RUNTIME / f"agent-loop-{base}.ok-until"
        okf.write_text(str(now + 600), encoding="utf-8")
        old = now - ok_ago
        os.utime(okf, (old, old))
    return now


def test_probe_stall_takeover_allows_other_agents(prep):
    """Решение владельца (17.11, T1058): runner-задачи агента, стоящего в
    probe-простое дольше 2 ч, может снять другой агент; проверка needs при
    снятии сохраняется — без нужной возможности чужую задачу не берём."""
    _set_probe_stall(streak_s=3 * 3600)
    task = {"runner": "claude", "needs": ""}
    assert leases.probe_stall_s("claude") >= config.PROBE_STALL_TAKEOVER_S
    assert leases.eligible(task, "opencode", ["bash", "web"]) is True
    assert leases.eligible(task, "claude", []) is True
    assert leases.eligible({**task, "needs": "mcp"}, "opencode",
                           ["bash", "web"]) is False
    assert leases.eligible({**task, "needs": "mcp"}, "claude",
                           ["mcp"]) is True


def test_probe_stall_short_keeps_runner_pinned(prep):
    """Простой короче порога — runner по-прежнему закреплён."""
    _set_probe_stall(streak_s=30 * 60)
    assert leases.probe_stall_s("claude") < config.PROBE_STALL_TAKEOVER_S
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "opencode", []) is False


def test_probe_stall_interrupted_no_takeover(prep):
    """Полоса сбоев оборвана (последний ретрай давно — цикл ожил или умер):
    простоя нет, чужих к runner-задачам не пускаем."""
    now = time.time()
    _set_probe_stall(streak_s=3 * 3600, now=now - 4 * 3600)
    assert leases.probe_stall_s("claude") == 0.0
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "opencode", []) is False


def test_probe_stall_recovered_ok_until_no_takeover(prep):
    """Свежий ok-until (probe недавно проходил) обрывает полосу сбоев —
    простоя нет даже при длинном журнале сбоев."""
    _set_probe_stall(streak_s=3 * 3600, ok_ago=60)
    assert leases.probe_stall_s("claude") == 0.0
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "opencode", []) is False


def test_probe_stall_without_backoff_no_takeover(prep):
    """Журнал сбоев есть, но активного бэкоффа (probe-until) нет — цикл не
    в простое, takeover не включается."""
    _set_probe_stall(streak_s=3 * 3600, in_backoff=False)
    assert leases.probe_stall_s("claude") == 0.0
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "opencode", []) is False


def test_probe_stall_quota_backoff_no_takeover(prep):
    """Квотный бэкофф (ретрай раз в 6 ч, окно probe-until = now+21600) —
    takeover НЕ включается, как бы длинна ни была полоса сбоев (ревью F001:
    у квотного простоя есть дата сброса, он не транзиентный сбой шлюза)."""
    now = time.time()
    _set_probe_stall(streak_s=3 * 3600, now=now)
    (config.RUNTIME / "agent-loop-claude.probe-until").write_text(
        str(now + 21600), encoding="utf-8")  # квотное окно вместо обычного
    assert leases.probe_stall_s("claude") == 0.0
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "opencode", []) is False


def test_probe_stall_takeover_not_for_engine(prep):
    """Takeover не открывает очередь движку (ревью F002): engine решает
    только подзадачи без runner — инвариант «очередь — локальные агенты»."""
    _set_probe_stall(streak_s=3 * 3600)
    assert leases.eligible({"runner": "claude", "needs": ""},
                           "engine", ["bash", "web", "mcp"]) is False
    assert leases.eligible({"runner": "any", "needs": ""},
                           "engine", ["bash", "web", "mcp"]) is False
    # подзадачи без runner движок берёт, как и раньше
    assert leases.eligible({"needs": ""},
                           "engine", ["bash", "web", "mcp"]) is True


# --- Разовый алерт о probe-шторме (2026-11-25-T1418) -------------------------

def test_probe_storm_alert_fires_once_per_storm(prep):
    """Шторм (непрерывный probe-простой дольше порога): алерт приходит
    РОВНО ОДИН — повторные вызовы в пределах кулдауна молчат, шторм после
    паузы длиннее кулдауна алертуется заново."""
    now = _set_probe_stall(streak_s=45 * 60)
    text = leases.probe_storm_alert(now=now)
    assert "claude" in text
    # повторные тики в кулдаун — тишина (не спамить)
    assert leases.probe_storm_alert(now=now + 60) == ""
    assert leases.probe_storm_alert(now=now + 30 * 60) == ""
    # шторм после паузы длиннее кулдауна: свежая полоса сбоев (старая давно
    # оборвана — ретраи не шли) — снова один алерт
    now2 = _set_probe_stall(streak_s=45 * 60, now=now + 5 * 3600)
    text2 = leases.probe_storm_alert(now=now2)
    assert "claude" in text2
    assert leases.probe_storm_alert(now=now2 + 60) == ""


def test_probe_storm_alert_silent_on_clean_day(prep):
    """Чистый день (нет журнала сбоев) и короткая полоса ниже порога —
    тишина, маркер не пишется."""
    assert leases.probe_storm_alert() == ""
    assert not (config.RUNTIME / "probe-storm-alert.last").exists()
    now = _set_probe_stall(streak_s=10 * 60)  # меньше порога 30 мин
    assert leases.probe_storm_alert(now=now) == ""
    assert not (config.RUNTIME / "probe-storm-alert.last").exists()


def test_probe_storm_alert_picks_longest_agent(prep):
    """Шторм у нескольких агентов — алерт называет самого простаивающего."""
    now_ = time.time()
    _set_probe_stall(streak_s=45 * 60, agent="claude#1",
                     base="claude", now=now_)
    _set_probe_stall(streak_s=90 * 60, agent="opencode#1",
                     base="opencode", now=now_)
    text = leases.probe_storm_alert(now=now_)
    assert "opencode" in text


def test_probe_storm_alert_respects_quota_backoff(prep):
    """Квотный бэкофф штормом не считается: у простоя есть дата сброса
    квоты (ревью F001), алерт по нему не нужен."""
    now = time.time()
    _set_probe_stall(streak_s=3 * 3600, now=now)
    (config.RUNTIME / "agent-loop-claude.probe-until").write_text(
        str(now + 21600), encoding="utf-8")
    assert leases.probe_storm_alert(now=now) == ""
    assert not (config.RUNTIME / "probe-storm-alert.last").exists()


def test_claim_respects_too_many_attempts(prep, monkeypatch):
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 3)
    t = _task()
    store.update_task(t["id"], attempts=3)
    with pytest.raises(leases.TooManyAttempts):
        leases.claim(t["id"], "opencode")
    # краш-цикл: задача честно блокируется, не висит открытой
    assert store.read_task(t["id"])["status"] == "blocked"


def test_claim_revives_gate_burned_dead_letter(prep, monkeypatch):
    """СТОП-гейты постановки до появления компенсации выжигали attempts без
    единой реальной работы (волна P1/P2 30.11, T1539): dead_lettered задача
    с установленным released_open_at возрождается — компенсация считается
    ДО проверки лимита. Краш-цикл (без released_open_at) блокируется как
    прежде — см. test_claim_respects_too_many_attempts."""
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 3)
    t = _task()
    store.update_task(t["id"], attempts=3,
                      released_open_at=store.now_iso())
    owner = leases.claim(t["id"], "opencode")
    task = store.read_task(t["id"])
    assert task["status"] == "in_progress"
    # 3 → компенсация 2 → +1 = 3: счётчик зажат на месте, не растёт
    assert task["attempts"] == 3
    leases.release(t["id"], "opencode", run_id=owner["run_id"])
    store.update_task(t["id"], status="open",
                      released_open_at=store.now_iso())
    leases.claim(t["id"], "claude")
    assert store.read_task(t["id"])["attempts"] == 3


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
    leases.release(t["id"], "opencode",
                   run_id=leases.info(t["id"])["run_id"])  # каталог исчез
    store.update_task(t["id"], status="in_progress", assignee="opencode",
                      lease_until="2000-01-01T00:00:00")
    touched = queue_service.sweep()
    assert t["id"] in touched
    task = store.read_task(t["id"])
    assert task["status"] == "open"
    assert task["assignee"] == ""


def test_queue_sweep_does_not_reopen_task_finished_after_scan(prep, monkeypatch, tmp_path):
    from server import queue_service

    # sweep в машине с живым atomloom уходит в ветку has_runs=True
    # (status=None) — изолируем каталог runs в tmp, чтобы проверялся
    # именно ghost-путь с выборкой in_progress.
    monkeypatch.setattr(config, "STATE", tmp_path / "state")

    tid = _task()["id"]
    lease = leases.claim(tid, "opencode")
    list_tasks = store.list_tasks

    def scan(*args, **kwargs):
        if kwargs.get("status") != "in_progress":
            return list_tasks(*args, **kwargs)
        with leases._LOCK, store._WRITE_LOCK:
            assert leases.release(tid, "opencode", run_id=lease["run_id"])
            snapshot = list_tasks(*args, **kwargs)
            store.update_task(tid, status="done", result="Итог уже сохранён")
        return snapshot

    monkeypatch.setattr(store, "list_tasks", scan)
    assert tid not in queue_service.sweep()
    task = store.read_task(tid)
    assert task["status"] == "done"
    assert task["result"] == "Итог уже сохранён"
    assert not task.get("next_claim_after")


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
    leases.release(t["id"], "opencode",
                   run_id=leases.info(t["id"])["run_id"])
    # opencode задачу больше не отдают, claude — берёт
    assert queue_service.next_for("opencode", {"bash", "web"}) is None
    got = queue_service.next_for("claude", {"bash", "web"})
    assert got and got["id"] == t["id"]

# --- Fencing по run_id (assistant-006, T514 -> строгий режим 12.11) ---------

def test_fencing_rejects_missing_run_id(prep):
    """assistant-006: старый worker с тем же именем БЕЗ run_id не может
    продлить или завершить более новую попытку — пропущенный обязательный
    идентификатор отклоняется (omitted_run_id_can_renew/release = false)."""
    t = _task()
    leases.claim(t["id"], "opencode")
    with pytest.raises(leases.LeaseHeld, match="run_id"):
        leases.heartbeat(t["id"], "opencode", lease_s=600)
    with pytest.raises(leases.LeaseHeld, match="run_id"):
        leases.heartbeat(t["id"], "opencode", lease_s=600, run_id="")
    # release без run_id чужую (свою же старую) аренду не сносит
    assert leases.release(t["id"], "opencode") is False
    assert leases.info(t["id"]) is not None


def test_fencing_rejects_stale_run_id(prep):
    """Устаревший run_id отклоняется в heartbeat и release: попытка, потерявшая
    аренду (задачу взяли заново), не управляет новым запуском."""
    t = _task()
    old = leases.claim(t["id"], "opencode", lease_s=1)
    time.sleep(1.1)  # аренда истекла
    new = leases.claim(t["id"], "opencode", lease_s=600)
    assert new["run_id"] != old["run_id"]
    with pytest.raises(leases.LeaseHeld, match="устарела"):
        leases.heartbeat(t["id"], "opencode", run_id=old["run_id"])
    assert leases.release(t["id"], "opencode", run_id=old["run_id"]) is False
    assert leases.info(t["id"]) is not None  # новая аренда не задета
    assert leases.heartbeat(t["id"], "opencode",
                            run_id=new["run_id"])["run_id"] == new["run_id"]
    assert leases.release(t["id"], "opencode", run_id=new["run_id"]) is True


def test_file_fallback_without_run_id_still_works(prep):
    """Файловый fallback (mkdir при лежащем сервере, отказ T512/№3) пишет
    owner.json без run_id — строгий fencing для такой аренды не применяется,
    переходы по имени агента работают как раньше."""
    import json as _json
    t = _task()
    d = config.LEASES / t["id"]
    d.mkdir(parents=True)
    owner = dict(agent="claude", pid=0, started="2026-11-12T10:00:00",
                 lease_until="2099-01-01T00:00:00")
    (d / "owner.json").write_text(_json.dumps(owner), encoding="utf-8")
    hb = leases.heartbeat(t["id"], "claude", lease_s=600)
    assert hb["agent"] == "claude"
    assert leases.release(t["id"], "claude") is True
    assert leases.info(t["id"]) is None


def test_force_release_removes_lease_of_cancelled_task(prep):
    """T2870: cancel владельца на задаче с живой арендой оставлял каталог
    аренды; реоупен уточнением возвращал задачу в open, но next/claim
    отказывали до истечения lease_until. force_release снимает такую
    аренду и чистит assignee/lease_until."""
    t = _task()
    leases.claim(t["id"], "claude")
    # владелец отменяет задачу: status=dropped при живой аренде
    store.update_task(t["id"], status="dropped")
    assert leases.info(t["id"]) is not None

    assert leases.force_release(t["id"]) is True
    assert leases.info(t["id"]) is None
    task = store.read_task(t["id"])
    assert task["status"] == "dropped"  # статус force_release не меняет
    assert task["assignee"] == ""
    assert task["lease_until"] == ""
    # реоупен уточнением → задача снова берётся в работу
    store.update_task(t["id"], status="open")
    lease = leases.claim(t["id"], "opencode")
    assert lease["agent"] == "opencode"


def test_sweep_renews_activity_with_owner_run_id(prep):
    """Sweep продлевает аренду работающего агента С его run_id: иначе строгий
    fencing сам бы отклонил продление живой работе."""
    t = _task()
    lease = leases.claim(t["id"], "opencode", lease_s=1)
    time.sleep(1.1)
    (config.LOGS / (t["id"] + ".log")).write_text(
        "работа идёт", encoding="utf-8")  # свежая активность
    touched = leases.sweep()
    assert t["id"] not in touched
    owner = leases.info(t["id"])
    assert owner is not None
    assert owner["run_id"] == lease["run_id"]
    assert owner["lease_until"] > lease["lease_until"]


def test_sibling_slot_respects_failure_cooldown(prep):
    from server import queue_service
    task = _task()
    store.update_task(task["id"], agent_fail_at={"opencode#1": store.now_iso()})
    assert queue_service.next_for("opencode#2", {"bash"}) is None
    assert queue_service.next_for("claude", {"bash"})["id"] == task["id"]


def test_next_continues_when_another_slot_wins_claim(prep, monkeypatch):
    from server import queue_service
    first = _task("Первая")
    second = _task("Вторая")
    monkeypatch.setattr(config, "ORCHESTRATOR_ENABLED", False)
    monkeypatch.setattr(queue_service, "ready_tasks", lambda exclude: [first, second])
    real_claim = leases.claim

    def race(task_id, agent, **kwargs):
        if task_id == first["id"]:
            real_claim(task_id, "claude")
        return real_claim(task_id, agent, **kwargs)

    monkeypatch.setattr(leases, "claim", race)
    assert queue_service.next_for("opencode", {"bash"})["id"] == second["id"]
    assert leases.info(first["id"])["agent"] == "claude"


def test_fifo_still_observes_routing_and_claim_rechecks_owner_changes(prep, monkeypatch):
    from server import orchestrator
    monkeypatch.setattr(config, "ORCHESTRATOR_ENABLED", False)
    first = _task("С данными", runner="claude", needs=["mcp"])
    second = _task("Без внешних данных")
    assert orchestrator.select_task([first, second], "opencode", {"bash"})["id"] == second["id"]
    with pytest.raises(leases.LeaseHeld):
        leases.claim(first["id"], "opencode", caps={"bash"})
    store.update_task(second["id"], status="waits_owner")
    with pytest.raises(leases.LeaseHeld):
        leases.claim(second["id"], "opencode", caps={"bash"})
    assert leases.info(first["id"]) is None and leases.info(second["id"]) is None


def test_competing_claim_at_attempt_limit_preserves_live_task(prep, monkeypatch):
    task = _task()
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 1)
    lease = leases.claim(task["id"], "claude")
    before = store.read_task(task["id"])
    with pytest.raises(leases.LeaseHeld):
        leases.claim(task["id"], "opencode", caps={"bash"})
    assert store.read_task(task["id"]) == before
    assert leases.info(task["id"])["run_id"] == lease["run_id"]


def test_starved_open_tasks_reports_unreachable_routing(prep):
    from server import orchestrator, queue_service

    blocked = _task("MCP для агента без MCP", runner="opencode", needs="bash,mcp")
    runnable = _task("MCP для Codex", runner="codex", needs="bash,mcp")

    assert {task["id"] for task in queue_service.starved_open_tasks()} == {blocked["id"]}
    selected = queue_service.next_for("codex", orchestrator.caps_for("codex"), peek=True)
    assert selected["id"] == runnable["id"]
    assert leases.info(runnable["id"]) is None


def test_release_open_compensates_attempt_after_long_gap(prep):
    """Явный release open — добровольный возврат, а не краш попытки:
    компенсация attempts не ограничена 120 c. Раньше СТОП-гейты, чьи
    попытки разнесены на минуты, выжигали лимит без работы — 20 задач
    волны P1/P2 ушли в dead_lettered за день (30.11, T1536)."""
    from datetime import datetime, timedelta, timezone
    t = _task()
    for _ in range(6):
        claim = leases.claim(t["id"], "claude")
        # release open (как роут /release): метка времени + снятие аренды
        store.update_task(t["id"], status="open",
                          released_open_at=store.now_iso())
        assert leases.release(t["id"], "claude",
                              run_id=claim["run_id"]) is True
        # пауза 10 минут до следующего взятия — раньше выжигала попытку
        back = (datetime.now(timezone.utc) - timedelta(minutes=10)).isoformat()
        store.update_task(t["id"], released_open_at=back)
    task = store.read_task(t["id"])
    assert task["status"] == "open"
    assert not task.get("dead_lettered")
    assert int(task.get("attempts") or 0) <= 1
    # задача по-прежнему берётся очередью
    got = leases.claim(t["id"], "opencode")
    assert got["task_id"] == t["id"]


def test_managed_claim_timeout_never_leaves_multiple_tasks_per_slot(prep):
    a, b = _task("первая"), _task("вторая")
    slot = dict(agent="claude", managed_loop=True, pid=os.getpid())
    with pytest.raises(leases.LeaseHeld):
        leases.claim(a["id"], **slot, claim_before=int(time.time()) - 1)
    assert not leases.info(a["id"])
    lease = leases.claim(a["id"], **slot)
    with pytest.raises(leases.LeaseHeld):
        leases.claim(b["id"], **slot)
    assert not leases.info(b["id"])
    assert not store.read_task(b["id"]).get("attempts")
    assert leases.claim(b["id"], "claude#1", managed_loop=True, pid=os.getpid())
    assert leases.info(a["id"])["run_id"] == lease["run_id"]


def test_lost_claim_response_recovery_requires_this_loop_and_attempt(prep):
    from scripts.recover_claim import recover
    task = _task()
    start = int(time.time())
    lease = leases.claim(task["id"], "claude#1", managed_loop=True, pid=os.getpid())
    path = config.LEASES / task["id"] / "owner.json"
    assert recover(path, "claude#1", os.getpid(), start) == lease["run_id"]
    assert not recover(path, "claude", os.getpid(), start)
    assert not recover(path, "claude#1", os.getpid() + 1, start)
    assert not recover(path, "claude#1", os.getpid(), start + 60)
    leases.heartbeat(task["id"], "claude#1", run_id=lease["run_id"], worker_pid=os.getpid())
    assert not recover(path, "claude#1", os.getpid(), start)
