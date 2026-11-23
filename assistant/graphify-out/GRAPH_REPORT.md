# Graph Report - assistant  (2026-11-20)

## Corpus Check
- 532 files · ~736,819 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 20 file(s) not represented in the graph (top: .plist 7, (none) 6, .csv 1)

## Summary
- 7225 nodes · 18621 edges · 450 communities (239 shown, 211 thin omitted)
- Extraction: 97% EXTRACTED · 3% INFERRED · 0% AMBIGUOUS · INFERRED: 547 edges (avg confidence: 0.88)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `5ddc96f4`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- test_autopilot_engine_empty_exec_roles_idle
- tests/test_plan.py
- test_notify.py
- api.ts
- create_task
- improve.py
- ContextSidebar.tsx
- views.py
- append_log
- learning.py
- TaskDetailPanel.tsx
- test_recovery_scenarios.py
- .post
- test_autopilot_engine_takes_second_while_running_under_limit
- .mcp.json
- auth.py
- SkillServiceTabs.tsx
- package.json
- Runner
- WorkflowEditor.tsx
- security.py
- list_tasks
- handle_message
- quality.py
- 📖 Руководство пользователя ассистента
- Markdown.tsx
- TgClient
- success_metrics.py
- test_cost.py
- time
- search_index.py
- test_schedule.py
- ChiefOfStaffPage.tsx
- test_email_poll.py
- ensure_skill
- test_security_policy.py
- settings.py
- test_task_plan.py
- server/agent.py
- llm_roles
- test_api.py
- bridge.py
- claim
- llm.py
- speechRu.ts
- _normalize_plan
- update_task
- _run_exec
- main.py
- json
- test_runner.py
- test_note_kinds.py
- orchestrator.py
- events.py
- require_owner_decision
- test_compute.py
- client
- post
- re
- context.py
- test_execution_budget.py
- test_profiles_harness.py
- test_telegram_bot.py
- analyze
- results.py
- observability.py
- test_evals.py
- react
- resources.py
- chief_api.py
- IMPLEMENTATION STATUS — прогресс реализации платформы
- Личный ИИ-ассистент: дизайн
- post
- list_tasks
- Автономный движок + хаб инструментов: дизайн (v2 исполнения)
- Личный ИИ-ассистент
- eligible
- model_registry.py
- llm-usage.py
- compute.py
- memory.py
- workspace.py
- chief_of_staff.py
- knowledge.py
- Composer.tsx
- create_stages
- TaskResultSpeech.tsx
- leases.py
- _post_event
- parallelize_task
- note_kind.py
- agent-loop.sh
- test_recovery_scenarios.py
- properties
- analyze_prompt
- compute_score
- threading
- create
- store.py
- ClarifyCard.tsx
- type
- test_evals_replay.py
- test_settings.py
- Исполнение агентами: найденная реализация
- ThreadRegistry.tsx
- properties
- skill.md
- compilerOptions
- План реализации (проект, эволюция)
- Целевая архитектура платформы (проектное решение)
- ADR-NNNN: <название решения>
- Технический аудит модулей ассистента — 2026-11-06
- Находки: ядро очереди (средний риск)
- Находки: LLM, знания, безопасность (средний риск)
- tests/test_agent.py
- os
- model_router.py
- test_skill_ai_assist.py
- time
- cache.py
- test_zombie_heartbeat_notifies_only_on_repeat
- Дизайн Workflow Engine (проект)
- Запуск личного ассистента (soft/assistant) — единый источник
- types.ts
- duty-watch.sh
- start_experiment
- _noop_runner
- _maybe_take_next_open_task
- test_concurrency_stages.py
- Текущая архитектура ассистента (Architecture Baseline)
- test_memory_trust.py
- Дизайн Knowledge Engine (проект)
- Находки: инфраструктура (агент «остальные модули»)
- Как пользоваться ассистентом (руководство владельца, T427/P5-20)
- Анализ личного ассистента и план развития
- Дизайн системы Skills v4 (проект)
- Карта модернизации модулей: FIX / IMPROVE / KEEP / DEFER / REJECT
- FakeFilesClient
- system.py
- TaskResultSpeech.test.tsx
- _mk_parent_with_subtask
- test_restart_script.py
- test_tools.py
- claim_task
- Модель данных (проектное расширение)
- 2026-11-12-assistant.md
- Архитектура ассистента
- stt.py
- server/__init__.py
- test_flow.py
- classify_note
- task_result.schema.json
- universal_catalog
- План миграции (обратная совместимость)
- Находки: ядро очереди (высокий риск)
- test_skill_pack_lifecycle.py
- job_status
- task_sections.py
- start.sh
- items
- _FakeRequest
- health
- IMPLEMENTATION STATUS — редизайн UI (задача 2026-11-14-T967)
- Стратегия тестирования
- Находки: LLM, знания, безопасность (высокий риск)
- test_notify_final_answer_channels
- WorkflowEditor.test.tsx
- policy.py
- test_execution_recovery.py
- atomic_write_text
- workflow.py
- Модель безопасности (найденное + проект)
- Карта подсистем
- Дизайн-система (T407)
- Г. Подробный план по возможностям
- env.sh
- browser-tabs-clean.sh
- docindex-watchdog.sh
- netzone-watchdog.sh
- run.sh
- stop.sh
- harness.py
- summary
- claim_task
- test_clone_mail.py
- system.md
- close-stale-sso-tabs.sh
- docindex-count.sh
- docindex-crawl-full2.sh
- docindex-supervisor.sh
- rotate-logs.sh
- service-watchdog.sh
- start-assistant.sh
- ui-screentest.sh
- 4. Workflow — многошаговые процессы
- complete_job
- status
- clarify.py
- enabled_llm_roles
- test_run_lifts_pause_and_wakes_capacity
- release_task
- chief_day_plan.py
- Жизненный цикл задачи (найденная реализация)
- harvest.md
- solve.md
- start.md
- test_tg_send_and_tg_call_reuse_shared_client
- ACCESSIBILITY_REPORT.md
- COMPONENT_INVENTORY.md
- DESIGN_DIRECTION.md
- INFORMATION_ARCHITECTURE.md
- INTERACTION_GUIDELINES.md
- RESPONSIVE_STRATEGY.md
- VISUAL_QA_REPORT.md
- dashboard
- append_note
- sa-form.sh
- sa-links.sh
- sa-probe.sh
- sa-revise1.sh
- sa-revise10.sh
- sa-revise11.sh
- sa-revise12.sh
- sa-revise13.sh
- sa-revise14.sh
- sa-revise15.sh
- sa-revise16.sh
- sa-revise16b.sh
- sa-revise16c.sh
- sa-revise17.sh
- sa-revise18.sh
- sa-revise2.sh
- sa-revise3.sh
- sa-revise4.sh
- sa-revise5.sh
- sa-revise6.sh
- sa-revise7.sh
- sa-revise8.sh
- sa-revise9.sh
- sa-select.sh
- walk
- archive/README.md
- check.sh
- close-safari-tabs.sh
- dev.sh
- docindex-cleanup.sh
- docindex-crawl-batch.sh
- docindex-crawl-full.sh
- docindex-crawl-missing.sh
- docindex-crawl-new.sh
- docindex-crawl-space.sh
- docindex-crawl-space2.sh
- docindex-crawl-space3.sh
- docindex-full2-restart.sh
- docindex-ingest.sh
- docindex-ingest2.sh
- docindex-spaces-cql.sh
- docindex-spaces-full.sh
- docindex-verify.sh
- docindex-watchdog-restart.sh
- e2e.sh
- fix-net.sh
- install.sh
- install-loops.sh
- kill-stale-uvicorn.sh
- UI-аудит текущего интерфейса (задача 2026-11-14-T967, 14.11.2026)
- metrics-success.sh
- restart-once.sh
- safari-agent-windows-cleanup.sh
- safari-tab.sh
- smoke.sh
- Опыт навыка: oms-audit-flow
- scripts/README.md
- exchange_mail.py
- test_loop_resume.py
- test_smtp_send_sets_in_reply_to
- test_skill_settings_patch_and_read
- test_skill_settings_auto_dialog_flag
- test_note_resets_attempts_so_blocked_task_can_be_closed
- publish_skill_version
- _metric_signals
- email.py
- plan
- Evaluation Dataset — эталонные задания ассистента
- Статус реализации (T953, 14.11.2026)
- start
- @vitejs/plugin-react
- notify.py
- test_patch_status_change_is_logged_in_history
- test_task_notes_pagination
- AgentsPanel.tsx
- test_note_with_attachments_adds_files_to_task
- test_notes_count_endpoint_agent_notes_not_owner
- category
- test_list_tasks_sorted_by_updated_desc
- assert_change_allowed
- Уведомления
- rank_task
- ADR-0001: Файловое состояние очереди и атомарный захват аренды через mkdir
- test_stop_engine_calls_runner_stop
- assistant
- UX-модель Telegram-бота
- Что мешало работать с задачами ассистента
- _accounts_poll
- Navigation Flow и callback-контракты
- Выполнено
- План тестирования Telegram-бота
- dependencies
- Мультиагентность: как брать задачи и не мешать друг другу
- read_log
- scripts
- draw_mouse.py
- Приложение 2. Конкретные фрагменты предлагаемых изменений
- Entry
- Compute Workers pilot (T427/P5-19, вердикт T421 — PILOT)
- _StubLLM
- name
- test_em_poll_allow_from_filter
- verification_status
- cleanup-scratch.sh
- screenagent — быстрый GUI-агент для macOS
- _apply_playbook
- Что владелец получил в 24 завершённых задачах
- test_note_edit_replaces_text_and_resume
- test_task_report_endpoint
- evals-regression.sh
- FakeAudio2
- Пять направлений развития: реализация 17 ноября 2026
- StickyAudio
- test_task_log_default_tail_10
- test_patch_task_intent
- @testing-library/jest-dom
- test_patch_priority_is_gone
- detect_kind
- execution_api.py
- pid_alive
- test_checkpoint_api_fencing_and_roundtrip
- test_release_handoff_stored_and_visible
- unchecked_plan_items
- axtree.py
- test_release_blocked_keeps_log
- test_release_blocked_shows_reason_without_requesting_owner_action
- test_skill_workflow_empty_graph_removes_workflow
- test_get_task_etag_304
- test_ws_brief_keeps_notes_tail
- Как ассистент выполнил задачи 19 ноября
- speechRu.test.ts
- to_screen
- test_subtask_parent_link
- tg_env
- test_task_card_nan_float_does_not_500
- test_note_appends_and_keeps_status
- test_note_on_skill_instance_goes_to_experience
- fake_run
- test_patch_result_persists
- Безопасность Telegram-интеграции
- observability.py
- test_autopilot_engine_skips_queue_tasks
- test_run_internal_error_does_not_stick_in_progress
- test_resume_route_returns_context
- test_bot_post_retries_once_on_transient
- chief-of-staff/IMPLEMENTATION_STATUS.md
- _plan_done_index
- test_task_list_nan_float_does_not_500
- ACTION_REGISTRY.md
- AUTONOMY_POLICY.md
- COMMUNICATION_POLICY.md
- DECISION_MEMORY.md
- EVENT_PROCESSING.md
- test_clone_status_board
- client

