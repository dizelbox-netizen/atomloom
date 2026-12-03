# TEST_REPORT — Голосовое управление отовсюду (T1512)

## Команды и результаты (фактические)

| Команда | Результат |
|---|---|
| `.venv/bin/pytest tests/test_voice.py tests/test_telegram_bot.py -q` | **99 passed** (19 в test_voice: 14 исходных + 5 на ревью) |
| `.venv/bin/pytest -q` (полный набор, после исправлений ревью) | **1612 passed, 1 failed** (test_preferences.py::test_e2e_scenario — доревьюонный сбой в зоне store-дедупликации, воспроизводится без правок voice; 2:14) |
| `web: npx vitest run Composer.test.tsx voiceConsent.test.ts` | **16 passed** |
| `web: npx tsc --noEmit` | OK (0 ошибок) |
| `.venv/bin/python -m py_compile` (voice.py, router.py, main.py, config.py) | OK |
| ruff | не запущен: песочница запрещает ~/.cache/uv (uvx) и ruff нет в .venv |

## Дополнительные тесты (исправления ревью T1512, 30.11)

| Находка ревью | Исправление | Тест |
|---|---|---|
| 1 [medium] purge_expired не вызывался | `voice.retention_loop` в lifespan main.py (чистит сразу + раз в час, отменяется при остановке) | `test_retention_loop_runs_purge` |
| 2 [medium] идемпотентность деградировала после 100 запросов | `find_by_idempotency` — полный проход по каталогу (retention ограничивает объём); `list_requests` сортирует по created_at | `test_idempotency_beyond_list_limit`, `test_list_requests_newest_first` |
| 3 [low] лимит 300 с не работал в API-пути | `POST /api/voice/transcribe` принимает Form `duration` и валидирует тем же лимитом | `test_api_rejects_long_duration` |
| 4 [low] LOW_CONFIDENCE не использовался | `transcribe_request(confidence=…)`: confidence < 0.6 → `uncertainties` + обязательное подтверждение даже для show_status | `test_low_confidence_forces_confirmation` |
| 5 [low] фоновая задача без ссылки (GC/потеря исключения) | `voice.spawn_bg` (множество `_BG_TASKS` + done_callback, паттерн main._spawn_bg) | покрытие через `test_retention_loop_runs_purge`, API-путь `test_api_transcribe_background_poll` |

## Обязательные сценарии (п.7 промпта)

- **Повторное голосовое Update не создаёт вторую задачу** —
  `test_voice_update_twice_no_duplicate_task`: дубль по update_id-offset,
  по idempotency_key и при утрате state-файла (рестарт) — везде 1 задача.
- **Нет STT / сбой → запрос текста, не вымышленный transcript** —
  `test_voice_without_stt_replies_hint` (существующий), 
  `test_transcribe_failure_no_fake_transcript`: status=failed,
  transcript пуст.
- **Чужой voice не прикрепляется к задаче другого владельца** —
  `test_confirm_actor_mismatch_403`: actor не совпал → 403.
- **Удаление аудио не удаляет подтверждённый текст** —
  `test_purge_removes_old_keeps_task_text`: запрос удалён по retention,
  текст задачи сохранён. Аудио-байты вообще не хранятся.

## Сквозной сценарий (раздел 1 промпта)

`test_api_transcribe_interpret_confirm`: голосовой файл →
POST /api/voice/transcribe (wait) → transcript «Создай задачу проверить
метрики сервиса» → intent=new_task → confirm → задача создана в store →
повторный confirm → already_done, задач по-прежнему 1.
Telegram-путь: голос → «Распознаю…» → предпросмотр с интентом → «Да» →
задача со ссылкой (`test_voice_update_twice_no_duplicate_task`).

## Не проверено / ограничения

- Реальный whisper/STT не запускался: провайдера на машине нет; STT
  замокан в тестах. Подключение — `notify.telegram.stt_command`.
- REST-эндпоинты проверены TestClient (изолированный state), не живым
  сервером: правки вступят в силу после рестарта сервиса.
- Speech error rate / доля исправлений: нет размеченного набора — метрика
  не собиралась (нужен реальный STT-провайдер).
