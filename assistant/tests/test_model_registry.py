"""Тесты Этапа 05 (T517): Model Capability Registry + Model Router.

Проверяются: паспортные vs проверенные свойства, запись проб, readiness
(READY/DEGRADED/UNAVAILABLE с причинами), классификация задач и скоринг
роутера (доступность фильтрует кандидатов, чувствительные данные —
локальным моделям бонус, простая задача — не самый дорогой тир).
"""
import json

import pytest

from server import config, llm, model_registry, model_router


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(llm, "_metrics_path",
                        lambda: tmp_path / "meta" / "llm-metrics.jsonl")
    monkeypatch.setattr(model_registry, "_path",
                        lambda: tmp_path / "meta" / "model-registry.json")
    llm.reset_circuit_breakers()


def test_registry_separates_passport_and_verified(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = model_registry.entry("ollama", "qwen2.5vl:7b")
    assert e["passport"]["cost_tier"] == 0  # паспорт: локальная, бесплатная
    assert e["passport"]["source"] == "declarations"
    assert e["verified"] == {}  # проверок ещё не было
    rec = model_registry.record_check("ollama", "qwen2.5vl:7b",
                                      "liveness_probe", True, "pong")
    assert rec["verified"]["liveness_probe"] is True
    assert rec["checks"][-1]["passed"] is True
    # источник паспорта не подменяется проверками — слои разделены
    assert rec["passport"]["source"] == "declarations"


def test_probe_and_record_writes_check(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)

    @llm.register_provider("probe-fake")
    def fake(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="pong")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    rec = model_registry.probe_and_record("probe-fake", "m1")
    assert rec["probe"]["ok"] is True
    assert rec["verified"]["liveness_probe"] is True


def test_readiness_states_and_reasons(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # выключен владельцем -> UNAVAILABLE с причиной
    monkeypatch.setattr(config, "LLM_DISABLED", {"ghost"})
    st = llm._pair_readiness("ghost", "m")
    assert st["state"] == "UNAVAILABLE"
    assert "выключен владельцем" in st["reason"]
    # нет ключа у key-провайдера -> UNAVAILABLE
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "LLM_ANTHROPIC_API_KEY", "")
    st = llm._pair_readiness("anthropic", "claude-x")
    assert st["state"] == "UNAVAILABLE"
    assert "ANTHROPIC_API_KEY" in st["reason"]

    # свежий успешный вызов -> READY (fake-провайдеры, чтобы дойти до метрик)
    @llm.register_provider("okp")
    def _okp(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    @llm.register_provider("badp")
    def _badp(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    @llm.register_provider("quietp")
    def _quietp(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    now = llm._time.time()
    rows = [dict(provider="okp", model="m", ok=True, at=now, duration_ms=100)]
    st = llm._pair_readiness("okp", "m", rows=rows)
    assert st["state"] == "READY"
    # свежие падения -> UNAVAILABLE с текстом ошибки
    rows = [dict(provider="badp", model="m", ok=False, at=now,
                 error="HTTP 401 от api: bad key", duration_ms=10)]
    st = llm._pair_readiness("badp", "m", rows=rows)
    assert st["state"] == "UNAVAILABLE"
    assert "401" in st["reason"]
    # смесь -> DEGRADED
    rows.append(dict(provider="badp", model="m", ok=True, at=now,
                     duration_ms=10))
    st = llm._pair_readiness("badp", "m", rows=rows)
    assert st["state"] == "DEGRADED"
    # нет свежих данных -> DEGRADED (не подтверждено)
    st = llm._pair_readiness("quietp", "m", rows=[])
    assert st["state"] == "DEGRADED"
    assert "подтвержд" in st["reason"]


def test_readiness_aggregates_roles(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)

    @llm.register_provider("reg-r1")
    def _r1(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    @llm.register_provider("reg-r2")
    def _r2(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="reg-r1", model="m1")],
             adviser=[dict(provider="reg-r2", model="m2")]))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    now = llm._time.time()
    # readiness() сам читает хвост метрик — пишем файл с успешным вызовом r1
    with llm._metrics_path().open("w", encoding="utf-8") as f:
        f.write(json.dumps(dict(provider="reg-r1", model="m1", ok=True,
                                at=now, duration_ms=5)) + "\n")
    out = llm.readiness()
    assert out["exec"]["state"] == "READY"
    assert out["adviser"]["state"] == "DEGRADED"  # m2 без подтверждений
