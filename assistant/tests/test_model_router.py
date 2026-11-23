"""Тесты Model Router (Этап 05, T517): классификация задач и скоринг.

Проверяются: детерминированная классификация (категория/сложность/инструменты/
чувствительность), фильтрация недоступных кандидатов, локальные модели для
чувствительных данных, стоимость для простых задач, требование tool-calling.
T704 (п.3.2): правило роутинга по сложности — механические/шаблонные →
дешёвые локальные, многошаговые/reasoning → сильная модель; признаки
сложности — из learning (len, importance, has_skill).
"""
from server import model_router


def _cand(prov, model, ready=True, cost=0, tools=True, data=("local",),
          ok_rate=1.0):
    return dict(
        provider=prov, model=model,
        passport=dict(cost_tier=cost, tools=tools, speed_tier=1,
                      data_classes=list(data)),
        verified={"observed": {"calls": 5, "ok_rate": ok_rate,
                               "avg_ms": 100}} if ok_rate is not None else {},
        readiness=dict(state="READY" if ready else "UNAVAILABLE",
                       reason="" if ready else "выключен"))


def test_router_classify():
    cls = model_router.classify({"text": "Реализуй модуль на python с тестами",
                                 "tags": ["code"]})
    assert cls["category"] == "coding"
    assert cls["complexity"] == "low"
    cls = model_router.classify({"text": "извлеки таблицу из отчёта",
                                 "needs": ["mcp"]})
    assert cls["category"] == "extraction"
    assert cls["needs_tools"] is True
    cls = model_router.classify({"text": "проверь токен доступа и секреты"})
    assert cls["sensitive"] is True


def test_router_excludes_unavailable():
    cand = _cand("a", "m", ready=False)
    scored, reason = model_router._candidate_score(
        cand, model_router.classify({}))
    assert scored <= -100.0
    assert "выключен" in reason


def test_router_prefers_local_for_sensitive():
    cls = model_router.classify({"text": "работа с секретами и токенами"})
    local = _cand("ollama", "local-m", data=("local", "internal"))
    external = _cand("external", "big", cost=3, data=("public",))
    s_local, _ = model_router._candidate_score(local, cls)
    s_ext, _ = model_router._candidate_score(external, cls)
    assert s_local > s_ext


def test_router_penalizes_expensive_for_simple():
    cls = model_router.classify({"text": "короткая задача"})  # low complexity
    cheap = _cand("a", "m", cost=0)
    pricey = _cand("b", "m", cost=3)
    s_cheap, _ = model_router._candidate_score(cheap, cls)
    s_pricey, _ = model_router._candidate_score(pricey, cls)
    assert s_cheap > s_pricey


def test_router_requires_tools():
    cls = dict(category="general", complexity="low", needs_tools=True,
               sensitive=False)
    no_tools = _cand("a", "m", tools=False)
    scored, reason = model_router._candidate_score(no_tools, cls)
    assert scored <= -100.0
    assert "tool-calling" in reason


def test_router_rank_orders_and_filters(tmp_path, monkeypatch):
    from server import config, llm, model_registry

    (tmp_path / "meta").mkdir(exist_ok=True)
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(llm, "_metrics_path",
                        lambda: tmp_path / "meta" / "llm-metrics.jsonl")
    monkeypatch.setattr(model_registry, "_path",
                        lambda: tmp_path / "meta" / "model-registry.json")
    monkeypatch.setattr(model_registry, "read_all", lambda: {
        "good/m": _cand("good", "m", cost=0, ok_rate=0.95),
        "bad/m": _cand("bad", "m", ready=False),
    })
    ranked = model_router.rank({"text": "что-то простое"})
    assert [c["provider"] for c in ranked] == ["good"]
    assert ranked[0]["readiness"] == "READY"
    assert model_router.route({"text": "что-то простое"})["provider"] == "good"


def test_router_disabled_by_default(monkeypatch):
    monkeypatch.delenv("ASSISTANT_MODEL_ROUTER", raising=False)
    assert model_router.enabled() is False
    monkeypatch.setenv("ASSISTANT_MODEL_ROUTER", "1")
    assert model_router.enabled() is True


