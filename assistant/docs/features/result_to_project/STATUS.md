# STATUS: Из результата в проект одним действием (T1516)

Дата: 30.11.2026. Статус: **реализовано, тесты и сборка пройдены**.

## Что сделано

| Слой | Файл | Что |
|---|---|---|
| Backend | `server/project_draft.py` (новый) | build_draft / confirm_draft: классификация рекомендаций, provenance, идемпотентность, дедуп, компенсация |
| API | `server/main.py` | 3 эндпоинта: preview / confirm / draft GET |
| Frontend | `web/src/api.ts` | типы + previewProjectDraft / confirmProjectDraft / getProjectDraft |
| Frontend | `web/src/components/ProjectDraftPanel.tsx` (новый) | кнопка у done-задачи, модалка предпросмотра, подтверждение |
| Frontend | `web/src/components/TaskDetailPanel.tsx` | подключение панели в блок контракта |
| Frontend | `web/src/components/ProjectDraftPanel.test.tsx` (новый) | 4 теста компонента |
| Тесты | `tests/test_project_draft.py` (новый) | 14 тестов, включая E2E через API и компенсацию сбоя |

## Контракты v1

- `ProjectDraft`: `draft_id` (детерминированный `draft-<task_id>-<hash8>`),
  `source_task`, `source_result_version`, `title`, `goal`, `criteria[]`,
  `risks[]`, `duplicates[]`, `task_nodes[]` (key, title, text, decision,
  verification_status, provenance), `idempotency_key`.
- `ProjectDraftNode.decision` ∈ approved | proposed | excluded;
  refuted не поднимается выше excluded (API отклоняет 400).
- Confirm payload: `draft_id`, `idempotency_key`, `title`, `goal`,
  `confirm_duplicate`, `nodes[]` (key + decision владельца), `by`.
- Ответ confirm: `parent` (id/title/url), `stages[]`, `reused`,
  `conversion_run_id`. Повторный confirm того же результата возвращает
  `reused: true` и тот же `parent_id` — второй проект не создаётся.
- ConversionRun: `state/meta/project_conversions/conv-<task>-<hash8>.json`,
  ключ `to-project:<task_id>:<hash8>`, статусы confirmed | failed.

## Ограничения (MVP, осознанные)

- Дедуп цели — по нормализованной строке среди задач с тегом `project`;
  семантическое «похожие проекты» без LLM (совпадение подстрок заголовка).
- Этапы не получают intent-карточки с provenance в machine-readable поле —
  прогенанс в тексте этапа.
- «Добавить этапы в существующий проект» не реализовано: при дубликате
  предлагается подтвердить существующий проект вручную или сознательно
  создать новый (confirm_duplicate).

## Блокеры / следующий шаг

- **Нужен рестарт сервера**, чтобы эндпоинты заработали на живом инстансе:
  `! bash scripts/fix-net.sh` (правка не подхватывается без рестарта).
