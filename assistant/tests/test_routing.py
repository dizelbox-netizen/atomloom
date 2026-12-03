"""Тесты умной экономии моделей (фича 26/30, T1500, волна P2).

Обязательные сценарии контракта фичи:
- чувствительные данные: внешний провайдер отфильтрован политикой данных;
- провайдер с 401 (auth-сбой) получает UNAVAILABLE и fallback на следующего;
- отсутствующая tool-capability исключает модель;
- shadow mode не изменяет боевой путь;
- canary: перестановка для доли задач, регрессия → автоматический rollback.

Расширяют существующие тесты model_router (T517/T704/assistant-008),
не дублируя их.
"""
import json

from server import llm, model_router, routing


def _cand(prov, model, ready=True, cost=0, tools=True, data=("local",),
          ok_rate=1.0, context="128k"):
    return dict(
        provider=prov, model=model,
        passport=dict(cost_tier=cost, tools=tools, speed_tier=1,
                      data_classes=list(data), context=context),
        verified={"observed": {"calls": 5, "ok_rate": ok_rate,
                               "avg_ms": 100}} if ok_rate is not None else {},
        readiness=dict(state="READY" if ready else "UNAVAILABLE",
                       reason="" if ready else "401 Unauthorized"))


def test_task_class_mapping():
    """Классы задач контракта фичи 26 детерминированы."""
    assert routing.task_class({"text": "реализуй модуль на python"}) == "code"
    assert routing.task_class({"text": "найди и сравни подходы"}) == "research"
    assert routing.task_class({"text": "извлеки таблицу из отчёта"}) == "simple_extract"
    assert routing.task_class({"text": "отправь анонс в чатзон"}) == "external_action"
    assert routing.task_class({"text": "проверь токен доступа и секреты"}) == "review"
    assert routing.task_class({"text": "разбери инцидент", "importance": "critical"}) == "review"
    assert routing.task_class({"text": "посмотри скриншот дашборда"}) == "multimodal"
    assert routing.task_class({"text": "слово " * 400}) == "reasoning"
    # короткий общий запрос — без выдуманного класса
    assert routing.task_class({"text": "какой сегодня день"}) == "general"


def test_sensitive_external_blocked_by_data_policy():
    """Hard-фильтр политики данных: чувствительные данные — внешний
    провайдер (без класса local) не кандидат никогда."""
    cls = model_router.classify({"text": "работа с секретами и токенами"})
    external = _cand("external", "big", cost=3, data=("public",))
    blocked = routing.hard_filters(external, cls, {})
    assert any(b.startswith("data_policy") for b in blocked)
    local = _cand("ollama", "local-m", data=("local", "internal"))
    assert routing.hard_filters(local, cls, {}) == []


def test_decide_never_selects_policy_violation(monkeypatch):
    """decide(): запрещённый по политике провайдер не выбирается ради
    экономии — даже если он дешевле и быстрее."""
    from server import model_registry
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "cheap-ext/m": _cand("cheap-ext", "m", cost=0, data=("public",)),
        "local/m": _cand("local", "m", cost=3, data=("local",))})
    d = routing.decide({"id": "d1", "text": "разбери паспортные данные клиента"})
    assert d["task_class"] == "review"
    assert d["selected"]["provider"] == "local"
    assert d["filters"] == ["data_policy"]
    blocked_ext = [c for c in d["candidates"] if c["provider"] == "cheap-ext"][0]
    assert blocked_ext["score"] is None
    assert any(b.startswith("data_policy") for b in blocked_ext["blocked"])


def test_auth_401_excluded_and_fallback_records_reason(monkeypatch):
    """Провайдер с 401: readiness UNAVAILABLE исключает его из кандидатов;
    при живом вызове fallback на следующего — причина зафиксирована."""
    import json as _json

    from server import config, model_registry

    calls = []

    @llm.register_provider("r401-first")
    def first(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("r401-first")
        raise ValueError("401 Unauthorized: bad key")

    @llm.register_provider("r401-second")
    def second(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("r401-second")
        return llm.LLMResponse(text="ok")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="r401-first", model="m"),
                   dict(provider="r401-second", model="m")], adviser=[]))
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "r401-first/m": _cand("r401-first", "m", ready=False),
        "r401-second/m": _cand("r401-second", "m")})
    resp = llm.chat_with_fallback(
        "m", [{"role": "user", "content": "hi"}], role="exec",
        task=dict(id="r401-task", text="задача для проверки fallback"))
    assert resp.text == "ok"
    assert calls == ["r401-first", "r401-second"]

    rows = [_json.loads(l) for l in
            model_router._shadow_path().read_text().splitlines() if l.strip()]
    assert rows and rows[-1]["mode"] == "shadow"
    assert rows[-1]["used"] == "r401-second/m"
    fb = rows[-1]["fallbacks"]
    assert fb and fb[0]["provider"] == "r401-first"
    assert "401" in fb[0]["error"]

    # UNAVAILABLE-кандидат не в допустимых RouteDecision
    d = routing.decide(dict(id="r401-task", text="что-то простое"),
                       persist=False)
    blocked = [c for c in d["candidates"] if c["provider"] == "r401-first"][0]
    assert blocked["score"] is None
    assert any(b.startswith("health") for b in blocked["blocked"])


