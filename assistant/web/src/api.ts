import { byNewest } from "./taskSort";
import type {
  AgentProfile,
  ContextDoc,
  KnowledgeDoc,
  PlanItem,
  QualityOverview,
  RoleProvider,
  StageInfo,
  Task,
  TaskRunner,
} from "./types";

// Мобильная версия (T038): QR передаёт токен моста в ?bt=... — сохраняем и
// дальше ходим на /api/bridge/* с заголовком x-assistant-token.
try {
  const bt = new URLSearchParams(window.location.search).get("bt");
  if (bt) localStorage.setItem("assistant.bridgeToken", bt);
} catch {
  /* без localStorage (приватный режим) — просто без токена */
}

// ETag-кэш GET-запросов (T442): сервер ставит ETag по updated и отвечает
// 304 без тела, если данные не менялись — периодические опросы (список раз
// в 20 с, открытая задача раз в 10 с) перестают качать и парсить мегабайты.
// Вместе с ETag храним и распарсенное тело: при 304 возвращаем его, а не
// null. Раньше null означал «оставь прежние данные», но при ПЕРВОМ открытии
// задачи прежних данных у панели нет (mount делает setTask(null)) — панель
// навсегда оставалась на «Загрузка…», пока владелец не перезагружал страницу
// (баг 06.11, T467).
const etagCache = new Map<string, CachedResponse>();
const ETAG_CACHE_MAX = 300;

export function tasksWebSocketUrl(): string {
  const url = new URL("/ws/tasks", window.location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url.toString();
}

type CachedResponse = { etag: string; data: unknown };

async function api<T>(
  path: string, init?: RequestInit, decode?: (body: unknown, cached?: CachedResponse) => T,
): Promise<T> {
  // T503: весь /api/* на не-loopback требует токен (middleware сервера) —
  // шлём его на любой /api/*, не только /api/bridge/*.
  if (path.startsWith("/api/")) {
    const bt = localStorage.getItem("assistant.bridgeToken");
    if (bt) {
      init = {
        ...init,
        headers: { ...(init?.headers as Record<string, string>), "x-assistant-token": bt },
      };
    }
  }
  const isGet = !init?.method || init.method === "GET";
  const headers: Record<string, string> = { ...((init?.headers as Record<string, string>) || {}) };
  const cached = isGet ? etagCache.get(path) : undefined;
  if (cached) headers["If-None-Match"] = cached.etag;
  const res = await fetch(path, { ...init, headers });
  if (res.status === 304) {
    // данные не изменились — отдаём закэшированное тело, а не null:
    // вызывающий может не иметь прежних данных (первое открытие задачи
    // в этой вкладке, T467)
    return (cached?.data ?? null) as T;
  }
  if (!res.ok) {
    if (res.status === 404 || res.status === 403) etagCache.delete(path);
    throw Object.assign(new Error((await res.text()) || res.statusText), { status: res.status });
  }
  if (!isGet) return res.json() as Promise<T>;
  const etag = res.headers.get("ETag");
  const body = await res.json();
  const data = decode ? decode(body, cached) : body;
  if (!etag) return data as T;
  if (etagCache.has(path)) etagCache.delete(path);
  etagCache.set(path, { etag, data });
  // LRU: при переполнении вытесняем самые старые записи
  while (etagCache.size > ETAG_CACHE_MAX) {
    const oldest = etagCache.keys().next().value;
    if (oldest === undefined) break;
    etagCache.delete(oldest);
  }
  return data as T;
}

// Гранты владельца (assistant-007, T742): destructive/публикации MCP
// требуют заранее данного владельцем разрешения; confirm агента — не согласие.
export type OwnerGrant = {
  id: string;
  at: string;
  status: string; // requested | granted | denied | revoked | consumed | expired
  by?: string;
  op: string; // mcp_destructive | mcp_publish
  server?: string;
  tool?: string;
  target?: string;
  text?: string;
  summary?: string;
  reason?: string;
  task_id?: string;
  agent?: string;
  one_shot?: boolean;
  expires_at?: string;
};
export const listGrants = () =>
  api<{ grants: OwnerGrant[] }>("/api/policy/grants");
export const decideGrant = (id: string, decision: "grant" | "deny", ttlS?: number) =>
  api<OwnerGrant>(`/api/policy/grants/${id}/decision`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(ttlS ? { decision, ttl_s: ttlS } : { decision }),
  });
export const revokeGrant = (id: string, comment = "") =>
  api<OwnerGrant>(`/api/policy/grants/${id}/revoke`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ comment }),
  });

// Предпросмотр последствий (Dry Run, фича 21/30, T1499): ActionPlan с
// preview/approve/apply; approve — только владелец.
export type ActionPlan = {
  plan_id: string;
  schema_version: number;
  status: string; // preview | approved | applied | partial | stale | cancelled | expired
  tool_id: string;
  title?: string;
  requester?: string;
  task_id?: string;
  hash: string;
  hash_ok: boolean;
  targets: { task_id: string; rev: number; title?: string; fields?: Record<string, unknown> }[];
  targets_count: number;
  diff: Record<string, unknown>[];
  warnings: string[];
  risk: string;
  rollback: string | null;
  supported: boolean;
  created_at?: string;
  expires_at?: string;
  approved_by?: string;
  approved_at?: string;
  result?: {
    applied: { task_id: string }[];
    failed: { task_id: string | null; reason: string }[];
    conflicts: { task_id: string; reason: string }[];
    applied_count: number;
    failed_count: number;
  } | null;
};
export type ApplyOutcome = {
  already_applied: boolean;
  status: string;
  result: ActionPlan["result"];
  plan: ActionPlan;
};
export const previewActions = (payload: {
  tool_id: string;
  actions: Record<string, unknown>[];
  title?: string;
  task_id?: string;
  ttl_s?: number;
}) =>
  api<ActionPlan>("/api/actions/preview", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const listActionPlans = () =>
  api<{ plans: ActionPlan[] }>("/api/actions");
export const approveActionPlan = (id: string, comment = "") =>
  api<ActionPlan>(`/api/actions/${id}/approve`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ comment }),
  });
export const cancelActionPlan = (id: string, comment = "") =>
  api<ActionPlan>(`/api/actions/${id}/cancel`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ comment }),
  });
export const applyActionPlan = (id: string, idempotencyKey: string) =>
  api<ApplyOutcome>(`/api/actions/${id}/apply`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ idempotency_key: idempotencyKey }),
  });

// Автопилот целей (фича 01/30, T1501): Goal над Task — измеримый критерий,
// итерации через обычные задачи, оценки с доказательствами, needs_owner.
export type GoalTimelineEntry = {
  ts: string;
  actor: string;
  event: string;
  detail?: string;
};
// Фаза 7 (T2594): ход прогона цели — стратегия, бюджет, подтверждённые
// результаты, неудачные гипотезы, причины перепланирования, решения
export type GoalView = {
  goal_id: string;
  strategy?: {
    mode: string;
    mode_label: string;
    skills: string[];
    agents: string[];
    plan_version?: number;
  };
  budget?: {
    iterations_used: number;
    max_iterations: number;
    max_tasks?: number;
    elapsed_s: number;
    wallclock_limit_s?: number;
  };
  confirmed_results?: { task_id: string; summary: string }[];
  failed_attempts?: {
    observed: number;
    target: number;
    note: string;
    checked_at?: string;
  }[];
  replan_reasons?: {
    kind: string;
    reason: string;
    from_version: number;
    to_version: number;
  }[];
  decisions_needed?: string[];
  // текущая итерация: задача, её статус и исход верификации (goal_loop.goal_view)
  iteration?: {
    task_id: string | null;
    status: string;
    assignee: string;
    current_step: string;
    result_outcome: string;
    result?: string;
    verified: boolean | null;
    blockers: { id: string; title: string; status: string }[];
  };
};
export type GoalProgram = { months: number; daily_tasks: number; monthly_profit?: number | null };
export type GoalIdea = { title: string; reason: string; kind: string; ref: string; rejected: boolean;
  score?: number | null; factor?: number; risk: string; gain?: number; hours?: number };
export type GoalLearning = {
  applied: number;
  reports: number;
  sources: Record<string, { at?: string; error?: string; revision?: string }>;
  models: { key: string; name: string; state: "active" | "waiting" | "diversity" | "quarantined";
    samples: number; minimum: number; validation?: number; loss?: number; baseline?: number; metric: string }[];
  archive?: {
    screens: number; ideas: number; portfolios: number; updated: string; rejected: number;
    counts: Record<string, number>; source: string;
    reasons: { text: string; count: number }[];
    candidates: { idea: string; title?: string; trial: string; version: string; sessions: number; trades: number;
      base: number; stress: number; drawdown: number; estimate?: number | null }[];
  } | null;
};
export const goalLearning = (id: string) => api<GoalLearning>(`/api/goals/${id}/learning`);
export type GoalResearch = { task_id: string; hypothesis: string; finding: string;
  method: string; verdict: string; refs: string[]; verified_by: string; opportunities: GoalIdea[] };
type MonthlyResult = { month: string; revenue: number; costs: number; net: number; ref: string };
export type GoalPortfolio = {
  window_used: number; day_used: number; method: string;
  roadmap: { at: string; objective: string }[];
  queue: GoalIdea[];
  tools: { title: string; artifact: string; task_id: string }[];
  economics: Partial<Record<"actual" | "sandbox" | "backtest", MonthlyResult>>;
  stats: { reviewed?: number; explored?: number; discarded?: number; rejected?: number;
    algorithms?: number; tools?: number; prototypes?: number; sales?: number; pending?: number;
    model?: { validation: number; loss: number; baseline: number } | null };
  summaries: { at: string; reviewed: number; rejected: number; tools: number;
    opportunities: number; algorithms: number; prototypes: number; sales: number }[];
};
export const goalResearch = (id: string, offset = 0) =>
  api<{ items: GoalResearch[]; total: number }>(`/api/goals/${id}/research?offset=${offset}`);
export type GoalRun = {
  waiting_until?: string;
  stage_since?: string;
  step_started_at?: string;
  pending?: { evaluation?: { task_id: string; note?: string; report?: { finding?: string; hypothesis?: string } } };
  unconfirmed?: { task_id: string; reason: string; note?: string }[];
  run_id: string;
  goal_id: string;
  stage: string; // planned | executing | verifying | needs_owner | achieved | not_achieved
  iteration: number;
  task_ids: string[];
  evidence_refs: string[];
  next_action: string;
  started_at?: string;
};
export type GoalSearch = {
  recorded_count?: number;
  review?: { id: string; status: string; assignee?: string } | null;
  assignee?: string;
  verification?: string;
  review_reason?: string;
  unfinished?: string;
  next_research?: string;
  research_reason?: string;
  task_updated?: string | null;
  plan?: PlanItem[];
  global_remaining?: number;
  pilot?: { start: string; end: string; days: number; counts: number[]; empty: boolean;
    source: string; suggestion: string;
    recheck?: { source: string; changed: number; candidates: string[] } | null } | null;
  criteria?: string[];
  used: number; remaining: number; focus: string; warning: string;
  window_expired: boolean; window_hours: number; max_iterations: number;
  latest: string; suggestion: string; task_status?: string;
  completed_steps: number; current_step: string;
  reason: string; question: string; options: string[];
  history: {
    hypothesis: string; finding: string; progress_kind: string; observed: number;
    task_id?: string; checked_at: string; evidence_refs: string[];
  }[];
};
export type Goal = {
  program?: GoalProgram | null;
  portfolio?: GoalPortfolio | null;
  search?: GoalSearch | null;
  goal_id: string;
  revision: number;
  title: string;
  success_metric: { criterion_id: string; direction: string; unit: string };
  baseline: number;
  target: number;
  deadline?: string;
  risk_class: string;
  scope?: string;
  max_iterations: number;
  allowed_actions: string[];
  status: string; // draft | active | paused | achieved | not_achieved | cancelled
  run: GoalRun | null;
  progress: number | null;
  last_evaluation: {
    criterion_id: string;
    observed_value: number;
    evidence_refs: string[];
    passed: boolean;
    checked_at: string;
    note?: string;
  } | null;
  created_at?: string;
  updated_at?: string;
};
export const createGoal = (payload: Record<string, unknown>) =>
  api<Goal>("/api/goals", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const updateGoal = (id: string, payload: Record<string, unknown>) =>
  api<Goal>(`/api/goals/${id}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const listGoals = () => api<{ goals: Goal[] }>("/api/goals");
export const getGoal = (id: string) => api<Goal>(`/api/goals/${id}`);
export const goalAction = (id: string, action: string) =>
  api<Goal>(`/api/goals/${id}/${action}`, { method: "POST" });
export const goalNextIteration = (id: string, answer: {
  answer: string; revision: number; renew_window?: boolean; max_iterations?: number; program?: GoalProgram;
}) => api<Goal>(`/api/goals/${id}/next-iteration`, {
  method: "POST", headers: { "Content-Type": "application/json" },
  body: JSON.stringify(answer),
});
export const goalEvaluate = (
  id: string,
  observed_value: number,
  evidence_refs: string[],
  task_id: string,
  report?: Record<string, unknown>,
) =>
  api<Goal>(`/api/goals/${id}/evaluate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ observed_value, evidence_refs, task_id, report }),
  });
export const goalTimeline = (id: string) =>
  api<{ goal_id: string; timeline: GoalTimelineEntry[] }>(
    `/api/goals/${id}/timeline`,
  );
export const goalView = (id: string) =>
  api<GoalView>(`/api/goals/${id}/view`);

// Фабрика тестов (фича 28/30, T1518): TestPlan по диффу, прогоны,
// приёмка (только владелец) и сводка в Quality.
export type TestScenario = {
  kind: string;
  title: string;
  hits: string[];
  duplicates: string[];
  generatable: boolean;
};
export type TestArtifact = {
  artifact_id: string;
  scenario: string;
  kind: string;
  requirement_ref: string;
  file_ref: string;
  review_status: string; // pending | accepted | rejected
  reviewed_by?: string | null;
  accepted_path?: string | null;
  baseline_result: string; // passed | failed | error | timeout | not_run
  after_result?: string | null;
};
export type TestRunRow = {
  artifact_id: string;
  attempt: number;
  environment: string;
  status: string;
  output_tail?: string;
  actor: string;
  at?: string;
};
export type TestPlan = {
  plan_id: string;
  schema_version: number;
  task_id: string;
  diff_ref: string;
  requirements: string[];
  risk_class: string;
  commands: string[];
  affected_files: string[];
  changed_symbols: string[];
  scenarios: TestScenario[];
  artifacts: TestArtifact[];
  runs: TestRunRow[];
  status: string;
  actor: string;
  created_at: string;
};
export type TestReport = {
  task_id: string;
  summary: {
    plans: number;
    artifacts: number;
    passed: number;
    failed: number;
    not_run: number;
    accepted: number;
    rejected: number;
  };
  plans: TestPlan[];
  quality: { checks: Record<string, unknown>[]; rework_count: number };
};
export const listTestPlans = () =>
  api<{ plans: TestPlan[] }>("/api/test-factory");
