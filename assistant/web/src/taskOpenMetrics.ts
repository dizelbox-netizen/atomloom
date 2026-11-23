/** Local measurements of a user opening a task, through its first visible frame. */
export const TASK_OPEN_STORAGE_KEY = "assistant.taskOpenMetrics.v1";
export const TASK_OPEN_LIMIT = 100;
export const TASK_OPEN_SLOW_MS = 1000;
export type TaskOpenSource = "list" | "search" | "navigation" | "created" | "direct";
export type TaskOpenVisibility = "foreground" | "background" | "unknown";
export type TaskOpenOutcome = "pending" | "error" | "opened" | "cancelled" | "failed" | "abandoned";
export type TaskOpenSample = {
  id: string;
  taskId: string;
  source: TaskOpenSource;
  visibility: TaskOpenVisibility;
  outcome: TaskOpenOutcome;
  startedAt: number;
  updatedAt: number;
  wallMs: number;
  visibleMs: number;
  retries: number;
  errors: number;
  revision: number;
};

type Dependencies = {
  now: () => number;
  epoch: () => number;
  visible: () => boolean;
  id: () => string;
  read?: () => unknown;
  write?: (samples: TaskOpenSample[]) => void;
};
type Start = { at?: number; visibility?: TaskOpenVisibility; visibleBeforeStart?: number };
type Active = { row: TaskOpenSample; start: number; last: number; visible: boolean };
const sources = new Set(["list", "search", "navigation", "created", "direct"]);
const outcomes = new Set(["pending", "error", "opened", "cancelled", "failed", "abandoned"]);
const visibilities = new Set(["foreground", "background", "unknown"]);
const nonnegative = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v) && v >= 0;

function valid(value: unknown): value is TaskOpenSample {
  if (!value || typeof value !== "object") return false;
  const row = value as TaskOpenSample;
  return typeof row.id === "string" && row.id.length > 0 && row.id.length <= 100
    && typeof row.taskId === "string" && row.taskId.length > 0 && row.taskId.length <= 256
    && sources.has(row.source) && outcomes.has(row.outcome) && visibilities.has(row.visibility)
    && [row.startedAt, row.updatedAt, row.wallMs, row.visibleMs].every(nonnegative)
    && row.startedAt <= 8.64e15 && row.updatedAt <= 8.64e15
    && row.visibleMs <= row.wallMs + 1
    && [row.retries, row.errors, row.revision].every((v) => nonnegative(v) && Number.isSafeInteger(v));
}

function merge(...groups: unknown[]): TaskOpenSample[] {
  const rows = new Map<string, TaskOpenSample>();
  for (const group of groups) {
    if (!Array.isArray(group)) continue;
    for (const value of group.slice(-TASK_OPEN_LIMIT)) {
      if (!valid(value)) continue;
      const previous = rows.get(value.id);
      if (!previous || value.revision >= previous.revision) {
        // Only the metric contract is persisted, never arbitrary storage fields.
        const { id, taskId, source, visibility, outcome, startedAt, updatedAt,
          wallMs, visibleMs, retries, errors, revision } = value;
        rows.set(id, { id, taskId, source, visibility, outcome, startedAt, updatedAt,
          wallMs, visibleMs, retries, errors, revision });
      }
    }
  }
  return [...rows.values()].sort((a, b) => a.updatedAt - b.updatedAt || a.id.localeCompare(b.id)).slice(-TASK_OPEN_LIMIT);
}

/** Pure recorder. The browser adapter supplies clocks, storage and visibility. */
export class TaskOpenRecorder {
  private rows: TaskOpenSample[] = [];
  private active: Active | null = null;
  private listeners = new Set<() => void>();
  persistent = true;
  constructor(private deps: Dependencies) { this.sync(); }