def test_missing_tool_capability_excluded(monkeypatch):
    """Задача требует инструментов — модель без tool-calling исключается."""
    from server import model_registry
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "plain/m": _cand("plain", "m", tools=False),
        "toolsy/m": _cand("toolsy", "m", cost=1)})
    d = routing.decide({"id": "d2", "text": "извлеки данные", "needs": ["mcp"]},
                       persist=False)
    assert d["classification"]["needs_tools"] is True
    assert d["selected"]["provider"] == "toolsy"
    blocked = [c for c in d["candidates"] if c["provider"] == "plain"][0]
    assert blocked["score"] is None
    assert any("capabilities" in b for b in blocked["blocked"])


def test_context_and_budget_filters():
    """Достаточность контекста и явный бюджет — hard-фильтры."""
    cls = model_router.classify({"text": "слово " * 3000})  # ~1000 токенов
    small = _cand("s", "m", context="8k")  # 8k — проходит
    assert routing.hard_filters(small, cls, {"text": "слово " * 1000}) == []
    blocked = routing.hard_filters(
        small, cls, {"text": "слово " * 300000})  # ~600k токенов > 8k
    assert any(b.startswith("context") for b in blocked)
    # бюджет: явный лимит тира задачи
    pricey = _cand("p", "m", cost=3)
    assert routing.hard_filters(pricey, cls, {"max_cost_tier": 1})
    assert routing.hard_filters(pricey, cls, {"max_cost_tier": 3}) == []
    assert routing.hard_filters(pricey, cls, {}) == []  # без лимита — мягкий фактор


def test_shadow_mode_does_not_change_behavior(monkeypatch):
    """Shadow по умолчанию: порядок кандидатов прежний, поведение не меняется;
    shadow-запись имеет mode=shadow."""
    from server import config, model_registry

    calls = []

    @llm.register_provider("sh-first")
    def first(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("sh-first")
        return llm.LLMResponse(text="ok")

    @llm.register_provider("sh-best")
    def best(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("sh-best")
        return llm.LLMResponse(text="ok-best")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="sh-first", model="m"),
                   dict(provider="sh-best", model="m")], adviser=[]))
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "sh-first/m": _cand("sh-first", "m", cost=3, data=("public",),
                            ok_rate=0.5),
        "sh-best/m": _cand("sh-best", "m", cost=0, data=("local",),
                           ok_rate=1.0)})
    monkeypatch.delenv("ASSISTANT_MODEL_ROUTER", raising=False)
    llm.chat_with_fallback("m", [{"role": "user", "content": "hi"}],
                           role="exec",
                           task=dict(id="sh-task", text="задача"))
    assert calls == ["sh-first"]
    import json as _json
    rows = [_json.loads(l) for l in
            model_router._shadow_path().read_text().splitlines() if l.strip()]
    assert rows and rows[-1]["mode"] == "shadow"