export const acceptTestArtifact = (
  taskId: string,
  planId: string,
  artifactId: string,
  decision: "accepted" | "rejected",
) =>
  api<TestPlan>(`/api/tasks/${taskId}/tests/accept`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ plan_id: planId, artifact_id: artifactId, decision }),
  });

// Сохраняем полный снимок вместе с ETag. Старый сервер, первый запрос
// и истёкшая база возвращают обычный массив. Дельту отдельно не кэшируем.
function decodeBoard(body: unknown, cached?: CachedResponse): Task[] {
  if (Array.isArray(body)) return body;
  const patch = body as { base: string; changed: Task[]; removed: string[] };
  if (!cached || !Array.isArray(cached.data) || patch?.base !== cached.etag ||
      !Array.isArray(patch.changed) || !Array.isArray(patch.removed)) {
    throw new Error("Не удалось сверить список задач");
  }
  const tasks = new Map<string, Task>(cached.data.map((t: Task) => [t.id, t]));
  for (const id of patch.removed) tasks.delete(id);
  for (const task of patch.changed) tasks.set(task.id, task);
  return [...tasks.values()].sort(byNewest);
}

let boardRequest: Promise<Task[]> | undefined;

// Старые версии сервера очищали assignee при освобождении задачи и
// не передавали автора результата в краткой карточке.
export const listResultAuthors = () =>
  api<{ results: { task_id: string; saved_by: string }[] }>("/api/results");

export const listTasks = (params?: { status?: string; tag?: string; q?: string }) => {
  const qs = new URLSearchParams();
  if (params?.status) qs.set("status", params.status);
  if (params?.tag) qs.set("tag", params.tag);
  if (params?.q) qs.set("q", params.q);
  // brief=1: лёгкие карточки без notes/history (T442) — список 24.5 МБ -> ~1 МБ
  qs.set("brief", "1");
  if (qs.size > 1) return api<Task[]>("/api/tasks?" + qs.toString());
  qs.set("changes", "1");
  // Доска, диагностика и повторное монтирование могут запросить один снимок.
  boardRequest ??= api<Task[]>("/api/tasks?" + qs.toString(), { cache: "no-store" }, decodeBoard)
    .finally(() => { boardRequest = undefined; });
  return boardRequest;
};

/** Карточка задачи целиком; null почти не встречается (только если 304
 * пришёл без кэша — например, после сброса кэша при тестах). */
/** notesLimit (T657): серверная пагинация чата — карточка несёт только
 *  последние N заметок (+notes_offset/notes_total); старые добирает
 *  getTaskNotes. Без опции — полная карточка как раньше. */
export const getTask = (id: string, opts?: { notesLimit?: number; signal?: AbortSignal }) => {
  const qs = opts?.notesLimit != null ? `?notes_limit=${opts.notesLimit}` : "";
  return api<Task | null>(`/api/tasks/${id}${qs}`, opts?.signal ? { signal: opts.signal } : undefined);
};

/** Чанк старых сообщений чата (T657): заметки с индексами
 *  [max(0, before-limit), before) полного списка. */
export type TaskNotesChunk = {
  ok: boolean;
  task_id: string;
  notes: string[];
  offset: number;
  total: number;
  has_more: boolean;
};

export const getTaskNotes = (id: string, before: number, limit: number) =>
  api<TaskNotesChunk>(`/api/tasks/${id}/notes?before=${before}&limit=${limit}`);

export const getTaskLog = (id: string) =>
  api<{ id: string; log: string }>(`/api/tasks/${id}/log`);

/** Структурированный результат задачи (Result Registry, assistant-012):
 *  один актуальный контракт — summary, проверки, ограничения, артефакты;
 *  meta.version растёт при каждом исправлении (исправление обновляет
 *  связанную версию, а не создаёт новый отчёт). */
export type ResultCheck = { name?: string; status?: string; evidence_refs?: string[] };
export type TaskResultContract = {
  schema_version?: string;
  category?: string;
  status?: string;
  outcome?: string;
  summary?: string;
  findings?: Array<{ id: string; title?: string; severity?: string; verification_status?: string; evidence_refs?: string[] }>;
  artifacts?: string[];
  checks?: ResultCheck[];
  limitations?: string[];
  next_actions?: string[];
  attempt_id?: string;
};
export type TaskResultFull = {
  versions?: import("./components/VersionDiff").Revision[];
  rework_log?: {at:string; comment:string}[];
  assessment?: {question:string; warnings:string[]; refs:{id:string; found:boolean}[]; external:number; proof_count:number};
  task_id: string;
  result: TaskResultContract;
  evidence?: { artifacts?: Record<string, "intact" | "missing" | "invalid"> };
  meta?: { saved_at?: string; saved_by?: string; attempt_id?: string; version?: number; supersedes?: string;
    verification_warning?: string; finalized_reason?: string };
  verification?: { required?: string; achieved?: string; verified?: boolean;
    outcome?: string; independent_review?: boolean };
};
/** Контракт задачи или null (нет структурированного результата — норма). */
export const getTaskResult = (id: string) =>
  api<TaskResultFull | null>(`/api/tasks/${id}/result`).catch(() => null);

/** Проект из результата (промпт 30/30, T1516): черновик конвертации. */
export type ProjectDraftNode = {
  key: string;
  title: string;
  text?: string;
  decision: "approved" | "proposed" | "excluded";
  severity?: string;
  verification_status?: string;
  origin?: string;
  provenance?: { finding_id?: string; source_task?: string;
    source_attempt?: string; source_result_version?: number;
    source_result_hash?: string };
};
export type ProjectDraft = {
  schema_version: string;
  draft_id: string;
  status: string;
  source_task: string;
  source_attempt?: string;
  source_result_hash: string;
  source_result_version?: number;
  idempotency_key: string;
  title: string;
  goal: string;
  criteria: string[];
  risks?: string[];
  task_nodes: ProjectDraftNode[];
  duplicates?: Array<{ task_id?: string; match?: string; idempotency_key?: string }>;
};
export type ProjectConversion = {
  reused?: boolean;
  run: { run_id?: string; status: string; parent_id?: string;
    created_task_ids: string[]; idempotency_key?: string; error?: string };
  parent?: { id: string; text?: string };
  stages?: string[];
};
export const previewProjectDraft = (id: string) =>
  api<ProjectDraft>(`/api/tasks/${id}/to-project/preview`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const confirmProjectDraft = (id: string, payload: Record<string, unknown>) =>
  api<ProjectConversion>(`/api/tasks/${id}/to-project/confirm`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const getProjectDraft = (draftId: string) =>
  api<ProjectDraft>(`/api/project-drafts/${draftId}`);

/** Зарегистрированные артефакты задачи (Artifact Registry, §28). */
export type TaskArtifact = {
  id: string;
  name?: string;
  type?: string;
  path?: string;
  origin?: string;
  note?: string;
  version?: number;
  sha256?: string;
};
export const getTaskArtifacts = (id: string) =>
  api<{ artifacts: TaskArtifact[] }>(`/api/tasks/${id}/artifacts`);

/** Ссылка на содержимое артефакта (raw=true — как файл, открывается в новой вкладке). */
export const artifactUrl = (taskId: string, artifactId: string) =>
  `/api/tasks/${encodeURIComponent(taskId)}/artifacts/${encodeURIComponent(artifactId)}?raw=1`;

/** Карта доказательств (промпт 17/30, T1494): claims + пробелы. */
export type EvidenceMapClaim = {
  claim_id: string; text?: string; kind?: string; status?: string;
  effective_status?: string; severity?: string; source?: string;
  verification?: { method?: string; by?: string; llm?: boolean; note?: string };
  evidence: Array<{ evidence_id: string; artifact_id?: string; source_type?: string; relation?: string }>;
};
export type TaskEvidenceMap = {
  task_id: string; claims: EvidenceMapClaim[];
  gaps: Array<{ claim_id: string; text?: string; reason?: string }>;
};
export const getTaskClaims = (id: string) =>
  api<TaskEvidenceMap>(`/api/tasks/${encodeURIComponent(id)}/claims`);

/** Превью подтверждения (источник, sha256, excerpt содержимого). */
export type EvidencePreview = {
  evidence_id: string; task_id: string; claim_id?: string;
  source_type?: string; relation?: string; integrity?: string;
  artifact?: { id?: string; name?: string; type?: string; sha256?: string; origin?: string; access?: string };
  excerpt?: string; truncated?: boolean;
};
export const evidencePreview = (evidenceId: string) =>
  api<EvidencePreview>(`/api/evidence/${encodeURIComponent(evidenceId)}/preview`);

/** Совет экспертов (промпт 05/30, T1503): независимые варианты, сравнение
 * reviewer по рубрике, решение. 404 (совет не запускался) -> null. */
export type CouncilExpert = {
  candidate_id: string; provider: string; model: string;
  status: string; error?: string; reason?: string; workspace?: string;
};
export type CouncilOpinion = {
  candidate_id: string; provider: string; model: string;
  proposal: string; assumptions: string[]; evidence_refs: string[];
  tests: string[]; failure_modes: string[]; confidence_description: string;
  cost?: { chars?: number }; workspace?: string;
};
export type CouncilDecision = {
  status: string; selected: string; selected_by?: string; comment?: string;
  criteria?: Record<string, unknown>; unresolved: string[];
  verified_by: Array<{ kind?: string; ref?: string }>;
  verified?: boolean;
};
export type CouncilRun = {
  schema_version: string; task_id: string; run_id: string;
  status: string;
  experts: CouncilExpert[]; experts_independent: boolean;
  opinions: CouncilOpinion[];
  comparison: null | {
    summary?: string;
    scores?: Record<string, Record<string, string>>;
    selected: string; selected_status: string; unresolved: string[];
    reviewer?: { provider: string; model: string };
    reviewer_independent?: boolean;
  };
  decision: CouncilDecision | null;
  created_at?: string; updated_at?: string;
};
export const getCouncil = (id: string) =>
  api<CouncilRun>(`/api/tasks/${encodeURIComponent(id)}/council`).catch(() => null);
export const runCouncil = (
  id: string,
  payload: { criteria?: string[]; max_experts?: number; timeout_s?: number; budget?: number; idempotency_key?: string },
) =>
  api<CouncilRun>(`/api/tasks/${encodeURIComponent(id)}/council/run`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const councilDecision = (
  id: string,
  payload: { selected: string; comment?: string; verified_by?: Array<{ kind: string; ref: string }> },
) =>
  api<CouncilRun>(`/api/tasks/${encodeURIComponent(id)}/council/decision`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Живая карта проектов (промпт 23/30, T1519): связи task/skill/knowledge/
 * decision/service/code_ref/doc и радиус влияния. */
export type GraphEntityRef = { kind: string; id: string; scope?: string };
export type GraphEdgeView = {
  edge_id: string; from_: GraphEntityRef; to: GraphEntityRef;
  relation: string; status: string; confidence?: number;
  direction: "in" | "out"; source_ref?: string;
  from_label?: string; to_label?: string;
  target_missing?: boolean; source_missing?: boolean;
};
export type GraphNeighbors = {
  entity: GraphEntityRef; label: string; exists: boolean;
  edges: GraphEdgeView[];
  counts?: { total: number; confirmed: number; proposed: number };
};
export type GraphImpactAffected = {
  kind: string; id: string; label: string; depth: number;
  relation: string; status: string; via?: string;
  edge_id?: string; exists: boolean;
};
export type GraphImpact = {
  entity: GraphEntityRef; label: string; exists: boolean;
  affected: GraphImpactAffected[]; truncated: boolean;
  counts?: { nodes: number; max_depth: number; max_nodes: number };
};
export const graphNeighbors = (kind: string, id: string, viewer = "owner") =>
  api<GraphNeighbors>(`/api/graph/neighbors?kind=${encodeURIComponent(kind)}&id=${encodeURIComponent(id)}&viewer=${encodeURIComponent(viewer)}`);
export const graphImpact = (kind: string, id: string, depth = 3, maxNodes = 200, viewer = "owner") =>
  api<GraphImpact>(`/api/graph/impact?kind=${encodeURIComponent(kind)}&id=${encodeURIComponent(id)}&depth=${depth}&max_nodes=${maxNodes}&viewer=${encodeURIComponent(viewer)}`);

/** Детектор неопределённости (промпт 18/30, T1495): что не удалось
 * подтвердить, конфликт/устаревание источников и риск-политика. */
export type UncertaintyItem = {
  uncertainty_id: string; statement: string; type: string;
  impact: "low" | "medium" | "high"; policy: string;
  claim_ref?: string; evidence_refs?: string[];
  verification_action?: string; unresolved: boolean;
  resolution?: { outcome: string; note?: string; by?: string; at?: string } | null;
  source?: string; created_by?: string; created_at?: string; updated_at?: string;
};
export type UncertaintySummary = {
  total: number; unresolved: number; resolved: number;
  by_type: Record<string, number>; by_impact: Record<string, number>;
  blocking: string[]; allow_auto: boolean; policy_action: string;
};
export type TaskUncertainties = {
  schema_version?: string; task_id: string; items: UncertaintyItem[];
  summary?: UncertaintySummary; updated_at?: string;
};
export const getTaskUncertainties = (id: string) =>
  api<TaskUncertainties>(`/api/tasks/${encodeURIComponent(id)}/uncertainties`);
export const detectUncertainties = (id: string) =>
  api<TaskUncertainties>(`/api/tasks/${encodeURIComponent(id)}/uncertainties/detect`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const resolveUncertainty = (
  id: string, uncertaintyId: string, outcome: string, note = "",
) =>
  api<UncertaintyItem>(
    `/api/tasks/${encodeURIComponent(id)}/uncertainties/${encodeURIComponent(uncertaintyId)}/resolve`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ outcome, note }),
    },
  );

/** Автоматический исследователь (промпт 22/30, T1504): гипотезы ->
 * проверки -> выводы, бюджет и причина остановки. */
export type ResearchHypothesis = {
  hypothesis_id: string; claim: string; prediction?: string;
  evidence_needed?: string;
  status: "untested" | "supported" | "rejected" | "inconclusive";
  observation_ids?: string[]; problems?: string[];
  created_by?: string; created_at?: string; updated_at?: string;
};
export type ResearchRun = {
  run_id: string; task_id: string; question: string; scope?: string;
  prohibited_sources?: string[]; hypothesis_limit: number;
  experiment_budget: number; deadline?: string; expected_evidence?: string;
  status: "active" | "completed" | "stopped"; stop_reason?: string;
  plan?: { kind: string; title: string; status: string }[];
  hypotheses: ResearchHypothesis[];
  observations: {
    observation_id: string; hypothesis_id: string; source_type: string;
    artifact_id: string; relation: string; text?: string;
    judge?: string; created_by?: string; created_at?: string;
  }[];
  budget?: { steps_used: number; experiments_used: number };
  report?: {
    facts?: { observation_id: string; source_type: string; artifact_id: string;
      relation: string; text?: string }[];
    supported?: string[]; rejected?: string[]; uncertain?: string[];
    gaps?: { hypothesis_id: string; claim: string }[];
    next_experiment?: string[]; stop_reason?: string; disclaimer?: string;
  } | null;
  created_at?: string; updated_at?: string;
};
export type ResearchRunSummary = {
  run_id: string; task_id: string; question: string;
  status: "active" | "completed" | "stopped"; stop_reason?: string;
  hypotheses: number; observations: number;
  budget?: { steps_used: number; experiments_used: number };
  created_at?: string; updated_at?: string;
};
export const listResearchRuns = (taskId: string) =>
  api<{ runs: ResearchRunSummary[] }>(
    `/api/research/runs?task_id=${encodeURIComponent(taskId)}`);
export const getResearchRun = (runId: string) =>
  api<ResearchRun>(`/api/research/runs/${encodeURIComponent(runId)}`);
export const createResearchRun = (taskId: string, question: string,
  scope = "", experimentBudget = 5, by = "agent") =>
  api<ResearchRun>(`/api/research/runs`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ task_id: taskId, question, scope,
      experiment_budget: experimentBudget, by }),
  });
