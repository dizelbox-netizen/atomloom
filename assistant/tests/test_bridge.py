import pytest
from fastapi.testclient import TestClient

from server import config, llm, main
from server.bridge import ExecReq, FetchReq, LLMReq, _run_exec, _run_fetch


@pytest.fixture(autouse=True)
def local_exec_enabled(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "BRIDGE_EXEC_ENABLED", True)
    monkeypatch.setattr(config, "CACHE_DB", tmp_path / "cache.db")


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.KNOWLEDGE, config.CONTEXT):
        d.mkdir(parents=True)
    return TestClient(main.app)


def test_bridge_exec_echo(client):
    r = client.post("/api/bridge/exec",
                    json={"cmd": "printf hello", "timeout_s": 10})
    assert r.status_code == 200
    d = r.json()
    assert d["exit_code"] == 0 and d["stdout"] == "hello"
    assert d["timed_out"] is False


def test_bridge_exec_timeout(client):
    r = client.post("/api/bridge/exec",
                    json={"cmd": "sleep 5", "timeout_s": 1})
    assert r.json()["timed_out"] is True


def test_bridge_exec_rejects_cwd_outside_workspace(tmp_path):
    result = _run_exec(ExecReq(cmd="pwd", cwd=str(tmp_path)))
    assert result["ok"] is False
    assert result["error"] == "cwd must be inside the workspace root"


def test_bridge_exec_rejects_null_byte(client):
    # 04.12 (T3288): null-байт раньше ронял Popen до 500 «embedded null byte»
    r = client.post("/api/bridge/exec", json={"cmd": "echo\x00 hi"})
    assert r.status_code == 400
    assert "null byte" in r.json()["detail"]


def test_bridge_fetch_rejects_non_http(client):
    r = client.post("/api/bridge/fetch", json={"url": "file:///etc/passwd"})
    assert r.status_code == 200 and r.json()["ok"] is False
    assert r.json()["error"] == "unsupported_scheme"


class _FakeResp:
    """Фейковый httpx.Response для _run_fetch (json не зовётся).
    Потоковое чтение (assistant-014): _run_fetch идёт через httpx.stream,
    поэтому мок — контекст-менеджер с iter_bytes."""

    def __init__(self, status_code, text, content_type, headers=None):
        self.status_code = status_code
        self._text = text
        self.headers = headers or {"content-type": content_type}
        self.charset_encoding = None  # как у httpx.Response без charset

    def iter_bytes(self):
        yield self._text.encode("utf-8")

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def test_bridge_fetch_mock(monkeypatch):
    calls = {}

    monkeypatch.setattr("server.bridge.security.assert_fetch_allowed", lambda _url: None)

    def fake_stream(method, url, **kw):
        calls.update(method=method, url=url, timeout=kw.get("timeout"),
                     follow_redirects=kw.get("follow_redirects"))
        return _FakeResp(200, "тело ответа", "text/plain")

    monkeypatch.setattr("server.bridge.httpx.stream", fake_stream)
    # use_cache=False: иначе первый прогон кэширует мок-ответ в
    # персистентный cache.db, а следующий возвращает кэш-хит мимо
    # fake_request (флаки полного прогона 04.11)
    res = _run_fetch(FetchReq(url="https://example.com/x", timeout_s=10,
                              use_cache=False))
    assert res["ok"] is True and res["status_code"] == 200
    assert res["body"] == "тело ответа"
    assert res["truncated"] is False
    assert calls["method"] == "GET" and calls["timeout"] == 10


def test_bridge_fetch_revalidates_redirect_target(monkeypatch):
    calls = []
    monkeypatch.setattr("server.bridge.security.assert_fetch_allowed",
                        lambda url: (_ for _ in ()).throw(ValueError("private"))
                        if "127.0.0.1" in url else None)

    class RedirectResp:
        status_code = 302
        headers = {"location": "http://127.0.0.1/admin"}

        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

    def fake_stream(method, url, **kw):
        calls.append((method, url, kw.get("follow_redirects")))
        return RedirectResp()

    monkeypatch.setattr("server.bridge.httpx.stream", fake_stream)
    res = _run_fetch(FetchReq(url="https://example.com/start"))
    assert res["ok"] is False and res["error"] == "blocked_by_security"
    assert len(calls) == 1 and calls[0][2] is False


def test_bridge_fetch_truncates_stream(monkeypatch):
    """assistant-014 (аудит 12.11): большой ответ ограничивается в потоке —
    тело копится не больше BRIDGE_FETCH_MAX_BYTES, флаг truncated виден."""
    monkeypatch.setattr("server.bridge.security.assert_fetch_allowed", lambda _url: None)
    big = "x" * (config.BRIDGE_FETCH_MAX_BYTES + 1000)

    def fake_stream(method, url, **kw):
        return _FakeResp(200, big, "text/plain")

    monkeypatch.setattr("server.bridge.httpx.stream", fake_stream)
    res = _run_fetch(FetchReq(url="https://example.com/big", use_cache=False))
    assert res["ok"] is True
    assert res["truncated"] is True
    assert len(res["body"]) == config.BRIDGE_FETCH_MAX_BYTES


def test_bridge_llm_proxy(monkeypatch):
    calls = {}

    def fake_chat(model, messages, *, provider=None, system=None, tools=None,
                  temperature=None):
        calls.update(model=model, provider=provider, system=system)
        return llm.LLMResponse(calls=[llm.ToolCall("bash", {"cmd": "ls"})])

    from server import bridge as bl
    monkeypatch.setattr(bl.llm, "chat", fake_chat)
    res = bl._run_llm_proxy(LLMReq(messages=[{"role": "user", "content": "hi"}],
                                   provider="fake", model="m"))
    assert calls["provider"] == "fake" and calls["model"] == "m"
    assert res["calls"] == [{"name": "bash", "arguments": {"cmd": "ls"}}]