def test_canary_reorders_for_bucket(monkeypatch):
    """Canary: задача в канареечной доле — порядок переставляется роутером
    (без ASSISTANT_MODEL_ROUTER), запись помечена mode=canary."""
    import json as _json

    from server import config, model_registry

    calls = []

    @llm.register_provider("cn-first")
    def first(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("cn-first")
        return llm.LLMResponse(text="ok")

    @llm.register_provider("cn-best")
    def best(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("cn-best")
        return llm.LLMResponse(text="ok-best")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="cn-first", model="m"),
                   dict(provider="cn-best", model="m")], adviser=[]))
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "cn-first/m": _cand("cn-first", "m", cost=3, data=("public",),
                            ok_rate=0.5),
        "cn-best/m": _cand("cn-best", "m", cost=0, data=("local",),
                           ok_rate=1.0)})
    monkeypatch.delenv("ASSISTANT_MODEL_ROUTER", raising=False)
    # задача вне канареечной доли — порядок прежний
    outside = dict(id="zzz-outside-bucket", text="задача")
    while routing.canary_active(outside["id"]):
        outside["id"] += "x"
    llm.chat_with_fallback("m", [{"role": "user", "content": "hi"}],
                           role="exec", task=outside)
    assert calls == ["cn-first"]
    # подбираем id в канареечной доле (макс. 20%) — перестановка включается
    routing.save_config(enabled=True, canary_percent=20)
    inside = dict(id="cn-inside", text="задача")
    while not routing.canary_active(inside["id"]):
        inside["id"] += "x"
    llm.chat_with_fallback("m", [{"role": "user", "content": "hi"}],
                           role="exec", task=inside)
    assert calls == ["cn-first", "cn-best"]
    rows = [_json.loads(l) for l in
            model_router._shadow_path().read_text().splitlines() if l.strip()]
    assert rows[-1]["mode"] == "canary"
    assert rows[-1]["used"] == "cn-best/m"


def test_canary_percent_validation():
    """Доля canary ограничена малым процентом; ноль выключает canary."""
    try:
        routing.save_config(enabled=True, canary_percent=50)
        raise AssertionError("ожидался отказ для canary_percent=50")
    except ValueError:
        pass
    cfg = routing.save_config(enabled=True, canary_percent=20)
    assert cfg["canary_percent"] == 20
    cfg = routing.save_config(enabled=True, canary_percent=0)
    assert cfg["enabled"] is False


def test_canary_rollback_on_regression(monkeypatch):
    """Регрессия canary (ok-rate ниже базы на margin) → автоматический
    rollback: canary выключена, решение зафиксировано в конфиге."""
    from server import model_router as mr

    rows = []
    # база (shadow): 20 успешных вызовов
    for i in range(20):
        rows.append(dict(task_id=f"b{i}", ok=True, mode="shadow"))
    # canary: 12 вызовов, почти все падают
    for i in range(12):
        rows.append(dict(task_id=f"c{i}", ok=(i == 0), mode="canary"))
    model_router._shadow_path().write_text(
        "\n".join(__import__("json").dumps(r) for r in rows) + "\n",
        encoding="utf-8")
    routing.save_config(enabled=True, canary_percent=10)
    res = routing.maybe_rollback(min_calls=10, margin=0.15)
    assert res["rolled_back"] is True
    assert routing.get_config()["enabled"] is False
    assert routing.get_config()["updated_by"] == "auto-rollback"


def test_no_rollback_without_regression():
    """Здоровая canary не откатывается."""
    import json as _json

    from server import model_router as mr
    rows = ([dict(task_id=f"b{i}", ok=True, mode="shadow") for i in range(20)]
            + [dict(task_id=f"c{i}", ok=True, mode="canary")
               for i in range(12)])
    mr._shadow_path().write_text(
        "\n".join(json.dumps(r) for r in rows) + "\n", encoding="utf-8")
    routing.save_config(enabled=True, canary_percent=10)
    res = routing.maybe_rollback(min_calls=10, margin=0.15)
    assert res["rolled_back"] is False
    assert routing.get_config()["enabled"] is True


def test_decision_roundtrip_and_no_task_text(tmp_path):
    """RouteDecision переживает сохранение/чтение; текст задачи и секреты
    не хранятся."""
    from server import model_registry
    monkeypatch = __import__("pytest").MonkeyPatch()
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "local/m": _cand("local", "m")})
    secret_task = dict(id="rt-task/пробел", text="СЕКРЕТНЫЙ ТОКЕН superkey123",
                       tags=["код"])
    d = routing.decide(secret_task, persist=True)
    loaded = routing.load_decision("rt-task/пробел")
    assert loaded and loaded["selected"]["provider"] == "local"
    assert loaded["schema_version"] == routing.SCHEMA_VERSION
    assert loaded["policy_version"] == routing.POLICY_VERSION
    assert isinstance(loaded["filters"], list)
    assert loaded["mode"] in ("router", "canary", "shadow", "off")
    raw = "\n".join(str(p.read_text()) for p in
                    routing._decisions_dir().glob("*.json"))
    assert "superkey123" not in raw
    assert "СЕКРЕТНЫЙ ТОКЕН" not in raw
    monkeypatch.undo()
