import { describe, expect, it } from "vitest";
import { byNewest } from "./taskSort";
import type { Task } from "./types";

// Перенесено из web/scripts/taskSort.test.ts (ручной node-тест → vitest, 23.10)
const mk = (id: string, created?: string, priority = 0, updated?: string) =>
  ({ id, created, priority, updated } as unknown as Task);

describe("byNewest — сортировка задач в списке", () => {
  it("сверху — с самым свежим updated, даже если создавались давно", () => {
    const out = [
      mk("touched", "2026-10-01", 1, "2026-10-17T12:00:00"),
      mk("fresh", "2026-10-16", 9, "2026-10-17T09:00:00"),
      mk("untouched", "2026-10-15", 5),
    ].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["touched", "fresh", "untouched"]);
  });

  it("без updated — новейшие созданные первыми, несмотря на приоритеты", () => {
    const out = [mk("old", "2026-10-01", 10), mk("mid", "2026-10-09", 5),
      mk("new", "2026-10-16", 1)].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["new", "mid", "old"]);
  });

  it("при равном времени выше задача с бо́льшим приоритетом", () => {
    const out = [mk("lo", "2026-10-16", 1), mk("hi", "2026-10-16", 99)]
      .sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["hi", "lo"]);
  });

  it("задача без даты опускается в самый низ", () => {
    const out = [mk("noid", undefined), mk("a", "2026-10-16", 5),
      mk("b", "2026-10-10", 5)].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["a", "b", "noid"]);
  });

  it("правка старой задачи выводит её выше свежесозданной", () => {
    const out = [
      mk("edited", "2026-10-01", 1, "2026-10-17T18:00:00"),
      mk("newborn", "2026-10-17", 1, "2026-10-17T10:00:00"),
    ].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["edited", "newborn"]);
  });
});
