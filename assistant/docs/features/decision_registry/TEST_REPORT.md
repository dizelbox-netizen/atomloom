# TEST_REPORT — Реестр решений (промпт 20/30, T1496)

Дата: 2026-11-30. Среда: локальная машина владельца, изолированный state
(tmp_path), production не затронут.

## Команды и результаты (фактические)

| Команда | Результат |
|---|---|
| `.venv/bin/pytest tests/test_decisions.py -q` | **10 passed** |
| `.venv/bin/pytest tests/test_knowledge_engine.py tests/test_knowledge_lifecycle.py tests/test_memory_trust.py -q` | **62 passed** (регресс knowledge-зоны) |
| `.venv/bin/pytest tests/ -q` (полный backend) | **1488 passed, 0 failed** (2 мин) |
| повторный полный прогон после финальных VERIFY-правок (kind-гейт, decided_by/decided_at), 30.11 | **1488 passed, 0 failed** (105 с) |
| `npx tsc --noEmit` (web/) | **0 ошибок** |
| `npx vitest run` (web/) | **42 files, 471 passed** |
| `npm run build` (web/) | ✓ built (под service.lock) |

## Обязательные сценарии промпта (раздел 7)

| Сценарий | Тест | Статус |
|---|---|---|
| Отклонённое решение найдено при повторной формулировке | test_rejected_found_on_rephrase + интеграционный test_api_redis_scenario_end_to_end | passed |
| Нет прав на проект → нет доступа к решению | test_project_acl_blocks_other_actor + HTTP 403/200 | passed |
| Изменённые условия → новое предложение, старое решение сохранено | test_changed_conditions_create_revisit_proposal + история/revision-связка | passed |
| AI не может утверждать нормативное решение от имени владельца | test_agent_cannot_accept_normative_decision + HTTP-проверка (accepted от агента → proposed) | passed |

## E2E (сквозной сценарий промпта, раздел 1)
test_api_redis_scenario_end_to_end: «месяц назад отказались от Redis» →
«агент снова предлагает redis для кэширования» → реестр возвращает решение с
already_decided=true, причиной (memcached) и revisit_if → условия изменились
(p99 350мс) → propose-revisit создаёт proposed-запись, связанную revisits,
старое решение остаётся rejected → история содержит revisit-proposed.
Плюс ACL-проверка и нормативный запрет в том же прогоне.

## Не запущено / границы
- Живой сервер не рестартовал (запрещено агенту): API-контракт проверен
  TestClient'ом того же приложения FastAPI; для входа в живой UI нужен
  рестарт владельцем.
- E2E через реальный браузер (playwright) не запускал — вкладка «Решения»
  проверена компиляцией tsc, юнит/интеграционными тестами API и сборкой;
  смоук вручную — после рестарта.
- Idempotency-ключи для повторных POST — вне MVP: повторный вызов создаёт
  новую запись с новым id (безопасно, дубликаты различимы по id/времени).
- FTS5/embedding — baseline реализован токен-пересечением + topic_norm
  (единый стиль с knowledge.search_rejected); FTS5 не подключался.

## Метрики результата (после ввода в эксплуатацию)
Duplicate recommendations / reuse rate / premature revisit — измеримы после
рестарта по записям реестра; в MVP счётчики не встроены.
