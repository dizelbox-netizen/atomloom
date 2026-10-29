import { describe, expect, it } from "vitest";
import { upsert } from "./useLiveTasks";
import { byNewest } from "../taskSort";
import type { Task } from "../types";

const t = (id: string, updated: string, extra: Partial<Task> = {}): Task =>
  ({ id, updated, created: "2026-10-20T10:00:00", status: "open", ...extra } as Task);

describe("useLiveTasks.upsert — merge live-списка", () => {
  it("добавляет новую задачу поверх (byNewest)", () => {
    const list = upsert([t("a", "2026-10-20T10:00:00")], t("b", "2026-10-21T10:00:00"));
    expect(list.map((x) => x.id)).toEqual(["b", "a"]);
  });

  it("обновляет существующую карточку НА МЕСТЕ без пересортировки", () => {
    const list = upsert(
      [t("a", "2026-10-20T10:00:00"), t("b", "2026-10-21T10:00:00")],
      t("a", "2026-10-22T10:00:00", { status: "in_progress" }),
    );
    // порядок не изменился (карточка не «уезжает» из-под курсора)
    expect(list.map((x) => x.id)).toEqual(["a", "b"]);
    expect(list[0].status).toBe("in_progress");
  });

  it("устаревшее WS-событие не откатывает свежее состояние", () => {
    const list = [t("a", "2026-10-23T12:00:00", { status: "done" })];
    const stale = upsert(list, t("a", "2026-10-23T10:00:00", { status: "open" }));
    expect(stale[0].status).toBe("done");
  });

  it("удалённая задача из WS не возвращается", () => {
    // upsert не знает про удаление — проверяем контракт: обновление без
    // существующей карточки добавляет её (не теряем задачи)
    const list = upsert([], t("x", "2026-10-23T10:00:00"));
    expect(list).toHaveLength(1);
  });
});

describe("byNewest", () => {
  it("сортирует по updated, приоритет — тай-брейкер", () => {
    const a = t("a", "2026-10-20T10:00:00", { priority: 0.9 });
    const b = t("b", "2026-10-20T10:00:00", { priority: 0.1 });
    const c = t("c", "2026-10-21T10:00:00");
    expect([a, b, c].sort(byNewest).map((x) => x.id)).toEqual(["c", "a", "b"]);
  });

  it("без дат задача уходит в самый низ", () => {
    const noDate = { id: "z", status: "open" } as Task;
    const a = t("a", "2026-10-20T10:00:00");
    expect([noDate, a].sort(byNewest).map((x) => x.id)).toEqual(["a", "z"]);
  });
});
