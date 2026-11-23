"""Health-зонд LLM (T699, п. 3.1 плана доработок): повторный сбой модели
исключает её из роутинга и создаёт задачу; обратный зонд возвращает модель
после восстановления."""
import pytest

from server import config, llm, llm_health, model_router, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME):
        d.mkdir(parents=True, exist_ok=True)


def _fail_n(provider, model, n):
    for _ in range(n):
        with pytest.raises(ValueError):
            llm.chat(model, [dict(role="user", content="hi")], provider=provider)


def test_repeated_failure_excludes_model_and_creates_task(tmp_path, monkeypatch):
    """Критерий готовности: повторный сбой тестового провайдера исключает
    его из роутинга (readiness UNAVAILABLE, router score -100) и создаёт
    задачу с причиной; третий сбой дубликат задачи не плодит."""
    _prep(tmp_path, monkeypatch)

    @llm.register_provider("hb-bad")
    def bad(model, messages, *, system=None, tools=None, temperature=None):
        raise ValueError("HTTP 404 от http://x/v1: model 'nope' not found")

    with pytest.raises(ValueError):
        llm.chat("hb-m", [dict(role="user", content="hi")], provider="hb-bad")
    with pytest.raises(ValueError):
        llm.chat("hb-m", [dict(role="user", content="hi")], provider="hb-bad")

    assert llm._circuit_open("hb-bad", "hb-m")
    rd = llm._pair_readiness("hb-bad", "hb-m")
    assert rd["state"] == "UNAVAILABLE"
    assert "исключена из роутинга health-зондом" in rd["reason"]

    # router отбрасывает недоступную пару
    cand = dict(passport={}, readiness=dict(state=rd["state"], reason=rd["reason"]))
    score, reason = model_router._candidate_score(
        cand, dict(complexity="low", needs_tools=False, sensitive=False))
    assert score <= -100.0

    tasks = [t for t in store.list_tasks()
             if "hb-bad/hb-m" in str(t.get("text") or "")]
    assert len(tasks) == 1
    assert "HTTP 404" in tasks[0]["text"]

    with pytest.raises(ValueError):
        llm.chat("hb-m", [dict(role="user", content="hi")], provider="hb-bad")
    assert len([t for t in store.list_tasks()
                if "hb-bad/hb-m" in str(t.get("text") or "")]) == 1


def test_probe_success_returns_model_to_routing(tmp_path, monkeypatch):
    """Критерий готовности: восстановление — обратным зондом; успех
    возвращает модель в роутинг и отмечает задачу в журнале."""
    _prep(tmp_path, monkeypatch)
    state = {"fail": True}

    @llm.register_provider("hb-rec")
    def flaky(model, messages, *, system=None, tools=None, temperature=None):
        if state["fail"]:
            raise ValueError("HTTP 403 от http://x/v1: Forbidden")
        return llm.LLMResponse(text="pong")

    for _ in range(2):
        with pytest.raises(ValueError):
            llm.chat("hb-r", [dict(role="user", content="hi")], provider="hb-rec")
    assert llm._pair_readiness("hb-rec", "hb-r")["state"] == "UNAVAILABLE"

    state["fail"] = False
    tick = llm_health.probe_tick()
    assert tick["probed"] == 1 and tick["recovered"] == ["hb-rec/hb-r"]
    assert not llm._circuit_open("hb-rec", "hb-r")
    rd = llm._pair_readiness("hb-rec", "hb-r")
    assert rd["state"] in ("DEGRADED", "READY")

    tasks = [t for t in store.list_tasks()
             if "hb-rec/hb-r" in str(t.get("text") or "")]
    assert tasks and "восстановлена" in store.read_log(tasks[0]["id"])


def test_probe_failure_keeps_model_excluded(tmp_path, monkeypatch):
    """Зонд, который не прошёл, модель не возвращает — пара остаётся
    исключённой до успешного проба."""
    _prep(tmp_path, monkeypatch)

    @llm.register_provider("hb-dead")
    def dead(model, messages, *, system=None, tools=None, temperature=None):
        raise ValueError("timed out")

    for _ in range(2):
        with pytest.raises(ValueError):
            llm.chat("hb-d", [dict(role="user", content="hi")], provider="hb-dead")
    tick = llm_health.probe_tick()
    assert tick["probed"] == 1 and not tick["recovered"]
    assert tick["failed"][0]["pair"] == "hb-dead/hb-d"
    assert llm._circuit_open("hb-dead", "hb-d")


