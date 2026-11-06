# Инвентарь компонентов (T407)

| Компонент | Статус после редизайна |
|---|---|
| App (shell) | переработан: убраны fixed-кнопки и 500 мс-опрос |
| ContextSidebar | + блок «Разделы», + переключатель темы, + иконки в рейле |
| TaskBoard | + оформленные empty states (иконка + причина + действие) |
| TaskCard, FilterBar, Composer, TaskDetailPanel, Markdown, SkillsPanel, WorkflowEditor, SettingsPanel, DiagnosticsPanel, KnowledgeWindow, StagesPanel, ThreadRegistry, Lightbox | перекрашиваются через токены без правок; полировка — бэклог |
| hooks/useTheme | новый: dark/light/system, deep-link, сохранение |

76 unit-тестов (12 файлов) проходят; tsc чистый.