export const continueResearchRun = (runId: string, by = "owner") =>
  api<{ run_id: string; step: string; action: string; message: string;
    run: ResearchRun }>(
    `/api/research/runs/${encodeURIComponent(runId)}/continue`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ by }),
    });
export const stopResearchRun = (runId: string, reason = "human_decision",
  by = "owner") =>
  api<{ run_id: string; action: string; run: ResearchRun }>(
    `/api/research/runs/${encodeURIComponent(runId)}/stop`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ reason, by }),
    });

/** Полная стоимость и скорость поручения (assistant-013, T740): фазы времени
 * из истории задач + токены/кэш/повторы/ошибки из логов o3-прокси.
 * unknown — неатрибутированные запросы окна (CLI-токены вне атрибуции сессии). */
export type CostTokens = {
  requests: number;
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
  model_s: number;
  errors: number;
  retries: number;
  tool_calls: number;
  /** запросы, для которых прокси не сообщает кэш (модель без cache-полей) */
  cache_absent: number;
  /** агенты, чьи запросы остались вне атрибуции сессии (T1166) */
  agents?: string[];
};

export type TaskCost = {
  ok: boolean;
  task_id: string;
  status?: string;
  error?: string;
  time: {
    queue_s: number;
    work_s: number;
    model_s: number;
    tool_and_other_s: number;
    owner_wait_s: number;
    review_s?: number;
    unknown_s?: number;
    proxy_model_s?: number;
    engine_model_s?: number;
    ambiguous_model_s?: number;
  };
  attempts: { agent: string; start: string; end: string; wall_s: number; model_s: number }[];
  tokens: CostTokens;
  unknown: CostTokens;
  coverage?: { proxy_requests: number; unattributed_requests: number;
    engine_usage_known: boolean; cli_usage_complete: boolean; history_available: boolean;
    model_time_complete?: boolean };
  execution?: { source: string; run_count: number; usage_known: boolean;
    totals: Record<string, number>; runs: Record<string, unknown>[];
    errors?: { run_id: string; error: string }[] };
  recovery?: { verified_count: number; pending_count: number; error?: string };
  budget?: ExecutionBudget;
};

export type ExecutionBudget = Partial<Record<
  "max_llm_calls" | "max_tool_calls" | "max_tokens" | "timeout_s" | "max_repeated_calls", number>>;

export const setExecutionBudget = (id: string, budget: ExecutionBudget) =>
  api<{ task_id: string; budget: ExecutionBudget; budget_scope: string }>(`/api/tasks/${id}/execution-budget`, {
    method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(budget),
  });

export const getTaskCost = (id: string) =>
  api<TaskCost>(`/api/tasks/${id}/cost`);

// Умная экономия моделей (T1500, промпт 26/30): последнее RouteDecision
// задачи — «почему выбрана модель» (hard-фильтры, кандидаты, reason).
export type RoutingCandidate = {
  provider: string;
  model: string;
  readiness?: string;
  score: number | null;
  reason?: string;
  blocked?: string[];
};

export type TaskRoutingDecision = {
  schema_version: number;
  task_id: string;
  role?: string;
  mode?: string;
  policy_version: string;
  task_class: string;
  created_at?: string;
  selected: RoutingCandidate | null;
  reason: string;
  candidates: RoutingCandidate[];
};

export const getTaskRouting = (id: string) =>
  api<TaskRoutingDecision>(`/api/routing/decisions/${encodeURIComponent(id)}`);

// Машина времени выполнения (T1498, промпт 16/30): append-only хроника
// попыток с курсорной пагинацией, список попыток и их сравнение.
export type TimelineEvent = {
  event_id: string;
  parent_event_id?: string | null;
  type: string;
  at: string;
  actor: string;
  task_id: string;
  attempt_id?: string | null;
  summary: string;
  source: string;
  payload?: Record<string, unknown>;
};

export type TimelinePage = {
  task_id: string;
  schema_version: string;
  events: TimelineEvent[];
  total: number;
  cursor: number;
  next_cursor?: number | null;
};

export type TaskAttempt = {
  attempt_id: string;
  agent: string;
  started?: string | null;
  finished?: string | null;
  status?: string | null;
  result_summary?: string | null;
  result_status?: string | null;
  usage?: Record<string, number | null> | null;
};

export type AttemptsCompare = {
  task_id: string;
  schema_version: string;
  left: TaskAttempt;
  right: TaskAttempt;
  differences: { field: string; label: string; left: unknown; right: unknown }[];
  same: boolean;
};

export const getTaskTimeline = (id: string, cursor = 0, limit = 50, kind = "all") =>
  api<TimelinePage>(`/api/tasks/${id}/timeline?cursor=${cursor}&limit=${limit}&kind=${encodeURIComponent(kind)}`);

export const getTaskAttempts = (id: string) =>
  api<{ task_id: string; attempts: TaskAttempt[]; count: number }>(`/api/tasks/${id}/attempts`);

export const compareTaskAttempts = (id: string, left: string, right: string) =>
  api<AttemptsCompare>(`/api/tasks/${id}/attempts/compare?left=${encodeURIComponent(left)}&right=${encodeURIComponent(right)}`);


export const createTask = (payload: {
  text: string;
  attachments?: string[];
  source?: string;
  email_result?: boolean;
  /** T479: промт анализируется, составляется план -> флоу этапов -> задачи */
  parallelize?: boolean;
  schedule?: string;
  interval_s?: number;
  kind?: string;
  skill?: string;
  enabled?: boolean;
  run_mode?: string;
  schedule_text?: string;
  duration_min?: number;
  runner?: TaskRunner;
  /** Связанная задача-родитель (сервер линкует подзадачу, main.py create_task). */
  parent?: string;
}) =>
  api<Task>("/api/tasks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

// --- Типизированные задачи (скилы): сводки и накопление опыта ---

export type SkillDoc = {
  name: string;
  title?: string;
  /** тело шаблона задачи («что нужно сделать») */
  text?: string;
  /** содержимое skill.md (шаблон + настройки во frontmatter) */
  skill: string;
  /** накопленный опыт experience.md */
  experience: string;
  runs: number;
  last: string;
  enabled?: boolean;
  run_mode?: "manual" | "schedule";
  schedule_text?: string;
  schedule_next?: string | null;
  /** сколько должен выполняться скил (минут от создания) */
  duration_min?: number;
  /** «до скольки времени» — дата/время окончания работы скила */
  until?: string;
  /** интервал обновления фонового процесса (минут) */
  update_interval_min?: number;
  /** после done экземпляра результат уходит письмом (T237) */
  email_result?: boolean;
  created?: string;
  importance?: string;
  tags?: string[];
  runner?: string;
  needs?: string | string[];
  inputs?: {
    name: string;
    type?: "string" | "number" | "integer" | "boolean";
    required?: boolean;
    default?: unknown;
    label?: string;
    description?: string;
  }[];
  success_criteria?: string[];
  max_concurrent?: number;
  misfire_policy?: "skip" | "queue";
  /** опубликованная (неизменяемая) версия шаблона; экземпляры её фиксируют */
  published_version?: number | null;
  /** всего снапшотов в versions/ */
  version_count?: number;
  /** §7: статус жизненного цикла скила */
  lifecycle?: "draft" | "published" | "deprecated" | "archived";
  /** настройки скила (T438): булевы флаги из frontmatter skill.md */
  settings?: Record<string, boolean>;
};

/** Пакет скила (§7): все файлы каталога + sha256 для проверки при импорте. */
export type SkillPack = {
  format: "assistant-skill-pack";
  version: number;
  manifest: {
    name: string;
    title?: string;
    published_version?: number | null;
    lifecycle?: string;
    exported_at?: string;
  };
  files: Record<string, string>;
  sha256: Record<string, string>;
};

export type SkillSummary = Pick<SkillDoc,"name"|"title"|"enabled"|"settings"|"run_mode">;
export function listSkills(): Promise<SkillDoc[]>;
export function listSkills(brief:true): Promise<SkillSummary[]>;
export function listSkills(brief=false) {
  return api<SkillDoc[]>(brief?"/api/skills?brief=1":"/api/skills");
}

export const getSkill = (name: string) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}`);

export const addExperience = (name: string, text: string, taskId?: string) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/experience`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ task_id: taskId, text }),
  });

export const createSkill = (payload: Record<string, unknown>) =>
  api<SkillDoc>("/api/skills", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const patchSkill = (name: string, patch: Record<string, unknown>) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });

export const previewSkill = (name: string, inputs: Record<string, unknown> = {}) =>
  api<{ name: string; text: string; inputs: Record<string, unknown>; success_criteria: string[] }>(
    `/api/skills/${encodeURIComponent(name)}/preview`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ inputs }),
    },
  );

export const runSkill = (name: string, inputs: Record<string, unknown> = {}) =>
  api<Task>(`/api/skills/${encodeURIComponent(name)}/run`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ inputs }),
  });

/** Переименовать скил (T043): переносит каталог и перепривязывает задачи. */
export const publishSkill = (name: string, comment = "") =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/publish`, {
    method: "POST",
    body: JSON.stringify({ comment }),
  });

export const rollbackSkill = (name: string, v: number) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/rollback`, {
    method: "POST",
    body: JSON.stringify({ v }),
  });

export const listSkillVersions = (name: string) =>
  api<{ versions: { v: number; ts?: string; comment?: string }[] }>(
    `/api/skills/${encodeURIComponent(name)}/versions`,
  );

/** Клонировать скил (§23.1/§32): копия шаблона, опыта, скриптов и
 * workflow; версии и история запусков у клона свои (v1 — снапшот клона). */
/** Экспорт скила (§7): пакет с sha256-проверкой. */
export const exportSkill = (name: string) =>
  api<SkillPack>(`/api/skills/${encodeURIComponent(name)}/export`);

/** Импорт скила (§7): существующий перезаписывается только с replace. */
export const importSkill = (pack: SkillPack, replace = false) =>
  api<SkillDoc>("/api/skills/import", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ pack, replace }),
});

export const cloneSkill = (name: string, newName: string) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/clone`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: newName }),
  });

/** Метрики скила (Фаза 9): агрегация запусков по версиям шаблона. */
export type SkillMetrics = {
  skill: string;
  runs: number;
  done_rate: number;
  versions: {
    version: string;
    runs: number;
    done: number;
    blocked: number;
    done_rate: number;
    avg_duration_s: number | null;
    avg_feedback: number | null;
  }[];
  recent: {
    task_id: string;
    version: string;
    status?: string;
    duration_s: number | null;
    at?: string;
    feedback: number | null;
  }[];
};
export const getSkillMetrics = (name: string) =>
  api<SkillMetrics>(`/api/skills/${encodeURIComponent(name)}/metrics`);

/** Self-Improvement (§36, T384): предложения улучшений скила — создаются
 * анализом фактов запусков, применяются только по решению владельца. */
export type SkillImprovement = {
  id: string;
  skill: string;
  at: string;
  task_id?: string;
  kind: string;
  severity: string;
  title: string;
  facts: string[];
  change?: Record<string, unknown> | null;
  occurrences?: number;
  status: "proposed" | "accepted" | "rejected";
  decided_by?: string;
  decided_at?: string;
  comment?: string;
  applied?: Record<string, unknown>;
};
export const listSkillImprovements = (name: string) =>
  api<{ skill: string; enabled: boolean; proposals: SkillImprovement[] }>(
    `/api/skills/${encodeURIComponent(name)}/improvements`,
  );
export const analyzeSkillImprovements = (name: string) =>
  api<{ new: number; proposals: SkillImprovement[] }>(
    `/api/skills/${encodeURIComponent(name)}/improvements/analyze`,
    { method: "POST" },
  );
export const decideSkillImprovement = (
  name: string,
  id: string,
  decision: "accept" | "reject",
  comment = "",
  runEvalsg = false,
) =>
  api<{ ok: boolean; id: string; status: string; applied: Record<string, unknown> }>(
    `/api/skills/${encodeURIComponent(name)}/improvements/${encodeURIComponent(id)}/decision`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ decision, comment, run_evals: runEvalsg }),
    },
  );

export const renameSkill = (name: string, newName: string) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/rename`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: newName }),
  });

/** S8.2: AI-черновик скила по описанию (не сохраняется — подтверждает владелец). */
export const aiDraftSkill = (prompt: string) =>
  api<{ name: string; title?: string; text: string; inputs?: unknown[]; success_criteria?: string[]; runner?: string; raw?: string }>(
    "/api/skills/ai-draft", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ prompt }),
    });

/** Фабрика навыков (P1-06, T1514): предложения из повторяемых done-задач. */
export type SkillOpportunityInput = {
  name: string;
  type?: "string" | "number";
  required?: boolean;
  description?: string;
  secret_filtered?: boolean;
};

export type SkillOpportunity = {
  cluster_id: string;
  task_ids: string[];
  size: number;
  common_keywords: string[];
  common_tags: string[];
  score: number;
  verified_quality: boolean;
  kind: "new" | "improvement";
  similar_existing_skills: Array<{ name: string; title?: string; similarity: number }>;
  suggested_name: string;
  suggested_title: string;
  template: string;
  inputs: SkillOpportunityInput[];
  success_criteria: string[];
  needs_review: boolean;
  status: "proposed" | "drafted" | "dismissed";
  draft_id?: string;
  evidence?: { tasks?: Array<{ id: string; quality_confirmed: boolean }>; param_samples?: Array<{ name: string; sample?: string; secret_filtered?: boolean }> };
};

export type SkillFactoryDraft = {
  schema_version: number;
  draft_id: string;
  cluster_id: string;
  name: string;
  title: string;
  template: string;
  inputs: SkillOpportunityInput[];
  success_criteria: string[];
  source_tasks: string[];
  validation_errors: string[];
  needs_review: boolean;
};

export const listSkillOpportunities = () =>
  api<{ enabled: boolean; min_cluster: number; opportunities: SkillOpportunity[] }>(
    "/api/skills/opportunities",
  );
export const createSkillOpportunityDraft = (clusterId: string) =>
  api<{ draft: SkillFactoryDraft; duplicate: boolean }>(
    `/api/skills/opportunities/${encodeURIComponent(clusterId)}/draft`,
    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({}) },
  );
export const dismissSkillOpportunity = (clusterId: string) =>
  api<{ ok: boolean }>(
    `/api/skills/opportunities/${encodeURIComponent(clusterId)}/dismiss`,
    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({}) },
  );

