# TEST_REPORT.md — AI-помощник на встречах (промпт 10/30, задача T1511)

Дата: 30.11.2026. Все прогоны — на изолированном state (tmp_path), без
production-данных и внешних отправок.

## Команды и результаты

| Команда | Результат |
|---|---|
| `.venv/bin/python -m pytest tests/test_meetings.py -q` | **9 passed** (0.9s) |
| `.venv/bin/python -m pytest tests/test_meetings.py tests/test_api.py tests/test_store.py -q` | **156 passed** (21s) — смежные не сломаны |
| `cd web && npx vitest run` | **498 passed** (46 файлов) |
| `cd web && npm run build` (tsc -b + vite) | **успешно** (2 TS-ошибки найдены и исправлены по ходу) |

Примечание: предупреждения «api.telegram.org» в stderr прогонов — сетевые
отказы песочницы для не связанных с фичей тестов телеграма; на результат
не влияют.

## Обязательные кейсы промпта (раздел 7)

| Кейс | Тест | Статус |
|---|---|---|
| «может быть сделаем» не становится обязательством | `test_hedged_phrase_is_not_obligation` | ✅ |
| Повторный import не создаёт новые действия | `test_reimport_does_not_duplicate` | ✅ |
| Недоступное STT объясняется явно | `test_api_rejects_audio_with_explicit_stt_error` (422) | ✅ |
| Незнакомый участник не получает доступ к записи | `test_api_unknown_participant_gets_no_access` (403) | ✅ |
| Модификация после approve создаёт новую ревизию | `test_edit_after_approve_creates_new_revision` | ✅ |

Негативные: пустая стенограмма (400), approve из approved (идемпотентно),
create-actions из draft (409), повторный create-actions без дублей,
несуществующая встреча (404) — `test_import_validates_input`,
`test_approve_and_create_actions_negative`.

## E2E-сценарий

`test_api_import_and_full_flow` (TestClient): стенограмма с неоднозначными
фразами («может быть сделаем автотесты», поручение без исполнителя) →
черновик протокола с привязкой к строкам → правка пункта → approve →
create-actions создаёт задачи **только** из подтверждённых поручений с
известным исполнителем → повторный вызов дублей не даёт. Пройден в составе
9 passed.

## Не запускалось / ограничения

- E2E на живом сервере не выполнялся: процесс запущен до появления
  `/api/meetings` (curl сейчас отдаёт 404), рестарт в задаче запрещён.
  Проверку на живом сервисе сделает владелец после рестарта
  (`! bash scripts/fix-net.sh`).
- Линтеры: eslint фронта на изменённой зоне не гонялся (vitest + tsc пройдены);
  python-линтера в репозитории для фоновых задач нет — стиль следует
  соседним модулям.