## God Nodes (most connected - your core abstractions)
1. `read_task()` - 417 edges
2. `update_task()` - 291 edges
3. `create_task()` - 218 edges
4. `api()` - 99 edges
5. `append_log()` - 83 edges
6. `claim()` - 74 edges
7. `ensure_skill()` - 66 edges
8. `TaskDetailPanel()` - 65 edges
9. `run_skill()` - 65 edges
10. `_post_event()` - 65 edges

## Surprising Connections (you probably didn't know these)
- `Хаб инструментов (`server/bridge.py`) — режимы доступа` --references--> `chat()`  [INFERRED]
  docs/superpowers/specs/2026-10-16-engine-bridge-design.md → server/llm.py
- `Task 2: провайдер `omniroute` в `llm.py`` --references--> `_ollama()`  [INFERRED]
  docs/superpowers/plans/2026-10-16-settings-connections.md → server/llm.py
- `Ключевые потоки` --references--> `create_task()`  [INFERRED]
  docs/architecture.md → server/store.py
- `Прогон 8 — уточнения 17:54 / 17:55 / 17:56 (14.11, opencode#2)` --references--> `taskDescription()`  [INFERRED]
  docs/ui-redesign/IMPLEMENTATION_STATUS.md → web/src/utils.ts
- `Инварианты обработчика callback` --references--> `is_allowed()`  [INFERRED]
  docs/telegram/CALLBACK_CONTRACTS.md → server/telegram/auth.py

## Import Cycles
- 2-file cycle: `web/src/components/Markdown.tsx -> web/src/components/ThreadRegistry.tsx -> web/src/components/Markdown.tsx`
- 2-file cycle: `server/chief_day_plan.py -> server/chief_of_staff.py -> server/chief_day_plan.py`
- 2-file cycle: `server/context.py -> server/knowledge.py -> server/context.py`
- 2-file cycle: `server/notify.py -> server/review.py -> server/notify.py`
- 2-file cycle: `server/notify.py -> server/settings.py -> server/notify.py`
- 2-file cycle: `server/compute.py -> server/plan.py -> server/compute.py`
- 2-file cycle: `server/plan.py -> server/queue_service.py -> server/plan.py`
- 2-file cycle: `server/plan.py -> server/workflow.py -> server/plan.py`
- 2-file cycle: `server/orchestrator.py -> server/profiles.py -> server/orchestrator.py`
- 2-file cycle: `server/queue_service.py -> server/workflow.py -> server/queue_service.py`
- 2-file cycle: `server/quality.py -> server/workflow.py -> server/quality.py`
- 2-file cycle: `server/store.py -> server/workflow.py -> server/store.py`
- 2-file cycle: `server/results.py -> server/review.py -> server/results.py`
- 2-file cycle: `server/quality.py -> server/results.py -> server/quality.py`
- 2-file cycle: `server/orchestrator.py -> server/queue_service.py -> server/orchestrator.py`
- 2-file cycle: `server/llm.py -> server/llm_health.py -> server/llm.py`
- 2-file cycle: `server/search_index.py -> server/store.py -> server/search_index.py`
- 3-file cycle: `server/llm.py -> server/model_router.py -> server/model_registry.py -> server/llm.py`
- 3-file cycle: `server/email.py -> server/notify.py -> server/review.py -> server/email.py`
- 3-file cycle: `server/events.py -> server/store.py -> server/workflow.py -> server/events.py`

## Communities (450 total, 211 thin omitted)

### Community 1 - "tests/test_plan.py"
Cohesion: 0.03
Nodes (79): 6. Завершение (release), pending_text(), set_llm_roles(), _append_task_note(), _post_status_note(), aggregate(), assess_complexity(), _can_aggregate() (+71 more)

### Community 2 - "test_notify.py"
Cohesion: 0.05
Nodes (31): _speak_neural(), speak_owner_action(), _voice_cfg(), rate(), notify_cfg(), test_handle_callback_list_builds_rows(), test_handle_callback_menu_help_cancel(), test_handle_callback_new_sets_pending() (+23 more)

### Community 3 - "api.ts"
Cohesion: 0.04
Nodes (126): Web, addEmailAccount(), addExperience(), addQualityCheck(), AgentProfilesView, aiDraftSkill(), analyzeSkillImprovements(), api() (+118 more)

### Community 4 - "create_task"
Cohesion: 0.04
Nodes (66): Review Focus, Task 2: Хранилище задач (server/store.py), unstrand_reopened_parents(), append_note(), create_task(), save_inbox_attachment(), _task_path(), test_completed_card_hides_historical_unanswered_form() (+58 more)

### Community 5 - "improve.py"
Cohesion: 0.13
Nodes (21): approve(), _baseline_task_ids(), change_area(), compare(), enabled(), _exp_history(), _experiments_path(), list_experiments() (+13 more)

### Community 6 - "ContextSidebar.tsx"
Cohesion: 0.05
Nodes (54): Task 9: Фронтенд — колонка «В курсе» (дайджесты + знания + harvest), react-dom, @testing-library/react, vitest, react-dom@^18.3.1, getContext(), readContext(), runHarvest() (+46 more)

### Community 7 - "views.py"
Cohesion: 0.08
Nodes (29): _cb_agent(), agent_card(), agents_view(), api(), _cat_tasks(), _cat_title(), esc(), fmt_dt() (+21 more)

### Community 8 - "append_log"
Cohesion: 0.04
Nodes (78): commit_release(), append_history(), _autosolve(), append_log(), amend_stages(), _append_stage(), apply_conditions(), apply_confirm_gate() (+70 more)

### Community 9 - "learning.py"
Cohesion: 0.13
Nodes (24): _auc(), _dot(), evaluate(), _train(), _events_path(), features(), _load(), _log_event() (+16 more)

### Community 10 - "TaskDetailPanel.tsx"
Cohesion: 0.05
Nodes (79): artifactUrl(), confirmBeta(), editNote(), getTaskArtifacts(), getTaskCost(), getTaskLog(), getTaskNotes(), getTaskResult() (+71 more)

### Community 11 - "test_recovery_scenarios.py"
Cohesion: 0.10
Nodes (18): backups_dir(), _compose_filters(), create_backup(), _cross_process_lock(), drill(), _include(), _manifest_path(), _reject_empty_archive() (+10 more)

### Community 12 - ".post"
Cohesion: 0.06
Nodes (23): configure_engine(), _free_port(), poll(), srv(), Srv, stub_llm(), test_01_health_and_static(), test_02_task_full_lifecycle() (+15 more)

### Community 13 - "test_autopilot_engine_takes_second_while_running_under_limit"
Cohesion: 0.18
Nodes (7): _launch_subtasks_for_test(), main_launch(), test_autopilot_engine_takes_most_prioritized(), test_autopilot_engine_takes_second_while_running_under_limit(), test_launch_subtasks_runs_parallel(), fake_start(), test_run_engine_starts_runner()

### Community 14 - ".mcp.json"
Cohesion: 0.05
Nodes (57): CODEGRAPH_TELEMETRY, DO_NOT_TRACK, MEMORY_FILE_PATH, codegraph, npx, python3, /Users/edudorov/go/src/gitlab.ozon.ru/oms/go/soft/assistant/.venv/bin/python, /Users/edudorov/.local/bin/uvx (+49 more)

### Community 15 - "auth.py"
Cohesion: 0.12
Nodes (13): Команды бота, Настройки (`state/settings.json` → `notify.telegram`), allow_groups(), allowed_users(), is_allowed(), is_owner(), learn_chat(), _tg_section() (+5 more)

### Community 16 - "SkillServiceTabs.tsx"
Cohesion: 0.10
Nodes (35): cancelWorkflow(), decideKnowledgeEntry(), decideStage(), getKnowledge(), getOrchestratorAgents(), getQuality(), KnowledgeEntry, listBridgeTools() (+27 more)

### Community 17 - "package.json"
Cohesion: 0.10
Nodes (27): eslint, @eslint/js, jsdom, tailwindcss, @testing-library/dom, @testing-library/user-event, @types/react, @types/react-dom (+19 more)

### Community 18 - "Runner"
Cohesion: 0.13
Nodes (12): 4. Работа, clean_handoff(), _Finished, _LeaseLost, _one_line(), Runner, _Stopped, _Timeout (+4 more)

### Community 19 - "WorkflowEditor.tsx"
Cohesion: 0.06
Nodes (42): bridgeLlm(), BASE_TEMPLATE, bezierGeom(), byName(), depBase(), edgeTypes, Field(), FlowCanvas() (+34 more)

### Community 20 - "security.py"
Cohesion: 0.11
Nodes (12): unregister(), upload_artifact(), handler(), assert_fetch_allowed(), _audit_path(), audit_rows(), is_command_allowed(), _is_public_ip() (+4 more)

### Community 21 - "list_tasks"
Cohesion: 0.15
Nodes (22): due_scheduled(), _maybe_autosolve(), _supersede_stale(), tick(), _tick_locked(), _as_int_or_0(), find_scheduled_occurrence(), parse_dt() (+14 more)

### Community 22 - "handle_message"
Cohesion: 0.11
Nodes (31): _cb_skillrun(), _cb_task(), _chief_command(), _command(), create_task(), _created_kb(), handle_callback(), handle_message() (+23 more)

### Community 23 - "quality.py"
Cohesion: 0.08
Nodes (33): task_quality_overview(), add_check(), all_passed(), blocking(), checks(), enabled(), handle_stage_done(), maintenance_tick() (+25 more)

### Community 24 - "📖 Руководство пользователя ассистента"
Cohesion: 0.08
Nodes (24): 10. Справочник API, 11. Типовые проблемы (FAQ), 1. Что это и как устроено, 3. Скилы (шаблоны задач), 5. Мультиагентность: кто решает задачи, 6. Подключения и мост инструментов, 7. Знания, контекст, поиск, 8. Диагностика и наблюдаемость (+16 more)