def test_chat_with_fallback_router_reorder(monkeypatch):
    """ASSISTANT_MODEL_ROUTER=1: кандидаты переставляются по скорингу;
    по умолчанию (флаг выключен) порядок прежний."""
    from server import config, llm, model_registry

    calls = []

    @llm.register_provider("rr-first")
    def first(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("rr-first")
        return llm.LLMResponse(text="ok-first")

    @llm.register_provider("rr-best")
    def best(model, messages, *, system=None, tools=None, temperature=None):
        calls.append("rr-best")
        return llm.LLMResponse(text="ok-best")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="rr-first", model="m"),
                   dict(provider="rr-best", model="m")], adviser=[]))
    # роутер оценивает rr-best выше (готов, дешёв, локальный)
    monkeypatch.setattr(
        model_registry, "read_all", lambda: {
            "rr-first/m": _cand("rr-first", "m", cost=3, data=("public",),
                                ok_rate=0.5),
            "rr-best/m": _cand("rr-best", "m", cost=0, data=("local",),
                               ok_rate=1.0)})
    task = {"text": "задача средней сложности для проверки порядка"}

    # по умолчанию роутер выключен — порядок ролей прежний
    monkeypatch.delenv("ASSISTANT_MODEL_ROUTER", raising=False)
    llm.chat_with_fallback("m", [{"role": "user", "content": "hi"}],
                           role="exec", task=task)
    assert calls == ["rr-first"]

    # с включённым роутером первым идёт лучший кандидат
    monkeypatch.setenv("ASSISTANT_MODEL_ROUTER", "1")
    llm.chat_with_fallback("m", [{"role": "user", "content": "hi"}],
                           role="exec", task=task)
    assert calls == ["rr-first", "rr-best"]


def test_router_classify_learning_features():
    # признаки сложности из learning: has_skill — механическая;
    # len_long / высокая важность / подзадачи с зависимостями — многошаговая
    cls = model_router.classify(dict(
        text="отправь отчёт по шаблону", skill="дежурство-oms-duty"))
    assert cls["mechanical"] is True
    assert cls["multi_step"] is False
    cls = model_router.classify(dict(text="слово " * 400))
    assert cls["multi_step"] is True
    assert cls["mechanical"] is False
    cls = model_router.classify(dict(text="разбери инцидент",
                                     importance="critical"))
    assert cls["multi_step"] is True
    cls = model_router.classify(dict(text="разбери инцидент по шагам",
                                     subtask=True, stage_deps=[1, 2]))
    assert cls["multi_step"] is True
    # короткая задача механической категории — тоже шаблонная
    cls = model_router.classify(dict(text="собери список и отправь"))
    assert cls["mechanical"] is True


def test_router_mechanical_prefers_cheap_local():
    cls = model_router.classify(dict(
        text="собери список и отправь", skill="анонс"))
    assert cls["mechanical"] is True
    local = _cand("ollama", "local-m", cost=0, data=("local",))
    pricey = _cand("external", "big", cost=3, data=("public",), ok_rate=0.9)
    s_local, reason_local = model_router._candidate_score(local, cls)
    s_pricey, reason_pricey = model_router._candidate_score(pricey, cls)
    assert s_local > s_pricey
    assert "локальная модель" in reason_local
    assert "выше лимита" in reason_pricey


def test_router_multistep_prefers_strong():
    cls = dict(category="general", complexity="high", needs_tools=False,
               sensitive=False, mechanical=False, multi_step=True)
    strong = _cand("external", "big", cost=3, data=("public",))
    cheap = _cand("ollama", "tiny", cost=0, data=("local",))
    s_strong, _ = model_router._candidate_score(strong, cls)
    s_cheap, _ = model_router._candidate_score(cheap, cls)
    assert s_strong > s_cheap


def test_router_multistep_penalizes_cheap_model():
    cls = dict(category="general", complexity="high", needs_tools=False,
               sensitive=False, multi_step=True)
    cheap = _cand("ollama", "tiny", cost=0)
    scored, reason = model_router._candidate_score(cheap, cls)
    assert scored > -100.0
    assert "дешёвая модель" in reason


def test_sufficient_path_classification():
    """assistant-008, шаг 1: достаточный путь объясняется ограничением."""
    staged = model_router.sufficient_path(dict(text="слово " * 400))
    assert staged["path"] == "staged" and staged["reason"]
    recipe = model_router.sufficient_path(
        dict(text="собери список и отправь", skill="анонс"))
    assert recipe["path"] == "recipe"
    agent = model_router.sufficient_path(
        dict(text="извлеки таблицу из отчёта", needs=["mcp"]))
    assert agent["path"] == "agent"
    reviewed = model_router.sufficient_path(dict(text="проверь токен доступа"))
    assert reviewed["path"] == "reviewed"
    direct = model_router.sufficient_path(dict(text="какой сегодня день"))
    assert direct["path"] == "direct"


