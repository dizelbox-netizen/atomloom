import type {
  ContextDoc,
  KnowledgeDoc,
  PlanItem,
  RoleProvider,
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

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  if (path.startsWith("/api/bridge/")) {
    const bt = localStorage.getItem("assistant.bridgeToken");
    if (bt) {
      init = {
        ...init,
        headers: { ...(init?.headers as Record<string, string>), "x-assistant-token": bt },
      };
    }
  }
  const res = await fetch(path, init);
  if (!res.ok) throw new Error((await res.text()) || res.statusText);
  return res.json() as Promise<T>;
}

export const listTasks = (params?: { status?: string; tag?: string; q?: string }) => {
  const qs = new URLSearchParams();
  if (params?.status) qs.set("status", params.status);
  if (params?.tag) qs.set("tag", params.tag);
  if (params?.q) qs.set("q", params.q);
  const s = qs.toString();
  return api<Task[]>("/api/tasks" + (s ? `?${s}` : ""));
};

export const getTask = (id: string) => api<Task>(`/api/tasks/${id}`);
export const getTaskLog = (id: string) =>
  api<{ id: string; log: string }>(`/api/tasks/${id}/log`);

export const createTask = (payload: {
  text: string;
  attachments?: string[];
  source?: string;
  email_result?: boolean;
  schedule?: string;
  interval_s?: number;
  kind?: string;
  skill?: string;
  enabled?: boolean;
  run_mode?: string;
  schedule_text?: string;
  duration_min?: number;
  runner?: TaskRunner;
}) =>
  api<Task>("/api/tasks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });

// --- Типизированные задачи (навыки): сводки и накопление опыта ---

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
  /** сколько должен выполняться навык (минут от создания) */
  duration_min?: number;
  /** «до скольки времени» — дата/время окончания работы навыка */
  until?: string;
  /** интервал обновления фонового процесса (минут) */
  update_interval_min?: number;
  /** после done экземпляра результат уходит письмом (T237) */
  email_result?: boolean;
  created?: string;
  importance?: string;
  priority?: number;
  tags?: string[];
  runner?: string;
  needs?: string | string[];
  inputs?: { name: string; type?: "string" | "number" | "integer" | "boolean"; required?: boolean; default?: unknown; description?: string }[];
  success_criteria?: string[];
  max_concurrent?: number;
  misfire_policy?: "skip" | "queue";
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

/** Переименовать навык (T043): переносит каталог и перепривязывает задачи. */
export const renameSkill = (name: string, newName: string) =>
  api<SkillDoc>(`/api/skills/${encodeURIComponent(name)}/rename`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: newName }),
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

/** Добавить уточнение/комментарий к задаче; resume=true — возобновить, если
 *  done/blocked; attachments — вложенные файлы (rel из /api/upload). */
export const addNote = (
  id: string,
  text: string,
  resume?: boolean,
  attachments?: string[],
) =>
  api<Task>(`/api/tasks/${id}/note`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      text,
      resume: Boolean(resume),
      attachments: attachments ?? [],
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

export const searchContext = (query: string, limit = 8) =>
  api<ContextHit[]>(`/api/context/search?q=${encodeURIComponent(query)}&limit=${limit}`);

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
  autopilot_s: number;
  exec_roles: number;
  /** Есть ли настроенные решающие LLM (встроенный движок реально сможет) */
  engine_ready: boolean;
  running: number;
  in_progress: number;
  open_tasks: number;
  /** ИИ-агент на связи (heartbeat < 5 мин) */
  agent_alive: boolean;
  agent_last_seen: number | null;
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
};

export type NotifySettings = {
  telegram: { enabled: boolean; has_token: boolean; chat_id: string };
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
  telegram?: { enabled?: boolean; bot_token?: string; chat_id?: string };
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
  provider: "mailru" | "gmail" | "custom";
  login: string;
  imap_host: string;
  imap_port: number;
  smtp_host: string;
  smtp_port: number;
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
  collect?: boolean; send?: boolean;
}) =>
  api<{ ok: boolean; account: EmailAccount }>("/api/email/accounts", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(p),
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
  const cmd = [
    "printf %s " + textToHex(clipped) + " | xxd -r -p > " + reqFile,
    "state/runtime/tts-venv/bin/edge-tts --voice " + safeVoice + " --file " + reqFile
      + " --write-media state/inbox/" + file,
    "rm -f " + reqFile,
  ].join(" && ");
  // edge-tts периодически отвечает NoAudioReceived (троттлинг Microsoft) —
  // без повтора каждая такая фраза сбрасывала озвучку на роботизированный
  // запасной голос браузера. Пробуем ещё дважды с паузой.
  let lastError: Error | null = null;
  for (let attempt = 0; attempt < 3; attempt += 1) {
    if (attempt > 0) {
      await new Promise((resolve) => setTimeout(resolve, 1500 + attempt * 1000));
    }
    const result = await api<BridgeExecResult>("/api/bridge/exec", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ cmd, timeout_s: 240 }),
    });
    if (result.exit_code === 0 && !result.timed_out) return file;
    lastError = new Error(
      (result.stderr || result.stdout || "edge-tts failed").slice(0, 200),
    );
  }
  throw lastError ?? new Error("edge-tts failed");
};