### Community 25 - "Markdown.tsx"
Cohesion: 0.10
Nodes (33): DocsPage(), openLightbox(), anchorId(), Block, CALLOUTS, clickImg(), collectImgs(), collectParaImages() (+25 more)

### Community 26 - "TgClient"
Cohesion: 0.06
Nodes (20): bot_post(), cfg_ready(), default_client(), _drop(), drop_shared_client(), _shared_client(), tg_cfg(), TgClient (+12 more)

### Community 27 - "success_metrics.py"
Cohesion: 0.09
Nodes (31): baseline_path(), _categories_snapshot(), _category(), compute(), goals_document(), _iter_jsonl(), _llm_tokens_ok(), _load_tasks() (+23 more)

### Community 28 - "test_cost.py"
Cohesion: 0.11
Nodes (23): _add_tokens(), _blank_tokens(), model_breakdown(), _parse_dt(), pending_summary(), task_cost(), time_breakdown(), client() (+15 more)

### Community 29 - "time"
Cohesion: 0.11
Nodes (18): execute(), main(), Компоненты, _center(), run(), click(), diff_region(), drag() (+10 more)

### Community 30 - "search_index.py"
Cohesion: 0.05
Nodes (53): context(), _connect(), _db(), _ensure(), rebuild(), _rebuild_locked(), remove_task(), _row() (+45 more)

### Community 31 - "test_schedule.py"
Cohesion: 0.11
Nodes (28): Fields, _fmt_dow(), _grab_int(), human_schedule(), _matches(), next_cron(), next_run(), parse_cron() (+20 more)

### Community 32 - "ChiefOfStaffPage.tsx"
Cohesion: 0.06
Nodes (61): addChiefEntry(), ChiefArea, ChiefBoard, ChiefCapture, ChiefDayPlan, ChiefDayPlanAction, ChiefDraft, ChiefEntry (+53 more)

### Community 33 - "test_email_poll.py"
Cohesion: 0.06
Nodes (25): _allowed_senders(), _imap_backoff_active(), _imap_backoff_key(), _imap_backoff_load(), _imap_backoff_set(), _letter_attachments(), _msg_body(), poll_accounts_once() (+17 more)

### Community 34 - "ensure_skill"
Cohesion: 0.07
Nodes (39): build_skill_recipe(), consolidate_skill_experience(), get_skill(), get_skill_workflow(), put_skill_workflow(), _script_path(), append_experience(), build_recipe() (+31 more)

### Community 35 - "test_security_policy.py"
Cohesion: 0.06
Nodes (28): handler(), handler(), _resolve(), handler(), client(), _hdr(), _mk_lease(), test_agent_lease_enables_write() (+20 more)

### Community 36 - "settings.py"
Cohesion: 0.10
Nodes (24): _tg_learn_chat(), email_secret(), _env_secret_clear(), _env_secret_set(), get_settings(), _mcp_view(), _notify_view(), _provider_view() (+16 more)

### Community 37 - "test_task_plan.py"
Cohesion: 0.08
Nodes (22): _plan_texts(), _prep(), test_delete_plan(), test_delete_plan_stays_empty(), test_owner_note_appends_plan_item(), test_parse_plan_ignores_inline_marker_in_description(), test_plan_capital_idempotent_put(), test_plan_gets_verify_block() (+14 more)

### Community 38 - "server/agent.py"
Cohesion: 0.10
Nodes (20): Task 10: Harvest-цикл (server/agent.py + POST /api/harvest), _agent_env(), _default_make_proc(), _drain(), harvest_prompt(), _lock_path(), _mcp_args(), _new_log_lines() (+12 more)

### Community 39 - "llm_roles"
Cohesion: 0.11
Nodes (11): Task 1: Каркас проекта + конфиг + тест-инфраструктура, ensure_layout(), llm_roles(), test_ensure_layout_creates_state_dirs(), test_ensure_layout_idempotent(), test_llm_roles_falls_back_to_single_executor(), test_llm_roles_returns_configured_list(), test_set_llm_roles_empty_list_is_explicit_configuration() (+3 more)

### Community 40 - "test_api.py"
Cohesion: 0.04
Nodes (9): test_autopilot_engine_idle_at_limit(), test_custom_worker_can_claim_with_capabilities_from_peek(), test_harvest_runs_mocked(), test_list_brief_strips_heavy_fields(), test_list_etag_differs_between_variants(), test_note_resumes_done_task(), test_release_blocked_no_duplicate_when_clarify_pending(), test_run_engine_rejects_when_busy() (+1 more)

### Community 41 - "bridge.py"
Cohesion: 0.04
Nodes (60): Task 2: Мост инструментов (`server/bridge.py`), Task 3: REST `/api/settings/*` (`server/settings.py`), Task 4: выключатель моста `BRIDGE_EXEC_ENABLED`, bridge.py (изменение — малая), llm.py (изменение), Server, Эндпоинты `/api/settings` (server/settings.py — новый APIRouter), bridge_audit() (+52 more)

### Community 42 - "claim"
Cohesion: 0.08
Nodes (36): claim(), info(), release(), start(), _target(), chat(), transfer(), _claim_result() (+28 more)

### Community 43 - "llm.py"
Cohesion: 0.06
Nodes (43): _cerebras(), _gemini(), _groq(), LLMResponse, _ollama(), _openai(), _openai_style(), _openrouter() (+35 more)

### Community 44 - "speechRu.ts"
Cohesion: 0.08
Nodes (34): applyRules(), applyStressDictionary(), expandNumbersWithUnits(), expandRates(), expandSlashes(), HUNDREDS_GEN, HUNDREDS_NOM, MILLION (+26 more)

### Community 45 - "_normalize_plan"
Cohesion: 0.33
Nodes (3): _cap_first(), _normalize_plan(), _parse_plan_entries()

### Community 46 - "update_task"
Cohesion: 0.04
Nodes (80): get_outcome(), _legacy_review_proof(), read_result_full(), _agent_base(), enabled(), _finalize_final_answer(), is_eligible(), maybe_auto_review() (+72 more)

### Community 47 - "_run_exec"
Cohesion: 0.11
Nodes (16): Task 1: Конфигурация и провайдеры LLM, Review Focus, Task 2: провайдер `omniroute` в `llm.py`, Task 5: веб — страница «Подключения», Task 6: финал — документация и живая проверка, Завершение, «Подключения»: страница настроек + провайдер OmniRoute — план реализации, OmniRoute (развёртывание — шаг пользователя) (+8 more)

### Community 48 - "main.py"
Cohesion: 0.04
Nodes (34): _agent_heartbeat_age(), artifact_read_endpoint(), artifacts_list_endpoint(), clone_status_board(), cost_pending(), events_recent_endpoint(), get_knowledge_entry(), get_task_notes() (+26 more)

### Community 49 - "json"
Cohesion: 0.07
Nodes (23): main(), load_key(), main(), call(), main(), main(), call(), load_key() (+15 more)

### Community 50 - "test_runner.py"
Cohesion: 0.11
Nodes (24): active(), active_count(), stop(), _fake_chat(), chat(), _prep(), test_runner_builds_provider_history_with_tool_turns(), chat() (+16 more)

### Community 51 - "test_note_kinds.py"
Cohesion: 0.11
Nodes (28): _flat_plan(), _mk_task(), _task(), test_agent_note_kind_ignored(), test_agent_report_cannot_become_owner_control(), test_auto_detect_status_without_kind(), test_bad_kind_rejected(), test_cancel_dropped_is_stop_state() (+20 more)

### Community 52 - "orchestrator.py"
Cohesion: 0.11
Nodes (24): is_enabled(), is_sandboxed(), _agent_loop_supervisor(), _loop_lease_active(), active_by_base(), _agent_cli(), agent_id(), alive_slots() (+16 more)

### Community 53 - "events.py"
Cohesion: 0.08
Nodes (24): canonical_type(), emit(), envelope(), on_event(), tail(), _spawn_planner(), _link_subtask(), patch_task() (+16 more)

### Community 54 - "require_owner_decision"
Cohesion: 0.07
Nodes (19): _api_access_guard(), confirm_task(), decide_stage_endpoint(), grant_decision_endpoint(), grant_request_endpoint(), grant_revoke_endpoint(), _lan_ip(), mobile_qr_svg() (+11 more)

### Community 55 - "test_compute.py"
Cohesion: 0.18
Nodes (18): next_job(), strategy(), submit_job(), test_browser_and_shell_require_explicit_caps(), test_capability_routing_filters_work_types(), test_complete_foreign_job_rejected(), test_fail_requeues_until_attempts_exhausted(), test_payload_limits() (+10 more)

### Community 57 - "post"
Cohesion: 0.12
Nodes (9): heartbeat(), next_job(), register(), strategy(), submit(), sweep(), test_tg_send_http_error_does_not_raise(), _fake_post() (+1 more)

### Community 58 - "re"
Cohesion: 0.05
Nodes (37): coords(), jpeg_size(), main(), shot_full(), t(), vlm(), _agg_sentences(), _dedup() (+29 more)

### Community 59 - "context.py"
Cohesion: 0.09
Nodes (27): _assemble(), _cache_put(), _clean_md(), current_task_hits(), _docs_cached(), _file_roots(), _file_unit(), _fingerprint() (+19 more)

### Community 60 - "test_execution_budget.py"
Cohesion: 0.13
Nodes (24): BudgetExceeded, _dir(), RunBudget, status(), _valid_run(), validate_budget(), deco(), Tool (+16 more)

### Community 61 - "test_profiles_harness.py"
Cohesion: 0.14
Nodes (21): get_agent_profile(), get(), needs_for(), pick_agent(), preferred(), _profile(), read_all(), save() (+13 more)

### Community 62 - "test_telegram_bot.py"
Cohesion: 0.06
Nodes (71): Состояния диалогов, handle_update(), api_response(), FakeClient, msg(), _skill_response(), _task_response(), test_agent_off_requires_confirmation() (+63 more)

### Community 63 - "analyze"
Cohesion: 0.16
Nodes (24): analyze(), decide(), _instances(), list_proposals(), on_release(), _path(), _save(), skill_improvements() (+16 more)

### Community 64 - "results.py"
Cohesion: 0.05
Nodes (63): acceptance(), achieved_level(), _achieved_level(), add_review_findings(), _artifact_intact(), artifacts(), _check_id(), _check_version() (+55 more)