def test_chat_with_fallback_pinned_preferred_first(monkeypatch):
    """assistant-008: явный исполнитель (preferred) не пересортировывается
    роутером — фиксированный runner / выбор владельца приоритетен."""
    from server import config, llm, model_registry

    calls = []

    @llm.register_provider("pp-pinned")
    def pinned_prov(model, messages, *, system=None, tools=None,
                    temperature=None):
        calls.append("pp-pinned")
        return llm.LLMResponse(text="ok-pinned")

    @llm.register_provider("pp-best")
    def best_prov(model, messages, *, system=None, tools=None,
                  temperature=None):
        calls.append("pp-best")
        return llm.LLMResponse(text="ok-best")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="pp-best", model="m"),
                   dict(provider="pp-pinned", model="m")], adviser=[]))
    # роутер однозначно предпочёл бы pp-best (готов, дешёв, локальный)
    monkeypatch.setattr(
        model_registry, "read_all", lambda: {
            "pp-pinned/m": _cand("pp-pinned", "m", cost=3, data=("public",),
                                 ok_rate=0.5),
            "pp-best/m": _cand("pp-best", "m", cost=0, data=("local",),
                               ok_rate=1.0)})
    monkeypatch.setenv("ASSISTANT_MODEL_ROUTER", "1")
    task = dict(id="s1", text="задача средней сложности для проверки порядка")
    llm.chat_with_fallback(
        "m", [dict(role="user", content="hi")], role="exec",
        preferred=dict(provider="pp-pinned", model="m"), task=task)
    assert calls == ["pp-pinned"]


def test_chat_with_fallback_shadow_row(tmp_path, monkeypatch):
    """assistant-008, шаг 3: shadow-запись предложения router против
    фактического пути при выключенном роутере; текст задачи не пишется."""
    import json as _json

    from server import config, llm, model_registry

    calls = []

    @llm.register_provider("sr-fail")
    def fail_prov(model, messages, *, system=None, tools=None,
                  temperature=None):
        calls.append("sr-fail")
        raise ValueError("падаю по сценарию теста")

    @llm.register_provider("sr-ok")
    def ok_prov(model, messages, *, system=None, tools=None,
                temperature=None):
        calls.append("sr-ok")
        return llm.LLMResponse(text="ok")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="sr-fail", model="m"),
                   dict(provider="sr-ok", model="m")], adviser=[]))
    monkeypatch.setattr(
        model_registry, "read_all", lambda: {
            "sr-fail/m": _cand("sr-fail", "m", cost=3, data=("public",),
                               ok_rate=0.5),
            "sr-ok/m": _cand("sr-ok", "m", cost=0, data=("local",),
                             ok_rate=1.0)})
    monkeypatch.delenv("ASSISTANT_MODEL_ROUTER", raising=False)
    task = dict(id="s2", text="секретная строка задачи не должна попасть в журнал")
    llm.chat_with_fallback("m", [dict(role="user", content="hi")],
                           role="exec", task=task)

    rows = [_json.loads(l) for l in
            (tmp_path / "router-shadow.jsonl").read_text().splitlines()
            if l.strip()]
    assert len(rows) == 1
    row = rows[0]
    assert row["used"] == "sr-ok/m"
    assert row["ok"] is True
    assert row["suggested"] == "sr-ok/m"
    assert row["order"] == ["sr-fail/m", "sr-ok/m"]
    assert row["task_id"] == "s2"
    assert row["path"] in ("direct", "agent", "staged", "recipe", "reviewed")
    assert "секретная строка" not in (tmp_path / "router-shadow.jsonl").read_text()

    # выключение shadow владельцем — новых записей нет
    monkeypatch.setenv("ASSISTANT_ROUTER_SHADOW", "0")
    llm.chat_with_fallback("m", [dict(role="user", content="hi")],
                           role="exec", task=task)
    rows2 = [_json.loads(l) for l in
             (tmp_path / "router-shadow.jsonl").read_text().splitlines()
             if l.strip()]
    assert len(rows2) == 1


def test_chat_with_fallback_shadow_none_without_task(tmp_path, monkeypatch):
    """Без task shadow-записи нет — прежнее поведение полностью сохранено."""
    import json as _json

    from server import config, llm

    @llm.register_provider("sr2-only")
    def only(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="ok")

    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(
        config, "_ROLE_PROVIDERS",
        dict(exec=[dict(provider="sr2-only", model="m")], adviser=[]))
    llm.chat_with_fallback("m", [dict(role="user", content="hi")], role="exec")
    assert not (tmp_path / "router-shadow.jsonl").exists()
