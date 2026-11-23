import { beforeEach, describe, expect, it, vi } from "vitest";
import { TaskOpenRecorder, TASK_OPEN_LIMIT, taskOpenSummary, TASK_OPEN_STORAGE_KEY,
  beginTaskOpen, getTaskOpenRecorder, installTaskOpenMetrics, type TaskOpenSample } from "./taskOpenMetrics";

function fixture() {
  let clock = 0;
  let visible = true;
  let sequence = 0;
  let storage: unknown = [];
  const write = vi.fn((rows: TaskOpenSample[]) => { storage = structuredClone(rows); });
  const read = vi.fn(() => structuredClone(storage));
  const recorder = new TaskOpenRecorder({ now: () => clock, epoch: () => 1_700_000_000_000 + clock,
    visible: () => visible, id: () => `sample-${++sequence}`, read, write });
  return { recorder, read, write, advance: (ms: number) => { clock += ms; },
    visibility: (value: boolean) => { visible = value; recorder.visibilityChanged(); } };
}

beforeEach(() => localStorage.clear());

describe("task opening measurements", () => {
  it("counts a user journey once, keeps retries and genuine long durations", () => {
    const f = fixture();
    const token = f.recorder.begin("T1", "list")!;
    expect(f.recorder.begin("T1", "list")).toBe(token);
    f.advance(8000); f.recorder.failure(token);
    f.advance(2000); f.recorder.retry("T1");
    f.advance(110_000); expect(f.recorder.finish(token)).toBe(true);
    expect(f.recorder.finish(token)).toBe(false);
    f.advance(5000);
    const rows = f.recorder.snapshot();
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ outcome: "opened", wallMs: 120_000, retries: 1, errors: 1 });
    expect(taskOpenSummary(rows, "click")).toEqual({ count: 1, p50: 120_000, p95: 120_000, max: 120_000 });
  });

  it("old cancellation/response cannot complete the next card", () => {
    const f = fixture();
    const old = f.recorder.begin("old", "search")!;
    f.advance(1500);
    const current = f.recorder.begin("new", "navigation")!;
    expect(f.recorder.finish(old)).toBe(false);
    f.recorder.failure(old);
    f.advance(25); f.recorder.finish(current);
    expect(f.recorder.snapshot().map((row) => [row.taskId, row.outcome, row.errors]))
      .toEqual([["old", "cancelled", 0], ["new", "opened", 0]]);
    expect(taskOpenSummary(f.recorder.snapshot(), "click").count).toBe(1);
  });

  it("same task reopened after closing gets a new token", () => {
    const f = fixture();
    const old = f.recorder.begin("T1", "list")!;
    f.advance(20); f.recorder.cancel();
    const current = f.recorder.begin("T1", "search")!;
    expect(current).not.toBe(old);
    expect(f.recorder.finish(old)).toBe(false);
    expect(f.recorder.finish(current)).toBe(true);
    expect(f.recorder.snapshot()).toHaveLength(2);
  });

  it("hidden waiting is retained and excluded from foreground percentiles", () => {
    const f = fixture();
    const token = f.recorder.begin("T-bg", "list")!;
    f.advance(100); f.visibility(false);
    f.advance(60_000); expect(f.recorder.finish(token)).toBe(false);
    f.visibility(true); f.advance(200); f.recorder.finish(token);
    expect(f.recorder.snapshot()[0]).toMatchObject({ visibility: "background", wallMs: 60_300, visibleMs: 300 });
    expect(taskOpenSummary(f.recorder.snapshot(), "click").count).toBe(0);
    f.visibility(false);
    f.recorder.begin("T-hidden-direct", "direct", { at: 0, visibility: "foreground" });
    expect(f.recorder.snapshot().at(-1)?.visibility).toBe("background");
  });

  it("direct links and post-create opens do not mix with clicks or unknown visibility", () => {
    const f = fixture();
    f.advance(200);
    const direct = f.recorder.begin("T-direct", "direct", { at: 0, visibility: "foreground", visibleBeforeStart: 200 })!;
    f.advance(100); f.recorder.finish(direct);
    const unknown = f.recorder.begin("T-unknown", "direct", { at: 0, visibility: "unknown", visibleBeforeStart: 0 })!;
    f.advance(100); f.recorder.finish(unknown);
    f.recorder.finish(f.recorder.begin("T-created", "created")!);
    const rows = f.recorder.snapshot();
    expect(taskOpenSummary(rows, "direct")).toMatchObject({ count: 1, max: 300 });
    expect(taskOpenSummary(rows, "click").count).toBe(0);
    expect(taskOpenSummary(rows, "created").count).toBe(1);
  });

  it("keeps failed and unfinished slow openings instead of discarding them", () => {
    const f = fixture();
    const token = f.recorder.begin("T-failed", "list")!;
    f.advance(45_000); f.recorder.failure(token); f.recorder.cancel();
    f.recorder.begin("T-pending", "list"); f.advance(90_000);
    const rows = f.recorder.snapshot();
    expect(rows[0]).toMatchObject({ outcome: "failed", wallMs: 45_000 });
    expect(rows[1]).toMatchObject({ outcome: "pending", wallMs: 90_000 });
    expect(taskOpenSummary(rows, "click").count).toBe(0);
  });

  it("retains terminal samples in memory when storage read or write fails", () => {
    for (const method of ["read", "write"] as const) {
      const f = fixture();
      const token = f.recorder.begin("T-local", "list")!;
      f.advance(7000);
      f[method].mockImplementation(() => { throw new Error("blocked storage"); });
      f.recorder.finish(token);
      expect(f.recorder.snapshot()).toMatchObject([{ outcome: "opened", wallMs: 7000 }]);
      expect(f.recorder.persistent).toBe(false);
      f.recorder.clear();
      expect(f.recorder.snapshot()).toEqual([]);
    }
  });

  it("bounds local history and repairs malformed JSON without recording contents", () => {
    const f = fixture();
    for (let i = 0; i < TASK_OPEN_LIMIT + 20; i += 1) {
      const token = f.recorder.begin(`T-${i}`, "list")!;
      f.advance(1); f.recorder.finish(token);
    }
    expect(f.recorder.snapshot()).toHaveLength(TASK_OPEN_LIMIT);
    expect(f.recorder.snapshot()[0].taskId).toBe("T-20");
    localStorage.setItem(TASK_OPEN_STORAGE_KEY, "{unfinished");
    const browser = getTaskOpenRecorder();
    browser.begin("T-repaired", "list"); browser.cancel();
    expect(JSON.parse(localStorage.getItem(TASK_OPEN_STORAGE_KEY)!)).toMatchObject([{ taskId: "T-repaired" }]);
  });

  it("snapshots are pure and cross-tab merges converge without storage feedback", () => {
    let clock = 0;
    let storage: unknown = [];
    let staleRead = false;
    let writes = 0;
    const make = (id: string) => new TaskOpenRecorder({ now: () => clock, epoch: () => 1000 + clock,
      visible: () => true, id: () => id,
      read: () => id === "B" && staleRead ? [] : structuredClone(storage),
      write: (rows) => { writes += 1; storage = structuredClone(rows); } });
    const a = make("A"); const b = make("B");
    a.subscribe(() => a.snapshot()); b.subscribe(() => b.snapshot());
    a.begin("T-A", "list");
    staleRead = true; b.begin("T-B", "search"); staleRead = false;
    a.sync(true); b.sync(true);
    const settledWrites = writes;
    const revision = a.snapshot()[0].revision;
    clock += 100;
    for (let i = 0; i < 10; i += 1) { a.snapshot(); b.snapshot(); a.sync(true); b.sync(true); }
    expect(writes).toBe(settledWrites);
    expect(a.snapshot()[0].revision).toBe(revision);
    expect((storage as TaskOpenSample[]).map((row) => row.id).sort()).toEqual(["A", "B"]);
  });

  it("keeps input time across the microtask checkpoint between capture and React", async () => {
    vi.useFakeTimers();
    const browser = getTaskOpenRecorder();
    browser.cancel(); browser.clear();
    const now = vi.spyOn(performance, "now").mockReturnValue(430);
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
    const button = document.createElement("button");
    document.body.append(button);
    try {
      installTaskOpenMetrics();
      button.addEventListener("click", async () => {
        await Promise.resolve(); // Chromium may checkpoint between DOM listeners.
        beginTaskOpen("T-capture", "list");
      });
      const event = new MouseEvent("click", { bubbles: true });
      Object.defineProperty(event, "timeStamp", { value: 10 });
      button.dispatchEvent(event);
      await Promise.resolve(); await Promise.resolve();
      browser.finish(browser.token("T-capture")!);
      expect(browser.snapshot()).toMatchObject([{ taskId: "T-capture", wallMs: 420 }]);
    } finally {
      button.remove(); browser.cancel(); browser.clear(); now.mockRestore(); visibility.mockRestore();
      vi.clearAllTimers(); vi.useRealTimers();
    }
  });
});