export const patchTask = (id: string, patch: Record<string, unknown>) =>
  api<Task>(`/api/tasks/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });

export const runTask = (id: string) =>
  api<{ ok: boolean }>(`/api/tasks/${id}/run`, { method: "POST" });

/** План задачи: полная замена дерева / отметка пункта (path — индексы). */
export const setPlan = (id: string, plan: PlanItem[]) =>
  api<Task>(`/api/tasks/${id}/plan`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ plan }),
  });

export const togglePlan = (id: string, path: number[], done?: boolean) =>
  api<Task>(`/api/tasks/${id}/plan/toggle`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(done === undefined ? { path } : { path, done }),
  });

export const stopTask = (id: string) =>
  api<{ ok: boolean }>(`/api/tasks/${id}/stop`, { method: "POST" });

/** T618 (мера 4): подтверждение беты владельцем — статус beta -> done.
 *  Замечания вместо подтверждения — обычным уточнением (addNote). */
export const confirmBeta = (id: string, comment?: string) =>
  api<Task>(`/api/tasks/${id}/confirm`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ comment: comment || "" }),
  });

/** Добавить уточнение/комментарий к задаче; resume=true — возобновить, если
 *  done/blocked; attachments — вложенные файлы (rel из /api/upload). */
export const addNote = (
  id: string,
  text: string,
  resume?: boolean,
  attachments?: string[],
  kind?: string,
) =>
  api<Task>(`/api/tasks/${id}/note`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      text,
      resume: Boolean(resume),
      attachments: attachments ?? [],
      kind: kind && kind !== "auto" ? kind : undefined,
    }),
  });

export const uploadFiles = async (files: File[]): Promise<string[]> => {
  const fd = new FormData();
  files.forEach((f) => fd.append("files", f));
  const res = await fetch("/api/upload", { method: "POST", body: fd });
  if (!res.ok) throw new Error(await res.text());
  const data = (await res.json()) as { files: string[] };
  return data.files;
};

/** Редактирование уточнения владельца (T961): заменить текст заметки по
 *  индексу (порядок как в GET /api/tasks/{id}, с учётом notes_offset).
 *  Сервер помечает «(изменено …)» и возвращает задачу в работу. */
export const editNote = (id: string, index: number, text: string) =>
  api<Task>(`/api/tasks/${id}/note/${index}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ text }),
  });

export const getKnowledge = () => api<KnowledgeDoc[]>("/api/knowledge");

export const getContext = () => api<ContextDoc[]>("/api/context");

export type ContextHit = {
  kind: string;
  updated?: string | null;
  path: string;
  title: string;
  score: number;
  matched: string[];
  snippet: string;
  /** Хит-задача (T030): id задачи — по клику открываем её просмотр. */
  task_id?: string;
};

export type SearchResults = {
  items: ContextHit[];
  counts: Record<string, number>;
  next_offset: number | null;
};

export const searchContext = (query: string, limit = 8,
  opts?: { signal?: AbortSignal; kind?: string; order?: string; offset?: number }) => {
  const params = new URLSearchParams({ q: query, limit: String(limit) });
  if (opts?.kind) {
    params.set("browse", "1");
    params.set("kind", opts.kind);
    params.set("order", opts.order ?? "relevance");
    params.set("offset", String(opts.offset ?? 0));
  }
  return api<ContextHit[] | SearchResults>(`/api/context/search?${params}`, { signal: opts?.signal });
};

export const readContext = (file: string, signal?: AbortSignal) =>
  api<{ content: string }>(
    `/api/context/${file.split("/").map(encodeURIComponent).join("/")}`,
    { signal },
  );

export const inboxUrl = (file: string) =>
  // rel теперь содержит путь «ГГГГ/ММ/ДД/имя»: слэши не кодируем (роут
  // /api/inbox/{file:path} ожидает их литерально), кодируем каждый сегмент.
  `/api/inbox/${file.split("/").map(encodeURIComponent).join("/")}`;

export const runHarvest = () => api<{ ok: boolean }>("/api/harvest", { method: "POST" });

// --- Живой честный статус «работает ли ассистент» ---

export type Health = {
  ok: boolean;
  executor: string;
  /** Рестарт-детектор (T427/P0-2): свежий mtime server/*.py vs старт процесса */
  code?: {
    newest_mtime?: string | null;
    newest_file?: string;
    proc_started?: string;
    restart_needed?: boolean;
  };
  autopilot_s: number;
  exec_roles: number;
  /** Есть ли доступные модели исполнителя, включая ещё не проверенные. */
  engine_ready: boolean;
  /** Есть ли доступные модели советника. */
  adviser_ready?: boolean;
  llm_readiness?: Record<"exec" | "adviser", {
    state: "READY" | "DEGRADED" | "UNAVAILABLE";
    reason: string;
    configured: boolean;
    available: boolean;
    pairs: Array<{ provider: string; model: string; state: string; reason: string; available: boolean }>;
  }>;
  running: number;
  in_progress: number;
  open_tasks: number;
  /** ИИ-агент на связи (heartbeat < 5 мин) */
  agent_alive: boolean;
  agent_last_seen: number | null;
  /** Подозрения на зависание (T623): протухшие/отсутствующие аренды, backoff */
  stuck_tasks?: {
    total: number;
    expired_lease?: string[];
    no_lease?: string[];
    backoff?: string[];
    starved?: string[];
    error?: boolean;
  };
  /** Живые аренды: task_id -> агент, время claim и срок аренды. */
  leases?: Record<
    string,
    { agent?: string; started?: string; lease_until?: string; stale?: boolean }
  >;
  loops?: Record<string, Record<string, unknown>>;
  orchestrator?: {
    enabled: boolean;
    autoscale: boolean;
    open_tasks: number;
    agents: Record<string, OrchestratorAgent>;
  };
  search_index?: { tasks?: number; error?: string };
  queue_metrics?: {
    oldest_open?: { id: string; age_s?: number | null } | null;
    oldest_in_progress?: { id: string; age_s?: number | null } | null;
    avg_claim_latency_s?: number | null;
    last_terminal?: { id: string; status: string; at: string } | null;
  };
  llm_metrics?: LlmMetrics;
};

let pendingHealth: Promise<Health> | undefined;
export const getHealth = () => pendingHealth ??= api<Health>("/api/health")
  .finally(() => { pendingHealth = undefined; });

export type LlmMetrics = {
  recent?: Record<string, unknown>[];
  by_provider?: Record<string, { ok: number; fail: number; avg_ms: number }>;
  circuit_breakers?: Record<string, { open?: boolean; failures?: number }>;
};

export const getLlmMetrics = () => api<LlmMetrics>("/api/llm/metrics");

/** Метрики HTTP-запросов сервера (T3469): агрегат по маршрутам с рестарта. */
export type ReqMetric = {
  route: string;
  count: number;
  errors: number;
  avg_ms: number;
  p50_ms: number;
  p95_ms: number;
  max_ms: number;
  total_s: number;
};

export type ReqMetricsView = {
  index?: string;
  pressure?: {load_per_cpu: number; available_mb: number | null; reasons: string[]; limited: boolean};
  slow?: {route:string; target_ms:number; p95_ms:number; count:number}[];
  since?: number;
  window_s?: number;
  routes?: ReqMetric[];
  long_poll?: ReqMetric[];
};

export const getReqMetrics = () => api<ReqMetricsView>("/api/reqmetrics");

/** Compute-кластер (фича 24, T1521): воркеры, очередь заданий, операции. */
export type ComputeWorker = {
  id: string;
  host: string;
  os_name: string;
  work_types: string[];
  caps: string[];
  max_jobs: number;
  active: number;
  last_seen: number;
  registered: number;
  online: boolean;
};

export type ComputeJob = {
  id: string;
  type: string;
  status: "queued" | "running" | "done" | "failed" | "cancelled";
  operation?: string;
  op_version?: string;
  workflow_ref?: string;
  progress?: { value?: number; message?: string; at?: number } | null;
  result?: unknown;
  error?: string | null;
  created: number;
  started?: number | null;
  finished?: number | null;
  worker?: string | null;
};

export type ComputeOperation = {
  version: string;
  description?: string;
  required: string[];
};

export type ComputeStatus = {
  workers: ComputeWorker[];
  jobs_by_status: Record<string, number>;
  jobs_total: number;
  limits: {
    jobs_per_worker: number;
    payload_max_bytes: number;
    artifact_max_bytes: number;
    worker_stale_s: number;
  };
  work_types: string[];
};

export const getComputeStatus = () => api<ComputeStatus>("/api/compute/status");
export const getComputeJobs = (limit = 20) =>
  api<{ jobs: ComputeJob[] }>(`/api/compute/jobs?limit=${limit}`);
export const getComputeOperations = () =>
  api<{ operations: Record<string, ComputeOperation> }>(
    "/api/compute/operations",
  );

/** Дашборд качества очереди (T427/P4-17) */
export type QualityDashboard = {
  window_days: number;
  done: number;
  reopened: number;
  reopen_rate: number | null;
  reopened_tasks?: number;
  reopen_denominator?: number;
  done_time_estimated?: number;
  first_try_done?: number;
  first_try_rate?: number | null;
  first_try_measured?: number;
  first_try_unknown?: number;
  retried_done?: number;
  avg_attempts?: number | null;
  attempts_measured?: number;
  attempts_unknown?: number;
  owner_interventions?: number;
  owner_notes?: number;
  owner_status_changes?: number;
  system_notes_excluded?: number;
  blocked: number;
  blocked_share: number;
  median_solve_s: number | null;
  solved_measured: number;
  /** Наблюдаемые доработки среди задач с завершёнными проверками. */
  false_completion_rate?: number | null;
  false_completed?: number;
  checked_done?: number;
  unchecked_done?: number;
  check_coverage?: number | null;
  data_quality?: {
    history_missing_tasks: number;
    history_capped_tasks: number;
    history_invalid_tasks: number;
    done_time_unknown: number;
    result_read_errors: number;
  };
  trend: { day: string; done: number }[];
};

export const getQualityDashboard = (windowDays = 14) =>
  api<QualityDashboard>(`/api/quality/dashboard?window_days=${windowDays}`);

export type OrchestratorAgent = {
  /** Вкл/выкл агента владельцем (T365): выключенный не берёт новые задачи */
  enabled?: boolean;
  active: number;
  alive_slots: number[];
  desired_slots: number[];
  caps: string[];
  load: number;
};

export type SystemStatus = {
  orchestrator: {
    enabled: boolean;
    autoscale: boolean;
    open_tasks: number;
    agents: Record<string, OrchestratorAgent>;
  };
  cache: { entries: number; hits: number; error?: string };
  learning: { events?: number; features?: number; last?: Record<string, unknown> };
  resources?: Record<string, Record<string, unknown>>;
  backups?: { file: string; size: number; mtime: string }[];
  audit?: Record<string, unknown>[];
};

export const getSystemStatus = () => api<SystemStatus>("/api/system/status");

/** Включить/выключить ИИ-агента очереди (T365): выключенный не берёт новые задачи */
export const setAgentEnabled = (name: string, enabled: boolean) =>
  api<Record<string, unknown>>(`/api/agents/${name}/enabled`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled }),
  });

export const sendTaskFeedback = (
  id: string,
  score: number,
  comment = "",
  actor = "owner",
) =>
  api<Task>(`/api/tasks/${id}/feedback`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ score, comment, actor }),
  });

// --- Настройки «Подключения» (server/settings.py, /api/settings) ---

export type ProviderSettings = {
  has_key: boolean;
  base_url: string;
  model: string;
};

export type LlmSavePayload = {
  provider: string;
  api_key?: string;
  base_url?: string;
  model?: string;
};

export type RoleView = {
  /** первый исполнитель роли (обратная совместимость со старым клиентом) */
  provider: string;
  model: string;
  /** множественный выбор: полный список пар {provider, model} */
  providers: RoleProvider[];
};

export type McpServerView = {
  name: string;
  transport: string;
  /** true — сервер включён (по умолчанию включены все) */
  enabled: boolean;
};

export type McpSettings = {
  configured: boolean;
  config_path: string | null;
  servers: McpServerView[];
  /** битый .mcp.json — конфиг не прочитан */
  error?: string;
};

export type Settings = {
  providers: Record<string, ProviderSettings>;
  roles: {
    exec: RoleView;
    adviser: RoleView;
  };
  exec: { enabled: boolean; max_timeout_s: number; max_bytes: number };
  bridge_tools: string[];
  integrations: { name: string; status: string }[];
  /** MCP-серверы с галочками вкл/выкл; отсутствует до рестарта (новый бэкенд) */
  mcp?: McpSettings;
  /** Каналы уведомлений и управления (T040); отсутствует до рестарта бэкенда */
  notify?: NotifySettings;
  /** Голосовые уведомления о ручных действиях (T415); отсутствует до рестарта */
  voice?: VoiceSettings;
};

export type VoiceSettings = {
  enabled: boolean;
  /** Имя системного голоса macOS (say -v), по умолчанию Milena (T684) */
  name: string;
  rate: number;
  /** Нейроголос edge-tts (T677): тот же, что читает чат; say — запасной */
  neural?: string;
};

export type NotifySettings = {
  telegram: { enabled: boolean; has_token: boolean; chat_id: string; proxy: string };
  email: {
    enabled: boolean;
    imap_host: string; imap_port: string; imap_user: string; has_pass: boolean;
    smtp_host: string; smtp_port: string; smtp_user: string; has_smtp_pass: boolean;
    allow_from: string; poll_s: number | string;
    task_result_recipients?: string;
    recipients?: string;
  };
};

export const getSettings = () => api<Settings>("/api/settings");

/** Голосовые уведомления (T415): {enabled?, name?, rate?, neural?}. */
export const setVoice = (payload: { enabled?: boolean; name?: string; rate?: number; neural?: string }) =>
  api<Settings>("/api/settings/voice", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const saveLlm = (payload: LlmSavePayload) =>
  api<Settings>("/api/settings/llm", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const saveRoles = (payload: {
  role: "exec" | "adviser";
  providers?: RoleProvider[];
  provider?: string;
  model?: string;
}) =>
  api<Settings>("/api/settings/roles", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const saveExec = (payload: {
  enabled?: boolean;
  max_timeout_s?: number;
  max_bytes?: number;
}) =>
  api<Settings>("/api/settings/exec", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const testLlm = (payload: { provider: string; model?: string }) =>
  api<{ ok: boolean; text?: string; error?: string }>("/api/settings/llm/test", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Галочка одного MCP-сервера ({name, enabled}) или всех сразу ({all, enabled}). */
export const saveMcp = (payload: { name?: string; all?: boolean; enabled: boolean }) =>
  api<Settings>("/api/settings/mcp", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Каналы уведомлений/управления (T040): telegram + email. */
export const saveNotify = (payload: {
  telegram?: { enabled?: boolean; bot_token?: string; chat_id?: string; proxy?: string };
  email?: Record<string, unknown>;
}) =>
  api<Settings>("/api/settings/notify", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const testNotify = (channel: "telegram" | "email") =>
  api<{ ok: boolean; error?: string }>("/api/settings/notify/test", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ channel }),
  });

// --- Мост инструментов: shell на машине владельца (вне песочницы) ---
export type BridgeExecResult = {
  exit_code?: number;
  stdout?: string;
  stderr?: string;
  ok?: boolean;
  error?: string;
  timed_out?: boolean;
};

/** Выполнить shell-команду через /api/bridge/exec (cwd — корень assistant). */
/** LLM-помощник в конструкторе workflow (T415): черновик графа по текстовому
 *  описанию процесса. Использует роль "exec" на сервере. */
export const bridgeLlm = (opts: {
  system?: string;
  messages: { role: string; content: string }[];
  temperature?: number;
}) =>
  api<{ text: string; calls?: { name: string; arguments: string }[] }>(
    "/api/bridge/llm",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(opts),
    },
  );

export const bridgeExec = (cmd: string, timeout_s = 120) =>
  api<BridgeExecResult>("/api/bridge/exec", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ cmd, timeout_s }),
  });

