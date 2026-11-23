from server import config, store
from server.tools import registry


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path / "root")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    (config.ROOT).mkdir(parents=True)
    (config.TASKS).mkdir(parents=True)
    (config.META).mkdir(parents=True)
    (config.RUNTIME).mkdir(parents=True)
    return config.ROOT


def test_registry_has_core_tools():
    names = {t["name"] for t in registry.list_tools()}
    assert {"bash", "read_file", "write_file", "list_dir",
            "fetch_url", "ask", "log", "finish"} <= names


def test_dispatch_unknown_tool():
    res = registry.dispatch("no_such", {}, ctx={})
    assert res["ok"] is False and "unknown" in res["error"]


def test_write_and_read_file_within_root(tmp_path, monkeypatch):
    root = _prep(tmp_path, monkeypatch)
    res = registry.dispatch("write_file",
                            {"path": "notes/a.md", "content": "привет"},
                            ctx={"task_id": "T1"})
    assert res["ok"] is True
    assert (root / "notes" / "a.md").read_text() == "привет"
    r2 = registry.dispatch("read_file", {"path": "notes/a.md"}, ctx={})
    assert r2["result"]["content"] == "привет"


def test_file_tools_reject_outside_root(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    outside = tmp_path / "outside"
    outside.mkdir()
    leaked = outside / "leak.txt"
    res = registry.dispatch("read_file",
                            {"path": "../secrets.txt"},
                            ctx={})
    assert res["ok"] is False
    # абсолютный путь, указывающий вне ROOT
    res2 = registry.dispatch("write_file",
                             {"path": str(leaked), "content": "x"},
                             ctx={})
    assert res2["ok"] is False
    assert not leaked.exists()  # диск вне ROOT не тронут


def test_log_writes_runtime_log_and_returns(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    res = registry.dispatch("log", {"line": "шаг тест"},
                            ctx={"task_id": "T9"})
    assert res["ok"] is True
    assert "шаг тест" in store.read_log("T9")


def test_bash_tool_respects_exec_disabled(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)  # задаёт ROOT/TASKS/META/RUNTIME на tmp
    monkeypatch.setattr(config, "BRIDGE_EXEC_ENABLED", False)
    res = registry.dispatch("bash", {"cmd": "echo hi"}, ctx={})
    assert res["ok"] is False and "disabled" in res["error"]


def test_finish_sets_status(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    tid = store.create_task(text="решить").get("id") or "T0"
    res = registry.dispatch("finish", {"ok": True, "result": "готово"},
                            ctx={"task_id": tid})
    assert res["ok"] is True
    t = store.read_task(tid)
    assert t["status"] == "done" and t["result"] == "готово"


def test_ask_uses_adviser_roles_with_fallback(tmp_path, monkeypatch):
    """Несколько советников: первый упал — инструмент ответит вторым (живым)."""
    import sys
    from server import llm, tools  # noqa: F401 (ask.py импортируется реестром)
    import server.tools.ask as ask_mod

    monkeypatch.setattr(config, "_ROLE_SET", {"exec": False, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [], "adviser": [
                            {"provider": "broken", "model": "x"},
                            {"provider": "ollama", "model": "q3"}]})
    monkeypatch.setattr(config, "_role_idx", {})
    seen = []

    def fake(model, messages, *, provider=None, system=None, tools=None,
             temperature=None):
        seen.append(provider)
        if provider == "broken":
            raise ValueError("нет сети")
        return llm.LLMResponse(text="ответ живого советника")

    monkeypatch.setattr(ask_mod.llm, "chat", fake)
    res = registry.dispatch("ask", {"prompt": "вопрос"}, ctx={})
    assert res["ok"] is True
    assert res["result"]["answer"] == "ответ живого советника"
    assert seen == ["broken", "ollama"]  # пробовал по очереди


def test_ask_fails_when_all_advisers_down(tmp_path, monkeypatch):
    from server import llm
    import server.tools.ask as ask_mod

    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [], "adviser": [{"provider": "broken", "model": "x"}]})
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": False, "adviser": True})
    monkeypatch.setattr(config, "_role_idx", {})

    def boom(model, messages, *, provider=None, system=None, tools=None,
             temperature=None):
        raise ValueError("все советники недоступны")

    monkeypatch.setattr(ask_mod.llm, "chat", boom)
    res = registry.dispatch("ask", {"prompt": "вопрос"}, ctx={})
    assert res["ok"] is True  # инструмент «отвечает», но с текстом ошибки
    assert "все советники" in res["result"]["error"]


def test_finish_accepts_status_for_small_models(tmp_path, monkeypatch):
    # малые локальные модели (qwen3 и т.п.) шлют {'status': 'done'} без ok —
    # приём status сохраняет им работоспособность
    _prep(tmp_path, monkeypatch)
    tid = store.create_task(text="решить").get("id") or "T0"
    res = registry.dispatch("finish", {"status": "done", "result": "ок"},
                            ctx={"task_id": tid})
    assert res["ok"] is True
    t = store.read_task(tid)
    assert t["status"] == "done" and t["result"] == "ок"
    tid2 = store.create_task(text="стоп").get("id") or "T1"
    res2 = registry.dispatch("finish", {"status": "blocked", "result": "не смог"},
                             ctx={"task_id": tid2})
    assert res2["ok"] is True
    assert store.read_task(tid2)["status"] == "blocked"
