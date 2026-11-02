"""Общие фикстуры. Главное: глобальное состояние конфигурации ролей
(_ROLE_SET/_ROLE_PROVIDERS) переживает тесты и «протекает» между ними —
сбрасываем ДО каждого теста, иначе падают несвязанные тесты (fallback vs
явная очистка)."""
import pytest

from server import config, llm, search_index


@pytest.fixture(autouse=True)
def _reset_role_state(monkeypatch, tmp_path):
    config._ROLE_SET = {"exec": False, "adviser": False}
    config._ROLE_PROVIDERS = {"exec": [], "adviser": []}
    config._role_idx = {}
    # Индекс — отдельный глобальный путь, не следующий за config.META при
    # monkeypatch тестовых каталогов. Не даём задачам из tmp_path перезаписать
    # индекс рабочего state/ и пересекающиеся task id.
    monkeypatch.setattr(search_index, "DB", tmp_path / "tasks.index.db")
    llm.reset_circuit_breakers()
    yield