### Community 65 - "observability.py"
Cohesion: 0.09
Nodes (25): Task 5: Интеграция в `server/main.py` — режимы engine/autopilot + /api/bridge, _autopilot_loop(), _backup_loop(), _lease_sweep_loop(), _lifespan(), _llm_probe_loop(), _log_rotation_loop(), _queue_idle_reasons() (+17 more)

### Community 66 - "test_evals.py"
Cohesion: 0.14
Nodes (17): enabled(), eval_case_of_task(), _evals_path(), list_evals(), _now_iso(), _parse_ts(), run_evals(), skill_metrics() (+9 more)

### Community 67 - "react"
Cohesion: 0.05
Nodes (47): react, App(), ChiefOfStaffPage, loadBoardWidth(), PAGE_TITLES, PageId, pushRecent(), SkillsPanel (+39 more)

### Community 68 - "resources.py"
Cohesion: 0.25
Nodes (13): acquire(), active(), _dir(), heartbeat(), _now(), release(), _safe(), _stale() (+5 more)

### Community 69 - "chief_api.py"
Cohesion: 0.13
Nodes (36): _agent(), analysis_context(), announce_task(), api_errors(), board(), check_pilot_access(), control_day_plan(), day_plan() (+28 more)

### Community 70 - "IMPLEMENTATION STATUS — прогресс реализации платформы"
Cohesion: 0.12
Nodes (17): IMPLEMENTATION STATUS — прогресс реализации платформы, Архитектурные решения (кратко), Известные проблемы, Мастер-промпт: статусы целей, Незавершённое / следующая задача, Нужен рестарт сервера, Проход 10 (Фаза 12): retry-прогресс в UI + живая приёмка, Проход 14 (Фаза 13): клонирование навыков (§23.1/§32/§39.1) + вкладки Версии/Метрики (+9 more)

### Community 71 - "Личный ИИ-ассистент: дизайн"
Cohesion: 0.08
Nodes (22): agent.py, harvest.md — собрать новое, scoring.py, solve.md — решить задачу, system.md — роль и правила, Агент-сценарии (`agent/`), Бэкенд, Контекст и цель (+14 more)

### Community 72 - "post"
Cohesion: 0.04
Nodes (28): add_experience(), analyze_skill_improvements(), api_notify(), approve_skill_experiment(), checkpoint_task(), compare_skill_experiment(), decide_knowledge_entry(), decide_skill_improvement() (+20 more)

### Community 74 - "list_tasks"
Cohesion: 0.10
Nodes (41): list_tasks(), capture(), control_day_plan(), decide(), entry(), mail_record(), policy(), save_day_plan() (+33 more)

### Community 75 - "Автономный движок + хаб инструментов: дизайн (v2 исполнения)"
Cohesion: 0.08
Nodes (25): Task 11: Скрипты, README, полный smoke (реальный агент + MCP), Global Constraints, Global Constraints, Автономный движок + хаб инструментов: дизайн (v2 исполнения), Безопасность и лучшие практики, Контекст и проблема, Конфигурация (`server/config.py` + `.env`), Модели (`server/llm.py`) (+17 more)

### Community 76 - "Личный ИИ-ассистент"
Cohesion: 0.08
Nodes (22): Инструкция для ИИ-агентов (личный ассистент, мультиагентная очередь), Интерактивные уточнения (clarify-блок), Миссия, Приоритет источников (assistant-001, 12.11), Работа с сервисом и задачами, Роли и обязанность исполнителя, Устройство (как читать состояние), E2E-набор «от а до я» (T455) (+14 more)

### Community 77 - "eligible"
Cohesion: 0.10
Nodes (16): active(), base_agent(), eligible(), _needs_tokens(), probe_stall_s(), _lease_for(), _set_probe_stall(), test_eligible_routing() (+8 more)

### Community 78 - "model_registry.py"
Cohesion: 0.11
Nodes (16): Task 1: Конфиг читает `state/settings.json` + поля OmniRoute, config.py (изменение), apply_settings(), llm_attr(), _load_settings(), entry(), _observed_stats(), _path() (+8 more)

### Community 79 - "llm-usage.py"
Cohesion: 0.17
Nodes (11): assign_tasks(), detect_agent(), fmt(), launch_starts(), load_claims(), load_requests(), load_task_windows(), main() (+3 more)

### Community 80 - "compute.py"
Cohesion: 0.25
Nodes (12): drop_worker(), hint_for_plan(), _job_matches_worker(), list_workers(), _load_workers(), register_worker(), _save_workers(), sweep_jobs() (+4 more)

### Community 81 - "memory.py"
Cohesion: 0.15
Nodes (18): _check_level(), clear_runtime(), MemoryError, read(), _read_runtime(), _runtime_paths(), write(), mem_root() (+10 more)

### Community 82 - "workspace.py"
Cohesion: 0.18
Nodes (9): _norm_path(), path_conflicts(), prepare_worktree(), _read_registry(), register_paths(), _registry_path(), release_paths(), remove_worktree() (+1 more)

### Community 83 - "chief_of_staff.py"
Cohesion: 0.13
Nodes (47): action_policy(), analysis_context(), applicable_rules(), change(), _check_revision(), Conflict, _db(), decide() (+39 more)

### Community 84 - "knowledge.py"
Cohesion: 0.12
Nodes (19): context_view(), _date(), _dir(), enabled(), _encode(), get(), _legacy_entries(), list_entries() (+11 more)

### Community 85 - "Composer.tsx"
Cohesion: 0.15
Nodes (20): Task 8: Фронтенд — композер (текст + голос + файлы), addNote(), createSkill(), createTask(), runTask(), uploadFiles(), Composer(), MicIcon() (+12 more)

### Community 86 - "create_stages"
Cohesion: 0.11
Nodes (18): open_tasks(), _bad_stage_id(), create_stages(), _node_to_spec(), _stage_plan(), _mk_stages(), _prep(), test_create_stages_and_overview() (+10 more)

### Community 87 - "TaskResultSpeech.tsx"
Cohesion: 0.18
Nodes (15): synthesizeSpeech(), textToHex(), DEFAULT_VOICE, NEURAL_VOICES, pickBrowserVoice(), plainSpeechText(), rankedVoices(), readSavedVoice() (+7 more)

### Community 88 - "leases.py"
Cohesion: 0.10
Nodes (25): _check_fencing(), _claim_lease(), _dir(), heartbeat(), LeaseHeld, _local_host(), _managed_processes_gone(), _now() (+17 more)

### Community 89 - "_post_event"
Cohesion: 0.04
Nodes (43): artifact_create_endpoint(), clone_skill(), create_skill(), create_task(), delete_agent_profile(), delete_note(), delete_plan(), delete_task() (+35 more)

### Community 90 - "parallelize_task"
Cohesion: 0.13
Nodes (13): begin_parallelize(), parallelize_task(), _plan_items(), test_analyze_prompt_llm_down_returns_none(), boom(), test_parallelize_creates_stages_and_plan(), test_parallelize_headings_go_to_agent_without_adviser(), test_parallelize_no_paragraph_split_without_llm() (+5 more)

### Community 91 - "note_kind.py"
Cohesion: 0.16
Nodes (11): amend_intent(), amend_plan(), replace(), content(), owner_updates(), _strings(), tagged(), validate_intent() (+3 more)

### Community 92 - "agent-loop.sh"
Cohesion: 0.25
Nodes (11): agent_ok(), kill_tree(), log(), log_probe_failure(), notify_owner(), run_with_timeout(), agent-loop.sh script, smoke_checks() (+3 more)

### Community 93 - "test_recovery_scenarios.py"
Cohesion: 0.06
Nodes (29): prune(), _fake_backup(), prep(), _task(), test_backup_drill_restores_to_temp(), test_backup_failure_removes_partial_archive(), test_backup_manifest_and_verify(), test_backup_prune_keeps_daily_tier() (+21 more)

### Community 94 - "properties"
Cohesion: 0.12
Nodes (16): maxLength, type, minLength, type, properties, enum, type, details (+8 more)

### Community 95 - "analyze_prompt"
Cohesion: 0.15
Nodes (11): analyze_prompt(), _prompt_chunks(), _system_prompt(), _llm_json(), fake(), test_analyze_prompt_long_text_sent_in_sections(), test_analyze_prompt_rejects_bad_deps(), test_analyze_prompt_rejects_cycle() (+3 more)

### Community 96 - "compute_score"
Cohesion: 0.29
Nodes (11): Task 3: Приоритизация (server/scoring.py), _age(), compute_score(), _deadline(), _importance(), _push(), _mk(), test_blocked_by_reduces() (+3 more)

### Community 97 - "threading"
Cohesion: 0.07
Nodes (36): call(), _close_process(), close_sessions(), _content_text(), _http_rpc(), list_tools(), load_servers(), MCPError (+28 more)

### Community 98 - "create"
Cohesion: 0.19
Nodes (20): create(), decide(), _prep(), test_collect_scope_inheritance(), test_create_defaults_proposed(), test_create_rejected_requires_decision_fields(), test_create_validation_errors(), test_decide_flow_and_history() (+12 more)

### Community 99 - "store.py"
Cohesion: 0.05
Nodes (41): 3. Inputs и валидация, 4. Запуск, 1. Создание, context_file(), cron_expr_valid(), activity_digest(), add_artifact(), _artifacts_index_path() (+33 more)

### Community 100 - "ClarifyCard.tsx"
Cohesion: 0.10
Nodes (36): AnswerNotesContext, answerTitle(), clarifyBlocks(), ClarifyCard(), clarifyKey(), ClarifyPayload, ClarifyQuestion, ClarifyRoundContext (+28 more)

### Community 101 - "type"
Cohesion: 0.13
Nodes (15): description, items, type, description, items, type, type, items (+7 more)

### Community 102 - "test_evals_replay.py"
Cohesion: 0.08
Nodes (48): compare(), fake_env(), last_report(), load_dataset(), _main(), _now_iso(), _run_check(), run_replay() (+40 more)

### Community 103 - "test_settings.py"
Cohesion: 0.12
Nodes (5): client(), test_notify_password_goes_to_env_file(), test_retired_provider_omniroute_purged(), test_voice_settings_roundtrip(), test_write_settings_strips_legacy_passwords()

### Community 104 - "Исполнение агентами: найденная реализация"
Cohesion: 0.18
Nodes (10): 10. Готовность к Harness Gateway, 1. Кто исполняет задачи, 2. Цикл agent-loop.sh (846 строк), 4. Harness-адаптеры (фактическая спецификация провайдеров), 5. Мост инструментов (server/bridge.py) — toolplane, 6. MCP-мост (server/mcp.py), 7. LLM-слой (server/llm.py), 8. Встроенный движок (runner.py + tools/) (+2 more)

