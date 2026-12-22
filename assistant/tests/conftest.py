import os

"""Общие фикстуры. Главное: глобальное состояние конфигурации ролей
(_ROLE_SET/_ROLE_PROVIDERS) переживает тесты и «протекает» между ними —
сбрасываем ДО каждого теста, иначе падают несвязанные тесты (fallback vs
явная очистка)."""
import pytest

from server import config, llm, model_router, orchestrator, routing, search_index


@pytest.fixture(autouse=True)
def _isolate_queue_workers(monkeypatch, tmp_path):
    # TestClient starts the supervisor during lifespan. A manual /run can
    # also request a slot directly, even with the supervisor disabled.
    # Real shell loops poll port 8700 regardless of the test's STATE.
    monkeypatch.setattr(config, "AGENT_LOOP_SUPERVISE_S", 0)
    monkeypatch.setenv("ASSISTANT_AGENT_LOOP_SUPERVISE_S", "0")

    def isolated(operation):
        def invoke(base, slot, script):
            # Orchestrator tests use their own script under tmp_path.
            if not script.resolve().is_relative_to(tmp_path.resolve()):
                return False
            return operation(base, slot, script)
        return invoke

    monkeypatch.setattr(orchestrator, "_start_slot", isolated(orchestrator._start_slot))
    monkeypatch.setattr(orchestrator, "_stop_slot", isolated(orchestrator._stop_slot))


