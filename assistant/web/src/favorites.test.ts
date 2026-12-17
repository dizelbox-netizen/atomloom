import { describe, expect, it } from "vitest";
import { loadFavorites, FAVORITES_MAX } from "./favorites";

/** Избранное (T3530): хранилище в localStorage под прежним ключом
 *  assistant.pinned — прежние «закреплённые» становятся избранными. */
const KEY = "assistant.pinned";

describe("favorites (T3530: избранное для задач)", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("пустое хранилище — пустой список", () => {
    expect(loadFavorites()).toEqual([]);
  });

  it("читает прежние «закреплённые» из assistant.pinned", () => {
    localStorage.setItem(KEY, JSON.stringify(["2026-12-10-T3530", "2026-12-09-T3400"]));
    expect(loadFavorites()).toEqual(["2026-12-10-T3530", "2026-12-09-T3400"]);
  });

  it("битый JSON не роняет чтение", () => {
    localStorage.setItem(KEY, "{oops");
    expect(loadFavorites()).toEqual([]);
  });

  it("нестроковые значения отбрасываются", () => {
    localStorage.setItem(KEY, JSON.stringify(["t1", 42, null, "t2"]));
    expect(loadFavorites()).toEqual(["t1", "t2"]);
  });

  it("лимит избранного — не больше FAVORITES_MAX", () => {
    const many = Array.from({ length: FAVORITES_MAX + 5 }, (_, i) => `t${i}`);
    localStorage.setItem(KEY, JSON.stringify(many));
    expect(loadFavorites()).toHaveLength(FAVORITES_MAX);
  });
});
