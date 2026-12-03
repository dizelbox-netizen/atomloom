# План: Из результата в проект одним действием (промпт 30/30, T1516)

Задача: `2026-11-30-T1516`, волна P1, фича 30/30.
Источник: результат завершённого исследования/аудита (Result Registry,
`state/results/<task_id>.json`) превращается в проект — родительскую задачу
с этапами — одним действием владельца, без копипаста и потери источников.

## Чек-лист

- [x] A. Стоп-условие: T1493–T1498 все в `done` (проверено перед стартом).
- [x] B. Разведка: results.py, workflow.py, store.py, quality.py; контракты
      findings (verification_status), create_stages (латинские имена этапов,
      «Готово, когда»), cancel_workflow (компенсация).
- [x] C. Backend `server/project_draft.py`: build_draft (классификация
      confirmed/evidence_ok -> approved, refuted -> excluded,
      unverified/evidence_failed -> proposed), provenance на каждый узел,
      risks из limitations, criteria из success_criteria.
- [x] D. Идемпотентность + дедуп + компенсация: ConversionRun с ключом
      `to-project:<task_id>:<hash8>`, реестр `state/meta/project_conversions/`;
      дедуп по источнику и по нормализованной цели; при сбое create_stages —
      cancel_workflow (этапы и родитель -> dropped), run -> failed, ретрай тем
      же ключом работает.
- [x] E. API `server/main.py`: POST /api/tasks/{id}/to-project/preview,
      POST /api/tasks/{id}/to-project/confirm,
      GET /api/project-drafts/{draft_id}.
- [x] F. UI `web/src/components/ProjectDraftPanel.tsx`: кнопка у done-задачи,
      модалка предпросмотра с редактированием title/goal и решениями по
      каждому узлу (включить/исключить/вернуть), предупреждение о дублях,
      refuted без включения, unverified-approved с предупреждением, экран
      успеха с переходом в созданный проект.
- [x] G. Тесты: 14 backend (test_project_draft.py) + 4 компонентных
      (ProjectDraftPanel.test.tsx), vitest, tsc, сборка web под service.lock,
      полный pytest.
- [x] H. Документация: PLAN/STATUS/TEST_REPORT в docs/features/result_to_project/.
- [x] I. VERIFY по требованиям тела задачи + отчёт в чат + release.

## Ключевые решения

1. MVP без Project Store: проект = родительская Task (tags: project) + этапы
   через workflow.create_stages. Отсутствие Goal Engine не блокирует.
2. Идемпотентность только для confirmed-рунов: failed-рун позволяет ретрай
   (детерминированный run_id перезаписывает запись).
3. Имена этапов — латиница (требование _bad_stage_id в workflow), ключ узла
   = `f|a-<n>-<slug>`; кириллические заголовки транслитерируются в slug
   урезанием до ASCII-подстроки, при пустом slug — fallback `node`.
4. Прогенанс в тексте каждого этапа: «Источник: находка F001, отчёт X,
   попытка Y, версия Z.» — источник доступен из каждой новой задачи.
5. Изменение хэша результата между preview и confirm блокирует confirm
   (результат пересобрался — черновик устарел).
