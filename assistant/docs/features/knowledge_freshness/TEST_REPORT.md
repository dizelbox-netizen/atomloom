# TEST REPORT: Память с контролем актуальности (T1497)

Дата: 30.11.2026. Окружение: локальное, изолированный state (pytest tmp_path).

## Команды и результаты

| Команда | Результат |
|---|---|
| `.venv/bin/python -m pytest tests/test_knowledge_freshness.py tests/test_knowledge_engine.py tests/test_knowledge_lifecycle.py tests/test_decisions.py -q` | **35 passed**, 1 warning (deprecation starlette) |
| `cd web && npx tsc --noEmit` | **0 ошибок** (exit 0) |
| `cd web && npx vitest run src/components/SearchPage.test.tsx` | **3 passed** |

## Обязательные сценарии (промпт 19/30 §7)

| Сценарий | Тест | Итог |
|---|---|---|
| Документ изменился → знание stale | `test_source_change_marks_stale` | ✅ статус stale, причина «исходник изменился» в warning, `requires_verification=true` |
| Статичное решение не устаревает из-за возраста | `test_age_alone_does_not_stale` | ✅ observed_at=2020, исходник совпадает → confidence=validated |
| Stale не подаётся как подтверждённый факт | `test_stale_not_served_as_fact` | ✅ confidence=stale, warning непустой, запись в конце выдачи collect |
| Недоступный источник ≠ verified | `test_missing_source_not_verified` | ✅ stale; revalidate отдаёт missing, статус не «validated» |
| Старые ссылки и история сохранены | `test_supersede_preserves_history` | ✅ supersedes/superseded_by, история старой дополнена, не стёрта |
| Идемпотентность revalidate | `test_revalidate_idempotent` | ✅ повторный вызов — тот же результат, статус не меняется |
| Первая фиксация исходника — не «changed» | `test_revalidate_first_observation` | ✅ unverified + запись хэша |
| rejected: пересмотр только по факту | `test_rejected_needs_revisit_on_change` | ✅ статус rejected сохранён, в истории needs_revisit |
| API (stale/revalidate/supersede, 404) | `test_api_freshness_endpoints` | ✅ schema_version=1, причины и метрики; неизвестный kid → 404 |

## Не запускалось / ограничения

- E2E на живом сервере: правки backend требуют рестарта сервиса (из задачи
  рестартовать запрещено); фронтенд-дистрибутив не пересобирался под
  service.lock. Логика покрыта unit-тестами через TestClient (без LIFESPAN-
  зависимостей watcher).
- Smoke существующих зон: прогнан knowledge/decisions кластер и SearchPage
  vitest; полный `pytest -q` не запускался из-за параллельных правок других
  агентов в рабочем дереве — риск несовместимостей минимален (дифф аддитивен).