def _no_say(text, voice, rate):
    """Реальную озвучку в тестах не запускаем."""
    raise AssertionError(f"не должен запускать say: {text!r}")




def _mk_lease(task_id="t-policy", agent="claude#1"):
    """Живая аренда для проверки политики атрибуции (X-Assistant-Agent)."""
    import json as _j
    from datetime import datetime, timedelta, timezone
    d = config.LEASES / task_id
    d.mkdir(parents=True, exist_ok=True)
    (d / "owner.json").write_text(_j.dumps(dict(
        agent=agent, pid=0, host="t",
        started=datetime.now(timezone.utc).isoformat(),
        lease_until=(datetime.now(timezone.utc)
                     + timedelta(minutes=10)).isoformat())), encoding="utf-8")


_HEADERS = dict()
_HEADERS["x-assistant-agent"] = "claude#1"

def test_bridge_tts_spawns_say(client, monkeypatch):
    from server import bridge as bl
    spawned = {}

    def fake_spawn(text, voice, rate):
        spawned.update(text=text, voice=voice, rate=rate)
        return 4242

    monkeypatch.setattr(bl, "_spawn_say", fake_spawn)
    _mk_lease()
    r = client.post("/api/bridge/tts", headers=_HEADERS,
                    json={"text": "  Привет, ассистент!  ", "rate": 150})
    assert r.status_code == 200
    assert r.json() == {"ok": True, "pid": 4242}
    assert spawned == {"text": "Привет, ассистент!", "voice": "Milena",
                       "rate": 150}


def test_bridge_tts_rejects_empty(client, monkeypatch):
    from server import bridge as bl
    monkeypatch.setattr(bl, "_spawn_say", _no_say)
    _mk_lease()
    r = client.post("/api/bridge/tts", headers=_HEADERS,
                    json={"text": "   "})
    assert r.status_code == 400


def test_say_voice_resolve(monkeypatch):
    """T684 (уточнение): неустановленное имя голоса (нейро-id, «Светлана»)
    резолвится в установленный русский системный голос с сохранением рода:
    мужское нейро-имя — в мужской русский, женское — в первый русский
    (женский); установленное имя проходит как есть; без say — как есть."""
    from server import bridge as bl
    voices = [dict(name="Alex", lang="en_US", sample=""),
              dict(name="Milena", lang="ru_RU", sample="")]
    monkeypatch.setattr(bl, "installed_say_voices", lambda: voices)
    assert bl._resolve_say_voice("ru-RU-SvetlanaNeural") == "Milena"
    # мужское нейро-имя без мужского русского — первый русский (Milena)
    assert bl._resolve_say_voice("ru-RU-DmitryNeural") == "Milena"
    assert bl._resolve_say_voice("Milena") == "Milena"
    assert bl._resolve_say_voice("Alex") == "Alex"
    monkeypatch.setattr(bl, "installed_say_voices", lambda: [])
    assert bl._resolve_say_voice("Светлана") == "Светлана"
    # установлен мужской русский — Дмитрия говорим им, а не Milena (T684)
    voices_yuri = [dict(name="Milena", lang="ru_RU", sample=""),
                   dict(name="Yuri", lang="ru_RU", sample="")]
    monkeypatch.setattr(bl, "installed_say_voices", lambda: voices_yuri)
    assert bl._resolve_say_voice("ru-RU-DmitryNeural") == "Yuri"
    assert bl._resolve_say_voice("ru-RU-SvetlanaNeural") == "Milena"


def test_bridge_tts_spawn_command(monkeypatch, tmp_path):
    """_spawn_say стартует say с текстовым файлом из RUNTIME и отдаёт pid."""
    from server import bridge as bl, config
    monkeypatch.setattr(config, "RUNTIME", tmp_path)
    monkeypatch.setattr(bl, "installed_say_voices",
                        lambda: [dict(name="Milena", lang="ru_RU", sample="")])
    procs = []

    class _FakeProc:
        def __init__(self, args):
            self._args = args
            self.pid = 4711

    def fake_popen(args, **kw):
        procs.append((args, kw))
        return _FakeProc(args)

    monkeypatch.setattr(bl.subprocess, "Popen", fake_popen)
    pid = bl._spawn_say("Голос!", voice="Milena", rate=150)
    assert pid == 4711
    assert len(procs) == 1
    args, kw = procs[0]
    assert args[:2] == ["say", "-v"] and args[-1].endswith(".txt")
    assert kw["start_new_session"] is True
    # файл с текстом создан в RUNTIME
    fname = args[args.index("-f") + 1]
    assert (tmp_path / fname.split("/")[-1]).exists()
    assert (tmp_path / fname.split("/")[-1]).read_text() == "Голос!"


def test_bridge_llm_proxy_fallback_without_provider(monkeypatch):
    """T1273: bridge/llm без явного провайдера идёт через chat_with_fallback
    (T499): выключенные владельцем провайдеры не кандидаты — раньше били
    напрямую в LLM_EXEC_PROVIDER (19.11: 11×502 по выключенному anthropic)."""
    calls = {}

    def fake_fallback(model, messages, *, role="exec", system=None, tools=None,
                      temperature=None, **kw):
        calls.update(model=model, role=role)
        return llm.LLMResponse(calls=[])

    from server import bridge as bl
    monkeypatch.setattr(bl.llm, "chat_with_fallback", fake_fallback)
    res = bl._run_llm_proxy(LLMReq(messages=[{"role": "user", "content": "hi"}],
                                   model="m"))
    assert res["text"] == ""
    assert calls["role"] == "exec" and calls["model"] == "m"
