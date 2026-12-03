# TEST_REPORT: Контекст по контактам (промпт 11/30, T1509)

Дата: 30.11.2026. Команды и фактические результаты.

## Backend: pytest

```
.venv/bin/pytest tests/test_contacts.py -q
→ 17 passed, 1 warning in ~2s
```

Покрытые обязательные сценарии промпта (раздел 7):

| Сценарий | Тест | Результат |
|---|---|---|
| Два разных человека с одним именем не объединяются | `test_same_name_contacts_are_not_merged_automatically` | pass |
| Корпоративная роль не видит личный контакт | `test_personal_scope_hidden_from_non_owner`, `test_project_scope_acl` | pass |
| Старая неподтверждённая договорённость помечена устаревшей | `test_stale_fact_marked_not_deleted` | pass |
| Удалённый источник больше не используется | `test_removed_source_fact_unavailable` | pass |
| Карточка показывает только факты с источниками | `test_card_shows_only_sourced_facts`, `test_fact_requires_source_ref` | pass |
| Merge с аудитом, без confirm — отказ, повторный merge — ошибка | `test_merge_requires_confirm`, `test_merge_moves_identifiers_and_facts_with_audit` | pass |
| Split с историей и без confirm | `test_split_unmerges_with_history`, `test_split_unknown_identifier_fails` | pass |
| Валидация полей | `test_create_contact_validation_errors` | pass |
| Связка с задачами (contacts-поле, email в тексте) | `test_task_matches_by_contacts_field_and_identifiers` | pass |
| Состояние переживает перезапуск | `test_restart_survives_state` | pass |

E2E (один сквозной сценарий, TestClient, изолированный tmp-state):
`test_api_e2e_create_task_context_merge_split` — создать два одноимённых
контакта → поиск → задача с обязательством → факт с source_ref → карточка
контекста → merge (без confirm → отказ; с confirm → 200) → split → в
итоге два активных контакта. **pass**.

Смежные тесты не сломаны:
```
.venv/bin/pytest tests/test_decisions.py tests/test_day_planner.py -q
→ 25 passed
```

## Frontend

```
npx tsc -b        → 0 ошибок
npx eslint src/components/ContactsPanel.tsx src/components/ContactsPanel.test.tsx
                  → 0 замечаний
npx vitest run src/components/ContactsPanel.test.tsx
                  → 6 passed
```

Полный vitest: `508 passed, 6 failed`. Все 6 провалов —
`TaskDetailPanel.test.tsx`, предсуществующие (мок `../api` без
`graphNeighbors` из параллельной задачи T1494/T1495; дифф этой задачи
TaskDetailPanel не касался — проверено `git diff`).

## Границы проверенного

- Живой сервер работал на коде до исправлений `merged_into`/stale:
  backend-исправления и страница «Контакты» требуют пересборки `web/`
  и рестарта сервера владельцем (`! bash scripts/fix-net.sh`). На живом
  сервере проверен только `GET /api/contacts` → `{"entries":[],
  "enabled":true}` (маршрут зарегистрирован и отвечает).
- E2E — на TestClient с изолированным tmp-`state/`, не на production-данных.
- Линтеры/типизация фронта — на изменённой зоне; полный vitest-прогон
  содержит предсуществующие провалы (см. выше).
