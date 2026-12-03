# TEST_REPORT — Фича 12/30 «Умные дайджесты» (задача 2026-11-30-T1508)

Дата: 2026-11-30. Агент: claude#2 (run 8aee13a4928b). Python: .venv (3.11.17).

## Unit / интеграционные (backend)

Команда: `.venv/bin/python -m pytest tests/test_digests.py -q`
Результат: **11 passed**.

| Кейс (промпт, раздел 7) | Тест | Результат |
|---|---|---|
| Один период не отправляется дважды | test_same_window_not_sent_twice, test_digest_id_stable | pass |
| Источник недоступен — предупреждающий текст | test_source_unavailable_warning | pass |
| Пустой день — нет длинного дайджеста | test_empty_day_no_digest | pass |
| Событие чужого workspace не появляется | test_foreign_scope_event_excluded | pass |
| Тихие часы соблюдаются | test_quiet_hours_postponed | pass |
| Технические события исключаются | test_technical_events_excluded | pass |
| Переживает рестарт (run-файлы, watermark) | test_restart_persistence | pass |
| Production-рассылка выключена по умолчанию | test_send_disabled_by_default | pass |
| Два тика в пределах отправки не дублируют | test_tick_same_hour_single_run | pass |
| API: preview/settings/history/test-send (негатив: 400 без тест-чата, 400 на невалидный send_hour) | test_api_preview_settings_history_test_send | pass |

Дополнительно: тестовая отправка стабится в тестах (autouse-фикстура
`_no_real_send`) — реальные Telegram-чаты из тестов не задеваются.

## UI (web)

- `npx vitest run src/components/DigestsPanel.test.tsx` → **4 passed**
  (секции дайджеста, empty-состояние, error-состояние, partial-warning);
- `npx tsc -b --noEmit` → 0 ошибок;
- `npm run build` (tsc -b && vite build, под service.lock) → ok.

## E2E (демонстрация пользовательского сценария)

`.venv/bin/python` + реальный `state/meta/events.outbox.jsonl` (read-only):
preview за 24 ч собрал дайджест с разделами «Главное / Нужен ты / Далее»,
confidence=full, digest_id стабильный. Раздел «Нужен ты» показал 6 реальных
задач (2 blocked, 4 waits_owner) — сценарий «не 25 событий, а короткий отчёт»
выполнен (сводка с цифрами + сгруппированные пункты).

Production-отправка в Telegram в демонстрации не выполнялась: send_enabled
по умолчанию выключен (политика промпта — не засорять production); доставка
покрыта тестами со стабом send_text.

## Регресс (полный прогон)

Команда: `.venv/bin/python -m pytest tests/ -q`
Результат: **1574 passed, 4 failed** (2:18).

Падения — НЕ из зоны этой фичи, все 4 — voice-подсистема, параллельно
реализуемая другим агентом (P1-13 «Голосовое управление», opencode#1,
файлы tests/test_voice.py untracked, test_telegram_bot.py изменён до
старта этой задачи):

- tests/test_telegram_bot.py::test_voice_with_stt_confirms_then_creates
- tests/test_voice.py::test_voice_update_twice_no_duplicate_task
- tests/test_voice.py::test_voice_oversize_rejected
- tests/test_voice.py::test_api_rejects_bad_upload

Проверка причастности: `pytest tests/test_telegram_bot.py --deselect …voice…`
→ **79 passed** — весь telegram-контракт, включая правки router.py/client.py
этой задачи, зелёный; падают только STT-кейсы незавершённой voice-фичи.

## Ограничения

- Новый код сервера требует рестарта сервиса, чтобы эндпоинты /api/digests/*,
  команда /digest и фоновый цикл заработали на живом сервере (рестарт из
  задачи запрещён правилами).
- LLM-пересказ («почему важно» на естественном языке) не входит в MVP —
  детерминированная сборка из событий/задач.
- Обратная связь из дайджеста («Пропустить тип событий», «Это важно») —
  следующий шаг, контракт настроек уже хранит max_items/исключения.