### Community 105 - "ThreadRegistry.tsx"
Cohesion: 0.14
Nodes (21): bridgeExec(), AutoTextarea(), b64(), CardApi, CardProps, czToMarkdown(), DutyThread, FALLBACK_STYLE (+13 more)

### Community 106 - "properties"
Cohesion: 0.13
Nodes (15): minLength, type, type, enum, type, properties, attempt_id, checks (+7 more)

### Community 107 - "skill.md"
Cohesion: 0.11
Nodes (17): 0. Контекст (перед работой), 1. Критическое ревью аудита (claude), 2. Группировка, 3. Задача группы (по каждой группе), 4. Цикл пункта доработок внутри задачи группы, 5. Фиксация и завершение, Журнал решений при позадачном переносе (правила сессии T674), Как флоу формируется (динамика) (+9 more)

### Community 108 - "compilerOptions"
Cohesion: 0.14
Nodes (13): compilerOptions, isolatedModules, jsx, lib, module, moduleResolution, noEmit, skipLibCheck (+5 more)

### Community 109 - "План реализации (проект, эволюция)"
Cohesion: 0.17
Nodes (11): План реализации (проект, эволюция), Правила (мастер-промпт §41), Фаза 1 — Skills: версионирование и статусы (первый инкремент), Фаза 2 — Составные задачи: зависимости этапов, Фаза 3 — Workflow Engine, Фаза 4 — Agent Profiles + Harness Gateway, Фаза 5 — Knowledge Engine, Фаза 6 — Quality Engine (+3 more)

### Community 110 - "Целевая архитектура платформы (проектное решение)"
Cohesion: 0.18
Nodes (11): 0. Принцип, 1. Соответствие: существующее → целевое, 2. Сущности и хранение (эволюция файловой модели), 3. Workflow Engine (server/workflow.py), 4. Harness Gateway (server/harness.py), 5. Knowledge Engine (server/knowledge.py), 6. Quality Engine (server/quality.py), 7. UI (эволюция web/src) (+3 more)

### Community 111 - "ADR-NNNN: <название решения>"
Cohesion: 0.17
Nodes (10): ADR-NNNN: <название решения>, Альтернативы, Контекст, Последствия, Решение, Условия пересмотра, ADR (Architecture Decision Records) — реестр архитектурных решений, Зачем (+2 more)

### Community 112 - "Технический аудит модулей ассистента — 2026-11-06"
Cohesion: 0.18
Nodes (11): Evaluation Dataset, Вывод по безопасности, Методика, Метрики и классификация задач, Находки: LLM, знания, безопасность (низкий риск), Находки: ядро очереди (низкий риск, дублирование, расширяемость), Ограничения аудита, Приоритизированный backlog (+3 more)

### Community 113 - "Находки: ядро очереди (средний риск)"
Cohesion: 0.18
Nodes (11): 10. search_index.py:139–151 — FTS limit до фильтра по статусу, 11. workflow.py:996 — cwd от parents[4], 12. workflow.py:1001–1015 — неограниченный буфер stdout tool-этапа, 13. main.py:279–318 — reap orphan heartbeats убивает процессы по подстроке, 14. store.py:2257–2275 — save_inbox_attachment: TOCTOU + неатомарная запись, 5. main.py:189 — незакреплённая фоновая задача, 6. leases.py:309–314 — автопродление аренды по mtime лога, 7. main.py:1144–1181 + queue_service.py:35–48 — long-poll сканирует всё (+3 more)

### Community 114 - "Находки: LLM, знания, безопасность (средний риск)"
Cohesion: 0.17
Nodes (12): 19. Маскирование DSN не покрывает keyword-формат, 20. /api/health без токена из LAN отдаёт внутренние метрики, 21. _is_local_client fail-open, 22. DNS rebinding TOCTOU в fetch, 23. LLM-таймаут 120 с × fallback-цепочка, 24. MCP stdio: зомби-процессы, 25. quality: таймаут script-проверки без верхней границы + спавн потоков, 26. quality: тихая потеря результатов в daemon-потоке (+4 more)

### Community 115 - "tests/test_agent.py"
Cohesion: 0.19
Nodes (19): Task 4: Запуск агента (server/agent.py) + сценарии в `agent/`, run_agent(), task_prompt(), _log_writer_proc(), _prep(), _proc_spawn_raises(), test_run_agent_does_not_restream_stale_log_on_restart(), test_run_agent_failure_marks_task_blocked_with_reason() (+11 more)

### Community 116 - "os"
Cohesion: 0.03
Nodes (34): Архитектура, Подключения (настройки провайдеров), actions(), element_at(), typer(), ask(), _bridge_llm(), _openai_compatible() (+26 more)

### Community 117 - "model_router.py"
Cohesion: 0.08
Nodes (27): chat_with_fallback(), _candidate_score(), classify(), enabled(), rank(), route(), handler(), _cand() (+19 more)

### Community 118 - "test_skill_ai_assist.py"
Cohesion: 0.18
Nodes (7): client(), prep(), _prep(), test_ai_draft_non_json_fallback(), test_ai_draft_parses_json(), test_suggest_stages_adviser_down(), test_suggest_stages_returns_proposal()

### Community 119 - "time"
Cohesion: 0.03
Nodes (57): Review Focus, Task 3: Реестр инструментов (`server/tools/`), Task 4: Автономный runner (`server/runner.py`), Task 6: Smoke и документация, Автономный движок + хаб инструментов: план реализации, Завершение, _anthropic(), anthropic_messages() (+49 more)

### Community 120 - "cache.py"
Cohesion: 0.11
Nodes (22): _clean(), cmd_add_file(), cmd_clear(), cmd_search(), cmd_stats(), connect(), strip_html(), upsert() (+14 more)

### Community 121 - "test_zombie_heartbeat_notifies_only_on_repeat"
Cohesion: 0.17
Nodes (6): test_run_interactive_emits_status_event(), test_zombie_heartbeat_notifies_only_on_repeat(), test_replay_lifespan_keeps_api_without_background_actions(), test_on_task_event_skips_channel_loop(), fake_create_task(), main()

### Community 122 - "Дизайн Workflow Engine (проект)"
Cohesion: 0.20
Nodes (9): 1. Ключевое решение, 2. Модуль server/workflow.py, 3. Типы узлов → исполнители, 4. Статусы этапов, 5. Retry, rework, отмена, 6. Устойчивость, 7. Feature flag, 8. Тесты (мастер-промпт §39.2-39.3) (+1 more)

### Community 123 - "Запуск личного ассистента (soft/assistant) — единый источник"
Cohesion: 0.20
Nodes (9): Если после fix-net.sh что-то не так, Запуск личного ассистента (soft/assistant) — единый источник, Чего НЕ делать агенту, Шаг 1. Диагностика, Шаг 2. Попытка подъёма агентом (одна, без ретраев), Шаг 3. ЯВНО попросить владельца выполнить команду (обязательно), Шаг 4. Подтверждение (всегда, живым запросом), Шаг 5. Проверить фоновые циклы (+1 more)

### Community 124 - "types.ts"
Cohesion: 0.06
Nodes (44): Task 6: Фронтенд — каркас (Vite + React + TS + Tailwind 4), Task 7: Фронтенд — хуки, список задач, детали с живым стримом, getTask(), listTasks(), tasksWebSocketUrl(), task, ALL, Chip() (+36 more)

### Community 125 - "duty-watch.sh"
Cohesion: 0.47
Nodes (9): duty_active(), janitor_safari(), learn_full_periodic(), learn_periodic(), log(), notify_attention(), notify_window_expired(), duty-watch.sh script (+1 more)

### Community 126 - "start_experiment"
Cohesion: 0.21
Nodes (17): save_evals(), start_experiment(), read_skill_workflow(), _instance(), _prep(), _proposal(), _skill_with_workflow(), test_canary_regression_rollback_restores_baseline() (+9 more)

### Community 127 - "_noop_runner"
Cohesion: 0.20
Nodes (5): _noop_runner(), test_create_big_task_no_subtasks_by_default(), test_create_big_task_splits_with_decompose_flag(), test_create_scheduled_big_task_not_split(), test_run_parent_task_rejected()

### Community 128 - "_maybe_take_next_open_task"
Cohesion: 0.15
Nodes (10): _maybe_take_next_open_task(), on_done(), on_line(), _open_tasks_excluding_parents(), active_limit_reached(), test_autopilot_idle_when_agent_busy(), must_not_start(), test_autopilot_ignores_non_open() (+2 more)

### Community 129 - "test_concurrency_stages.py"
Cohesion: 0.10
Nodes (23): 3. Dispatcher (выбор исполнителя), _assign_executor(), _agent_failed_recently(), finish_fastpath(), _history_entry(), _lease_live_held(), mark_backoff(), next_for() (+15 more)

### Community 130 - "Текущая архитектура ассистента (Architecture Baseline)"
Cohesion: 0.22
Nodes (8): 1. Общий контур, 2. Стек, 3. Модель данных, 4. Ключевые подсистемы (server/), 5. Жизненный цикл задачи (кратко, детали в EXISTING_TASK_LIFECYCLE.md), 6. Frontend (web/src, ~9.7k строк), 7. Чего НЕТ (пробелы относительно целевой платформы), Текущая архитектура ассистента (Architecture Baseline)

### Community 131 - "test_memory_trust.py"
Cohesion: 0.12
Nodes (31): relevant_for_task(), search(), annotate_snippet(), collect(), is_personal_scope(), _now(), recall(), test_context_search_finds_tasks_and_results() (+23 more)

### Community 132 - "Дизайн Knowledge Engine (проект)"
Cohesion: 0.22
Nodes (8): 1. Области (scope), 2. Запись знаний (md + frontmatter), 3. Память отклонённых рекомендаций (мастер-промпт §10), 4. Пополнение (контролируемое), 5. Поиск, 6. API, 7. Достоверность, Дизайн Knowledge Engine (проект)

### Community 133 - "Находки: инфраструктура (агент «остальные модули»)"
Cohesion: 0.22
Nodes (9): 30. Синхронные блокировки event loop в четырёх эндпоинтах (высокий), 31. cache.py — sqlite-соединения не закрываются (средний), 32. notify.py: Telegram offset не персистится (средний), 33. settings.py: read-modify-write без лока (средний), 34. email.py: send_task_result отправляет первому получателю (средний), 35. flow.py: падение фонового планирования оставляет родителя in_progress (средний), 36. events.py: перезапись всего outbox на каждое событие (средний/низкий), 37. schedule.py: never-matching cron жгёт CPU (средний) (+1 more)

