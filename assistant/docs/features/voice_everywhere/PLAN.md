# PLAN — Голосовое управление отовсюду (T1512, промпт 13/30)

## Существующая реализация (не дублируем — расширяем)

- `server/telegram/stt.py` (T953) — STT-адаптер: `notify.telegram.stt_command`,
  ffmpeg ogg→wav, таймауты, честный отказ без настроенного STT, очистка tmp.
- `server/telegram/router.py::_voice_input` (T953) — голос в Telegram →
  STT → предпросмотр → подтверждение → задача.
- `web/src/hooks/useSpeech.ts` (T621) — Web Speech API в Composer: уровни
  микрофона, таймауты тишины, подсказки разрешений по браузерам.
- `web/src/voiceConsent.ts` (assistant-012) — оголённое согласие в диктовке.
- `server/bridge.py` — TTS (`/api/bridge/tts`, macOS `say`).

## MVP

Серверный конвейер `server/voice.py`:

- **VoiceRequest** (schema_version=1) в `state/voice/<request_id>.json`:
  request_id, source, actor, chat, media (file_id/имя/размер/длительность/
  MIME), lang, transcript, confidence, status (received/transcribing/
  transcribed/failed/confirmed/rejected), intent (kind/parameters/
  requires_confirmation), task_id, idempotency_key, retention, created_at/
  updated_at, result. Аудио-байты НЕ хранятся (только метаданные).
- **classify_intent**: только разрешённые команды — new_task, add_note,
  show_status, draft_response; свободный текст → new_task с обязательным
  подтверждением.
- **Валидация загрузки**: ≤10 МБ, ≤300 с, MIME/суффикс из белого списка;
  имена временных файлов генерирует сервер (нет traversal), tmp очищается.
- **confirm** — идемпотентный: повторный confirm возвращает прежний результат,
  вторую задачу не создаёт; actor mismatch → 403.
- **retention**: настройки `voice_input` (enabled/consent/retention_days);
  аудио удаляется сразу после транскрипции, запросы чистятся по
  retention_days; подтверждённый текст живёт в задаче независимо от аудио.

API (FastAPI-роут, аддитивно):

- `POST /api/voice/transcribe` — multipart-файл → 202 + request (фон:
  статусы через `GET /api/voice/requests/{id}`), либо `wait=true` — синхронно.
- `POST /api/voice/interpret` — интент по тексту или существующему запросу.
- `POST /api/voice/confirm` — исполнение интента через существующий Task API
  (store.create_task / store.append_note / store.read_task).
- `GET /api/voice/requests/{request_id}` — статус.

Telegram: `_voice_input` идёт через конвейер (idempotency_key = tg update_id),
интенсы учитываются в подтверждении.

## Файлы

- новый: `server/voice.py`, `tests/test_voice.py`, `docs/features/voice_everywhere/*`
- правки: `server/config.py` (+VOICE dir), `server/main.py` (+роут),
  `server/telegram/router.py` (голос через конвейер)

## Тесты (п.7 промпта)

1. Повторное голосовое Update/confirm не создаёт вторую задачу.
2. Нет STT/низкая уверенность → status=failed/запрос текста, не вымышленный
   transcript.
3. Чужой voice не прикрепляется к задаче другого владельца (actor mismatch).
4. Удаление аудио не удаляет подтверждённый текст.
Плюс: лимиты/MIME-негативы, retention purge, API-интеграция (TestClient).

## Feature flag и откат

- `settings.voice_input.enabled=false` — роуты 503, Telegram-голос честно
  сообщает об отключении.
- Откат: удалить роут из main.py и voice.py; telegram возвращается к старой
  ветке (изменение в router.py изолировано в `_voice_input`).

## Риски

- whisper возвращает текст без confidence → confidence=None, подтверждение
  обязательно (консервативный дефолт).
- Транскрипция в MVP выполняется в процессе сервера с таймаутом 180 с;
  для API-пути статус через polling, долгие аудио — как failed по таймауту.
