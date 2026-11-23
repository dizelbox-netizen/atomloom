"""Тесты Фазы 10 (T384): сквозные сценарии §39.6 (E2E) — 8 обязательных
сценариев мастер-промпта на уровне модели данных (store/workflow/quality/
knowledge), без сети и LLM. Исполнители-агенты эмулируются claim/release."""
import json

from server import config, knowledge, quality, queue_service, store, workflow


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


def _skill(name, wf=None, scripts=None):
    store.ensure_skill(name, context="шаблон")
    d = config.SKILLS / name
    if wf is not None:
        (d / "workflow.json").write_text(
            json.dumps(wf, ensure_ascii=False), encoding="utf-8")
    sd = d / "scripts"
    sd.mkdir(exist_ok=True)
    for f, b in (scripts or {}).items():
        (sd / f).write_text(b, encoding="utf-8")
    return d


def _stage(pid, name):
    for s in workflow.stages(pid):
        if s.get("stage_name") == name:
            return s
    raise KeyError(name)


def _solve_agent_stage(sid, agent="claude#1", result="готово"):
    """Эмуляция агента: claim -> release done."""
    from server import leases
    lease = leases.claim(sid, agent)
    assert store.read_task(sid)["assignee"] == agent
    leases.release(sid, agent, run_id=lease["run_id"])
    store.update_task(sid, status="done", result=result, assignee="",
                      lease_until="")
    queue_service.append_history(sid, from_status="in_progress",
                                 to_status="done", actor=agent,
                                 reason=result[:100])
    st = store.read_task(sid)
    if st.get("skill") and result:
        store.append_experience(st["skill"], sid, result)
    workflow.on_step_done(sid)


def queue_release_done(tid, agent, result, run_id=""):
    from server import leases
    leases.release(tid, agent, run_id=run_id)
    store.update_task(tid, status="done", result=result, assignee="",
                      lease_until="")
    queue_service.append_history(tid, from_status="in_progress",
                                 to_status="done", actor=agent,
                                 reason=result[:100])
    # как в release-эндпоинте: результат запуска навыка — в опыт
    t = store.read_task(tid)
    if t.get("skill") and result:
        store.append_experience(t["skill"], tid, result)
    if workflow.stages(tid):
        workflow.on_step_done(tid)


# 39.6.1: простой Skill — создать и выполнить задачу
def test_e2e_simple_skill_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("простой")
    t = store.run_skill("простой")
    assert t and t.get("skill") == "простой"
    queue_release_done(t["id"], "claude#1", "результат простого навыка")
    assert store.read_task(t["id"])["status"] == "done"
    # опыт навыка дополнен результатом запуска (release done пишет в опыт)
    exp = (config.SKILLS / "простой" / "experience.md").read_text(
        encoding="utf-8")
    assert "результат простого навыка" in exp


# 39.6.2: многоагентный Skill — вся цепочка этапов
def test_e2e_multiagent_chain(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="анализ", text="Анализ", profile="analyst"),
        dict(name="реализация", text="Реализация", deps=["анализ"],
             profile="developer"),
        dict(name="ревью", text="Ревью", deps=["реализация"],
             profile="reviewer"),
    ])
    _skill("цепочка", wf=wf)
    t = store.run_skill("цепочка")
    pid = t["id"]
    # этап 2 не выдаётся, пока deps не выполнены
    s2 = _stage(pid, "реализация")
    assert not workflow.is_runnable(store.read_task(s2["id"]))
    _solve_agent_stage(_stage(pid, "анализ")["id"])
    # после завершения этапа 1 этап 2 готов к выдаче
    assert workflow.is_runnable(store.read_task(s2["id"]))
    _solve_agent_stage(s2["id"])
    _solve_agent_stage(_stage(pid, "ревью")["id"])
    parent = store.read_task(pid)
    assert parent["status"] == "done"
    assert all(s["status"] == "done" for s in workflow.stages(pid))


# 39.6.3: параллельные этапы (join any)
def test_e2e_parallel_stages_join_any(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="л1", text="Ветка 1"),
        dict(name="л2", text="Ветка 2"),
        dict(name="сборка", text="Сборка", deps=["л1", "л2"], join="any"),
    ])
    _skill("параллель", wf=wf)
    t = store.run_skill("параллель")
    pid = t["id"]
    l1, l2, asm = (_stage(pid, n) for n in ("л1", "л2", "сборка"))
    _solve_agent_stage(l1["id"])
    # join=any: достаточно одной ветки — сборка уже готова
    assert workflow.is_runnable(store.read_task(asm["id"]))
    _solve_agent_stage(asm["id"])
    # join=any не освобождает л2 от её собственного завершения — родитель
    # агрегируется, когда все ветки закрыты
    assert store.read_task(pid)["status"] == "open"
    _solve_agent_stage(l2["id"])
    assert store.read_task(pid)["status"] == "done"


