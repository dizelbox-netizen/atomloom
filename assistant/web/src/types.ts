export type TaskStatus = "open" | "in_progress" | "review" | "blocked" | "waits_owner" | "beta" | "done" | "dropped" | "scheduled" | "archived";
export type TaskRunner = "any" | "claude" | "codex" | "opencode" | "gpt-oss";

/** Intent-карточка цели (assistant-001): что на самом деле нужно от задачи —
 *  ожидаемый результат, требования и ограничения; заполняется агентом после
 *  claim. Для старых задач поле отсутствует. */
export interface TaskIntent {
  mode?: "answer" | "research" | "plan" | "execute" | "wait";
  goal?: string;
  scope?: string;
  requirements?: string[];
  constraints?: string[];
  changes?: string[];
}

export interface TaskPendingClarify {
  json: string;
  key: string;
  note_index: number;
}

export interface Task {
  loom_run?: string;
  formula_pin?: {formula?:string; version?:number; hash?:string};
  formula_result_pending?: boolean;
  inbox_event?: {id:string; type:string; source:string; data:{item_id:string; repository?:string; iid?:string}};
  id: string;
  status: TaskStatus;
  urgency?: string;
  importance?: string;
  tags: string[];
  source?: string;
  created?: string;
  updated?: string;
  /** Ревизия задачи (оптимистическая блокировка сервера) — растёт при
   * каждой правке; UI сравнивает по ней свежесть событий. */
  rev?: number;
  text: string;
  /** Короткое название (≤120 симв., автогенерация из описания, T906):
   *  показывается в карточке и шапке панели; полное описание — по кнопке
   *  «Описание». Для старых задач отсутствует — показываем text. */
  title?: string;
  attachments?: string[];
  context_links?: string[];
  duplicate_of?: string;
  result?: string;
  verification?: "pending" | "verified" | "completed_unverified";
  log?: string;
  schedule?: string;
  interval_s?: number;
  schedule_next?: string;
  schedule_parent?: string;
  progress_at?: string;
  /** Планировщик подзадач: родитель и подзадачи (разбиение большой задачи). */
  parent?: string;
  children?: string[];
  /** Исходная задача, результат которой проверяет это ревью. */
  review_of?: string;
  /** Этап workflow (Фаза 2): имя в графе родителя + зависимости. */
  stage_name?: string;
  stage_deps?: string[];
  stage_join?: string;
  /** Фаза 3 (T384): тип узла workflow (agent по умолчанию). */
  stage_type?: "agent" | "tool" | "approval" | "gate";
  stage_skipped?: boolean;
  approval_required?: boolean;
  /** Назначенный исполнитель для подзадачи ({provider, model}). */
  executor?: { provider: string; model: string };
  /** Агент, взявший задачу в работу (lease): opencode/claude/codex/engine. */
  assignee?: string;
  /** Исполнитель, сдавший результат до освобождения аренды. */
  result_agent?: string;
  /** Кто может взять задачу из очереди; отсутствие значения означает любого. */
  runner?: string;
  /** До какого времени действует аренда агента (ISO), продлевается heartbeat. */
  lease_until?: string;
  /** Уточнения пользователя (комментарии к задаче). */
  notes?: string[];
  /** План выполнения (агент составляет после взятия задачи; чекбоксы в UI). */
  plan?: PlanItem[];
  /** Intent-карточка цели (assistant-001): цель, требования, ограничения. */
  intent?: TaskIntent;
  /** Тип задачи: обычная ("normal") или типизированная как скил ("skill"). */
  kind?: string;
  /** Имя скила для типизированной задачи (state/skills/<slug>/). */
  skill?: string;
  /** Скил v2 (T015): включён ли (планирование/запуск разрешены). */
  enabled?: boolean;
  /** Тип запуска скила: manual | schedule (свободное расписание). */
  run_mode?: string;
  /** Расписание скила в свободной форме (валидирует ИИ-агент). */
  schedule_text?: string;
  /** Необязательная длительность активности скила, минуты. */
  duration_min?: number;
  /** История жизненного цикла: claim/release/sweep/возврат в очередь. */
  history?: TaskHistoryEntry[];
  /** Exponential backoff после потери аренды. */
  next_claim_after?: string;
  agent_fail_at?: Record<string, string> | null;
  /** Задача перепробовала максимум запусков и снята с автоповтора. */
  dead_lettered?: boolean;
  feedback_score?: number;
  feedback_comment?: string;
  feedback_actor?: string;
  /** Лёгкая карточка (T442): список/WS несут хвост заметок + счётчик вместо
   *  полных notes/history — иначе список из 360 задач весил 24 МБ. */
  brief?: boolean;
  notes_tail?: string[];
  notes_count?: number;
  /** Серверная пагинация чата (T657): notes — хвост полного списка заметок,
   *  notes_offset — индекс первой загруженной заметки, notes_total — всего. */
  notes_offset?: number;
  notes_total?: number;
  /** Полная история проверена сервером; null — действующих вопросов нет. */
  pending_clarify?: TaskPendingClarify | null;
}

