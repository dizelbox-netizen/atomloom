"""Result Understanding (фаза 4 задания 2026-12-02-T2594).

Сценарий задания §4.4: три агента возвращают разные типы результатов
(структурированный реестр с находками и артефактами, вычислительный
результат, текстовый результат без записи в реестре) — следующий агент
получает единую структурированную сводку (UnifiedResult) и корректные
ссылки на первичные данные. Оригинал не изменяется нормализацией.
"""
import json

import pytest

from server import config, evidence_map, events, goals, result_understanding as ru, results, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(events, "OUTBOX",
                        tmp_path / "meta" / "events.outbox.jsonl")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS,
              config.ARTIFACTS, config.CLAIMS, config.UNCERTAINTY,
              config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def _task(env, title, result_text=""):
    return store.create_task(text=title)["id"]


def test_unified_result_from_registry_with_findings_and_artifact(env):
    task_id = store.create_task(text="Разработка фичи")["id"]
    store.update_task(task_id, status="done",
                      result="реализация завершена, тесты зелёные")
    results.register_artifact(task_id, kind="file", content="+code line")
    results.save_result(task_id, dict(
        category="development",
        summary="Реализована фича, тесты прошли",
        outcome="completed_unverified",
        findings=[dict(id="F001", title="Фича работает",
                       severity="medium", verification_status="evidence_ok",
                       evidence_refs=["A001"], details="дифф приложен"),
                  dict(id="F002", title="Пограничный случай не проверен",
                       severity="low", verification_status="unverified")],
        limitations=["покрытие частичное"],
        next_actions=["проверить пограничный случай"]), by="opencode")

    ur = ru.normalize(task_id)

    assert ur["source"] == "registry"
    assert ur["outcome"] == "completed_unverified"
    assert [f["finding_id"] for f in ur["verified_findings"]] == ["F001"]
    assert [f["finding_id"] for f in ur["unverified_findings"]] == ["F002"]
    assert ur["verified_findings"][0]["evidence_refs"] == ["A001"]
    assert len(ur["artifacts"]) == 1
    assert ur["artifacts"][0]["kind"] == "file"
    assert ur["artifacts"][0]["sha256"]
    assert "покрытие частичное" in ur["limitations"]
    assert ur["recommendations"] == ["проверить пограничный случай"]
    # полная форма: received → well_formed; verified нет (исход не verified)
    assert "received" in ur["readiness"]
    assert "well_formed" in ur["readiness"]
    assert "confirmed" not in ur["readiness"]


def test_unified_result_calculation_structured_data(env):
    task_id = store.create_task(text="Расчёт retention")["id"]
    store.update_task(task_id, status="done", result="расчёт готов")
    data = dict(
        retention_days=7, per_partition_gb=dict(median=1.2, p90=2.4))
    results.save_result(task_id, dict(
        category="calculation", summary="Retention посчитан",
        outcome="completed_unverified", data=data), by="opencode")

    ur = ru.normalize(task_id)

    assert ur["structured_data"] == data
    assert not ur["verified_findings"] and not ur["unverified_findings"]
    assert "well_formed" in ur["readiness"]


def test_text_adapter_for_task_without_registry(env):
    task_id = store.create_task(text="Исследование")["id"]
    store.update_task(task_id, status="done",
                      result="Найдено три подхода, лучший — кэширование")

    ur = ru.normalize(task_id)

    assert ur["source"] == "text_adapter"
    assert "кэширование" in ur["summary"]
    assert len(ur["unverified_findings"]) == 1
    assert ur["verified_findings"] == []
    assert any("Result Registry" in x for x in ur["limitations"])
    assert "received" in ur["readiness"]
    assert "well_formed" not in ur["readiness"]


def test_normalize_none_without_any_result(env):
    task_id = store.create_task(text="Пустая задача")["id"]
    assert ru.normalize(task_id) is None


def test_readiness_levels_full_chain(env):
    task_id = store.create_task(text="Аудит")["id"]
    store.update_task(task_id, status="done", result="аудит завершён")
    results.save_result(task_id, dict(
        category="audit", summary="Аудит: находки подтверждены",
        outcome="completed_unverified",
        findings=[dict(id="F001", title="Дефект валидации",
                       severity="high",
                       verification_status="evidence_ok",
                       evidence_refs=[])],
        checks=[dict(name="grep по коду", status="passed",
                     evidence_refs=[])]), by="opencode")
    # confirmed требует независимого ревью — автор сам себе verified не ставит
    results.mark_verified(task_id, by="reviewer", note="ревью без замечаний")

    ur = ru.normalize(task_id)

    assert ur["readiness"] == ["received", "well_formed", "confirmed",
                               "sufficient"]


def test_goal_indicating_and_context_builder(env):
    payload = dict(
        title="Снизить p95 latency", direction="decrease",
        baseline=400.0, target=300.0, unit="ms", max_iterations=3,
        allowed_actions=["task.create"], risk_class="low",
        scope="stg", owner="owner")
    doc = goals.create_goal(payload)
    started = goals.start_goal(doc["goal_id"])
    task_id = started["run"]["task_ids"][0]
    store.update_task(task_id, status="done", result="p95 = 290 ms")
    results.save_result(task_id, dict(
        summary="Снизить p95 latency: измерение метрики дало 290 ms, "
                "критерий близок",
        outcome="completed_unverified",
        checks=[dict(name="измерение метрики", status="passed",
                     evidence_refs=[])]), by="opencode")
    results.mark_verified(task_id, by="reviewer", note="ревью без замечаний")

    ur = ru.normalize(task_id)
    goal_doc = goals.get_goal(goal_id=doc["goal_id"])

    assert ru.goal_indicating(task_id, ur, goal_doc) is True

    ctx = ru.build_goal_context(doc["goal_id"])
    assert ctx["goal_id"] == doc["goal_id"]
    assert ctx["iteration"] == 1
    assert ctx["last_evaluation"] is None  # evaluate ещё не вызывался
    assert len(ctx["iterations"]) == 1
    it = ctx["iterations"][0]
    assert it["task_id"] == task_id
    assert it["summary"].startswith("Снизить p95 latency")
    assert it["artifacts"] == []
    assert "p95" in json.dumps(ctx, ensure_ascii=False)


def test_normalization_does_not_modify_original(env):
    task_id = store.create_task(text="Отчёт")["id"]
    store.update_task(task_id, status="done", result="исходный текст")
    results.save_result(task_id, dict(
        summary="Оригинальная сводка", outcome="completed_unverified"),
        by="opencode")
    before = results.read_result_full(task_id)

    ur = ru.normalize(task_id)
    ur["summary"] = "ИЗМЕНЕНО"
    ur["outcome"] = "verified"

    after = results.read_result_full(task_id)
    assert after == before
    assert after["result"]["outcome"] == "completed_unverified"
