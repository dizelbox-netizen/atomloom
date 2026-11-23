"""T618: playbook «большая задача за один проход» в механике декомпозиции.

Меры (state/knowledge/big-task-one-pass-playbook.md v2, кейс T569→T602):
- мера 0: штурм вариантов — первый этап перед рабочими;
- мера 2: этап 0 «Верификационная стратегия»;
- мера 3: финальный адверсариальный QA-этап;
- мера 4: бета-гейт в aggregate — beta вместо авто-done;
- мера 5: секция «Готово, когда» обязательна в каждом этапе.
"""

import pytest

from server import config, flow, plan, store, workflow


@pytest.fixture()
def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "_role_idx", {})
    return


# --- мера 0/2/3: playbook-этапы в графе ---------------------------------------

def test_apply_playbook_adds_storm_verify_qa():
    defn = {"summary": "s", "nodes": [
        {"name": "работа-1", "text": "Сделать работу", "deps": []},
        {"name": "работа-2", "text": "Сделать ещё", "deps": []},
    ]}
    out = flow._apply_playbook(defn)
    names = [n["name"] for n in out["nodes"]]
    # порядок: штурм -> стратегия -> рабочие -> QA
    assert names == [flow.STORM_STAGE, flow.VERIFY_STAGE,
                     "работа-1", "работа-2", flow.QA_STAGE]
    by = {n["name"]: n for n in out["nodes"]}
    assert by[flow.STORM_STAGE]["deps"] == []
    assert by[flow.VERIFY_STAGE]["deps"] == [flow.STORM_STAGE]
    # рабочие зависят от стратегии
    assert by["работа-1"]["deps"] == [flow.VERIFY_STAGE]
    assert by["работа-2"]["deps"] == [flow.VERIFY_STAGE]
    # QA — после всех рабочих
    assert set(by[flow.QA_STAGE]["deps"]) == {"работа-1", "работа-2"}


def test_apply_playbook_normalizes_existing_and_deps():
    # модель сама создала playbook-этапы с кривыми deps — нормализуем,
    # не дублируем; ссылки рабочих этапов на playbook-этапы вычищаются
    defn = {"nodes": [
        {"name": "штурм-вариантов", "text": "модельный штурм",
         "deps": ["работа"]},
        {"name": "работа", "text": "Работа", "deps": ["штурм-вариантов",
                                                      "qa-контроль"]},
        {"name": "qa-контроль", "text": "модельный qa", "deps": []},
    ]}
    out = flow._apply_playbook(defn)
    names = [n["name"] for n in out["nodes"]]
    assert names.count(flow.STORM_STAGE) == 1
    assert names.count(flow.VERIFY_STAGE) == 1
    assert names.count(flow.QA_STAGE) == 1
    by = {n["name"]: n for n in out["nodes"]}
    #deps playbook-этапов канонические
    assert by[flow.STORM_STAGE]["deps"] == []
    assert by[flow.VERIFY_STAGE]["deps"] == [flow.STORM_STAGE]
    assert by[flow.QA_STAGE]["deps"] == ["работа"]
    # мусорные ссылки на playbook-этапы из рабочих deps убраны
    assert by["работа"]["deps"] == [flow.VERIFY_STAGE]


def test_playbook_stages_have_ready_when_and_texts():
    out = flow._apply_playbook({"nodes": [
        {"name": "a", "text": "Работа без секции", "deps": []}]})
    for n in out["nodes"]:
        assert "Готово, когда" in n["text"]
    storm = out["nodes"][0]
    assert "clarify" in storm["text"]
    assert "smoke-скрипт" in out["nodes"][1]["text"]
    assert "адверсариальн" in out["nodes"][-1]["text"]


# --- мера 5: «Готово, когда» в create_stages ---------------------------------

def test_create_stages_ensures_ready_when(_prep):
    pid = store.create_task(text="родитель", allow_duplicate=True)["id"]
    ids = workflow.create_stages(pid, [
        {"name": "без-секции", "text": "Просто работа"},
        {"name": "с-секцией", "text": "Работа\n\nГотово, когда: тест зелёный"},
    ])
    t1 = store.read_task(ids[0])
    t2 = store.read_task(ids[1])
    assert "Готово, когда" in t1["text"]          # дописана заглушка
    assert "тест зелёный" in t2["text"]           # существующая сохранена
    assert "заполнить исполнителем" not in t2["text"]


# --- мера 4: бета-гейт в aggregate --------------------------------------------