  subscribe = (callback: () => void) => {
    this.listeners.add(callback);
    return () => { this.listeners.delete(callback); };
  };
  private emit() { for (const callback of this.listeners) callback(); }
  sync(persistMerged = false) {
    if (!this.persistent) return;
    try {
      const external = this.deps.read?.();
      this.rows = merge(external, this.rows, this.active ? [this.active.row] : []);
      if (persistMerged && JSON.stringify(this.rows) !== JSON.stringify(merge(external))) this.deps.write?.(this.rows);
    }
    catch { this.persistent = false; }
    this.emit();
  }
  private save() {
    this.rows = merge(this.rows, this.active ? [this.active.row] : []);
    if (this.persistent) {
      try { this.rows = merge(this.deps.read?.(), this.rows); this.deps.write?.(this.rows); }
      catch { this.persistent = false; }
    }
    this.emit();
  }
  private update() {
    if (!this.active) return;
    const now = this.deps.now();
    const row = this.active.row;
    if (this.active.visible) row.visibleMs += Math.max(0, now - this.active.last);
    row.wallMs = Math.max(0, now - this.active.start);
    row.visibleMs = Math.min(row.visibleMs, row.wallMs);
    row.updatedAt = this.deps.epoch();
    row.revision += 1;
    this.active.last = now;
  }
  begin(taskId: string, source: TaskOpenSource, options: Start = {}): string | null {
    if (!taskId || taskId.length > 256) return null;
    if (this.active?.row.taskId === taskId) return this.active.row.id;
    this.cancel("cancelled");
    const now = this.deps.now();
    const start = Math.min(now, Math.max(0, options.at ?? now));
    const visible = this.deps.visible();
    const row: TaskOpenSample = { id: this.deps.id(), taskId, source,
      visibility: visible ? options.visibility ?? "foreground" : "background", outcome: "pending",
      startedAt: this.deps.epoch() - (now - start), updatedAt: this.deps.epoch(),
      wallMs: now - start, visibleMs: Math.min(now - start, options.visibleBeforeStart ?? (visible ? now - start : 0)),
      retries: 0, errors: 0, revision: 1 };
    this.active = { row, start, last: now, visible };
    this.rows = merge(this.rows, [row]);
    this.save();
    return row.id;
  }
  token(taskId: string): string | null { return this.active?.row.taskId === taskId ? this.active.row.id : null; }
  failure(token: string | null) {
    if (!token || this.active?.row.id !== token) return;
    this.update(); this.active.row.errors += 1; this.active.row.outcome = "error"; this.save();
  }
  retry(taskId: string) {
    if (this.active?.row.taskId !== taskId) return;
    this.update(); this.active.row.retries += 1; this.active.row.outcome = "pending"; this.save();
  }
  finish(token: string) {
    if (this.active?.row.id !== token || !this.deps.visible()) return false;
    this.update(); this.active.row.outcome = "opened";
    this.rows = merge(this.rows, [this.active.row]); this.active = null; this.save();
    return true;
  }
  cancel(outcome: "cancelled" | "abandoned" = "cancelled") {
    if (!this.active) return;
    this.update();
    this.active.row.outcome = this.active.row.outcome === "error" ? "failed" : outcome;
    this.rows = merge(this.rows, [this.active.row]); this.active = null; this.save();
  }
  visibilityChanged() {
    if (!this.active) return;
    this.update();
    this.active.visible = this.deps.visible();
    if (!this.active.visible) this.active.row.visibility = "background";
    this.save();
  }
  pulse() { if (this.active) { this.update(); this.save(); } }
  snapshot(): TaskOpenSample[] {
    if (!this.active) return merge(this.rows);
    const elapsed = Math.max(0, this.deps.now() - this.active.last);
    const wallMs = Math.max(0, this.deps.now() - this.active.start);
    const row = { ...this.active.row, wallMs,
      visibleMs: Math.min(wallMs, this.active.row.visibleMs + (this.active.visible ? elapsed : 0)) };
    return merge(this.rows, [row]);
  }
  clear() {
    this.rows = this.active ? [this.active.row] : [];
    if (this.persistent) {
      try { this.deps.write?.(this.rows); } catch { this.persistent = false; }
    }
    this.emit();
  }
}

