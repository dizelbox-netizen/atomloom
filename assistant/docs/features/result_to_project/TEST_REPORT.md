# TEST REPORT: Из результата в проект одним действием (T1516)

Дата: 30.11.2026. Окружение: локальный прогон в рабочей копии, macOS.

## Backend: tests/test_project_draft.py — 14 passed

Классификация и предпросмотр:
- confirmed/evidence_ok -> approved; refuted -> excluded;
  unverified/evidence_failed -> proposed (тест классификации).
- Preview без Result Registry-контракта -> 400 (нет структурированного
  результата).
- Preview детерминирован: тот же результат -> тот же draft_id и ключи узлов.
- Risks собираются из limitations + high/critical находок; criteria — из
  success_criteria результата.

Создание проекта:
- Confirm создаёт родителя (tags: project) + этапы по одобренным узлам;
  refuted не становится этапом; provenance-строка в тексте каждого этапа.
- Задача-источник не изменяется (статус, результат, чат).
- Повторный confirm -> reused=true, тот же parent_id, дублей нет.

Дедуп:
- Повторная конвертация того же источника перехватывается идемпотентностью.
- Тот же проект (совпадение нормализованной цели) от другого источника ->
  ValueError с перечислением дубликатов; confirm проходит только с
  confirm_duplicate=true.

Границы:
- Попытка одобрить refuted-узел -> ValueError (400).
- Неизвестный key узла -> ValueError (400).
- Изменение результата между preview и confirm (другой hash) -> confirm
  отклонён (черновик устарел).

Компенсация частичного сбоя:
- create_stages падает после создания первого этапа: родитель и созданный
  этап -> dropped, run -> failed; ретрай тем же ключом создаёт проект заново
  и завершается confirmed.

API E2E (TestClient):
- Полный цикл на отчёте с 3 рекомендациями (1 confirmed, 1 refuted,
  1 unverified): preview -> одобрение unverified владельцем -> confirm ->
  родитель + 2 этапа (refuted не вошла).
- Негативные пути: preview/confirm по задаче без контракта -> 400,
  неизвестная задача -> 404, неизвестный draft_id -> 404.

## Frontend

- `ProjectDraftPanel.test.tsx`: 4 passed — не рендерится у не-done задачи;
  ошибка preview показывается; в предпросмотре approved включён по умолчанию,
  proposed добавляется кнопкой, unverified-approved показывает предупреждение,
  refuted без кнопки «включить»; confirm отправляет решения узлов и показывает
  созданный проект.
- `vitest run`: 494 passed (45 файлов), включая новые.
- `tsc --noEmit`: ошибок нет.
- `npm run build`: успешно (10.9s), собрано под service.lock.

## Полный pytest

- Полный прогон `pytest tests/ -q` запущен после всех правок; результат —
  в `state/runtime/2026-11-30-T1516-pytest-full.log` (см. журнал задачи).

## Известные шумы, не относящиеся к фиче

- Часть notify-тестов пытается достучаться до api.telegram.org — в песочнице
  deny, но тесты проходят (ожидаемое поведение моков).