### Community 134 - "Как пользоваться ассистентом (руководство владельца, T427/P5-20)"
Cohesion: 0.22
Nodes (8): Восстановление, Запуск и остановка, Как пользоваться ассистентом (руководство владельца, T427/P5-20), Как читать борду, Навыки (повторяющиеся задачи), Полезные ручки, Ставить задачи, Что регулярно происходит само

### Community 135 - "Анализ личного ассистента и план развития"
Cohesion: 0.07
Nodes (30): T1128: понятная остановка и быстрое открытие карточки, А. Главные выводы, Анализ личного ассистента и план развития, Б. Что ассистент умеет сейчас и где проходит граница анализа, В. Приоритетный список улучшений, Выбор современных технологий, Д. Порядок реализации, зависимости и условия готовности, Е. Как измерять улучшения (+22 more)

### Community 136 - "Дизайн системы Skills v4 (проект)"
Cohesion: 0.25
Nodes (7): 1. Версионирование, 2. Статусы навыка, 3. Расширенный шаблон (мастер-промпт §6), 4. Операции, 5. Создание AI-агентом (мастер-промпт §8.2), 6. «Навык из задачи» (мастер-промпт §8.3), Дизайн системы Skills v4 (проект)

### Community 137 - "Карта модернизации модулей: FIX / IMPROVE / KEEP / DEFER / REJECT"
Cohesion: 0.25
Nodes (7): Карта модернизации модулей: FIX / IMPROVE / KEEP / DEFER / REJECT, Ограничения, Порядок выполнения, Распределение вердиктов, Сводная таблица (24 блока), Связь с дорожной картой T510 (12 этапов), Статусы и методика

### Community 138 - "FakeFilesClient"
Cohesion: 0.17
Nodes (12): FakeFilesClient, photo_msg(), _saved_rel(), test_bare_photo_without_context_hints(), test_callback_failure_answers_with_error(), __init__(), test_image_document_treated_like_photo(), test_photo_download_failure_reports() (+4 more)

### Community 139 - "system.py"
Cohesion: 0.12
Nodes (21): list_backups(), acquire_lock(), audit_rows(), cache_clear(), cache_stats(), create_backup(), create_plugin(), discover_sources() (+13 more)

### Community 140 - "TaskResultSpeech.test.tsx"
Cohesion: 0.14
Nodes (4): BrokenAudio, FakeAudio, STREAM_NAME_OPT, STREAM_OK

### Community 141 - "_mk_parent_with_subtask"
Cohesion: 0.25
Nodes (5): _mk_parent_with_subtask(), test_patch_dropped_cascades_open_subtasks(), test_release_blocked_cascades_open_subtasks(), test_release_done_cascades_open_subtasks(), test_release_open_does_not_cascade()

### Community 142 - "test_restart_script.py"
Cohesion: 0.33
Nodes (6): restart(), test_failed_launchd_restart_does_not_spawn_another_server(), test_legacy_service_keeps_script_start(), test_missing_health_is_a_failed_restart(), test_registered_service_restarts_through_launchd(), test_server_only_install_preserves_other_background_jobs()

### Community 143 - "test_tools.py"
Cohesion: 0.27
Nodes (12): dispatch(), _prep(), test_ask_fails_when_all_advisers_down(), test_ask_uses_adviser_roles_with_fallback(), fake(), test_bash_tool_respects_exec_disabled(), test_dispatch_unknown_tool(), test_file_tools_reject_outside_root() (+4 more)

### Community 144 - "claim_task"
Cohesion: 0.11
Nodes (13): _brief_card(), _brief_if(), _finite_of(), _w(), get_task(), _list_brief(), list_tasks(), note_task() (+5 more)

### Community 145 - "Модель данных (проектное расширение)"
Cohesion: 0.29
Nodes (6): Индексы, Ключи и целостность, Модель данных (проектное расширение), Политики доступа, Правила удаления/архивации, Сущности и носители

