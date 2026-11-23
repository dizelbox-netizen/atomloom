import { describe, expect, it } from "vitest";
import { byNewest } from "./taskSort";
import type { Task } from "./types";

// Перенесено из web/scripts/taskSort.test.ts (ручной node-тест → vitest, 23.10)
const mk = (id: string, created?: string, updated?: string) =>
  ({ id, created, updated } as unknown as Task);

describe("byNewest — сортировка задач в списке", () => {
  it("сверху — с самым свежим updated, даже если создавались давно", () => {
    const out = [
      mk("touched", "2026-10-01", "2026-10-17T12:00:00"),
      mk("fresh", "2026-10-16", "2026-10-17T09:00:00"),
      mk("untouched", "2026-10-15"),
    ].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["touched", "fresh", "untouched"]);
  });

  it("без updated — новейшие созданные первыми, несмотря на приоритеты", () => {
    const out = [mk("old", "2026-10-01"), mk("mid", "2026-10-09"),
      mk("new", "2026-10-16")].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["new", "mid", "old"]);
  });

  it("при равном времени выше задача с бо́льшим id", () => {
    const out = [mk("2026-11-14-T101", "2026-10-16"),
      mk("2026-11-14-T102", "2026-10-16")].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["2026-11-14-T102", "2026-11-14-T101"]);
  });

  it("задача без даты опускается в самый низ", () => {
    const out = [mk("noid"), mk("a", "2026-10-16"),
      mk("b", "2026-10-10")].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["a", "b", "noid"]);
  });

  it("правка старой задачи выводит её выше свежесозданной", () => {
    const out = [
      mk("edited", "2026-10-01", "2026-10-17T18:00:00"),
      mk("newborn", "2026-10-17", "2026-10-17T10:00:00"),
    ].sort(byNewest).map((t) => t.id);
    expect(out).toEqual(["edited", "newborn"]);
  });
});