def test_probe_tick_skips_disabled_provider(tmp_path, monkeypatch):
    """Выключенного владельцем провайдера зонд не трогает (он вернётся
    только после включения), но и не считает упавшим."""
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "LLM_DISABLED", {"hb-off"})

    @llm.register_provider("hb-off")
    def off(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    with llm._CB_LOCK:
        llm._CB_STATE["hb-off/hb-x"] = {"failures": 2, "until": 0.0,
                                        "excluded": True,
                                        "reason": "сбой", "excluded_at": 0.0}
    tick = llm_health.probe_tick()
    assert tick["skipped"] == ["hb-off/hb-x"] and not tick["failed"]


def test_fallback_skips_excluded_pair(monkeypatch):
    """chat_with_fallback не звонит в исключённую пару — fallback идёт
    дальше по списку ролей."""
    calls = []

    @llm.register_provider("hb-fb1")
    def first(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("hb-fb1")
        return llm.LLMResponse(text="ok")

    @llm.register_provider("hb-fb2")
    def second(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("hb-fb2")
        return llm.LLMResponse(text="ok")

    with llm._CB_LOCK:
        llm._CB_STATE["hb-fb1/m1"] = {"failures": 2, "until": 0.0,
                                      "excluded": True,
                                      "reason": "сбой", "excluded_at": 0.0}
    monkeypatch.setattr(llm.config, "_ROLE_SET", dict(exec=True, adviser=False))
    monkeypatch.setattr(llm.config, "_ROLE_PROVIDERS",
                        dict(exec=[dict(provider="hb-fb1", model="m1"),
                                   dict(provider="hb-fb2", model="m1")],
                             adviser=[]))
    resp = llm.chat_with_fallback("m1", [dict(role="user", content="hi")],
                                  role="exec")
    assert resp.text == "ok"
    assert calls == ["hb-fb2"]


def test_metrics_expose_excluded(tmp_path, monkeypatch):
    """llm_metrics отдаёт исключение и причину — владелец видит в health,
    какая пара выпала и почему (раньше circuit_breakers были пусты)."""
    _prep(tmp_path, monkeypatch)

    @llm.register_provider("hb-mx")
    def bad(model, messages, *, system=None, tools=None, temperature=None):
        raise ValueError("HTTP 404: not found")

    for _ in range(2):
        with pytest.raises(ValueError):
            llm.chat("hb-x", [dict(role="user", content="hi")], provider="hb-mx")
    metrics = llm.llm_metrics(limit=10)
    cb = metrics["circuit_breakers"]["hb-mx/hb-x"]
    assert cb["open"] is True and cb["excluded"] is True
    assert "404" in cb["reason"]


def test_metrics_stale_tail_not_reported_as_current(tmp_path, monkeypatch):
    """16.11, T1058: metrics.jsonl не пишется днями (провайдер выключен),
    а health показывал 3-дневный хвост как «текущие» сбои. Строки старше
    _METRICS_FRESH_S не попадают в recent/by_provider и в readiness."""
    _prep(tmp_path, monkeypatch)
    import json as _json
    import time as _time
    stale_at = _time.time() - 3 * 24 * 3600
    fresh_at = _time.time() - 60
    rows = [
        dict(at=stale_at, provider="ollama", model="old:7b", ok=False,
             duration_ms=5, error="HTTP 404"),
        dict(at=fresh_at, provider="live", model="m", ok=True, duration_ms=7),
    ]
    (llm._metrics_path()).write_text(
        "\n".join(_json.dumps(r) for r in rows) + "\n", encoding="utf-8")
    m = llm.llm_metrics(limit=10)
    assert [r.get("provider") for r in m["recent"]] == ["live"]
    assert set(m["by_provider"]) == {"live"}
    # readiness по устаревшей паре не должен считать её подтверждённой
    st = llm._pair_readiness("ollama", "old:7b")
    assert st["state"] != "READY"