def _parent_with_done_children(beta_gate: bool, tag: str | None = None):
    text = "Задача-родитель " + "с контекстом " * 100
    parent = store.create_task(text=text, allow_duplicate=True)
    ids = []
    for i in range(2):
        t = store.create_task(text="часть %d" % i, allow_duplicate=True)
        store.update_task(t["id"], parent=parent["id"], part_index=i + 1,
                          subtask=True, status="done", result="готово %d" % i)
        ids.append(t["id"])
    fields = dict(children=ids, tags=["parent"])
    if beta_gate:
        fields["beta_gate"] = True
    if tag:
        fields["tags"] = ["parent", tag]
    store.update_task(parent["id"], **fields)
    return parent["id"], ids


def test_aggregate_beta_gate_holds_parent(_prep):
    pid, _ = _parent_with_done_children(beta_gate=True)
    assert plan.aggregate(pid) is True
    parent = store.read_task(pid)
    assert parent["status"] == "beta"
    assert "Бета-гейт" in (parent["result"] or "")
    # заметка в чат — владелец видит, что нужно подтверждение
    notes = parent.get("notes") or []
    assert any("Бета-гейт" in n for n in notes)


def test_aggregate_beta_gate_done_after_confirm(_prep):
    pid, _ = _parent_with_done_children(beta_gate=True)
    plan.aggregate(pid)
    store.update_task(pid, status="done")  # как POST /confirm
    assert store.read_task(pid)["status"] == "done"


def test_aggregate_without_gate_still_done(_prep):
    pid, _ = _parent_with_done_children(beta_gate=False)
    assert plan.aggregate(pid) is True
    assert store.read_task(pid)["status"] == "done"


def test_aggregate_beta_gate_by_tag(_prep):
    pid, _ = _parent_with_done_children(beta_gate=False, tag="beta-gate")
    plan.aggregate(pid)
    assert store.read_task(pid)["status"] == "beta"


def test_aggregate_beta_gate_skipped_for_inner_stage(_prep):
    # вложенный subprocess-этап закрывается внешним графом — бета-гейт
    # не должен держать его в beta
    pid, _ = _parent_with_done_children(beta_gate=True)
    store.update_task(pid, parent="внешний-родитель", stage_name="вложение",
                      stage_deps=["предыдущий"])
    plan.aggregate(pid)
    assert store.read_task(pid)["status"] == "done"


def test_aggregate_blocked_children_stay_blocked(_prep):
    text = "Задача-родитель " + "с контекстом " * 100
    parent = store.create_task(text=text, allow_duplicate=True)
    t = store.create_task(text="часть", allow_duplicate=True)
    store.update_task(t["id"], parent=parent["id"], part_index=1,
                      subtask=True, status="blocked", result="не вышло")
    store.update_task(parent["id"], children=[t["id"]], beta_gate=True,
                      tags=["parent"])
    plan.aggregate(parent["id"])
    assert store.read_task(parent["id"])["status"] == "blocked"


# --- API: POST /confirm --------------------------------------------------------

def test_api_confirm_closes_beta(_prep):
    from fastapi.testclient import TestClient
    from server import main
    pid, _ = _parent_with_done_children(beta_gate=True)
    plan.aggregate(pid)
    with TestClient(main.app) as c:
        r = c.post(f"/api/tasks/{pid}/confirm", json={"comment": "ок"})
        assert r.status_code == 200, r.text
        assert r.json()["status"] == "done"
    # повторное подтверждение — конфликт (задача уже не в бете)
    with TestClient(main.app) as c:
        assert c.post(f"/api/tasks/{pid}/confirm", json={}).status_code == 409


def test_api_confirm_rejects_non_beta(_prep):
    from fastapi.testclient import TestClient
    from server import main
    pid, _ = _parent_with_done_children(beta_gate=False)
    with TestClient(main.app) as c:
        assert c.post(f"/api/tasks/{pid}/confirm", json={}).status_code == 409


# --- мера 0/4 в decompose-пути (POST /api/tasks decompose=true) ---------------

def test_maybe_decompose_adds_storm_and_beta_gate(_prep):
    text = "\n\n".join("## Часть %d\n%s" % (i, "текст " * 200)
                       for i in range(3))
    text += "\n\nВыполни массово и параллельно по всем частям."
    parent = store.create_task(text=text, allow_duplicate=True)
    ids = plan.maybe_decompose_task(store.read_task(parent["id"]))
    assert ids and len(ids) >= 4  # штурм + 3 части
    first = store.read_task(ids[0])
    assert "Штурм вариантов" in first["text"]
    assert "clarify" in first["text"]
    parent_card = store.read_task(parent["id"])
    assert parent_card.get("beta_gate") is True
    assert parent_card["children"][0] == ids[0]  # штурм — первый
