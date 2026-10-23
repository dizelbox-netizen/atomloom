"""Корневой conftest: ограничивает обход коллекции pytest.

tests/ — пакет, поэтому pytest сканирует и корень assistant/. Секретные и
служебные каталоги/файлы туда попадать не должны (ни по соображениям
приватности, ни потому, что файлы вроде .env.example могут быть недоступны
песочнице ИИ-агента — PermissionError валит всю коллекцию).
"""
collect_ignore = [".env.example", ".env"]
collect_ignore_glob = [
    ".omniroute", ".venv", ".idea", ".claude", ".git",
    "state", "web", "docs", "node_modules",
]
