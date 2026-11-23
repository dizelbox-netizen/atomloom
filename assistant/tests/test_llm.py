import pytest

from server import llm


def test_provider_registry_and_chat_default():
    @llm.register_provider("fake")
    def fake_provider(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="привет")

    resp = llm.chat("m-1", [{"role": "user", "content": "hi"}], provider="fake")
    assert resp.text == "привет"
    assert llm.PROVIDERS["fake"] is fake_provider


def test_chat_unknown_provider():
    with pytest.raises(ValueError):
        llm.chat("m", [], provider="no_such_provider")


def test_chat_disabled_provider_rejected(monkeypatch):
    """T452: отключённый в настройках провайдер не вызывается ни по одному
    пути (роли, /api/bridge/llm, /llm/test) — все идут через llm.chat()."""
    @llm.register_provider("fake_disabled")
    def fake_disabled(model, messages, *, system=None, tools=None,
                      temperature=None):
        return llm.LLMResponse(text="не должен вызываться")

    monkeypatch.setattr(llm.config, "LLM_DISABLED", {"fake_disabled"})
    with pytest.raises(ValueError, match="отключён"):
        llm.chat("m", [{"role": "user", "content": "hi"}],
                 provider="fake_disabled")


def test_tool_schema_normalizes():
    s = llm.tool_schema("bash", "выполнить команду",
                        {"cmd": {"type": "string"}}, ["cmd"])
    assert s["name"] == "bash"
    assert s["description"] == "выполнить команду"
    assert s["parameters"]["properties"]["cmd"] == {"type": "string"}
    assert s["parameters"]["required"] == ["cmd"]


def test_anthropic_history_alternates_roles_and_ties_tool_results():
    # Anthropic Messages API требует чередования user/assistant и связок
    # assistant(tool_use) -> user(tool_result) — конвертер обязан их строить
    c1 = llm.ToolCall("log", {"line": "x"}, id="cu1")
    c2 = llm.ToolCall("finish", {"ok": True, "result": "г"}, id="cu2")
    msgs = [
        {"role": "user", "content": "Задача:\nх"},
        llm.assistant_message("думаю", [c1, c2]),
        llm.tool_result_message(c1, "ok"),
        llm.tool_result_message(c2, "ok2"),
    ]
    out = llm.anthropic_messages(msgs)
    assert [m["role"] for m in out] == ["user", "assistant", "user", "user"]
    assert out[1]["content"][0] == {"type": "text", "text": "думаю"}
    assert out[1]["content"][1]["type"] == "tool_use"
    assert out[1]["content"][1]["id"] == "cu1"
    assert out[1]["content"][1]["input"] == {"line": "x"}
    assert out[2]["content"] == [{"type": "tool_result",
                                  "tool_use_id": "cu1", "content": "ok"}]


def test_openai_style_maps_http_error_to_value_error(monkeypatch):
    import httpx

    def fake_request(method, url, *, headers=None, json=None, timeout=None,
                     verify=True):
        req = httpx.Request(method, url)
        return httpx.Response(401, json={"error": {"message": "bad key"}},
                              request=req)

    monkeypatch.setattr(llm.httpx, "request", fake_request)
    # T452: llm.chat теперь уважает llm.disabled — тест проверяет маппинг
    # HTTP-ошибок, а не настройки, поэтому отключения сбрасываем
    monkeypatch.setattr(llm.config, "LLM_DISABLED", set())
    try:
        llm.chat("m1", [{"role": "user", "content": "hi"}], provider="ollama")
        assert False, "ожидался ValueError для HTTP 401"
    except ValueError as e:
        assert "401" in str(e) or "bad key" in str(e)


def test_chat_with_fallback_skips_disabled(monkeypatch):
    """T499: выключенный preferred/role-провайдер не кандидат — фолбэк идёт
    по включённым, а не падает на вызове «провайдер отключён»."""
    calls = []

    @llm.register_provider("fb-on")
    def on(model, messages, *, system=None, tools=None, temperature=None):
        calls.append(("fb-on", model))
        return llm.LLMResponse(text="ok")

    @llm.register_provider("fb-off")
    def off(model, messages, *, system=None, tools=None, temperature=None):
        calls.append(("fb-off", model))
        return llm.LLMResponse(text="ok")

    monkeypatch.setattr(llm.config, "LLM_DISABLED", {"fb-off"})
    monkeypatch.setattr(llm.config, "_ROLE_SET",
                        dict(exec=True, adviser=True))
    monkeypatch.setattr(llm.config, "_ROLE_PROVIDERS",
                        dict(exec=[dict(provider="fb-on", model="m1")],
                             adviser=[dict(provider="fb-off", model="m0")]))
    resp = llm.chat_with_fallback("m1", [dict(role="user", content="hi")],
                                  role="exec",
                                  preferred=dict(provider="fb-off", model="m0"))
    assert resp.text == "ok"
    assert calls == [("fb-on", "m1")]
