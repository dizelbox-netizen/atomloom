"""Автообнаружение источников (server/sources.py): локальные каталоги,
MCP-серверы (в т.ч. отказ загрузки), HTTP-плагины и фиксированные интеграции.
"""
from server import config, plugins, sources


def _dirs(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    state = tmp_path / "state"
    for name in ("knowledge", "context", "inbox", "skills"):
        (state / name).mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "STATE", state)
    monkeypatch.setattr(config, "KNOWLEDGE", state / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", state / "context")
    monkeypatch.setattr(config, "INBOX", state / "inbox")
    monkeypatch.setattr(config, "SKILLS", state / "skills")
    return state


def test_discover_counts_local_files(tmp_path, monkeypatch):
    state = _dirs(tmp_path, monkeypatch)
    (state / "knowledge" / "a.md").write_text("a", encoding="utf-8")
    (state / "context" / "b.md").write_text("b", encoding="utf-8")
    (state / "inbox" / "2026" / "12").mkdir(parents=True)
    (state / "inbox" / "2026" / "12" / "c.txt").write_text("c", encoding="utf-8")
    (state / "skills" / "myskill").mkdir()
    (state / "skills" / "myskill" / "skill.md").write_text("---\ntitle: x\n---\n", encoding="utf-8")
    (state / "skills" / "myskill" / "experience.md").write_text("exp", encoding="utf-8")
    import server.mcp as mcp
    monkeypatch.setattr(mcp, "load_servers", lambda: dict())
    monkeypatch.setattr(plugins, "list_plugins", lambda: [])
    out = sources.discover()
    kinds = dict((s["kind"], s) for s in out["local_sources"])
    assert set(kinds) == dict(knowledge=1, context=1, inbox=1, skills=1).keys()
    assert kinds["knowledge"]["name"] == "a"
    assert kinds["skills"]["name"] == "skill" and kinds["skills"]["file"] is True
    assert out["counts"]["local"] == 4
    assert out["mcp_servers"] == [] and out["plugins"] == []
    assert out["counts"]["integrations"] == len(out["integrations"]) == 10
    assert "chatzone" in out["integrations"] and "gitlab" in out["integrations"]


def test_discover_skips_missing_roots(tmp_path, monkeypatch):
    state = tmp_path / "state"
    (state / "knowledge").mkdir(parents=True)
    monkeypatch.setattr(config, "STATE", state)
    monkeypatch.setattr(config, "KNOWLEDGE", state / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", state / "context")  # не создан
    monkeypatch.setattr(config, "INBOX", state / "inbox")
    monkeypatch.setattr(config, "SKILLS", state / "skills")
    monkeypatch.setattr(plugins, "list_plugins", lambda: [])
    out = sources.discover()
    assert out["local_sources"] == [] and out["counts"]["local"] == 0


def test_discover_lists_mcp_and_plugins(tmp_path, monkeypatch):
    import server.mcp as mcp
    state = _dirs(tmp_path, monkeypatch)
    monkeypatch.setattr(mcp, "load_servers", lambda: dict(zeus=1, atlas=2))
    (state / "plugins").mkdir(exist_ok=True)
    monkeypatch.setattr(config, "PLUGINS_DIR", state / "plugins")
    monkeypatch.setattr(plugins, "list_plugins",
                        lambda: [dict(name="weather", url="http://x", type="http")])
    out = sources.discover()
    assert out["mcp_servers"] == ["atlas", "zeus"]
    assert out["plugins"] == [dict(kind="plugin", name="weather",
                                   url="http://x", type="http")]
    assert out["counts"]["mcp"] == 2 and out["counts"]["plugins"] == 1


def test_discover_survives_mcp_failure(tmp_path, monkeypatch):
    import server.mcp as mcp

    def boom():
        raise RuntimeError("нет конфига")
    state = _dirs(tmp_path, monkeypatch)
    monkeypatch.setattr(mcp, "load_servers", boom)
    monkeypatch.setattr(plugins, "list_plugins", lambda: [])
    out = sources.discover()
    assert out["mcp_servers"] == [] and out["counts"]["mcp"] == 0