// --- Email-аккаунты (T226, server/email.py, /api/email) ---
export interface EmailAccount {
  id: string;
  label: string;
  provider: "mailru" | "gmail" | "custom" | "exchange" | "microsoft365";
  login: string;
  imap_host: string;
  imap_port: number;
  smtp_host: string;
  smtp_port: number;
  ews_url?: string;
  collect: boolean;
  send: boolean;
}
export interface EmailMsg {
  uid: string;
  from_name: string;
  from_addr: string;
  subject: string;
  date: string;
  seen: boolean;
}
export const getEmailAccounts = () =>
  api<{ accounts: EmailAccount[] }>("/api/email/accounts");
export const addEmailAccount = (p: {
  label: string; provider: string; login: string; password: string;
  imap_host?: string; imap_port?: number; smtp_host?: string; smtp_port?: number;
  ews_url?: string; replace_id?: string; collect?: boolean; send?: boolean;
}) =>
  api<{ ok: boolean; account: EmailAccount }>("/api/email/accounts", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
export const startMicrosoftMailLogin = (p: {
  label: string; login: string; tenant: string; client_id: string; replace_id?: string;
}) =>
  api<{ login_id: string; user_code: string; retry_after: number }>("/api/email/accounts/microsoft365/device", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
export const finishMicrosoftMailLogin = (loginId: string) =>
  api<{ pending: true; retry_after: number } | { pending: false; account: EmailAccount }>(
    "/api/email/accounts/microsoft365/device/complete", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ login_id: loginId }),
    });
export const cancelMicrosoftMailLogin = (loginId: string) =>
  api<{ ok: boolean }>(`/api/email/accounts/microsoft365/device/${encodeURIComponent(loginId)}`, {
    method: "DELETE",
  });
export const patchEmailAccount = (id: string, p: Record<string, unknown>) =>
  api<{ ok: boolean; account: EmailAccount }>(`/api/email/accounts/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });
export const deleteEmailAccount = (id: string) =>
  api<{ ok: boolean }>(`/api/email/accounts/${id}`, { method: "DELETE" });
export const checkEmailAccount = (id: string) =>
  api<{ ok: boolean; imap: boolean; smtp: boolean; errors: string[] }>(
    `/api/email/accounts/${id}/check`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });
export const fetchEmailMessages = (id: string, limit = 10) =>
  api<{ messages: EmailMsg[] }>(`/api/email/accounts/${id}/messages?limit=${limit}`);
export const sendEmail = (id: string, p: { to: string; subject: string; body: string }) =>
  api<{ ok: boolean; to: string }>(`/api/email/accounts/${id}/send`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
  });

export const listSpeechVoices = () => api<{ local: string[] }>("/api/voice/voices");

// Плеер получает готовый звук. Текст не попадает в команды и каталог вложений.
export async function synthesizeSpeech(text: string, voice: string, signal?: AbortSignal): Promise<Blob> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  try {
    const token = localStorage.getItem("assistant.bridgeToken");
    if (token) headers["x-assistant-token"] = token;
  } catch { /* локальная вкладка без постоянного хранилища */ }
  const response = await fetch("/api/voice/speech", {
    method: "POST", headers, signal, body: JSON.stringify({ text, voice }),
  });
  if (!response.ok) {
    const info = await response.json().catch(() => null);
    throw new Error(typeof info?.detail === "string" ? info.detail : "Не удалось получить аудио");
  }
  if (response.headers.get("X-Speech-Voice") !== voice) throw new Error("Сервер вернул другой голос");
  const audio = await response.blob();
  if (!audio.size || !audio.type.startsWith("audio/")) throw new Error("Пустая аудиозапись");
  return audio;
}

// --- Workflow / этапы / качество / профили / знания (Фазы 2-6, T384) ---

/** Обзор графа этапов родителя (DAG-монитор в UI). */
export const listStages = (id: string) =>
  api<{ task_id: string; stages: StageInfo[]; paused?: boolean }>(`/api/tasks/${id}/stages`);

/** Пауза/возобновление многоагентного процесса (§25): на паузе этапы не выдаются. */
export const pauseWorkflow = (id: string, paused: boolean) =>
  api<{ task_id: string; paused: boolean }>(`/api/tasks/${id}/workflow/pause`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ paused }),
  });

/** Отмена многоагентного процесса (§25): незавершённые этапы -> dropped. */
export const cancelWorkflow = (id: string) =>
  api<{ ok: boolean }>(`/api/tasks/${id}/workflow/cancel`, { method: "POST" });

/** Решение владельца по approval-этапу: approve | reject. */
export const decideStage = (id: string, stage: string, decision: "approve" | "reject", comment = "") =>
  api<Task>(`/api/tasks/${id}/stages/${encodeURIComponent(stage)}/decision`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ decision, comment }),
  });

/** Сводка проверок качества задачи/этапа. */
export const getQuality = (id: string) =>
  api<QualityOverview>(`/api/tasks/${id}/quality`);

/** Добавить проверку качества: {type: script|human|agent, title, script?, max_rework?}. */
export const addQualityCheck = (id: string, payload: Record<string, unknown>) =>
  api<{ checks: unknown[] }>(`/api/tasks/${id}/quality`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Записать результат проверки (human/agent; script исполняет сервер). */
export const setQualityResult = (
  id: string,
  checkId: string,
  payload: { status: string; result?: string; evidence?: { kind: string; ref: string }[] },
) =>
  api<Task>(`/api/tasks/${id}/quality/${encodeURIComponent(checkId)}/result`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** workflow.json скила; 404 → null (скил без workflow). */
export const getSkillWorkflow = async (name: string) => {
  try {
    return await api<{ workflow: Record<string, unknown>; errors: string[] }>(
      `/api/skills/${encodeURIComponent(name)}/workflow`);
  } catch (error) {
    if ((error as {status?:number}).status !== 404) throw error;
    return null; // 404 — workflow не задан, запускается одиночной задачей
  }
};

/** Сохранить workflow.json скила (сервер валидирует; 400 при ошибках). */
export const saveSkillWorkflow = (name: string, workflow: Record<string, unknown>) =>
  api<{ ok: boolean; removed?: boolean; workflow: Record<string, unknown> }>(
    `/api/skills/${encodeURIComponent(name)}/workflow`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ workflow }),
    });

export type AgentProfilesView = {
  profiles: Record<string, AgentProfile>;
  known_caps: string[];
  adapters: string[];
};

export const listAgentProfiles = () =>
  api<AgentProfilesView>("/api/agent-profiles");

export const saveAgentProfile = (name: string, profile: AgentProfile) =>
  api<{ ok: boolean; name: string; profile: AgentProfile }>(
    `/api/agent-profiles/${encodeURIComponent(name)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(profile),
    });

/** Удалить оверрайд: профиль возвращается к встроенному дефолту. */
export const resetAgentProfile = (name: string) =>
  api<{ ok: boolean }>(`/api/agent-profiles/${encodeURIComponent(name)}`, {
    method: "DELETE",
  });

/** Живой статус агентов (§23.2 вкладка «Агенты» карточки скила). */
export type OrchestratorAgentsView = {
  enabled?: boolean;
  agents: Record<
    string,
    { enabled?: boolean; caps?: string[]; active?: number; load?: number }
  >;
};
export const getOrchestratorAgents = () =>
  api<OrchestratorAgentsView>("/api/agents");

/** Инструменты автономного движка (§23.2 вкладка «Инструменты»). */
export type BridgeTool = {
  name: string;
  description?: string;
  parameters?: Record<string, unknown>;
  required?: string[];
};
export const listBridgeTools = () =>
  api<{ tools: BridgeTool[] }>("/api/bridge/tools");

/** Честные возможности адаптеров-исполнителей (Harness Gateway). */
export type HarnessAdapter = {
  name: string;
  role?: string;
  supports?: Record<string, boolean>;
  [key: string]: unknown;
};
export const listHarness = () =>
  api<{ adapters: HarnessAdapter[] }>("/api/harness");

export type KnowledgeEntry = {
  id: string;
  scope: string;
  kind: string;
  status: string;
  title?: string;
  body?: string;
  service?: string;
  code_ref?: string;
  revisit_if?: string;
  decided_by?: string;
  confidence?: string;
  updated?: string;
  version?: number;
  legacy?: boolean;
  [key: string]: unknown;
};

export type KnowledgeEntriesView = {
  entries: KnowledgeEntry[];
  scopes: string[];
  kinds: string[];
  statuses: string[];
  enabled: boolean;
};

export const listKnowledgeEntries = (f: { scope?: string; kind?: string; status?: string; service?: string; legacy?: boolean } = {}) => {
  const qs = new URLSearchParams();
  if (f.scope) qs.set("scope", f.scope);
  if (f.kind) qs.set("kind", f.kind);
  if (f.status) qs.set("status", f.status);
  if (f.service) qs.set("service", f.service);
  if (f.legacy === false) qs.set("legacy", "0");
  const s = qs.toString();
  return api<KnowledgeEntriesView>("/api/knowledge/entries" + (s ? `?${s}` : ""));
};

export const createKnowledgeEntry = (payload: Record<string, unknown>) =>
  api<{ ok: boolean; entry: KnowledgeEntry }>("/api/knowledge/entries", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Решение владельца по записи: validate|reject|supersede|stale|archive. */
export const decideKnowledgeEntry = (kid: string, decision: string, comment = "") =>
  api<{ ok: boolean; entry: KnowledgeEntry }>(
    `/api/knowledge/entries/item/decision?kid=${encodeURIComponent(kid)}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ decision, comment }),
    });

/** Память отклонённых рекомендаций (гибридный поиск). */
export const searchRejectedKnowledge = (f: { service?: string; code_ref?: string; q?: string } = {}) => {
  const qs = new URLSearchParams();
  if (f.service) qs.set("service", f.service);
  if (f.code_ref) qs.set("code_ref", f.code_ref);
  if (f.q) qs.set("q", f.q);
  const s = qs.toString();
  return api<{ entries: KnowledgeEntry[] }>(
    "/api/knowledge/entries/rejected" + (s ? `?${s}` : ""));
};

/** Свежесть знаний (промпт 19/30, T1497): записи, требующие проверки. */
export type StaleKnowledgeItem = {
  id: string;
  title?: string;
  scope?: string;
  kind?: string;
  status?: string;
  effective_status?: string;
  reasons: string[];
  source_state?: string;
  provenance_ref?: string;
  last_checked_at?: string;
  observed_at?: string;
  superseded_by?: string;
  revisit_if?: string;
};

export type StaleKnowledgeView = {
  schema_version: number;
  entries: StaleKnowledgeItem[];
  metrics: {
    scanned: number;
    stale: number;
    stale_share: number;
    checked_total: number;
    time_to_revalidate_s?: number | null;
  };
};

export const getStaleKnowledge = () =>
  api<StaleKnowledgeView>("/api/knowledge/stale");

/** «Проверить актуальность»: сверить исходник с записанным хэшем. */
export const revalidateKnowledgeEntry = (kid: string) =>
  api<{ ok: boolean; source_state: string; recommendation: string; status: string }>(
    `/api/knowledge/entries/item/revalidate?kid=${encodeURIComponent(kid)}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ by: "owner" }),
    });

/** Реестр решений (промпт 20/30, T1496): DecisionRecord поверх Knowledge Engine. */
export type DecisionRecord = {
  id: string;
  scope: string;
  decision_type: string;
  status: string;
  title?: string;
  topic?: string;
  problem?: string;
  body?: string;
  service?: string;
  alternatives?: string[];
  rejected_options?: string[];
  choice?: string;
  reason?: string;
  revisit_if?: string;
  related_tasks?: string[];
  decided_by?: string;
  decided_at?: string;
  decision_summary?: string;
  already_decided?: boolean;
  match_reason?: string[];
  updated?: string;
  version?: number;
  [key: string]: unknown;
};

export type DecisionHistory = {
  entry: DecisionRecord;
  history: { at: string; action: string; by: string; comment?: string }[];
  revisions: DecisionRecord[];
};

export const searchDecisions = (f: { scope?: string; q?: string; type?: string; status?: string; service?: string; limit?: number } = {}) => {
  const qs = new URLSearchParams();
  if (f.scope) qs.set("scope", f.scope);
  if (f.q) qs.set("q", f.q);
  if (f.type) qs.set("type", f.type);
  if (f.status) qs.set("status", f.status);
  if (f.service) qs.set("service", f.service);
  if (f.limit) qs.set("limit", String(f.limit));
  const s = qs.toString();
  return api<{ entries: DecisionRecord[]; types: string[] }>("/api/decisions" + (s ? `?${s}` : ""));
};

export const createDecision = (payload: Record<string, unknown>) =>
  api<{ ok: boolean; entry: DecisionRecord }>("/api/decisions", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

/** Предложение пересмотра: новая proposed-запись, старое решение не меняется. */
export const proposeDecisionRevisit = (id: string, payload: { conditions: string; reason?: string }) =>
  api<{ ok: boolean; entry: DecisionRecord }>(
    `/api/decisions/${encodeURIComponent(id)}/propose-revisit`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });

export const getDecisionHistory = (id: string) =>
  api<DecisionHistory>(`/api/decisions/${encodeURIComponent(id)}/history`);

/** Табло «Мой клон» (вкладка «Дела», уточнение владельца 18.11): состояние
 *  дел на рабочих источниках — что кому отвечено, какие задачи в работе.
 *  Данные пишет clone_status.py навыка при прогоне; сервер только читает. */
export type CloneChatRow = {
  channel: string;
  thread_id: string;
  thread_url?: string;
  last_at?: string;
  last_by_owner: boolean;
  state: string;
  last_text?: string;
  posts?: number;
  owner_posts?: number;
  context_error?: string | null;
};

export type CloneTaskRow = {
  key: string;
  url?: string;
  summary?: string;
  status: string;
  due?: string | null;
  action?: string;
  source?: string;
};

export type CloneStatusBoard = {
  task_id?: string;
  generated_at?: string;
  summary?: {
    chats_total?: number;
    chats_waits_owner?: number;
    chats_answered?: number;
    chatzone_status?: string;
    tasks_open?: number;
    tasks_sampled?: number;
    tasks_by_status?: Record<string, number>;
    jit_live?: boolean;
    jit_error?: string | null;
  };
  chats?: CloneChatRow[];
  tasks?: CloneTaskRow[];
  activity?: Array<Record<string, unknown>>;
};

