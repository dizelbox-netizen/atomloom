"""Тесты Фазы 10 (T384): конкуренция исполнителей на этапах workflow
(§39.3) — двойной захват, истёкшая аренда, устаревший исполнитель,
повторная доставка события, сбой между изменением статуса и публикацией.
Ожидается: без двойного подтверждения и повреждения состояния."""
import concurrent.futures
import json

import pytest

from server import config, leases, queue_service, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES):
        d.mkdir(parents=True)


def _wf_skill(tmp_path, name="гонка"):
    wf = dict(nodes=[
        dict(name="а", text="Агентный этап"),
        dict(name="б", text="Б", deps=["а"]),
    ])
    store.ensure_skill(name, context="шаблон")
    d = config.SKILLS / name
    (d / "workflow.json").write_text(json.dumps(wf, ensure_ascii=False),
                                     encoding="utf-8")
    return store.run_skill(name)


def _stage(pid, name):
    for s in workflow.stages(pid):
        if s.get("stage_name") == name:
            return s
    raise KeyError(name)


def _claim(tid, agent):
    try:
        leases.claim(tid, agent)
        return True
    except leases.LeaseHeld:
        return False


# 39.3.1: два агента одновременно захватывают один этап — один победитель
def test_two_agents_claim_same_stage_only_one_wins(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    st = _stage(t["id"], "а")
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
        res = list(ex.map(
            lambda a: (a, _claim(st["id"], a)),
            ["claude#1", "opencode", "codex", "claude#2", "opencode",
             "codex", "claude#3", "opencode"]))
    winners = [a for a, ok in res if ok]
    assert len(winners) == 1
    assert store.read_task(st["id"])["assignee"] == winners[0]


# 39.3.2: истёкшая аренда — этап свободен, второй агент захватывает
def test_expired_lease_stage_reclaimable(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    st = _stage(t["id"], "а")
    leases.claim(st["id"], "claude#1", lease_s=1)
    from datetime import datetime, timedelta
    # lease_until в owner.json — в прошлом (протухла)
    d = config.LEASES / st["id"]
    owner = json.loads((d / "owner.json").read_text(encoding="utf-8"))
    owner["lease_until"] = store.fmt_dt(datetime.utcnow()
                                        - timedelta(seconds=5))
    (d / "owner.json").write_text(json.dumps(owner), encoding="utf-8")
    assert leases.stale(st["id"])
    assert _claim(st["id"], "opencode")
    assert store.read_task(st["id"])["assignee"] == "opencode"


# 39.3.3: устаревший исполнитель присылает результат — отклоняется
def test_stale_executor_result_rejected(tmp_path, monkeypatch):
    """Зомби-сессия (аренда слетела) не может завершить этап done; чужой
    release не снимает аренду."""
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    st = _stage(t["id"], "а")
    leases.claim(st["id"], "claude#1")
    # чужой release — отказ, аренда и статус не тронуты
    assert not leases.release(st["id"], "opencode")
    assert store.read_task(st["id"])["assignee"] == "claude#1"
    # зомби без аренды: finish_fastpath не его статус не пишет
    # (finish_fastpath требует in_progress + assignee=fastpath)
    assert not queue_service.finish_fastpath(
        st["id"], status="done", result="зомби-результат")
    # аренда слетела (release владельцем) — finish_fastpath отклоняется
    leases.release(st["id"], "claude#1")
    assert not queue_service.finish_fastpath(
        st["id"], status="done", result="после потери аренды")
    assert store.read_task(st["id"])["status"] in ("open", "in_progress")
    assert store.read_task(st["id"]).get("result") in (None, "")


# 39.3.4: повторная доставка события (on_step_done дважды) — без порчи
def test_duplicate_on_step_done_idempotent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    pid = t["id"]
    a = _stage(pid, "а")
    store.update_task(a["id"], status="done", result="ок")
    first = workflow.on_step_done(a["id"])
    second = workflow.on_step_done(a["id"])
    # родитель агрегируется без ошибки; повтор — не портит состояние
    assert store.read_task(a["id"])["status"] == "done"
    assert store.read_task(pid)["status"] in ("open", "in_progress")
    assert isinstance(first, dict) and isinstance(second, dict)
    # и третий вызов после завершения родителя — не ломает
    for s in workflow.stages(pid):
        if s["id"] != a["id"]:
            store.update_task(s["id"], status="done", result="ок")
    workflow.on_step_done(a["id"])
    assert store.read_task(pid)["status"] == "done"
    workflow.on_step_done(a["id"])
    assert store.read_task(pid)["status"] == "done"


# 39.3.5: сбой между изменением статуса и публикацией события
def test_event_publication_failure_leaves_consistent_state(
        tmp_path, monkeypatch):
    """Падение пост-обработки (event hook) после finish_fastpath не теряет
    результат: статус этапа done, повтор тика/hook консистентен."""
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    pid = t["id"]
    a = _stage(pid, "а")
    leases.claim(a["id"], "fastpath", pid=0)
    store.update_task(a["id"], status="in_progress", assignee="fastpath")
    ok = queue_service.finish_fastpath(a["id"], status="done",
                                       result="результат сохранён")
    assert ok
    # событие упало (эмуляция исключения пост-обработки)
    orig_hook = workflow.on_step_done

    def boom(child_id):
        raise RuntimeError("event bus down")
    monkeypatch.setattr(workflow, "on_step_done", boom, raising=False)
    try:
        workflow.on_step_done(a["id"])
    except RuntimeError:
        pass
    # состояние не повреждено: этап done, результат на месте
    ta = store.read_task(a["id"])
    assert ta["status"] == "done"
    assert ta.get("result") == "результат сохранён"
    # повторная доставка (hook восстановился) — агрегирует родителя
    monkeypatch.setattr(workflow, "on_step_done", orig_hook, raising=False)
    out = workflow.on_step_done(a["id"])
    assert isinstance(out, dict)


# 39.3.6: finish_fastpath только для своего in_progress — без двойного
# подтверждения
def test_finish_fastpath_no_double_confirm(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _wf_skill(tmp_path)
    a = _stage(t["id"], "а")
    leases.claim(a["id"], "fastpath", pid=0)
    store.update_task(a["id"], status="in_progress", assignee="fastpath")
    assert queue_service.finish_fastpath(a["id"], status="done",
                                         result="первый")
    # повторный finish по уже done-этапу — False (нет второго подтверждения)
    assert not queue_service.finish_fastpath(a["id"], status="done",
                                             result="второй")
    ta = store.read_task(a["id"])
    assert ta.get("result") == "первый"