export function taskOpenSummary(rows: TaskOpenSample[], kind: "click" | "direct" | "created") {
  const durations = rows.filter((row) => row.outcome === "opened" && row.visibility === "foreground"
    && (kind === "click" ? ["list", "search", "navigation"].includes(row.source) : row.source === kind))
    .map((row) => row.wallMs).sort((a, b) => a - b);
  const percentile = (p: number) => durations.length ? durations[Math.max(0, Math.ceil(durations.length * p) - 1)] : null;
  return { count: durations.length, p50: percentile(0.5), p95: percentile(0.95), max: durations.at(-1) ?? null };
}

let browserRecorder: TaskOpenRecorder | undefined;
let installed = false;
let inputStart: number | null = null;
let inputClear: number | undefined;
export function getTaskOpenRecorder(): TaskOpenRecorder {
  if (!browserRecorder) browserRecorder = new TaskOpenRecorder({
    now: () => performance.now(), epoch: () => Date.now(), visible: () => document.visibilityState === "visible",
    id: () => globalThis.crypto?.randomUUID?.() ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`,
    read: () => {
      const raw = localStorage.getItem(TASK_OPEN_STORAGE_KEY);
      if (!raw || raw.length > 150_000) return [];
      try { return JSON.parse(raw); } catch { return []; }
    },
    write: (samples) => localStorage.setItem(TASK_OPEN_STORAGE_KEY, JSON.stringify(samples)),
  });
  return browserRecorder;
}

export function installTaskOpenMetrics() {
  if (installed) return;
  installed = true;
  const recorder = getTaskOpenRecorder();
  const input = (event: Event) => {
    const now = performance.now();
    const stamp = event.timeStamp > 1e12 ? event.timeStamp - performance.timeOrigin : event.timeStamp;
    inputStart = Number.isFinite(stamp) && stamp >= 0 && stamp <= now ? stamp : now;
    window.clearTimeout(inputClear);
    inputClear = window.setTimeout(() => { inputStart = null; }, 0);
  };
  document.addEventListener("click", input, true);
  document.addEventListener("keydown", input, true);
  document.addEventListener("visibilitychange", () => recorder.visibilityChanged());
  window.addEventListener("pagehide", () => recorder.cancel("abandoned"));
  window.addEventListener("storage", (event) => {
    if (event.key === TASK_OPEN_STORAGE_KEY) {
      if (event.newValue === "[]" || event.newValue === null) recorder.clear();
      else recorder.sync(true);
    }
  });
  window.setInterval(() => recorder.pulse(), 5000);
}

export function beginTaskOpen(taskId: string, source: TaskOpenSource): string | null {
  installTaskOpenMetrics();
  return getTaskOpenRecorder().begin(taskId, source, { at: source === "created" ? undefined : inputStart ?? undefined });
}

export function beginDirectTaskOpen(taskId: string): string | null {
  installTaskOpenMetrics();
  const now = performance.now();
  let visibility: TaskOpenVisibility = document.visibilityState === "visible" ? "unknown" : "background";
  let visibleMs = 0;
  try {
    const entries = performance.getEntriesByType("visibility-state");
    if (entries.length && entries[0].startTime === 0) {
      visibility = "foreground";
      entries.forEach((entry, index) => {
        if (entry.name !== "visible") visibility = "background";
        else visibleMs += Math.max(0, Math.min(now, entries[index + 1]?.startTime ?? now) - entry.startTime);
      });
    }
  } catch { /* Other browsers keep direct links in the unknown-visibility group. */ }
  return getTaskOpenRecorder().begin(taskId, "direct", { at: 0, visibility, visibleBeforeStart: visibleMs });
}

export function cancelTaskOpen() { getTaskOpenRecorder().cancel(); }