export const getCloneStatus = () =>
  api<{ ok: boolean; board?: CloneStatusBoard; reason?: string }>("/api/clone/status");

export const chiefKinds = [
  "Task", "Project", "Commitment", "WaitingFor", "Event", "Idea",
  "Decision", "FollowUp", "Routine", "Reference",
] as const;
export type ChiefKind = (typeof chiefKinds)[number];
export type ChiefArea = "work" | "personal";
export type ChiefAction = "none" | "internal_task" | "email_send";
export type ChiefPriority = "low" | "normal" | "high" | "urgent";
export type ChiefDraft = { account: string; to: string; subject: string; body: string };
export type ChiefSource = { source: string; event_id: string; url: string };
export type ChiefCapture = {
  title: string; type: ChiefKind; area: ChiefArea; event_id: string;
  description: string; due_at: string | null; next_action: string; priority: ChiefPriority;
  task_id: string | null; project_id: string | null; source_url: string; assignee: string;
  action: ChiefAction; draft: ChiefDraft | Record<string, never>; confirmed: boolean;
  skill: string | null; profile: string | null; question?: string; contacts?: string[];
  plan?: string; answer?: string;
};
export type ChiefReview = { verdict: "ok" | "fail"; note?: string; at?: string; by?: string };
export type ChiefRework = { at: string; reason: string };
export type ChiefEntry = Omit<ChiefCapture, "confirmed"> & {
  id: string; status: string; revision: number; source: string; sources: ChiefSource[];
  dispatch?: string; task_status?: string; task_title?: string;
  plan?: string; answer?: string; review?: ChiefReview | null; rework?: ChiefRework | null;
};
export type ChiefPolicy = { paused: boolean; revision: number; levels: Record<string, number> };
export type ChiefSchedule = {
  times: Record<string, string>; zone: string; telegram: boolean; pilot_minutes: number;
};
export type ChiefHistory = {
  at: string; event: string; actor: string; fields?: string[]; outcome?: string;
  reason?: string; observed?: string; counts?: Record<string, number>; title?: string;
  evidence?: string; entry_title?: string; proposal?: string; corrected?: string;
  highlights?: { id: string; title: string; status: string; due_at: string | null; next_action: string }[];
};
export type ChiefRule = {
  id: string; version: number; title: string; body: string; source: string;
  applies_to: string[]; status: string;
};
export type ChiefBoard = {
  entries: ChiefEntry[]; policy: ChiefPolicy; schedule: Partial<ChiefSchedule>;
  sources: Record<string, string>; now: string;
  sync: Record<string, { status: string; checked_at: string; last_success: string | null }>;
};
export type ChiefDayPlan = {
  day: string; area: ChiefArea; revision: number;
  state: "draft" | "running" | "paused" | "done";
  steps: { text: string; task_id: string | null; status: string }[];
};
export type ChiefDayPlanAction = "start" | "pause" | "resume";

const chiefApi = "/api/chief-of-staff";
function chiefWrite<T>(path: string, method: string, data: unknown) {
  return api<T>(chiefApi + path, {
    method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data),
  });
}
export const getChiefBoard = (area: ChiefArea) => api<ChiefBoard>(`${chiefApi}?area=${area}`);
const dayPlanPath = (area: ChiefArea, day: string) => `/day-plans/${day}?area=${area}`;
export const getChiefDayPlan = (area: ChiefArea, day: string) =>
  api<ChiefDayPlan>(chiefApi + dayPlanPath(area, day));
export const saveChiefDayPlan = (area: ChiefArea, day: string, revision: number, text: string) =>
  chiefWrite<ChiefDayPlan>(dayPlanPath(area, day), "PUT", { revision, text });
export const controlChiefDayPlan = (area: ChiefArea, day: string, revision: number, action: ChiefDayPlanAction) =>
  chiefWrite<ChiefDayPlan>(dayPlanPath(area, day), "POST", { revision, action });
export type ChiefUnlinkedTask = {
  id: string; title: string; status: string; source_status?: string; question?: string;
};
export const getChiefUnlinkedTasks = (area: ChiefArea) =>
  api<ChiefUnlinkedTask[]>(`${chiefApi}/unlinked-tasks?area=${area}`);
export const getChiefDetails = (id: string) =>
  api<{ entry: ChiefEntry; history: ChiefHistory[] }>(`${chiefApi}/entries/${id}`);
export const getChiefHistory = (area: ChiefArea) => api<ChiefHistory[]>(`${chiefApi}/history?area=${area}`);
export const addChiefEntry = (data: ChiefCapture) =>
  chiefWrite<{ entry: ChiefEntry }>("/events", "POST", data);
export const editChiefEntry = (id: string, revision: number, fields: Partial<ChiefCapture> & { status?: string }) =>
  chiefWrite<ChiefEntry>(`/entries/${id}`, "PATCH", { revision, fields });
export const decideChiefEntry = (id: string, revision: number, decision: string) =>
  chiefWrite<ChiefEntry>(`/entries/${id}/decision`, "POST", { revision, decision });
export const verifyChiefEmail = (id: string, revision: number, accepted: boolean, evidence: string) =>
  chiefWrite<ChiefEntry>(`/entries/${id}/email-evidence`, "POST", { revision, accepted, evidence });
export const reworkChiefEntry = (id: string, revision: number, reason: string) =>
  chiefWrite<ChiefEntry>(`/entries/${id}/rework`, "POST", { revision, reason });
export const getChiefAttention = () =>
  api<{ work: number; personal: number }>(`${chiefApi}/attention`);
export const recordChiefFeedback = (id: string, revision: number, outcome: string, reason: string,
  corrected: string, repeatable: boolean) =>
  chiefWrite<ChiefEntry>(`/entries/${id}/feedback`, "POST", { revision, outcome, reason, corrected, repeatable });
export const updateChiefPolicy = (data: ChiefPolicy) =>
  chiefWrite<ChiefPolicy>("/policy", "PUT", data);
export const updateChiefSchedule = (data: ChiefSchedule) =>
  chiefWrite<ChiefSchedule>("/schedule", "PUT", data);
export const getChiefRules = (area: ChiefArea) =>
  api<{ history: ChiefRule[]; conflicts: string[] }>(`${chiefApi}/rules?area=${area}`);
export const writeChiefRule = (data: {
  id?: string; version?: number; title: string; body: string; source: string;
  area: ChiefArea; category: string; retire?: boolean;
}) => chiefWrite<ChiefRule>("/rules", "POST", data);


// --- Умные дайджесты (промпт 12/30, T1508) -----------------------------------

export type DigestItem = { text: string; ref?: string };
export type DigestRun = {
  digest_id: string;
  scope?: string;
  window?: { start?: string; end?: string };
  sections?: {
    main?: DigestItem[];
    done?: DigestItem[];
    attention?: DigestItem[];
    next?: DigestItem[];
  };
  counts?: Record<string, number>;
  confidence?: "full" | "partial" | string;
  warnings?: string[];
  empty?: boolean;
  delivery_status?: string;
  delivered_at?: string | null;
  created_at?: string;
};
export type DigestSettings = {
  frequency: string;
  timezone: string;
  send_hour: number;
  quiet_start: number;
  quiet_end: number;
  max_items: number;
  send_enabled: boolean;
  test_chat_id: string;
};
export const getDigestPreview = (hours = 24) =>
  api<DigestRun>(`/api/digests/preview?hours=${hours}`);
export const getDigestSettings = () =>
  api<{ settings: DigestSettings; enabled: boolean }>("/api/digests/settings");
export const patchDigestSettings = (patch: Partial<DigestSettings>) =>
  api<{ settings: DigestSettings }>("/api/digests/settings", {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
export const getDigestHistory = (limit = 20) =>
  api<{ runs: DigestRun[] }>(`/api/digests/history?limit=${limit}`);
export const testDigestSend = (hours = 24) =>
  api<{ ok: boolean; digest: DigestRun }>("/api/digests/test-send", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ hours }),
  });


/** Ревизор ненужной работы (промпт 29/30, T1515): WasteFinding —
 * кандидаты оптимизации; решение всегда за владельцем (assistant-013). */
export type WasteFinding = {
  schema_version: string; id: string; kind: string;
  object_refs: string[]; similar_refs: string[]; evidence: string[];
  usage: Record<string, unknown>; last_execution?: string;
  dependencies: string[]; risk: "low" | "medium" | "high";
  proposed_action: "keep" | "merge" | "archive" | "disable" | "review";
  status: "proposed" | "dismissed" | "approved" | "stale";
  reason: string; expected_gain_basis: string;
  revisit_if?: string | null; created_at: string; updated_at: string;
  actor?: string;
};
export type OptimizationAnalyzeSummary = {
  schema_version: string; at: string; actor: string;
  created: number; updated: number; suppressed: number;
  by_kind: Record<string, number>; total: number;
};
export type OptimizationPreview = {
  schema_version: string; finding_id: string; proposed_action: string;
  affected: Array<{ ref: string; kind: string }>;
  rollback: Array<{ ref: string; step: string }>;
  warnings: string[]; executable: boolean; note: string;
};
export const getOptimizationFindings = (kind = "", status = "") => {
  const q = new URLSearchParams({ live: "true" });
  if (kind) q.set("kind", kind);
  if (status) q.set("status", status);
  const qs = q.toString();
  return api<WasteFinding[]>(`/api/optimization/findings${qs ? "?" + qs : ""}`);
};
export const analyzeOptimization = () =>
  api<OptimizationAnalyzeSummary>("/api/optimization/analyze", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const decideOptimizationFinding = (
  id: string, decision: string, reason = "", revisitIf = "",
) =>
  api<WasteFinding>(
    `/api/optimization/findings/${encodeURIComponent(id)}/decision`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        decision, reason, revisit_if: revisitIf || undefined,
      }),
    },
  );
export const previewOptimizationFinding = (id: string) =>
  api<OptimizationPreview>(
    `/api/optimization/findings/${encodeURIComponent(id)}/preview`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    },
  );

export const getOptimizationDecisions = (id: string) =>
  api<Array<{
    finding_id: string; actor: string; reason: string;
    approved_action: string; at: string; decision: string;
  }>>(`/api/optimization/findings/${encodeURIComponent(id)}/decisions`);

// --- Протоколы встреч (промпт 10/30, T1511) -----------------------------------

export type MeetingFinding = {
  finding_id: string;
  kind: "agenda" | "decision" | "action" | "open_question";
  text: string;
  speaker?: string | null;
  timestamp?: string | null;
  source_span?: { line_start: number; line_end: number; excerpt: string } | null;
  owner?: string | null;
  due_at?: string | null;
  verification: "pending" | "confirmed" | "edited" | "rejected";
  edited_text?: string | null;
  action_task_id?: string | null;
};

export type MeetingMinutes = {
  version: number;
  status: "draft" | "approved";
  approved_by?: string | null;
  approved_at?: string | null;
  findings: MeetingFinding[];
};

export type MeetingSummary = {
  meeting_id: string;
  title: string;
  occurred_at?: string | null;
  timezone: string;
  status: "draft" | "approved";
  participants: string[];
  minutes_version: number;
  minutes_status: string;
  findings_total: number;
  created_at: string;
  updated_at: string;
};

export type MeetingRecord = MeetingSummary & {
  transcript: string;
  source_ref?: string | null;
  minutes: MeetingMinutes;
  revisions?: MeetingMinutes[];
};

export const listMeetings = () =>
  api<{ meetings: MeetingSummary[] }>("/api/meetings");
export const getMeeting = (id: string) =>
  api<MeetingRecord>(`/api/meetings/${encodeURIComponent(id)}`);
export const importMeeting = (payload: {
  transcript_text: string; title?: string; occurred_at?: string;
  participants?: string[]; source_ref?: string;
}) =>
  api<{ meeting_id: string; created: boolean; meeting: MeetingSummary }>(
    "/api/meetings/import",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );
export const updateMeetingMinutes = (
  id: string,
  findings: Array<Partial<MeetingFinding> & { finding_id: string }>,
) =>
  api<{ meeting_id: string; minutes: MeetingMinutes; status: MeetingRecord["status"] }>(
    `/api/meetings/${encodeURIComponent(id)}/minutes`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ findings }),
    },
  );
export const approveMeetingMinutes = (id: string, approvedBy = "owner") =>
  api<{ meeting_id: string; changed: boolean; minutes: MeetingMinutes }>(
    `/api/meetings/${encodeURIComponent(id)}/minutes/approve`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ approved_by: approvedBy }),
    },
  );
export const createMeetingActions = (id: string) =>
  api<{ meeting_id: string; created_count: number; created: Array<{ task_id: string }> }>(
    `/api/meetings/${encodeURIComponent(id)}/create-actions`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    },
  );
export const meetingMinutesMdUrl = (id: string) =>
  `/api/meetings/${encodeURIComponent(id)}/minutes.md`;

// --- Автопланировщик дня (промпт 14/30, T1510) -------------------------------

export type DayPlanBlock = {
  block_id: string;
  start: string;
  end: string;
  kind: "meeting" | "focus" | "break";
  label?: string;
};

export type DayPlanItem = {
  item_id: string;
  title: string;
  linked_task_id: string | null;
  kind: string;
  owner: "agent" | "owner";
  earliest: string | null;
  latest: string | null;
  est_lo: number;
  est_hi: number;
  est_basis: string;
  priority: number;
  deadline_kind: "hard" | "desirable" | "none";
  blocking: boolean;
  status: "planned" | "accepted" | "done" | "skipped" | "moved";
  slot: { start: string; end: string } | null;
  note?: string;
};

export type DayPlan = {
  schema_version: string;
  day: string;
  timezone: string;
  revision: number;
  status: "draft" | "accepted" | "done";
  availability: DayPlanBlock[];
  top_outcomes: Array<{ title: string; item_id: string; reason: string }>;
  items: DayPlanItem[];
  buffer_min: number;
  load: {
    required_min: number; available_min: number; accepted_min: number;
    buffer_min: number; overloaded: boolean;
  };
  conflicts: string[];
  assumptions: string[];
  history: Array<{ at: string; revision: number; action: string; actor: string; reason: string; changes: string[] }>;
  created_at: string;
  updated_at: string;
};

export const getDayPlan = (date: string) =>
  api<{ plan: DayPlan | null }>(
    `/api/day-plan?date=${encodeURIComponent(date)}`,
  );
export const generateDayPlan = (date: string, reason = "") =>
  api<{ plan: DayPlan }>("/api/day-plan/generate", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ date, reason, by: "owner" }),
  });
export const patchDayPlan = (
  date: string,
  revision: number,
  patch: { availability?: DayPlanBlock[]; item?: { item_id: string; action: "move" | "skip" | "complete" | "reopen"; start?: string; end?: string } },
) =>
  api<{ plan: DayPlan }>(`/api/day-plan/${encodeURIComponent(date)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision, by: "owner", ...patch }),
  });
export const acceptDayPlan = (date: string, revision: number) =>
  api<{ plan: DayPlan }>(`/api/day-plan/${encodeURIComponent(date)}/accept`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision, by: "owner" }),
  });
export const replanDayPlan = (date: string, revision: number, reason = "") =>
  api<{ plan: DayPlan }>(`/api/day-plan/${encodeURIComponent(date)}/replan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision, reason, by: "owner" }),
  });

