import pytest
from fastapi.testclient import TestClient

from server import config, llm, main
from server.bridge import ExecReq, FetchReq, LLMReq, _run_exec, _run_fetch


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


def test_bridge_fetch_rejects_non_http(client):
    r = client.post("/api/bridge/fetch", json={"url": "file:///etc/passwd"})
    assert r.status_code == 200 and r.json()["ok"] is False
    assert r.json()["error"] == "unsupported_scheme"


class _FakeResp:
    """Фейковый httpx.Response для _run_fetch (json не зовётся)."""
    def __init__(self, status_code, text, content_type):
        self.status_code = status_code
        self._text = text
        self.headers = {"content-type": content_type}

    @property
    def text(self):
        return self._text


def test_bridge_fetch_mock(monkeypatch):
    calls = {}

    monkeypatch.setattr("server.bridge.security.assert_fetch_allowed", lambda _url: None)

    def fake_request(method, url, **kw):
        calls.update(method=method, url=url, timeout=kw.get("timeout"))
        return _FakeResp(200, "тело ответа", "text/plain")

    monkeypatch.setattr("server.bridge.httpx.request", fake_request)
    # use_cache=False: иначе первый прогон кэширует мок-ответ в
    # персистентный cache.db, а следующий возвращает кэш-хит мимо
    # fake_request (флаки полного прогона 04.11)
    res = _run_fetch(FetchReq(url="https://example.com/x", timeout_s=10,
                              use_cache=False))
    assert res["ok"] is True and res["status_code"] == 200
    assert res["body"] == "тело ответа"
    assert calls["method"] == "GET" and calls["timeout"] == 10


def test_bridge_fetch_revalidates_redirect_target(monkeypatch):
    calls = []
    monkeypatch.setattr("server.bridge.security.assert_fetch_allowed",
                        lambda url: (_ for _ in ()).throw(ValueError("private"))
                        if "127.0.0.1" in url else None)

    class RedirectResp:
        status_code = 302
        headers = {"location": "http://127.0.0.1/admin"}
        text = ""

    def fake_request(method, url, **kw):
        calls.append((method, url, kw.get("follow_redirects")))
        return RedirectResp()

    monkeypatch.setattr("server.bridge.httpx.request", fake_request)
    res = _run_fetch(FetchReq(url="https://example.com/start"))
    assert res["ok"] is False and res["error"] == "blocked_by_security"
    assert len(calls) == 1 and calls[0][2] is False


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


def test_bridge_tts_spawns_say(client, monkeypatch):
    from server import bridge as bl
    spawned = {}

    def fake_spawn(text, voice, rate):
        spawned.update(text=text, voice=voice, rate=rate)
        return 4242

    monkeypatch.setattr(bl, "_spawn_say", fake_spawn)
    r = client.post("/api/bridge/tts",
                    json={"text": "  Привет, ассистент!  ", "rate": 150})
    assert r.status_code == 200
    assert r.json() == {"ok": True, "pid": 4242}
    assert spawned == {"text": "Привет, ассистент!", "voice": "Milena",
                       "rate": 150}


def test_bridge_tts_rejects_empty(client, monkeypatch):
    from server import bridge as bl
    monkeypatch.setattr(bl, "_spawn_say", _no_say)
    r = client.post("/api/bridge/tts", json={"text": "   "})
    assert r.status_code == 400


def test_bridge_tts_spawn_command(monkeypatch, tmp_path):
    """_spawn_say стартует say с текстовым файлом из RUNTIME и отдаёт pid."""
    from server import bridge as bl, config
    monkeypatch.setattr(config, "RUNTIME", tmp_path)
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
