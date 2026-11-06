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
    # Аренды — та же история, что и индекс: тестовые задачи получают id вида
    # <день>-T001…, совпадающий с живыми задачами рабочего state/leases/, и
    # next/claim видели «чужую» живую аренду → ready=[] и флаки-падения
    # (тесты test_queue_history_and_backoff, test_agents — 04.11, T408).
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    # Тесты настроек (POST /api/settings/exec) переключают BRIDGE_EXEC_ENABLED
    # в_process через apply_settings — без восстановления следующие файлы
    # (test_bridge) видят «exec disabled» (403) — найдено 05.11, T452.
    orig_exec = (config.BRIDGE_EXEC_ENABLED,
                 config.BRIDGE_EXEC_MAX_TIMEOUT_S, config.BRIDGE_EXEC_MAX_BYTES)
    orig_llm_disabled = set(config.LLM_DISABLED)
    yield
    (config.BRIDGE_EXEC_ENABLED,
     config.BRIDGE_EXEC_MAX_TIMEOUT_S, config.BRIDGE_EXEC_MAX_BYTES) = orig_exec
    config.LLM_DISABLED = orig_llm_disabled