export interface TaskHistoryEntry {
  at: string;
  from?: string;
  to: string;
  actor?: string;
  reason?: string;
}

/** Пункт плана задачи (вложенный чек-лист). path в API — путь индексов. */
export interface PlanItem {
  text: string;
  done: boolean;
  children?: PlanItem[];
}

/** Этап графа workflow (Фаза 7, T384): обзор /api/tasks/{id}/stages. */
export interface StageInfo {
  id: string;
  name: string;
  status: TaskStatus;
  deps: string[];
  join?: string;
  ready: boolean;
  type?: "agent" | "tool" | "gate" | "approval";
  /** «Кто может взять» (T487): runner этапа — назначенный исполнитель. */
  runner?: string | null;
  skipped?: boolean;
  approval_required?: boolean;
  result?: string;
  /** Текст этапа (T508): что конкретно делает исполнитель — видно в UI. */
  text?: string;
  /** Прогресс retry-цикла (Фаза 12): сделано попыток сверх первой / предел. */
  retry_count?: number;
  max_retries?: number | null;
}

/** Проверка качества этапа (Фаза 6): элемент quality[]. */
export interface QualityCheck {
  id: string;
  type: "script" | "human" | "agent";
  title?: string;
  script?: string;
  status: "pending" | "passed" | "failed" | "needs_rework" | "blocked" | "inconclusive" | "waived";
  result?: string;
  evidence?: { kind: string; ref: string }[];
  by?: string;
  checked_at?: string;
  error?: string;
}

/** Проверка качества в узле workflow.json (§24, T384, редактор WorkflowEditor). */
export interface WorkflowQualitySpec {
  type: "script" | "human" | "agent";
  title?: string;
  script?: string;
}

/** Условный переход (run_if) узла workflow.json: безопасный предикат без eval. */
export interface WorkflowRunIf {
  op: "succeeded" | "failed" | "result_contains";
  stage: string;
  value?: string;
}

/** Узел workflow.json скила: этап многоагентного графа (§24, T384). */
export interface WorkflowNode {
  name: string;
  type?: "agent" | "tool" | "gate" | "approval";
  text?: string;
  deps?: string[];
  join?: "all" | "any";
  script?: string;
  profile?: string;
  runner?: string;
  title?: string;
  timeout_s?: number;
  max_rework?: number;
  max_retries?: number;
  run_if?: WorkflowRunIf;
  /** Возврат на доработку (T415): этапы, которые этот узел переоткрывает. */
  rework?: string[];
  /** Условие возврата — предикат над собственным завершением узла. */
  rework_if?: { op: "failed" | "succeeded" | "result_contains"; value?: string };
  quality?: WorkflowQualitySpec[];
  [key: string]: unknown;
}

/** workflow.json скила: декларативный граф этапов. */
export interface WorkflowDef {
  nodes: WorkflowNode[];
  [key: string]: unknown;
}

/** Сводка качества /api/tasks/{id}/quality. */
export interface QualityOverview {
  task_id: string;
  checks: QualityCheck[];
  rework_count: number;
  max_rework: number;
  all_passed: boolean;
  blocking: string[];
}

/** Профиль агента (Фаза 4): роль исполнителя с caps/предпочтениями. */
export interface AgentProfile {
  title?: string;
  description?: string;
  caps?: string[];
  preferred_agents?: string[];
  tools?: string[];
  prompt_hints?: string;
  safety?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface RoleProvider {
  provider: string;
  model: string;
}

export interface KnowledgeDoc {
  file: string;
  title?: string;
  tags?: string[];
  body: string;
}

export interface ContextDoc {
  file: string;
  /** Человекочитаемый заголовок (автодайджест T416 отдаёт «Обзор активности»). */
  title?: string;
  source?: string;
  date?: string;
  body: string;
}

export type WsEvent =
  | { type: "hello" }
  | { type: "agent:step"; task_id: string; line: string }
  | { type: "agent:steps-clear"; task_id: string }
  | { type: "agent:done"; task_id: string; ok: boolean; status?: string; error?: string; task?: Task }
  | { type: "task:created"; task: Task }
  | { type: "task:updated"; task: Task }
  | { type: "task:deleted"; task_id: string }
  | { type: "task:status"; task_id: string; status: TaskStatus; task?: Task }
  | { type: "artifact:created"; task_id: string }
  | { type: "chief:updated"; entry: import("./api").ChiefEntry }
  | { type: "context:changed" }
  | { type: "knowledge:changed" }
  | { type: "skill:updated"; name?: string }
  | { type: "harvest:done"; ok?: boolean; error?: string };

export const STATUS_LABEL: Record<TaskStatus, string> = {
  open: "Ждёт решения",
  in_progress: "Решается",
  review: "Под ревью",
  blocked: "Приостановлена",
  waits_owner: "Требует действия владельца",
  beta: "Бета — ждёт подтверждения",
  done: "Готово",
  dropped: "Отложено",
  scheduled: "По расписанию",
  archived: "В архиве",
};
