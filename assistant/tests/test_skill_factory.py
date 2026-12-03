"""Тесты фабрики навыков (промпт 06/30, задача T1514).

Обязательные сценарии из задания:
- один повторённый случай без подтверждения качества — предложения нет;
- три похожие задачи → единый черновик без жёстко вшитых дат;
- существующий Skill с той же функцией → предложение улучшения, не дубль;
- параметр с секретом не попадает в шаблон;
- схема черновика проходит структурную валидацию (preview) + idempotency;
- сквозной сценарий через API (TestClient) с изолированным state/.
"""
from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from server import config, skill_factory, store


@pytest.fixture()
def factory_state(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "SKILL_FACTORY_DB", tmp_path / "skill_opportunities.json")
    monkeypatch.setattr(config, "SKILL_FACTORY_ENABLED", True)
    monkeypatch.setattr(config, "SKILL_FACTORY_MIN_CLUSTER", 3)
    # изоляция от реального каталога скилов (детект дубликатов)
    monkeypatch.setattr(skill_factory.store, "list_skills", lambda: [])
    return skill_factory


@pytest.fixture()
def tasks_dir(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    return tmp_path / "tasks"


@pytest.fixture()
def client(factory_state, tasks_dir):
    from server.main import app
    with TestClient(app) as c:
        yield c


def _mk_done(text: str, tags=None, result="готово", skill=""):
    t = store.create_task(text=text, tags=tags or [], allow_duplicate=True)
    store.update_task(t["id"], status="done", result=result)
    if skill:
        store.update_task(t["id"], skill=skill)
    return store.read_task(t["id"])


DEPLOY_TEXTS = [
    "Проверка деплоя сервиса oms-api 2026-11-29: джобы пайплайна зелёные, покрытие тестами не упало",
    "Проверка деплоя сервиса oms-api 2026-11-28: все джобы зелёные, покрытие тестами не упало",
    "Проверка деплоя сервиса oms-api 2026-11-27: джобы зелёные, покрытие тестами не упало",
]


# --- unit: повторяемость -------------------------------------------------------

def test_single_repeat_without_quality_no_opportunity(factory_state, tasks_dir):
    _mk_done(DEPLOY_TEXTS[0], tags=["deploy"])
    opps = factory_state.compute_opportunities()
    assert opps == []


def test_one_repeat_no_confirmed_quality_no_opportunity(factory_state, tasks_dir):
    # два повтора и результат пуст у части задач — предложения нет
    _mk_done(DEPLOY_TEXTS[0], tags=["deploy"], result="")
    _mk_done(DEPLOY_TEXTS[1], tags=["deploy"], result="")
    assert factory_state.compute_opportunities() == []


def test_three_similar_tasks_single_cluster(factory_state, tasks_dir):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    opps = factory_state.compute_opportunities()
    assert len(opps) == 1
    o = opps[0]
    assert o["size"] == 3
    assert o["verified_quality"] is True
    assert o["kind"] == "new"
    assert o["needs_review"] is False
    assert o["task_ids"] == sorted(o["task_ids"])
    assert len(o["task_ids"]) == 3


def test_below_min_cluster_param(factory_state, tasks_dir):
    for t in DEPLOY_TEXTS[:2]:
        _mk_done(t, tags=["deploy"])
    assert factory_state.compute_opportunities(min_n=3) == []
    assert len(factory_state.compute_opportunities(min_n=2)) == 1


# --- unit: шаблон без вшитых дат ----------------------------------------------

def test_draft_template_has_no_hardcoded_dates(factory_state, tasks_dir):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    opps = factory_state.compute_opportunities()
    template = opps[0]["template"]
    assert "2026-11-2" not in template
    assert "{{" in template and "}}" in template
    names = [i["name"] for i in opps[0]["inputs"]]
    assert names == ["дата"]


def test_existing_skill_same_function_improvement_not_duplicate(
        factory_state, tasks_dir, monkeypatch):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    # существующий навык с той же функцией
    store.ensure_skill("проверка-деплоя", context="Проверка деплоя сервиса")
    store.update_skill("проверка-деплоя", tags=["deploy"])
    # фикстура изолировала list_skills — возвращаем созданный навык
    monkeypatch.setattr(skill_factory.store, "list_skills",
                        lambda: [store.read_skill("проверка-деплоя")])
    opps = factory_state.compute_opportunities()
    assert len(opps) == 1
    o = opps[0]
    assert o["kind"] == "improvement"
    assert o["similar_existing_skills"], "должен указать существующий навык"
    assert o["similar_existing_skills"][0]["name"] == "проверка-деплоя"


def test_secret_param_not_in_template(factory_state, tasks_dir):
    texts = [
        "Ночная сверка отчётов по счёту с реестром, token: ghp_0123456789abcdef0123456789, итоги в таблицу",
        "Ночная сверка отчётов по счёту с реестром, токен: ghp_0123456789abcdef0123456789, итоги в таблицу",
        "Ночная сверка отчётов по счёту с реестром, пароль внутри, итоги в таблицу",
    ]
    for t in texts:
        _mk_done(t, tags=["recon"])
    opps = factory_state.compute_opportunities()
    assert len(opps) == 1
    o = opps[0]
    blob = str(o)  # шаблон + inputs + evidence целиком
    assert "ghp_0123456789" not in blob
    # при генерации черновика секрет тоже не проходит
    res = factory_state.create_draft(o["cluster_id"])
    assert res["duplicate"] is False
    d = res["draft"]
    assert "ghp_0123456789" not in str(d)
    assert d["validation_errors"] == []


# --- unit: черновик, idempotency, валидация -------------------------------------

def test_draft_idempotency_and_validation(factory_state, tasks_dir):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    factory_state.list_opportunities()  # заполняет предложения в хранилище
    opps = factory_state.list_opportunities()["opportunities"]
    cid = opps[0]["cluster_id"]
    r1 = factory_state.create_draft(cid, actor="owner")
    assert r1["duplicate"] is False
    assert r1["draft"]["validation_errors"] == []
    assert r1["draft"]["schema_version"] == 1
    assert r1["draft"]["source_tasks"] == opps[0]["task_ids"]
    assert "## Что нужно сделать" in r1["draft"]["template"]
    # повторный вызов возвращает тот же черновик
    r2 = factory_state.create_draft(cid, actor="owner")
    assert r2["duplicate"] is True
    assert r2["draft"]["draft_id"] == r1["draft"]["draft_id"]
    # статус предложения стал drafted
    opps2 = factory_state.list_opportunities()["opportunities"]
    match = [o for o in opps2 if o["cluster_id"] == cid]
    assert match and match[0]["status"] == "drafted"


def test_dismiss_persists_across_recompute(factory_state, tasks_dir):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    cid = factory_state.list_opportunities()["opportunities"][0]["cluster_id"]
    factory_state.dismiss_opportunity(cid)
    assert factory_state.list_opportunities()["opportunities"] == []


# --- API: сквозной сценарий -------------------------------------------------------

def test_api_end_to_end(client, factory_state, tasks_dir):
    for t in DEPLOY_TEXTS:
        _mk_done(t, tags=["deploy"])
    r = client.get("/api/skills/opportunities")
    assert r.status_code == 200
    data = r.json()
    assert data["enabled"] is True
    assert len(data["opportunities"]) == 1
    o = data["opportunities"][0]
    # draft
    r2 = client.post("/api/skills/opportunities/%s/draft" % o["cluster_id"])
    assert r2.status_code == 200
    d = r2.json()["draft"]
    assert d["validation_errors"] == []
    assert "2026-11-2" not in d["template"]
    # повторный вызов — idempotent
    r3 = client.post("/api/skills/opportunities/%s/draft" % o["cluster_id"])
    assert r3.status_code == 200
    assert r3.json()["duplicate"] is True
    # dismiss другого (несуществующего id — 404)
    assert client.post("/api/skills/opportunities/cdeadbeef0000/dismiss").status_code == 404
    # навык НЕ создан (публикация только вручную)
    assert store.read_skill(d["name"]) is None


def test_api_disabled_flag(client, factory_state, tasks_dir, monkeypatch):
    monkeypatch.setattr(config, "SKILL_FACTORY_ENABLED", False)
    r = client.get("/api/skills/opportunities")
    assert r.status_code == 400