// --- Обучение на действиях владельца (промпт 04/30, T1513) -------------------

export type LearningScope = { tags: string[]; project?: string };
export type LearningExample = {
  event_id: string;
  task_id: string;
  actor: string;
  original_ref: string;
  edited_ref: string;
  user_instruction: string;
  context_scope: LearningScope & { task_type?: string };
  created_at: string;
  rule_id: string | null;
};
export type LearningRule = {
  rule_id: string;
  text: string;
  condition: { task_type?: string; keywords?: string[] };
  scope: LearningScope;
  examples: string[];
  priority: number;
  status: "proposed" | "approved" | "rejected" | "disabled";
  version: number;
  approved_by: string | null;
  revisit_if: string | null;
  created_at: string;
  updated_at: string;
};
export type LearningStats = {
  enabled: boolean;
  schema_version: number;
  examples: number;
  rules: number;
  by_status: Record<string, number>;
  usage_total: number;
};
export type LearningUsageEntry = {
  rule_id: string;
  task_id: string;
  run_id: string;
  reason: string;
  applied_at: string;
};
export const getLearningProposals = () =>
  api<{ proposals: Array<{ rule: LearningRule; example: LearningExample }>; enabled: boolean }>(
    "/api/learning/proposals",
  );
export const getLearningRules = (status = "") =>
  api<{ rules: LearningRule[]; stats: LearningStats }>(
    `/api/learning/rules${status ? `?status=${encodeURIComponent(status)}` : ""}`,
  );
export const approveLearningRule = (id: string, patch: { text?: string; scope?: LearningScope }) =>
  api<{ rule: LearningRule }>(`/api/learning/rules/${encodeURIComponent(id)}/approve`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
export const rejectLearningRule = (id: string) =>
  api<{ rule: LearningRule }>(`/api/learning/rules/${encodeURIComponent(id)}/reject`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const disableLearningRule = (id: string) =>
  api<{ rule: LearningRule }>(`/api/learning/rules/${encodeURIComponent(id)}/disable`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const enableLearningRule = (id: string) =>
  api<{ rule: LearningRule }>(`/api/learning/rules/${encodeURIComponent(id)}/enable`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const getLearningRuleUsage = (id: string) =>
  api<{ rule: LearningRule; usage: LearningUsageEntry[]; total: number }>(
    `/api/learning/rules/${encodeURIComponent(id)}/usage`,
  );

/** Проактивный радар событий (промпт 03/30, T1502): сигналы, детекторы,
 *  здоровье источников. Внешних отправок радар не делает. */
export type RadarSignal = {
  schema_version: string;
  signal_id: string;
  source: string;
  source_event_id: string;
  event_type: string;
  category: string;
  subject_ref: string;
  severity: "informational" | "needs_investigation" | "urgent";
  observed_at: string;
  detected_at: string;
  evidence_refs: string[];
  confidence: number;
  permission_scope: string;
  dedupe_key: string;
  status: "open" | "snoozed" | "dismissed" | "resolved";
  task_id: string;
  snooze_until: string;
  count: number;
  route: string;
  decisions: Array<{
    decision_id: string;
    action: string;
    actor: string;
    reason: string;
    at: string;
    task_id?: string;
  }>;
};
export type RadarSignalsPage = {
  schema_version: string;
  total: number;
  items: RadarSignal[];
};
export type RadarDetector = {
  source: string;
  scope: string;
  threshold: number;
  cooldown_s: number;
  enabled: boolean;
};
export type RadarSourceHealth = {
  source: string;
  last_event_at: string;
  age_s: number | null;
  degraded: boolean;
};
export type RadarStatus = {
  schema_version: string;
  detectors: RadarDetector[];
  sources: RadarSourceHealth[];
  checked_at: string;
};
export const getRadarSignals = (
  filters: { status?: string; severity?: string; source?: string; limit?: number } = {},
) => {
  const p = new URLSearchParams();
  if (filters.status) p.set("status", filters.status);
  if (filters.severity) p.set("severity", filters.severity);
  if (filters.source) p.set("source", filters.source);
  p.set("limit", String(filters.limit ?? 100));
  return api<RadarSignalsPage>(`/api/radar/signals?${p.toString()}`);
};
export const postRadarDetect = () =>
  api<{ created: string[]; ran_at: string }>("/api/radar/detect", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
export const dismissRadarSignal = (id: string, reason = "") =>
  api<RadarSignal>(`/api/radar/signals/${encodeURIComponent(id)}/dismiss`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ reason }),
  });
export const snoozeRadarSignal = (id: string, minutes: number) =>
  api<RadarSignal>(`/api/radar/signals/${encodeURIComponent(id)}/snooze`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ minutes }),
  });
export const createTaskFromRadarSignal = (id: string, taskText = "") =>
  api<{ signal: RadarSignal; task: { id: string } }>(
    `/api/radar/signals/${encodeURIComponent(id)}/create-task`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ task_text: taskText }),
    },
  );
export const getRadarStatus = () => api<RadarStatus>("/api/radar/detectors/status");
export const updateRadarDetector = (patch: {
  source: string;
  scope: string;
  threshold?: number;
  enabled?: boolean;
}) =>
  api<{ detectors: RadarDetector[] }>("/api/radar/detectors", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });

/** Центр «Нужен ты» (промпт 09/30, T1505): единый агрегатор блокирующих
 *  решений владельца — уточнения задач (waits_owner), приостановленные
 *  (blocked), гейты качества, заявки на гранты policy. */
export type AttentionChoice = {
  id: string;
  title: string;
  requires_text?: boolean;
};
export type AttentionRanking = {
  score: number;
  base: number;
  blocking: number;
  risk: number;
  wait: number;
  waiting_hours: number;
  explanation: string;
};
export type AttentionItem = {
  schema_version: string;
  attention_id: string;
  origin_type: "task_clarify" | "task_blocked" | "quality_gate" | "policy_grant";
  origin_id: string;
  origin_revision: number;
  task_id: string;
  title: string;
  reason: string;
  urgency: string;
  blocking: string;
  risk: string;
  recommended_action: string;
  choices: AttentionChoice[];
  status: string;
  ranking: AttentionRanking;
};
export type AttentionCount = {
  pending: number;
  urgent: number;
  by_origin: Record<string, number>;
};
export type AttentionPage = {
  schema_version: string;
  filter: string;
  items: AttentionItem[];
  count: number;
  summary: AttentionCount;
  groups?: Array<{ task_id: string; count: number; items: AttentionItem[] }>;
};
export const getAttention = (
  filter: "pending" | "urgent" | "all" = "pending",
  groupBy = "",
) => {
  const p = new URLSearchParams({ filter });
  if (groupBy) p.set("group_by", groupBy);
  return api<AttentionPage>(`/api/attention?${p.toString()}`);
};
export const getAttentionCount = () => api<AttentionCount>("/api/attention/count");
export const attentionAct = (
  id: string,
  choice: string,
  note = "",
  expectedRevision?: number,
) =>
  api<{ decision: { attention_id: string; choice: string; at: string }; repeated: boolean }>(
    `/api/attention/${encodeURIComponent(id)}/act`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        choice,
        note,
        expected_revision: expectedRevision,
      }),
    },
  );
export const attentionSnooze = (id: string, untilS = 3600) =>
  api<{ attention_id: string; until: string }>(
    `/api/attention/${encodeURIComponent(id)}/snooze`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ until_s: untilS }),
    },
  );
export const getAttentionDigest = () =>
  api<{ text: string; count: number }>("/api/attention/digest");


/** Диспетчер обязательств (промпт 07/30, T1506): кто, что и до какого
 *  срока обещал; напоминание — только черновик, отправки нет. */
export interface CommitmentEvent {
  at: string;
  action: string;
  by: string;
  note?: string;
  was?: string;
  became?: string;
  reason?: string;
  score?: number;
  sender?: string;
  added_refs?: string[];
  fields?: string[];
  [key: string]: unknown;
}

export interface CommitmentSourceRef {
  kind: string;
  ref: string;
  at: string;
}

export interface Commitment {
  commitment_id: string;
  schema_version: number;
  subject: string;
  owner?: string;
  other_party: string;
  due_at?: string | null;
  time_zone?: string | null;
  scope: string;
  status: "proposed" | "waiting" | "reply_detected" | "resolved" | "cancelled";
  next_check?: string | null;
  snooze_until?: string | null;
  source_refs: CommitmentSourceRef[];
  related_task_ids?: string[];
  confidence: string;
  reviewed: boolean;
  reminder_draft?: { to: string; text: string; reason: string; created_at: string } | null;
  created: string;
  updated: string;
  version: number;
  history: CommitmentEvent[];
  body?: string;
}

export interface CommitmentSummary {
  total: number;
  waiting: number;
  overdue: number;
  proposed: number;
}

export interface CommitmentPage {
  schema_version: number;
  filter: string;
  items: Commitment[];
  count: number;
  summary: CommitmentSummary;
}

export const getCommitments = (filter: "all" | "proposed" | "waiting" | "overdue" = "all") =>
  api<CommitmentPage>(`/api/commitments?filter=${encodeURIComponent(filter)}`);

export const getCommitmentsWaiting = () => api<CommitmentPage>("/api/commitments/waiting");

export const getCommitmentsCount = () => api<CommitmentSummary>("/api/commitments/count");

export const getCommitment = (id: string) =>
  api<Commitment>(`/api/commitments/${encodeURIComponent(id)}`);

export const createCommitment = (payload: {
  subject: string;
  other_party: string;
  owner?: string;
  due_at?: string;
  time_zone?: string;
  scope?: string;
  source_refs: Array<{ kind?: string; ref: string; at?: string } | string>;
  related_task_ids?: string[];
  confidence?: string;
  body?: string;
}) =>
  api<{ commitment: Commitment; repeated: boolean; merged: boolean }>(
    "/api/commitments",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );

export const patchCommitment = (
  id: string,
  fields: Partial<Pick<Commitment, "subject" | "owner" | "other_party" | "due_at" | "time_zone" | "scope" | "next_check" | "related_task_ids" | "confidence">>,
  expectedRevision?: number,
) =>
  api<{ commitment: Commitment; repeated: boolean }>(
    `/api/commitments/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...fields, expected_revision: expectedRevision }),
    },
  );

export const commitAction = (
  id: string,
  action: "confirm" | "resolve" | "cancel" | "snooze" | "propose-reminder",
  payload: Record<string, unknown> = {},
) =>
  api<Record<string, unknown>>(
    `/api/commitments/${encodeURIComponent(id)}/${action}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );

export const matchCommitmentReply = (
  id: string,
  payload: { subject: string; sender: string; text: string; source_ref?: string },
) =>
  api<{ matched: boolean; score: number }>(
    `/api/commitments/${encodeURIComponent(id)}/match-reply`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );


/** Универсальный Inbox (промпт 08/30, T1507): очередь triage событий из
 *  почты, чатов, документов и задач. Элемент классифицируется
 *  автоматически (с обоснованием), решения — за владельцем. */
export interface InboxEvent {
  at: string;
  action: string;
  by: string;
  [key: string]: unknown;
}

export interface InboxItem {
  item_id: string;
  schema_version: number;
  source: string;
  external_id: string;
  content_version?: string;
  thread_ref?: string | null;
  item_type: string;
  sender?: string;
  received_at: string;
  title: string;
  preview: string;
  content_ref?: string | null;
  permissions?: string;
  scope: string;
  classification: "unclassified" | "task" | "idea" | "event" | "reference" | "ignore";
  confidence: string;
  rationale?: string;
  evidence?: string[];
  processing_status: "new" | "triaged" | "archived";
  linked_task_ids?: string[];
  created_task_id?: string | null;
  account?: string;
  channel?: string;
  channel_type?: "open" | "private" | "direct" | "group";
  channel_id?: string;
  author_name?: string;
  is_mention?: boolean;
  created: string;
  updated: string;
  version: number;
  history: InboxEvent[];
  body?: string;
  snoozed_until?: string | null;
}

export interface InboxSummary {
  total: number;
  new: number;
  triaged: number;
  archived: number;
  snoozed: number;
  unclassified: number;
}

export interface InboxPage {
  schema_version: number;
  filter: string;
  scope: string;
  items: InboxItem[];
  count: number;
  summary: InboxSummary;
}

export interface InboxSource {
  source: string;
  generation?: number;
  ok: boolean;
  error: string;
  at: string;
  watermark: string;
}

export interface InboxLinkSuggestion {
  task_id: string;
  task_title: string;
  score: number;
}

export const getInboxItems = (
  filter: "new" | "triaged" | "archived" | "snoozed" | "all" = "new",
  scope: "all" | "personal" | "work" = "all",
) =>
  api<InboxPage>(
    // Поиск и отложенные сообщения меняют состав диалога без повторной загрузки.
    `/api/inbox/items?filter=${encodeURIComponent(filter)}&scope=${encodeURIComponent(scope)}&group_direct=false`,
  );

export const getInboxCount = () => api<{ new: number; unclassified: number; total: number }>("/api/inbox/count");

export const getInboxSources = () => api<{ sources: InboxSource[] }>("/api/inbox/sources");

