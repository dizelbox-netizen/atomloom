export type TaskStatus = "open" | "in_progress" | "blocked" | "done" | "dropped" | "scheduled" | "archived";
export type TaskRunner = "any" | "claude" | "codex" | "opencode";

export interface Task {
  id: string;
  status: TaskStatus;
  priority: number;
  score_reason?: string;
  urgency?: string;
  importance?: string;
  tags: string[];
  source?: string;
  created?: string;
  updated?: string;
  text: string;
  attachments?: string[];
  context_links?: string[];
  duplicate_of?: string;
  result?: string;
  log?: string;
  schedule?: string;
  interval_s?: number;
  schedule_next?: string;
  schedule_parent?: string;
  /** Планировщик подзадач: родитель и подзадачи (разбиение большой задачи). */
  parent?: string;
  children?: string[];
  /** Назначенный исполнитель для подзадачи ({provider, model}). */
  executor?: { provider: string; model: string };
  /** Агент, взявший задачу в работу (lease): opencode/claude/codex/engine. */
  assignee?: string;
  /** Кто может взять задачу из очереди; отсутствие значения означает любого. */
  runner?: string;
  /** До какого времени действует аренда агента (ISO), продлевается heartbeat. */
  lease_until?: string;
  /** Уточнения пользователя (комментарии к задаче). */
  notes?: string[];
  /** План выполнения (агент составляет после взятия задачи; чекбоксы в UI). */
  plan?: PlanItem[];
  /** Тип задачи: обычная ("normal") или типизированная как навык ("skill"). */
  kind?: string;
  /** Имя навыка для типизированной задачи (state/skills/<slug>/). */
  skill?: string;
  /** Навык v2 (T015): включён ли (планирование/запуск разрешены). */
  enabled?: boolean;
  /** Тип запуска навыка: manual | schedule (свободное расписание). */
  run_mode?: string;
  /** Расписание навыка в свободной форме (валидирует ИИ-агент). */
  schedule_text?: string;
  /** Необязательная длительность активности навыка, минуты. */
  duration_min?: number;
  /** История жизненного цикла: claim/release/sweep/возврат в очередь. */
  history?: TaskHistoryEntry[];
  /** Exponential backoff после потери аренды. */
  next_claim_after?: string;
  /** Задача перепробовала максимум запусков и снята с автоповтора. */
  dead_lettered?: boolean;
  feedback_score?: number;
  feedback_comment?: string;
  feedback_actor?: string;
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
  | { type: "context:changed" }
  | { type: "knowledge:changed" }
  | { type: "skill:updated"; name?: string }
  | { type: "harvest:done"; ok?: boolean; error?: string };

export const STATUS_LABEL: Record<TaskStatus, string> = {
  open: "Ждёт решения",
  in_progress: "Решается",
  blocked: "Ждёт владельца",
  done: "Готово",
  dropped: "Отложено",
  scheduled: "По расписанию",
  archived: "В архиве",
};
