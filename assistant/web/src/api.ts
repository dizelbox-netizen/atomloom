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
const etagCache = new Map<string, { etag: string; data: unknown }>();
const ETAG_CACHE_MAX = 300;

export function tasksWebSocketUrl(): string {
  const url = new URL("/ws/tasks", window.location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url.toString();
}

async function api<T>(path: string, init?: RequestInit): Promise<T> {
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
  if (!res.ok) throw new Error((await res.text()) || res.statusText);
  if (!isGet) return res.json() as Promise<T>;
  const etag = res.headers.get("ETag");
  if (!etag) return res.json() as Promise<T>;
  const data = await res.json();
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

export const listTasks = (params?: { status?: string; tag?: string; q?: string }) => {
  const qs = new URLSearchParams();
  if (params?.status) qs.set("status", params.status);
  if (params?.tag) qs.set("tag", params.tag);
  if (params?.q) qs.set("q", params.q);
  // brief=1: лёгкие карточки без notes/history (T442) — список 24.5 МБ -> ~1 МБ
  qs.set("brief", "1");
  return api<Task[]>("/api/tasks?" + qs.toString());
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

export const listSkills = () => api<SkillDoc[]>("/api/skills");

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
  path: string;
  title: string;
  score: number;
  matched: string[];
  snippet: string;
  /** Хит-задача (T030): id задачи — по клику открываем её просмотр. */
  task_id?: string;
};

export const searchContext = (query: string, limit = 8, opts?: { signal?: AbortSignal }) =>
  api<ContextHit[]>(`/api/context/search?q=${encodeURIComponent(query)}&limit=${limit}`, { signal: opts?.signal });

export const readContext = (file: string) =>
  api<{ content: string }>(
    `/api/context/${file.split("/").map(encodeURIComponent).join("/")}`,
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

export const getHealth = () => api<Health>("/api/health");

export type LlmMetrics = {
  recent?: Record<string, unknown>[];
  by_provider?: Record<string, { ok: number; fail: number; avg_ms: number }>;
  circuit_breakers?: Record<string, { open?: boolean; failures?: number }>;
};

export const getLlmMetrics = () => api<LlmMetrics>("/api/llm/metrics");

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

// --- Озвучивание результатов (T348): живой нейроголос edge-tts ---------
// Синтез идёт на машине сервера: bridge exec собирает текст из hex и
// запускает edge-tts, mp3 кладётся в state/inbox и проигрывывается
// браузером как обычный <audio> — пауза и стоп работают нативно.

const TTS_TEXT_LIMIT = 15000;

/** Текст в hex: сервер собирает его обратно через xxd -r -p. */
function textToHex(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let hex = "";
  for (let i = 0; i < bytes.length; i += 1) {
    hex += bytes[i].toString(16).padStart(2, "0");
  }
  return hex;
}

// T684 (уточнение «до сих пор голос не мужской»): Дмитрий выборочно
// отклоняется Microsoft — NoAudioReceived на отдельных текстах («правок»,
// «Да, окончательно»; проверено живыми прогонами 11.11), Светлана и Остап
// те же фразы читают. Мужской запасной нейроголос: украинский Остап читает
// русский текст — озвучка остаётся мужской, пока жив хотя бы один из двух.
const MALE_RU_NEURAL_RE = /^ru-RU-(Dmitry|Dmytro)/i;
const MALE_NEURAL_FALLBACK = "uk-UA-OstapNeural";

/** Синтез речи нейроголосом: возвращает имя mp3 в state/inbox. */
export const synthesizeSpeech = async (text: string, voice: string): Promise<string> => {
  const safeVoice = /^[A-Za-z0-9-]+$/.test(voice) ? voice : "ru-RU-DmitryNeural";
  const clipped = text.length > TTS_TEXT_LIMIT ? text.slice(0, TTS_TEXT_LIMIT) : text;
  const bytes = new TextEncoder().encode(clipped);
  let hash = 5381;
  for (let i = 0; i < bytes.length; i += 1) {
    hash = ((hash * 33) ^ bytes[i]) >>> 0;
  }
  const id = safeVoice + "-" + hash.toString(16) + "-" + bytes.length.toString(16);
  const file = "tts-" + id + ".mp3";
  const reqFile = "state/runtime/tts-req-" + id + ".txt";
  const synth = (voiceId: string, out: string, attempts: number): Promise<string> => {
    const cmd = [
      // T684: готовый фрагмент не пересинтезируем — повторное прослушивание
      // не тратит квоту Microsoft, и троттлинг реже застаёт фолбэк.
      "test -s state/inbox/" + out,
      "printf %s " + textToHex(clipped) + " | xxd -r -p > " + reqFile,
      "state/runtime/tts-venv/bin/edge-tts --voice " + voiceId + " --file " + reqFile
        + " --write-media state/inbox/" + out,
      "rm -f " + reqFile,
      // T478 v3: edge-tts при NoAudioReceived успевает создать ПУСТОЙ mp3 и
      // упасть; гарантируем непустой файл — иначе браузер получил бы битый
      // фрагмент (молчаливый пропуск в плеере).
      "test -s state/inbox/" + out,
    ].join(" && ");
    // edge-tts периодически отвечает NoAudioReceived (троттлинг Microsoft) —
    // без повтора каждая такая фраза сбрасывала озвучку на роботизированный
    // запасной голос браузера. Окна троттлинга короткие и непредсказуемые:
    // пять попыток с растущей паузой, паузы 19.5 с суммарно — в пределах
    // клиентского потолка 45 с.
    const run = async (): Promise<string> => {
      const result = await api<BridgeExecResult>("/api/bridge/exec", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        // T478: edge-tts при сетевом ступоре висит молча - 240 с на попытку
        // означали до ~12 минут тишины в озвучке. 20 с хватает короткой фразе
        // с запасом (живые провалы NoAudioReceived приходят за 1-2 с),
        // зависший синтез обрывается и идёт следующая попытка.
        body: JSON.stringify({ cmd, timeout_s: 20 }),
      });
      if (result.exit_code === 0 && !result.timed_out) return out;
      throw new Error(
        (result.stderr || result.stdout || "edge-tts failed").slice(0, 200),
      );
    };
    const chain = async (): Promise<string> => {
      let lastError: Error | null = null;
      for (let attempt = 0; attempt < attempts; attempt += 1) {
        if (attempt > 0) {
          await new Promise((resolve) => setTimeout(resolve, [1000, 2500, 5000, 8000][attempt - 1]));
        }
        try {
          return await run();
        } catch (e) {
          lastError = e instanceof Error ? e : new Error(String(e));
        }
      }
      throw lastError ?? new Error("edge-tts failed");
    };
    return chain();
  };

  try {
    return await synth(safeVoice, file, 5);
  } catch (err) {
    // T684: у Дмитрия падение зависит от текста, а не от времени (проверено
    // живыми прогонами) — ретраи того же голоса не помогают. Мужской
    // запасной: Остап, чтобы озвучка не срывалась в женский голос браузера.
    if (!MALE_RU_NEURAL_RE.test(safeVoice)) throw err;
    const maleFile = "tts-" + MALE_NEURAL_FALLBACK + "-"
      + hash.toString(16) + "-" + bytes.length.toString(16) + ".mp3";
    return await synth(MALE_NEURAL_FALLBACK, maleFile, 3);
  }
};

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
  } catch {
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
export type ChiefUnlinkedTask = { id: string; title: string; status: string };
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