### Community 146 - "2026-11-12-assistant.md"
Cohesion: 0.11
Nodes (10): ADR-0002: Привилегированный мост /api/bridge/* как канал внешних действий агентов, Альтернативы, Контекст, Последствия, Решение, Условия пересмотра, Хранилище отклонённых рекомендаций, UI/UX-аудит (T407, 2026-11-04) (+2 more)

### Community 147 - "Архитектура ассистента"
Cohesion: 0.29
Nodes (6): Архитектура ассистента, Инварианты (не нарушать), Ключевые потоки, Модули server/ (по слоям), Общая картина, Ограничения по дизайну (осознанные компромиссы)

### Community 148 - "stt.py"
Cohesion: 0.17
Nodes (7): Callback-контракты, Инварианты обработчика callback, Контракты ввода (rework 14.11, уточнения владельца), _clean(), _ffmpeg_to_wav(), stt_command(), transcribe()

### Community 149 - "server/__init__.py"
Cohesion: 0.04
Nodes (28): _resolve_mcp_config(), outbox_append(), _read_lines(), _number(), _tokens(), handler(), register(), tool_class() (+20 more)

### Community 150 - "test_flow.py"
Cohesion: 0.11
Nodes (9): _prep(), test_analyze_prompt_garbage_answer(), test_api_parallelize_flag_plans_in_background(), test_fallback_bullets_build_flow(), test_fallback_bullets_many_items_grouped(), test_fallback_bullets_up_to_max_one_stage_per_item(), test_fallback_enumeration_builds_flow(), test_fallback_headings_build_flow() (+1 more)

### Community 151 - "classify_note"
Cohesion: 0.16
Nodes (13): classify_note(), feedback_profile(), is_owner_note(), owner_notes(), test_cancel_and_decision(), test_error_fix_new_scope_preference_new_fact(), test_explicit_system_authors_are_not_owner_feedback(), test_feedback_profile_counts() (+5 more)

### Community 152 - "task_result.schema.json"
Cohesion: 0.29
Nodes (6): additionalProperties, description, required, $schema, title, type

### Community 153 - "universal_catalog"
Cohesion: 0.17
Nodes (9): Тестирование, bridge_tool_specs(), _engine_tool_specs(), _infer_caps(), _tool_security(), ToolSpec, universal_catalog(), test_security_classes_follow_policy_engine() (+1 more)

### Community 154 - "План миграции (обратная совместимость)"
Cohesion: 0.33
Nodes (5): Откат, План миграции (обратная совместимость), Пошагово, Принципы, Рестарт и сборка

### Community 155 - "Находки: ядро очереди (высокий риск)"
Cohesion: 0.33
Nodes (5): 1. main.py:265 — NameError: logging; алерт простоя очереди мёртв, 2. queue_service.py:230–254 — призрачный sweep затирает done результатом «open», 3. main.py:2883 — WebSocket /ws/tasks отклоняет мобильного клиента из LAN, Находки: ядро очереди (высокий риск), _patch_uvicorn_log_ts()

### Community 156 - "test_skill_pack_lifecycle.py"
Cohesion: 0.25
Nodes (9): export_skill(), import_skill(), _skill_lifecycle(), _prep(), test_export_pack_contains_files_and_sha256(), test_import_rejects_corrupted_pack(), test_import_rejects_unsafe_paths_and_duplicate(), test_import_roundtrip_restores_catalog() (+1 more)

### Community 157 - "job_status"
Cohesion: 0.20
Nodes (9): compute_status(), download_artifact(), job(), jobs(), artifact_path(), cluster_status(), job_status(), list_jobs() (+1 more)

### Community 158 - "task_sections.py"
Cohesion: 0.09
Nodes (20): _fmt_note(), _replace_notes(), task_statement_view(), _user_text(), _embedded_id(), excluding(), insert_before(), _note_section() (+12 more)

### Community 159 - "start.sh"
Cohesion: 0.40
Nodes (4): acquire_svc_lock(), ASSISTANT_AUTOPILOT_POLL_S, ASSISTANT_EXECUTOR, start.sh script

### Community 160 - "items"
Cohesion: 0.40
Nodes (6): items, items, type, additionalProperties, required, findings

### Community 161 - "_FakeRequest"
Cohesion: 0.33
Nodes (4): _FakeRequest, test_api_access_lan_without_configured_token_403(), test_api_access_lan_without_token_403(), test_api_access_loopback_allowed()

### Community 162 - "health"
Cohesion: 0.16
Nodes (14): _path(), read_flags(), set_enabled(), health(), test_api_toggle_and_next_claim_guard(), test_flags_default_enabled_and_persist(), test_set_enabled_rejects_unknown_agent(), test_available_fallback_keeps_role_available() (+6 more)

### Community 163 - "IMPLEMENTATION STATUS — редизайн UI (задача 2026-11-14-T967)"
Cohesion: 0.15
Nodes (13): IMPLEMENTATION STATUS — редизайн UI (задача 2026-11-14-T967), Как продолжить, Не сделано (для следующих прогонов), Осталось (фазы B–H), Прогон 2 (14.11, ~16:30 МСК, opencode) — ревью-2 фиксы + deep-dive, Прогон 3 (14.11, ~19:40 МСК, claude#1) — Фаза A: Task Detail, результат первым, Прогон 6 (14.11, ~20:20 МСК, claude#2) — три уточнения владельца (17:10-17:14), Прогон 7 (14.11, ~20:35 МСК, opencode#1) — уточнения владельца 17:23 и 17:25 (+5 more)

### Community 164 - "Стратегия тестирования"
Cohesion: 0.40
Nodes (4): Метрики качества приёмки, Обязательные наборы (мастер-промпт §39), Принципы, Стратегия тестирования

### Community 165 - "Находки: LLM, знания, безопасность (высокий риск)"
Cohesion: 0.40
Nodes (5): 15. bridge/exec — произвольный shell без обязательного токена, 16. Блок-лист команд обходится тривиально, 17. /api/bridge/db принимает произвольный DSN и write=true без auth, 18. Warden-запрос с verify=False, Находки: LLM, знания, безопасность (высокий риск)

### Community 166 - "test_notify_final_answer_channels"
Cohesion: 0.09
Nodes (10): test_notify_final_answer_channels(), test_notify_final_answer_sends_full_report(), test_on_task_event_done_channels_split(), fake_em(), fake_tg(), run(), test_on_task_event_done_gated_by_pending_review(), run() (+2 more)

### Community 167 - "WorkflowEditor.test.tsx"
Cohesion: 0.18
Nodes (5): DOMMatrixReadOnlyStub, ResizeObserverStub, sample, WorkflowEditor(), WorkflowDef

### Community 168 - "policy.py"
Cohesion: 0.05
Nodes (45): Регресс-прогон (assistant-005, T739), _path(), record(), rows(), grants_list_endpoint(), active_grant(), _append_grant(), check() (+37 more)

### Community 169 - "test_execution_recovery.py"
Cohesion: 0.07
Nodes (46): assert_complete(), CheckpointConflict, _fencing_check(), last(), list_records(), _path(), record(), resume_context() (+38 more)

### Community 170 - "atomic_write_text"
Cohesion: 0.10
Nodes (18): 1. Модель «навык — это шаблон задачи», 2. Frontmatter skill.md (все поля), 5. Накопление опыта (знания навыка), 6. Редактирование и управление, 7. API навыков (main.py:1085-1217), 8. Пробелы относительно целевой модели (гипотеза -> в TARGET_ARCHITECTURE), Навыки: найденная реализация (Skills v3), inbox_file() (+10 more)

### Community 171 - "workflow.py"
Cohesion: 0.07
Nodes (54): Как «Личный управляющий» ведёт дело, set_execution_budget(), get_task_report(), task_stages_overview(), read_task(), run_skill(), launch_stages(), maintenance_tick() (+46 more)

### Community 172 - "Модель безопасности (найденное + проект)"
Cohesion: 0.50
Nodes (3): Модель безопасности (найденное + проект), Найденная реализация, Проектное расширение (мастер-промпт §33)

### Community 173 - "Карта подсистем"
Cohesion: 0.50
Nodes (4): LLM, знания, безопасность, Инфраструктура (агент «остальные модули», сводка), Карта подсистем, Ядро очереди

### Community 174 - "Дизайн-система (T407)"
Cohesion: 0.50
Nodes (3): Дизайн-система (T407), Темы, Токены

### Community 175 - "Г. Подробный план по возможностям"
Cohesion: 0.12
Nodes (16): assistant-001. Устойчиво понимать поручение и сохранять его границы, assistant-002. Разделить обсуждение, управление и изменение работы, assistant-003. Передавать нужную и достоверную память, assistant-004. Замкнуть цикл «сделал → проверил → исправил → передал результат», assistant-005. Оценивать полезный результат, а не количество закрытых задач, assistant-006. Продолжать длинные поручения с подтверждённого состояния, assistant-007. Сделать самостоятельность предсказуемой для владельца, assistant-008. Выбирать способ решения, исполнителя и модель по пользе (+8 more)

### Community 176 - "env.sh"
Cohesion: 0.50
Nodes (3): SCREENAGENT_VLM_MODEL, SCREENAGENT_VLM_URL, env.sh script

### Community 177 - "browser-tabs-clean.sh"
Cohesion: 0.83
Nodes (3): mcp_tabs(), browser-tabs-clean.sh script, tab_indices()

### Community 178 - "docindex-watchdog.sh"
Cohesion: 0.83
Nodes (3): corpus_size(), say(), docindex-watchdog.sh script

### Community 179 - "netzone-watchdog.sh"
Cohesion: 0.83
Nodes (3): find_sock(), log(), netzone-watchdog.sh script

### Community 180 - "run.sh"
Cohesion: 0.50
Nodes (3): ASSISTANT_AUTOPILOT_POLL_S, ASSISTANT_EXECUTOR, run.sh script

### Community 182 - "harness.py"
Cohesion: 0.22
Nodes (6): _adapter(), list_adapters(), resolve(), list_harness_adapters(), test_list_adapters_honest_caps(), test_resolve_adapters()

### Community 183 - "summary"
Cohesion: 0.50
Nodes (4): summary, maxLength, minLength, type

### Community 184 - "claim_task"
Cohesion: 0.24
Nodes (6): _norm(), claimed_context(), _caps(), claim_task(), next_task(), _recall_to_log()

### Community 185 - "test_clone_mail.py"
Cohesion: 0.12
Nodes (7): ReadOnlyInbox, test_clone_mail_marks_partial_content_and_converts_html(), test_clone_mail_uses_root_reference_to_match_a_reply(), test_clone_reads_exchange_only_for_the_selected_run(), test_clone_reads_latest_inbox_letters_without_setting_seen(), test_clone_requires_current_lease_and_owner_consent(), test_read_only_account_can_be_added_and_checked_without_smtp()

### Community 195 - "4. Workflow — многошаговые процессы"
Cohesion: 0.13
Nodes (19): max_rework(), 4.10 Полные примеры, 4.11 Ошибки валидации и как их читать, 4.12 Скил «go-dev»: собираем процесс разработки по шагам (полный разбор), 4.13 Собираем скил №2 (простой): «Какие задачи я уже делал», 4.14 Скрипты скила: что это и как писать, 4.15 ИИ-помощь и базовый шаблон в конструкторе, 4.1 Из чего состоит workflow (+11 more)

### Community 197 - "complete_job"
Cohesion: 0.28
Nodes (6): job_result(), complete_job(), _job_path(), _load_job(), put_artifact(), _save_job()

### Community 198 - "status"
Cohesion: 0.67
Nodes (3): status, enum, type

### Community 199 - "clarify.py"
Cohesion: 0.20
Nodes (11): _answer_title(), _cards(), is_answer(), parse_payload(), pending_card(), pending_view(), _text(), is_owner_note() (+3 more)

### Community 200 - "enabled_llm_roles"
Cohesion: 0.25
Nodes (5): enabled_llm_roles(), next_llm_role(), test_next_llm_role_round_robins_and_skips_broken(), test_adviser_default_empty_without_config(), test_next_llm_role_skips_disabled()

### Community 202 - "release_task"
Cohesion: 0.29
Nodes (3): _cleanup_browser_tabs(), release_task(), test_replay_release_cleanup_never_invokes_owner_browser_tools()

### Community 203 - "chief_day_plan.py"
Cohesion: 0.33
Nodes (11): advance(), _check_revision(), control(), get_plan(), _load(), _save(), save_plan(), _status() (+3 more)

### Community 204 - "Жизненный цикл задачи (найденная реализация)"
Cohesion: 0.33
Nodes (5): 3. Захват (claim) — атомарный, 5. Обмен сообщениями, 7. Обработка ошибок (сводно), 8. Точки расширения (для Workflow Engine), Жизненный цикл задачи (найденная реализация)

### Community 217 - "dashboard"
Cohesion: 0.13
Nodes (27): _checks(), _count(), dashboard(), _history(), _history_data(), _is_agent_note(), _note_owner_ts(), _parse() (+19 more)

### Community 218 - "append_note"
Cohesion: 0.08
Nodes (41): _delete_task_note(), _edit_task_note(), append_plan_item(), _bump_rev(), complete_plan_items(), _walk(), delete_note(), _dump_frontmatter() (+33 more)

### Community 268 - "UI-аудит текущего интерфейса (задача 2026-11-14-T967, 14.11.2026)"
Cohesion: 0.33
Nodes (5): UI-аудит текущего интерфейса (задача 2026-11-14-T967, 14.11.2026), План исправлений, Проблемы (по тексту задачи п.4 и по коду), Что переиспользуем, Что уже реализовано (не повторять)

### Community 274 - "Опыт навыка: oms-audit-flow"
Cohesion: 0.12
Nodes (15): 12.11.2026, T720: комментарии в коде — короткая одна строка, без задач и аудита, 12.11.2026, T720: коммитить в worktree только явные пути (не git add -A), 12.11 (T720, уточнение владельца), 13.11.2026, T720: финальный список «задача + MR» для ревьюверов, 19.11 T1234: правка 6 карточки группы 4 выпускалась без вариантов, Готовые значения, Готовые команды, Дедуплицированные правила (по датам) (+7 more)

### Community 276 - "exchange_mail.py"
Cohesion: 0.12
Nodes (29): application(), begin_login(), complete_login(), _element(), _ews_messages(), find(), get(), _ews_request() (+21 more)

### Community 277 - "test_loop_resume.py"
Cohesion: 0.14
Nodes (9): compact_resume(), _count(), main(), _strings(), context(), test_corrupt_or_stale_resume_cannot_be_used(), test_previous_api_is_accepted_only_when_first_pending_is_known(), test_resume_keeps_all_constraints_first_pending_and_truncation_counts() (+1 more)

### Community 282 - "publish_skill_version"
Cohesion: 0.13
Nodes (20): clone_skill(), _invalidate_due_skills_cache(), publish_skill_version(), read_skill_version(), rollback_skill_version(), skill_versions(), _prep(), test_clone_api_endpoint() (+12 more)

### Community 283 - "_metric_signals"
Cohesion: 0.42
Nodes (7): _add_or_bump(), _key(), _metric_signals(), _proposal(), _quality_signals(), _recipe_signal(), _stage_signals()

### Community 284 - "email.py"
Cohesion: 0.06
Nodes (43): _account_login(), _accounts(), add_account(), _attachment_text(), cancel_microsoft_login(), check_account(), chief_smtp_account(), _clone_mail_message() (+35 more)

### Community 285 - "plan"
Cohesion: 0.25
Nodes (5): 4. store.py:454–476 — поверхностная копия кэша задач, plan(), run_task(), compact(), front_app()

### Community 286 - "Evaluation Dataset — эталонные задания ассистента"
Cohesion: 0.25
Nodes (7): Evaluation Dataset — эталонные задания ассистента, Измерение 17 ноября 2026, Как запускать, Категории, Повторения (assistant-005, шаг 5), Разделение dev / control, Файл

### Community 287 - "Статус реализации (T953, 14.11.2026)"
Cohesion: 0.40
Nodes (4): Follow-up задачи, Ограничения (честно, с причиной), Реализовано и покрыто тестами, Статус реализации (T953, 14.11.2026)

### Community 288 - "start"
Cohesion: 0.25
Nodes (4): Telegram-бот ассистента: текущая реализация, Архитектура, start(), _tg_poll()

### Community 289 - "@vitejs/plugin-react"
Cohesion: 0.25
Nodes (6): @tailwindcss/vite, vite, @vitejs/plugin-react, @tailwindcss/vite@^4.0.0, vite@^6.0.0, @vitejs/plugin-react@^4.3.4

### Community 290 - "notify.py"
Cohesion: 0.07
Nodes (36): Сохранено без изменений (обратная совместимость), _api(), _bind_task_message(), _cfg(), _decode_subj(), _em_cfg(), _em_poll_once(), _em_send_sync() (+28 more)

### Community 293 - "AgentsPanel.tsx"
Cohesion: 0.24
Nodes (9): OrchestratorAgent, AGENT_LABELS, AgentCard(), AgentsPanel(), CAP_LABELS, Badge(), Button(), ButtonVariant (+1 more)

### Community 296 - "category"
Cohesion: 0.50
Nodes (4): description, enum, type, category

### Community 298 - "assert_change_allowed"
Cohesion: 0.33
Nodes (4): _apply_change(), assert_change_allowed(), test_guard_allows_planning_and_checks_area(), test_guard_rejects_forbidden_markers()

### Community 299 - "Уведомления"
Cohesion: 0.40
Nodes (4): Дедупликация и надёжность, Настройки, Уведомления, Что уходит в Telegram

### Community 300 - "rank_task"
Cohesion: 0.33
Nodes (6): 2. Ожидание исполнителя, rank_task(), ranked_tasks(), select_task(), test_rank_task_profile_bonus(), test_orchestrator_selects_more_important_task()

### Community 301 - "ADR-0001: Файловое состояние очереди и атомарный захват аренды через mkdir"
Cohesion: 0.29
Nodes (6): ADR-0001: Файловое состояние очереди и атомарный захват аренды через mkdir, Альтернативы, Контекст, Последствия, Решение, Условия пересмотра

### Community 305 - "UX-модель Telegram-бота"
Cohesion: 0.40
Nodes (4): UX-модель Telegram-бота, Ограничения, Решения, Экраны и переходы

### Community 366 - "Что мешало работать с задачами ассистента"
Cohesion: 0.25
Nodes (7): Как выполнялись поручения, Как проверить результат, Насколько надёжна отметка о проверке, Проверка после обновления, Что менялось после уточнений, Что мешало работать с задачами ассистента, Что сохранилось

### Community 368 - "_accounts_poll"
Cohesion: 0.29
Nodes (4): _accounts_poll(), _idle_watch_subprocess(), _poll_pass_subprocess(), start_poller()

### Community 369 - "Navigation Flow и callback-контракты"
Cohesion: 0.50
Nodes (3): Callback-контракты (prefix b:), Navigation Flow и callback-контракты, Правила

### Community 370 - "Выполнено"
Cohesion: 0.29
Nodes (7): Выполнено, Фаза 0 — Архитектурный аудит (100%), Фаза 1 — Версионирование навыков (100%, код + тесты + UI), Фаза 2 — Составные задачи: зависимости этапов (100%, код + тесты + UI), Фаза 3 — Workflow Engine (100%, код + тесты + минимальный UI), Фаза 4 — Agent Profiles + Harness Gateway (100%, код + тесты; API), Фаза 5 — Knowledge Engine (100%, код + тесты; API)

### Community 371 - "План тестирования Telegram-бота"
Cohesion: 0.50
Nodes (3): Не автоматизировано (ограничения), План тестирования Telegram-бота, Покрытие обязательных сценариев (п.27 ТЗ)

### Community 372 - "dependencies"
Cohesion: 0.33
Nodes (6): mermaid, @xyflow/react, dependencies, mermaid@^12.2.0, react@^18.3.1, @xyflow/react@^12.12.0

### Community 373 - "Мультиагентность: как брать задачи и не мешать друг другу"
Cohesion: 0.25
Nodes (8): Возможности агентов (caps) и роутинг, Захват через сервер (основной путь), Контрольные точки и передача (assistant-006, 12.11), Мультиагентность: как брать задачи и не мешать друг другу, Обязательное правило взятия в работу (механизм локов), Правила совместной работы, Проверка пригодности перед решением, Файловый fallback (если сервер лежит)

### Community 374 - "read_log"
Cohesion: 0.14
Nodes (6): task_log(), read_log(), test_run_engine_empty_exec_roles_hands_off_to_agent(), test_run_engine_hands_queue_task_to_local_agents(), test_run_interactive_hands_off_to_agent(), test_stop_interactive_unsticks_in_progress()

### Community 375 - "scripts"
Cohesion: 0.33
Nodes (6): scripts, build, dev, lint, preview, test

### Community 376 - "draw_mouse.py"
Cohesion: 0.62
Nodes (4): circle(), line(), main(), poly()

### Community 377 - "Приложение 2. Конкретные фрагменты предлагаемых изменений"
Cohesion: 0.33
Nodes (6): 1. Семантика статусов памяти — assistant-003, 2. Передача задачи model_router — assistant-008, 3. Завершение уведомления через существующую обёртку — assistant-014, 4. Проверка аргументов перед прямым вызовом инструмента — assistant-007/011, 5. Поведение диалога — assistant-002, псевдокод, Приложение 2. Конкретные фрагменты предлагаемых изменений

### Community 379 - "Compute Workers pilot (T427/P5-19, вердикт T421 — PILOT)"
Cohesion: 0.33
Nodes (5): Compute Workers pilot (T427/P5-19, вердикт T421 — PILOT), Зачем, Риски, Что пилотим, Шаги внедрения

### Community 381 - "name"
Cohesion: 0.67
Nodes (3): minLength, type, name

### Community 383 - "verification_status"
Cohesion: 0.67
Nodes (3): verification_status, enum, type

### Community 384 - "cleanup-scratch.sh"
Cohesion: 0.60
Nodes (5): act(), cleanup-scratch.sh script, skip_live(), status_of(), tid_of()

### Community 385 - "screenagent — быстрый GUI-агент для macOS"
Cohesion: 0.22
Nodes (8): screenagent — быстрый GUI-агент для macOS, Vision-провайдер (для canvas-приложений), Быстрый контур: e2e_fast (AX-first, ×10 к VLM-версии), Замеры (macOS, retina), Как достигается «быстрее человека», Ограничения и развитие, Принцип: два контура (главная идея), Установка и запуск

### Community 386 - "_apply_playbook"
Cohesion: 0.40
Nodes (4): _apply_playbook(), test_apply_playbook_adds_storm_verify_qa(), test_apply_playbook_normalizes_existing_and_deps(), test_playbook_stages_have_ready_when_and_texts()

### Community 387 - "Что владелец получил в 24 завершённых задачах"
Cohesion: 0.25
Nodes (6): Где нужен следующий шаг, Как отбирались задачи, Проверка скорости карточки в работающем интерфейсе, Что владелец получил в 24 завершённых задачах, Что проверено по каждой задаче, assistant: промпт цикла решения задач (копировать в headless-агент)

### Community 392 - "Пять направлений развития: реализация 17 ноября 2026"
Cohesion: 0.29
Nodes (7): Измерения сценариев, Итог проверок этапа, Применение этапа, Проверки и ограничения, Пять направлений развития: реализация 17 ноября 2026, Устойчивость продолжения, Что изменилось для владельца

### Community 399 - "detect_kind"
Cohesion: 0.27
Nodes (8): detect_kind(), test_clear_whole_task_cancellation_is_recognized(), test_detect_cancel_explicit(), test_detect_conservative_unknown(), test_detect_status_questions(), test_partial_or_discussed_cancel_is_not_a_task_cancellation(), test_status_nouns_do_not_look_like_new_commands(), test_status_with_new_constraint_remains_a_clarification()

### Community 401 - "pid_alive"
Cohesion: 0.17
Nodes (9): Global Constraints, Task 5: REST API + WebSocket (server/main.py), Личный ИИ-ассистент — план реализации, Пост-релизные замечания (вне скоупа v1), Автономный исполнитель (`server/runner.py`), agent_running(), stop_agent(), pid_alive() (+1 more)

### Community 405 - "axtree.py"
Cohesion: 0.19
Nodes (13): _attr(), _pt(), tree(), _walk(), main(), answer(), candidates(), input_field() (+5 more)

### Community 411 - "Как ассистент выполнил задачи 19 ноября"
Cohesion: 0.25
Nodes (7): Где результат пришлось добиваться повторными уточнениями, Как ассистент выполнил задачи 19 ноября, Как проверено, Масштаб повторной работы, Почему проверки пропустили проблемы, Что исправлено и загружено, Что осталось по задачам

### Community 425 - "fake_run"
Cohesion: 0.50
Nodes (4): test_run_with_mocked_agent(), fake_run(), test_ws_emits_in_progress_on_run(), fake_run()

### Community 430 - "Безопасность Telegram-интеграции"
Cohesion: 0.33
Nodes (5): Авторизация, Безопасность Telegram-интеграции, Защита действий, Опасные действия и политики, Секреты

### Community 431 - "observability.py"
Cohesion: 0.10
Nodes (19): _trace_http_middleware(), finish_span(), span(), _SpanCtx, start_span(), trace_tail(), _traces_path(), _write_span() (+11 more)

### Community 445 - "chief-of-staff/IMPLEMENTATION_STATUS.md"
Cohesion: 0.20
Nodes (6): Что уже умеет ассистент, Как оценивать качество управляющего, План первого эксплуатационного этапа, Границы первого выпуска, Повторная сверка задания, Состояние реализации

## Knowledge Gaps
- **23 isolated node(s):** `CODEGRAPH_TELEMETRY`, `DO_NOT_TRACK`, `MEMORY_FILE_PATH`, `codegraph`, `/Users/edudorov/.npm/_npx/9833c18b2d85bc59/node_modules/.bin/playwright-mcp` (+18 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 2711 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **211 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Web` connect `api.ts` to `bridge.py`, `types.ts`, `_run_exec`?**
  _High betweenness centrality (0.123) - this node is a cross-community bridge._
- **What connects `CODEGRAPH_TELEMETRY`, `DO_NOT_TRACK`, `MEMORY_FILE_PATH` to the rest of the system?**
  _23 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `tests/test_plan.py` be split into smaller, more focused modules?**
  _Cohesion score 0.03255372945638432 - nodes in this community are weakly interconnected._
- **Why does `bridge_tools()` connect `bridge.py` to `api.ts`?**
  _High betweenness centrality (0.122) - this node is a cross-community bridge._
- **Should `test_notify.py` be split into smaller, more focused modules?**
  _Cohesion score 0.04934687953555878 - nodes in this community are weakly interconnected._
- **Why does `Review Focus` connect `create_task` to `compute_score`, `server/agent.py`, `llm_roles`, `ContextSidebar.tsx`, `Автономный движок + хаб инструментов: дизайн (v2 исполнения)`, `pid_alive`, `Composer.tsx`, `types.ts`?**
  _High betweenness centrality (0.069) - this node is a cross-community bridge._
- **Should `api.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.03669064748201439 - nodes in this community are weakly interconnected._