"""Общие фикстуры. Главное: глобальное состояние конфигурации ролей
(_ROLE_SET/_ROLE_PROVIDERS) переживает тесты и «протекает» между ними —
сбрасываем ДО каждого теста, иначе падают несвязанные тесты (fallback vs
явная очистка)."""
import pytest

from server import config, llm


@pytest.fixture(autouse=True)
def _reset_role_state():
    config._ROLE_SET = {"exec": False, "adviser": False}
    config._ROLE_PROVIDERS = {"exec": [], "adviser": []}
    config._role_idx = {}
    llm.reset_circuit_breakers()
    yield
