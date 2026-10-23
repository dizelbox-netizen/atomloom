"""Автообнаружение доступных источников данных и инструментов.

Собирает локальные каталоги, MCP-серверы, HTTP-плагины и интеграции.
Это основа для «Обновить всё» и новых подключений без правки кода.
"""
from __future__ import annotations

from pathlib import Path

from server import config, plugins


def discover() -> dict:
    sources: list[dict] = []
    roots = [
        ("knowledge", config.KNOWLEDGE, "*.md"),
        ("context", config.CONTEXT, "*.md"),
        ("inbox", config.INBOX, "**/*"),
        ("skills", config.SKILLS, "*/skill.md"),
    ]
    for kind, root, pattern in roots:
        if not root.exists():
            continue
        for p in root.glob(pattern):
            if p.is_file():
                sources.append({"kind": kind, "path": str(p.relative_to(config.ROOT)),
                                "name": p.stem, "file": True})

    mcp_servers = []
    try:
        from server import mcp
        mcp_servers = sorted(mcp.load_servers().keys())
    except Exception:
        mcp_servers = []

    plugin_sources = []
    for item in plugins.list_plugins():
        plugin_sources.append({
            "kind": "plugin", "name": item.get("name"),
            "url": item.get("url"), "type": item.get("type"),
        })

    integrations = ["chatzone", "jira/jit", "itm", "gitlab", "confluence",
                    "itc", "monitoring", "texter", "alerts", "overload"]
    return {
        "local_sources": sources,
        "mcp_servers": mcp_servers,
        "plugins": plugin_sources,
        "integrations": integrations,
        "counts": {
            "local": len(sources), "mcp": len(mcp_servers),
            "plugins": len(plugin_sources), "integrations": len(integrations),
        },
    }