# 39.6.4: отрицательное ревью и доработка
def test_e2e_negative_review_then_rework(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="работа", text="Работа",
             quality=[dict(type="human", title="Ревью результата")]),
    ])
    _skill("ревью", wf=wf)
    t = store.run_skill("ревью")
    sid = _stage(t["id"], "работа")["id"]
    _solve_agent_stage(sid, result="черновик v1")
    # human-проверка заблокировала этап до решения владельца
    st = store.read_task(sid)
    assert st["status"] == "blocked" and st.get("approval_required")
    # отрицательное ревью -> доработка (этап снова open)
    quality.set_result(sid, "q-1", "needs_rework", result="не по ТЗ",
                       by="owner")
    st = store.read_task(sid)
    assert st["status"] == "open" and int(st.get("rework_count") or 0) == 1
    # исполнитель дорабатывает: done, ревью пройдено с evidence
    _solve_agent_stage(sid, result="черновик v2")
    quality.set_result(sid, "q-1", "passed", result="ок",
                       evidence=[dict(kind="doc", ref="review/123")],
                       by="owner")
    st = store.read_task(sid)
    assert st["status"] == "done"
    assert st["quality"][0]["status"] == "passed"
    assert st["quality"][0]["evidence"][0]["ref"] == "review/123"
    assert store.read_task(t["id"])["status"] == "done"


# 39.6.5: сохранение знания после завершения
def test_e2e_knowledge_saved_after_completion(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("знающий")
    t = store.run_skill("знающий")
    queue_release_done(t["id"], "claude#1", "кэширование выборок помогло")
    exp = (config.SKILLS / "знающий" / "experience.md").read_text(
        encoding="utf-8")
    assert "кэширование" in exp
    # структурированное знание доступно следующему запуску навыка
    e = knowledge.create(dict(
        scope="skill:знающий", kind="practice",
        title="Кэшировать выборки", body="Кэш снижает нагрузку",
        service="oms-core"))
    knowledge.decide(e["id"], "validate", by="owner")
    t2 = store.run_skill("знающий")
    got = knowledge.collect(["skill:знающий"], query="кэш выборки")
    assert any(g["id"] == e["id"] for g in got)
    assert t2.get("skill") == "знающий"


# 39.6.6: отклонённая рекомендация учитывается при повторном запуске
def test_e2e_rejected_recommendation_remembered(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("повторный")
    # первый анализ: рекомендация отклонена владельцем
    e = knowledge.create(dict(
        scope="service:oms-core", kind="rejected",
        title="Увеличить таймаут клиента до 60с",
        body="Отклонено: маскирует деградацию зависимости",
        service="oms-core", code_ref="client/http.py:timeout",
        decided_by="owner",
        revisit_if="после починки зависимости"))
    # повторный анализ того же кода — память отклонённых поднимается
    hits = knowledge.search_rejected(
        service="oms-core", code_ref="client/http.py:timeout",
        query="таймаут клиента")
    assert hits and hits[0]["id"] == e["id"]
    assert "маскирует" in hits[0]["body"]
    # hit содержит причину отклонения и условия пересмотра — агент обязан
    # не выдавать отклонённое как новое решение
    assert hits[0]["decided_by"] == "owner"
    assert hits[0].get("revisit_if")


# 39.6.7: перезапуск backend посреди workflow и восстановление
def test_e2e_backend_restart_mid_workflow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="а", text="А"),
        dict(name="б", text="Б", deps=["а"]),
        dict(name="tool", type="tool", script="ok.sh", deps=["б"]),
    ])
    _skill("живучесть", wf=wf, scripts={"ok.sh": "echo шаг3-готов"})
    t = store.run_skill("живучесть")
    pid = t["id"]
    _solve_agent_stage(_stage(pid, "а")["id"])
    _solve_agent_stage(_stage(pid, "б")["id"])
    # --- перезапуск: fresh-процесс, состояние только из файлов ---
    import importlib
    importlib.reload(workflow)
    importlib.reload(quality)
    sts = workflow.stages(pid)
    assert len(sts) == 3
    assert _stage(pid, "а")["status"] == "done"
    # тик нового процесса доисполняет tool-этап и агрегирует родителя
    workflow.maintenance_tick(sync=True)
    assert store.read_task(_stage(pid, "tool")["id"])["status"] == "done"
    assert store.read_task(pid)["status"] == "done"


# 39.6.8: старые задачи продолжают работать
def test_e2e_legacy_tasks_unaffected(tmp_path, monkeypatch):
    from server import leases
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="разобрать очередь писем", source="email")
    assert not t.get("skill") and not t.get("parent")
    lease = leases.claim(t["id"], "opencode")
    queue_release_done(t["id"], "opencode", "письма разобраны",
                       run_id=lease["run_id"])
    done = store.read_task(t["id"])
    assert done["status"] == "done"
    assert done["result"] == "письма разобраны"
    # workflow-механики на неё не влияют: этапов нет, отмена неприменима
    assert workflow.stages(t["id"]) == []
    try:
        workflow.cancel_workflow(t["id"])
        raise AssertionError("ожидалась ошибка cancel без этапов")
    except ValueError:
        pass
    assert workflow.is_runnable(done)