export const ingestInboxItem = (payload: {
  source: string;
  external_id: string;
  title?: string;
  text?: string;
  sender?: string;
  received_at?: string;
  thread_ref?: string;
  item_type?: string;
  content_ref?: string;
  scope?: string;
  content_version?: string;
}) =>
  api<{ item: InboxItem; repeated: boolean; created: boolean }>("/api/inbox/ingest", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const getInboxLinks = (id: string) =>
  api<{ suggestions: InboxLinkSuggestion[] }>(
    `/api/inbox/${encodeURIComponent(id)}/links`,
  );

export const inboxAction = (
  id: string,
  action: "classify" | "link" | "unlink" | "create-task" | "archive" | "undo",
  payload: Record<string, unknown> = {},
) =>
  api<Record<string, unknown>>(
    `/api/inbox/${encodeURIComponent(id)}/${action}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );

export const bulkInbox = (
  ids: string[],
  action: "archive" | "classify" | "email-seen",
  value = "",
) =>
  api<{ action: string; results: Array<{ item_id: string; ok: boolean; repeated?: boolean; mailbox_seen?: boolean; error?: string }>; ok_count: number }>(
    "/api/inbox/bulk",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ids, action, value }),
    },
  );

/** Пометить письмо прочитанным (EWS IsRead=true) прямо из карточки. */
export const inboxEmailSeen = (id: string) =>
  api<{ marked: boolean }>(`/api/inbox/${encodeURIComponent(id)}/email-seen`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });

/** Ответить в чатзон из карточки входящего (MCP send_post в тред/канал). */
export const inboxReply = (id: string, message: string) =>
  api<{ sent: boolean; channel: string }>(
    `/api/inbox/${encodeURIComponent(id)}/reply`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ message }),
    },
  );

/** Полный тред чатзона для карточки (уточнение владельца 03.12 19:33). */
export interface InboxThreadMessage {
  id: string;
  author: string;
  at: string;
  text: string;
}

export interface InboxThread {
  item_id: string;
  thread_id: string;
  channel: string;
  reply_count: number;
  root: InboxThreadMessage | null;
  replies: InboxThreadMessage[];
  next_cursor: string;
}

export const getInboxThread = (id: string, cursor = "") =>
  api<InboxThread>(
    `/api/inbox/${encodeURIComponent(id)}/thread`
      + (cursor ? `?cursor=${encodeURIComponent(cursor)}` : ""),
  );

/** Отложить элемент до срока (ISO) или снять отложение (until=""). */
export const inboxSnooze = (id: string, until: string) =>
  api<{ item: InboxItem; repeated: boolean }>(
    `/api/inbox/${encodeURIComponent(id)}/snooze`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ until }),
    },
  );

/** Настройки коллектора «Входящих» + правила (каналы чатзона, JIT-выборка). */
export interface InboxCollectorSettings {
  enabled: boolean;
  poll_s: number;
  lookback_h: number;
  max_per_pass: number;
  owner_handle: string;
  jit: boolean;
  jit_jql: string;
  jit_limit: number;
  calendar: boolean;
  calendar_days: number;
  chatzone: {
    enabled: boolean;
    channels: string[];
    mention_only_in: string[];
    direct_messages?: boolean;
    mentions?: boolean;
    poll_s: number;
  };
}

export interface InboxRule {
  id: string;
  enabled: boolean;
  source: string;
  field: string;
  op: string;
  value: string;
  action: string;
}

export const getInboxSettings = () =>
  api<{ settings: InboxCollectorSettings; rules: InboxRule[] }>("/api/inbox/settings");

export const saveInboxSettings = (payload: Partial<InboxCollectorSettings>) =>
  api<{ settings: InboxCollectorSettings }>("/api/inbox/settings", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const addInboxRule = (rule: Omit<InboxRule, "id">) =>
  api<{ rule: InboxRule }>("/api/inbox/rules", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(rule),
  });

export const deleteInboxRule = (id: string) =>
  api<{ deleted: string }>("/api/inbox/rules/delete", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id }),
  });


/** Контакты (Relationship Context, промпт 11/30, T1509): ContactRef,
 * факт и агрегат-карточка. Карточка показывает только факты с источниками. */
export interface Contact {
  id: string;
  scope: string;
  identifiers: string[];
  display_name: string;
  merged_into?: string | null;
  merge_history?: Array<Record<string, unknown>>;
  acl?: string[];
  version: number;
  updated: string;
}

export interface ContactFactEntry {
  fact_id: string;
  kind: string;
  text: string;
  source_ref: string;
  observed_at: string;
  status: string;
  availability?: "ok" | "stale" | "unavailable";
}

export interface ContactContextCard {
  contact: Contact;
  commitments: ContactTaskEntry[];
  topics: ContactTaskEntry[];
  questions: ContactTaskEntry[];
  facts: ContactFactEntry[];
  active_facts: ContactFactEntry[];
  schema_version: number;
  generated_at: string;
  actor: string;
}

export interface ContactTaskEntry {
  task_id: string;
  title: string;
  status: string;
  updated: string;
}

export const listContacts = (q = "", scope = "") =>
  api<{ entries: Contact[]; enabled: boolean }>(
    `/api/contacts?q=${encodeURIComponent(q)}&scope=${encodeURIComponent(scope)}`,
  );
export const getContactContext = (id: string) =>
  api<ContactContextCard>(`/api/contacts/${encodeURIComponent(id)}/context`);
export const createContact = (payload: {
  display_name: string;
  identifiers: string[];
  scope?: string;
  acl?: string[];
}) =>
  api<{ contact: Contact }>("/api/contacts", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const splitContact = (id: string, identifiers: string[]) =>
  api<{ contact: Contact }>(`/api/contacts/${encodeURIComponent(id)}/split`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ identifiers, confirm: true }),
  });


/** Внешние AI-команды (промпт 25/30, T1522): реестр внешних агентных
 *  служб и делегирование задач. MVP — mock-провайдер без сети, флаг
 *  по умолчанию выключен. */
export interface RemoteAgent {
  agent_id: string;
  schema_version: number;
  contract_version: number;
  name: string;
  provider: "mock" | "http";
  endpoint: string;
  description?: string;
  capabilities: string[];
  supported_contract_version: number;
  allowed_scopes: string[];
  trust_policy: { data_classification: string[] };
  auth_ref?: string;
  approved: boolean;
  enabled: boolean;
  health: { state: string; checked_at: string };
  created: string;
  updated: string;
  version: number;
  history: Array<{ at: string; action: string; by: string; [key: string]: unknown }>;
}

export interface DelegationArtifact {
  name: string;
  kind: string;
  content: string;
}

export interface Delegation {
  delegation_id: string;
  schema_version: number;
  contract_version: number;
  agent_id: string;
  idempotency_key?: string;
  task_ref?: string;
  objective: string;
  context_refs: Array<{ ref: string; classification: string }>;
  output_schema: { type: string; required: string[]; properties: Record<string, { type: string }> };
  time_budget_s?: number | null;
  allowed_tools: string[];
  trace_id: string;
  mock_scenario?: string;
  status: "pending" | "running" | "completed" | "failed" | "blocked" | "cancelled";
  actor: string;
  result?: {
    rejected: boolean;
    artifacts?: DelegationArtifact[];
    summary?: string;
    provider_identity?: { provider: string; agent_id: string; contract_version: number };
    schema_valid?: boolean;
    completed_at?: string;
    suggested_actions?: Array<Record<string, unknown>>;
    actions_executed: boolean;
    errors?: string[];
    raw?: unknown;
  } | null;
  error?: string | null;
  created: string;
  updated: string;
  version: number;
  history: Array<{ at: string; action: string; by: string; [key: string]: unknown }>;
}

export interface ExternalAgentsStatus {
  enabled: boolean;
  contract_version: number;
  providers: string[];
  executable_providers: string[];
  agents: number;
  delegations: number;
  active_delegations: number;
}

export const getExternalAgents = () =>
  api<{ items: RemoteAgent[]; status: ExternalAgentsStatus }>("/api/external-agents");

export const getExternalAgentsStatus = () =>
  api<ExternalAgentsStatus>("/api/external-agents/status");

export const createExternalAgent = (payload: {
  name: string;
  provider?: "mock" | "http";
  endpoint: string;
  description?: string;
  capabilities: string[];
  allowed_scopes: string[];
  trust_policy: { data_classification: string[] };
  auth_ref?: string;
}) =>
  api<RemoteAgent>("/api/external-agents", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const patchExternalAgent = (
  id: string,
  fields: Partial<Pick<RemoteAgent, "approved" | "enabled" | "description" | "capabilities">> & {
    allowed_scopes?: string[];
    trust_policy?: { data_classification: string[] };
  },
) =>
  api<RemoteAgent>(`/api/external-agents/${encodeURIComponent(id)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(fields),
  });

export const getDelegations = (filter: string = "all") =>
  api<{ items: Delegation[]; status: ExternalAgentsStatus }>(
    `/api/delegations?filter=${encodeURIComponent(filter)}`,
  );

export const getDelegation = (id: string) =>
  api<Delegation>(`/api/delegations/${encodeURIComponent(id)}`);

export const createDelegation = (payload: {
  agent_id: string;
  objective: string;
  context_refs: Array<{ ref: string; classification: string }>;
  output_schema?: { type: string; required: string[]; properties: Record<string, { type: string }> };
  idempotency_key?: string;
  task_ref?: string;
  time_budget_s?: number;
  allowed_tools?: string[];
  trace_id?: string;
  mock_scenario?: string;
}) =>
  api<{ delegation: Delegation; repeated: boolean }>("/api/delegations", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

export const delegationAction = (
  id: string,
  action: "cancel" | "execute",
  payload: Record<string, unknown> = {},
) =>
  api<{ delegation: Delegation }>(
    `/api/delegations/${encodeURIComponent(id)}/${action}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
  );

// Воспроизводитель ошибок (фича 27/30, T1517): BugCase → прогон теста в
// изолированном git-worktree до/после фикса → верификация исправления.
export type BugRunRow = {
  event?: string;
  case_id: string;
  phase: string; // repro | verify | regression
  run_id: string;
  ref?: string;
  status: string; // reproduced | passed | failed | inconclusive | error | timeout
  signature?: string;
  output_tail?: string;
  attempt?: number;
  actor: string;
  at?: string;
};
export type BugVerification = {
  event?: string;
  case_id: string;
  diff_ref: string;
  before_status: string;
  after_status: string;
  regression_status?: string | null;
  flaky: boolean;
  verified: boolean;
  actor: string;
  at?: string;
};
export type BugCase = {
  case_id: string;
  schema_version: number;
  task_id: string;
  title: string;
  observed_behavior: string;
  expected_behavior: string;
  repro_environment: string;
  affected_version?: string;
  code_refs?: string[];
  safety_constraints?: string[];
  regression_glob?: string;
  base_ref: string;
  actor: string;
  created_at: string;
  status: string;
  runs: BugRunRow[];
  verifications: BugVerification[];
};
export const listBugCases = () =>
  api<{ cases: BugCase[] }>("/api/bug-reproducer");
export const createBugCase = (payload: {
  task_id: string;
  title: string;
  observed_behavior: string;
  expected_behavior: string;
  test: string;
  regression_glob?: string;
  environment?: string;
}) =>
  api<BugCase>("/api/bugs", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
export const reproduceBug = (caseId: string, attempts?: number) =>
  api<BugRunRow>("/api/bugs/reproduce", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ case_id: caseId, attempts }),
  });
export const verifyBugFix = (caseId: string, fixDiff: string, force?: boolean) =>
  api<BugVerification>(`/api/bugs/${caseId}/verify-fix`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ fix_diff: fixDiff, force }),
  });

export type InboxTarget = { id: string; version: number };
export type InboxPreview = { matches: number; targets: InboxTarget[]; examples: {title: string; eligible: boolean}[] };
const ownerPost = <T,>(url: string, body: unknown) => api<T>(url, {
  method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
});
export const previewRule = (rule: Omit<InboxRule, "id"> | InboxTrigger, scope: string) =>
  ownerPost<InboxPreview>("/api/inbox/rules/preview", { rule, scope });
export const applyRule = (rule: InboxRule | InboxTrigger, scope: string, targets: InboxTarget[]) =>
  ownerPost<{applied: number; skipped: number; read_failed: number; reversible: InboxTarget[]}>("/api/inbox/rules/apply", {rule, scope, targets});
export const explainInbox = (id: string, scope: string) =>
  api<{rows: {id: string; value: string; reason: string}[]}>("/api/inbox/" + encodeURIComponent(id) + "/rules?scope=" + scope);

export const applyInboxRules = (id: string) =>
  ownerPost<{ applied: string[]; queued: string[]; skipped: { id: string; reason: string }[] }>(
    "/api/inbox/" + encodeURIComponent(id) + "/apply-rules", {});

export const savePreference = (text: string, tags: string[]) => ownerPost("/api/learning/rules", {text,tags});
export const removePreference = (id: string) => ownerPost("/api/learning/rules/" + encodeURIComponent(id) + "/delete", {});
export type DailyOverview = {
  promises: {mine:boolean; who:string; text:string; due?:string}[];
  waiting_count: number; registry_ok: boolean;
  waiting: {title:string; at:string; source:"inbox"|"duty"; id?:string}[];
  events: {title:string; at:string; host?:string; tasks:string[]; history:{title:string; at:string; findings:number}[]}[];
};
export const getDayOverview = () => api<DailyOverview>("/api/overview/day");
export const getDutyThreads = () => api<{threads: import("./components/ThreadRegistry").DutyThread[]; updated_at?:string}>("/api/duty/threads");

// Uses the same authentication and transport as the rest of the assistant.
export function loomApi<T>(path = "", body?: unknown) {
  return api<T>("/api/atomloom" + path, body === undefined ? undefined : {
    method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body),
  });
}

export type LoginStatus = "idle" | "waiting" | "verified" | "unverified" | "expired" | "failed" | "unavailable";
export const chatZoneLogin = (start: boolean) => {
  const path = "/api/inbox/chatzone/login";
  return start ? ownerPost<{status: LoginStatus}>(path, {}) : api<{status: LoginStatus}>(path);
};

export type TriggerCondition = Pick<InboxRule,"field"|"op"|"value">;
export type InboxTrigger = Pick<InboxRule,"source"|"action"|"enabled"> & {
  id?:string;rev:number;name:string;skill:string;groups:TriggerCondition[][];
  group_refs?:(number|null)[];configured?:boolean;
};
export type TriggerList = {schema:number;installed?:boolean;rules:InboxTrigger[];skills:{name:string;title:string;external:boolean;browser?:boolean;source?:string;consent?:string;
    operations?:{id:string;title:string}[]}[];
  observations?:Record<string,{since?:string|null;pending:number;last?:string}>;
  approval?:{source:string;checked_at?:string;engine:string;
    rules:Record<string,{binding:string;since?:string;pending:number;last?:string;
      outcome?:{status:string;reason?:string;task?:string}|null}>};
  recent:{rule:string;rule_rev?:number;updated?:string;item_id:string;status:string;task?:string;reason?:string}[]};
export type TriggerResult = {source:boolean;matched:boolean;checks:(boolean|null)[][]};
export const submitTrigger = <T,>(body:unknown) => ownerPost<T>("/api/inbox/triggers",body);

// The routing editor omits policy predicates. The read-only overview needs every condition.
export const getSkillTriggers = (name:string) => api<TriggerList>("/api/inbox/triggers?skill="+encodeURIComponent(name));

// Older processes can only provide a read-only view. Never send a compound predicate to them.
export async function getInboxTriggers():Promise<TriggerList>{
  try{return await api<TriggerList>("/api/inbox/triggers?view=routes");}
  catch(e){if(!/not found|404/i.test(String(e)))throw e;}
  type Legacy = Pick<InboxTrigger,"id"|"rev"|"skill"|"enabled"> & {team:string;direct:boolean;channels:string[];repositories:string[]};
  const [d,local]=await Promise.all([loomApi<{skills:string[];rules:Legacy[];recent:TriggerList["recent"]}>("/inbox"),getInboxSettings()]);
  const rules:InboxTrigger[]=d.rules.map(r=>{
    const common=[{field:"member_of",op:"equals",value:r.team}];
    if(r.repositories.length)common.push({field:"repository",op:"in",value:r.repositories.join(", ")},{field:"review",op:"equals",value:"true"});
    const groups=[];
    if(r.direct)groups.push([{field:"channel_type",op:"equals",value:"direct"},...common]);
    if(r.channels.length)groups.push([{field:"channel",op:"in",value:r.channels.join(", ")},...common]);
    return {id:r.id,rev:r.rev,name:r.skill==="oms-mr-approve"?"Апрув MR команды OMS":r.skill,
      enabled:r.enabled,source:"chatzone",action:"skill",skill:r.skill,groups};
  });
  const skills=[...new Set([...rules.map(r=>r.skill),...d.skills])].map(name=>({
    name,title:rules.find(r=>r.skill===name)?.name??name,external:name==="oms-mr-approve"}));
  for(const {id,enabled,source,action,field,op,value} of local.rules)
    rules.push({id,name:value,source,action,enabled,rev:1,skill:"",groups:[[{field,op,value}]]});
  return {schema:1,skills,rules,recent:d.recent};
}