@pytest.fixture(autouse=True)
def _reset_role_state(monkeypatch, tmp_path):
    # Фоновые тики тестового приложения не должны читать рабочий архив
    # или создавать модели по временной очереди.
    from server import goal_learning, research_archive, research_models
    async def no_background_training():
        return None
    monkeypatch.setattr(goal_learning, "run_loop", no_background_training)
    monkeypatch.setattr(research_models, "directory", lambda: tmp_path / "models" / "research")
    monkeypatch.setattr(research_archive, "path", lambda: tmp_path / "experiments.sqlite3")
    monkeypatch.setattr(research_archive, "source_path", lambda: tmp_path / "lab.sqlite3")
    config._ROLE_SET = {"exec": False, "adviser": False}
    config._ROLE_PROVIDERS = {"exec": [], "adviser": []}
    config._role_idx = {}
    # Индекс — отдельный глобальный путь, не следующий за config.META при
    # monkeypatch тестовых каталогов. Не даём задачам из tmp_path перезаписать
    # индекс рабочего state/ и пересекающиеся task id.
    monkeypatch.setattr(search_index, "DB", tmp_path / "tasks.index.db")
    monkeypatch.setattr(config, "CACHE_DB", tmp_path / "cache.db")
    monkeypatch.setattr(config, "DATABASES", tmp_path / "databases")
    monkeypatch.setattr(config, "ASSISTANT_DB_DIR", config.DATABASES / "assistant")
    monkeypatch.setattr(config, "MODELS", tmp_path / "models")
    monkeypatch.setattr(config, "LEARNING_DB", config.MODELS / "learning.json")
    monkeypatch.setattr(config, "GRAPH", tmp_path / "indexes/graph")
    monkeypatch.setattr(config, "LOGS", tmp_path / "logs")
    monkeypatch.setattr(config, "AUDIT", config.LOGS / "audit")
    config.AUDIT.mkdir(parents=True, exist_ok=True)
    llm.reset_circuit_breakers()
    # Аренды — та же история, что и индекс: тестовые задачи получают id вида
    # <день>-T001…, совпадающий с живыми задачами рабочего state/leases/, и
    # next/claim видели «чужую» живую аренду → ready=[] и флаки-падения
    # (тесты test_queue_history_and_backoff, test_agents — 04.11, T408).
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    # LLM-метрики — третий глобальный путь: server/llm.py пишет в
    # config.AUDIT/llm-metrics.jsonl (продовый state/logs/audit/), и pytest-прогоны
    # оставляли там эхо тестов (fake/fb-on, «ollama 401» в /api/health) —
    # искажали observability. Изолируем в tmp_path, как индекс и аренды выше
    # (найдено 06.11, T505).
    monkeypatch.setattr(llm, "_metrics_path", lambda: tmp_path / "llm-metrics.jsonl")
    # Shadow-журнал model_router (assistant-008) — шестой глобальный путь:
    # тесты с task в chat_with_fallback не должны писать боевой
    # state/logs/audit/router-shadow.jsonl (изоляция как у llm-метрик, T505).
    monkeypatch.setattr(model_router, "_shadow_path",
                        lambda: tmp_path / "router-shadow.jsonl")
    # RouteDecision и canary-конфиг (фича 26, T1500) — те же глобальные
    # пути config.META: изолируем, чтобы тестовые task id не писали боевые
    # state/meta/routing-decisions/ и не включали canary владельца.
    monkeypatch.setattr(routing, "_decisions_dir",
                        lambda: tmp_path / "routing-decisions")
    monkeypatch.setattr(routing, "_config_path",
                        lambda: tmp_path / "routing-config.json")
    # BACKUPS_DIR — четвёртый глобальный путь: тесты с `with TestClient(app)`
    # запускают startup-события (_backup_loop), и без изоляции каждый такой
    # тест писал боевой 341-МБ архив в state/backups (08.11, T619: 3 архива
    # за 4 минуты, без аудита — audit уходил в tmp-META).
    monkeypatch.setattr(config, "BACKUPS_DIR", tmp_path / "backups")
    # Каталог задач - пятый глобальный путь: тест, роняющий пару с auth-ошибкой
    # (test_llm.py "ollama/m1", текст мока "bad key"), через хук T699
    # (_record_failure -> _notify_excluded -> llm_health.on_model_excluded ->
    # store.create_task) создавал боевую задачу llm-health в рабочей очереди
    # (11.11: T713 "ollama/m1 исключена из роутинга" после каждого прогона).
    # Изолируем в tmp_path - тесты сами переправляют TASKS, где им нужен
    # нестандартный каталог (найдено 11.11, T713).
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    # Тесты настроек (POST /api/settings/exec) переключают BRIDGE_EXEC_ENABLED
    # в_process через apply_settings — без восстановления следующие файлы
    # (test_bridge) видят «exec disabled» (403) — найдено 05.11, T452.
    orig_exec = (config.BRIDGE_EXEC_ENABLED,
                 config.BRIDGE_EXEC_MAX_TIMEOUT_S, config.BRIDGE_EXEC_MAX_BYTES)
    # Герметичность к живой машине: config.py при импорте грузит
    # state/settings.json (_load_settings), и llm.disabled владельца
    # (напр. ollama, T496) протекал в тесты — guard «советников нет»
    # отсекал вызовы там, где тест стабит LLM и ждёт 200/502.
    # Тестам, которым нужен disabled, ставить его самим (monkeypatch).
    orig_llm_disabled = set(config.LLM_DISABLED)
    config.LLM_DISABLED = set()
    # fallback-провайдер советника — тот же источник утечек, что и
    # llm.disabled: apply_settings (roles.adviser.provider) пишет модульную
    # переменную, и без сброса «ollama» из чужого теста включала советника
    # в последующих (fallback-пара в llm_roles, T499).
    orig_adviser_provider = config.LLM_ADVISER_PROVIDER
    config.LLM_ADVISER_PROVIDER = os.environ.get("LLM_ADVISER_PROVIDER", "")
    yield
    (config.BRIDGE_EXEC_ENABLED,
     config.BRIDGE_EXEC_MAX_TIMEOUT_S, config.BRIDGE_EXEC_MAX_BYTES) = orig_exec
    config.LLM_DISABLED = orig_llm_disabled
    config.LLM_ADVISER_PROVIDER = orig_adviser_provider
