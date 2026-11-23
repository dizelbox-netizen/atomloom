# План тестирования Telegram-бота

Дата: 14.11.2026 (T953). Автотесты: `tests/test_telegram_bot.py` (52 шт.,
mock Telegram API — FakeClient + мок локального API). Реальный чат не
используется.

## Покрытие обязательных сценариев (п.27 ТЗ)

| # | Сценарий | Тест |
|---|---|---|
| 1 | /start авторизованного | test_start_authed_shows_menu |
| 2 | /start неизвестного | test_unknown_user_rejected |
| 3 | Главное меню | test_menu_counters_from_api |
| 4 | Навигация по разделам | test_skills_list_and_card, test_agents_view_states |
| 5 | Создание текстом | test_new_task_flow_via_button |
| 6 | Повторная доставка Update | test_duplicate_update_processed_once |
| 7 | Создание через кнопки | test_new_task_flow_via_button (b:new) |
| 8-9 | Список и пагинация | test_tasks_list_and_pagination, test_tasks_category_switch_and_pages |
| 10 | Открытие задачи | test_task_card_contextual_buttons |
| 11 | Добавление уточнения | test_note_flow_via_button |
| 12 | Привязка «ID: текст» | test_reply_id_colon_creates_note |
| 13 | Просмотр результата | test_task_card_contextual_buttons (result) |
| 14 | Skill с параметрами | test_skill_run_with_required_param_prompts |
| 15 | Ошибка параметров Skill | test_skill_input_invalid_number_reprompts |
| 16 | Просмотр агентов | test_agents_view_states, test_agent_off_requires_confirmation |
| 18 | Подтверждение решения | test_done_ok_claims_and_releases |
| 19 | Повторное нажатие подтверждения | test_done_ok_stale_confirmation_rejected |
| 20 | Устаревшая кнопка | test_task_card_missing_shows_stale_message |
| 21 | Отмена диалога | test_cancel_clears_pending |
| 22 | Восстановление после перезапуска | test_offset_survives_restart, test_pending_mode_survives_restart, test_state_ttl_clears_stale_input |
| 25-26 | Сбой/429 API | test_client_429_retries_after |
| 27 | Некорректная разметка | test_client_sends_and_parses_fallback |
| 30 | Неавторизованное управление | test_callback_unauth_no_action, test_group_chat_rejected |

## Не автоматизировано (ограничения)

- 17 (Workflow-этапы): просмотр цепочки задач не реализован — нет
  бэкенд-ручки представления этапов workflow; зафиксировано как
  ограничение в IMPLEMENTATION_STATUS.md.
- 23-24 (уведомления о завершении/дедуп): покрыты в tests/test_notify.py
  (test_on_task_event_*).
- 28 (длинный результат): обрезка покрыта task_result (лимит 3500);
  отдельного теста на 5000-знаковый результат нет — ручная проверка.
- 29 (ошибки загрузки файла): приём файлов в боте не реализован.
- E2E «Message → Task → Agent → Result → Telegram» — покрывается
  связкой тестов создания (5) + уведомлений (test_notify), сквозной
  прогон с реальным Telegram — только вручную (нет тестового бота).
