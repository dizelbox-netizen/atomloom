# Где лежат данные ассистента

Рабочее хранилище — `assistant/state/`. Базы, журналы, модели и индексы лежат в обычных каталогах. Все пути в таблице отсчитываются от `state/`.

| Данные | Где искать |
| --- | --- |
| Полнотекстовый поиск по Confluence и Jira OMS | `databases/confluence/docindex.db` |
| Реестр изменений Jira OMS | `databases/jira-oms/registry.db` |
| Вопросы и ответы дежурства | `databases/duty/qa-fts.db` |
| Дела, доска и кэш | `databases/assistant/chief-of-staff.sqlite3`, `board-v2.db`, `cache.db`. Предыдущая версия доски сохранена в `board-v1.db` |
| Поиск по задачам | `databases/assistant/tasks.index.db`. Исходные карточки лежат в `tasks/` |
| Индекс экспериментов TraderTip | `databases/experiments/experiments.sqlite3` |
| Выгрузки документации, очередь обхода и позиции загрузки | `indexes/documents/` |
| Граф кода и связи карты знаний | `indexes/graphify/` и `indexes/graph/edges.json` |
| Голосовые модели, модели исследований и обучение очереди | `models/speech/`, `models/research/`, `models/learning.json`, `models/learning-events.jsonl`, `models/model-registry.json` |
| Сервер, исполнители и прогоны задач | `logs/server.log`, `logs/agent-loop-*.log`, `logs/<id>.log`, `logs/archive/`, `logs/loops.jsonl` |
| Журналы загрузки документов, аудит и метрики | `logs/docindex/` и `logs/audit/` |
| PID, блокировки, сигналы активности и временные файлы | `runtime/` |
| Цели, контрольные точки и события для доставки | `meta/goals/`, `meta/checkpoints/`, `meta/events.outbox.jsonl` |
| Навыки, знания, контекст, результаты, вложения, артефакты | `skills/`, `knowledge/`, `context/`, `results/`, `inbox/`, `artifacts/` |
| Вывод инструментов, резервные копии и старые установки | `output/`, `backups/`, `archive/` |

## Поиск по документации

В SQLite-таблице `pages` хранятся заголовки, тексты для поиска, ссылки и идентификаторы страниц. Полный оригинал открывается по ссылке. Задачи Jira OMS используют пространство `jira-oms`. Чтобы получить число документов без Jira, выполните из каталога `assistant` следующую команду.

```sh
sqlite3 -readonly state/databases/confluence/docindex.db \
  "SELECT count(*) FROM pages WHERE space <> 'jira-oms'"
```

Поиск и загрузка используют общий индекс. Для проверки запустите `python3 scripts/docindex.py stats`.

## Переход со старой структуры

Сначала запустите `python3 scripts/data-layout.py` из каталога `assistant`. Без флага скрипт только показывает план. Перед переносом сделайте копию, дождитесь завершения активных задач и остановите сервер, исполнителей, индексаторы и их автоматический перезапуск. Проверьте пути журналов в установленных службах launchd. Поменяйте `state/runtime/*.log` на `state/logs/*.log`, а для наблюдателя документации используйте `state/logs/docindex/_watchdog-stdout.log`.

```sh
python3 scripts/data-layout.py --apply
python3 scripts/data-layout.py
```

Скрипт переносит данные на том же диске. Он снимает известные ссылки внутри хранилища, проверяет открытые базы и конфликты имён. При ошибке возвращает уже перенесённые файлы. Повторная проверка должна показать только путь к хранилищу. После запуска проверьте `/api/health`, поиск по задачам и документации. Параметр `ASSISTANT_STATE_DIR` позволяет тестировать сервис в отдельном каталоге.

Для полной копии сохраните весь `state/` при остановленных процессах записи. Обычный архив сервера содержит рабочие базы, выгрузки, модели, граф связей и аудит. Индекс экспериментов восстанавливается из TraderTip. Журналы процессов и временные файлы в обычный архив не входят. Храните копии с ограниченным доступом.

За пределами хранилища оставлены входы для Graphify и браузерных инструментов (`graphify-out`, `output`, `.playwright-mcp`). Они указывают на уже перенесённые данные внутри `state/`. Для копирования данных достаточно самого `state/`.
