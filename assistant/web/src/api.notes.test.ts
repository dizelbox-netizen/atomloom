import { afterEach, describe, expect, it, vi } from "vitest";
import { addNote } from "./api";

afterEach(() => vi.unstubAllGlobals());

describe("addNote — явный и автоматический тип", () => {
  it.each([undefined, "auto"])("опускает автоматический тип %s", async (kind) => {
    const fetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: "task" }) });
    vi.stubGlobal("fetch", fetch);
    await addNote("task", "что там?", false, [], kind);
    expect(JSON.parse(fetch.mock.calls[0][1].body)).not.toHaveProperty("kind");
  });

  it("сохраняет явно выбранное уточнение, даже когда текст похож на статус", async () => {
    const fetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ id: "task" }) });
    vi.stubGlobal("fetch", fetch);
    await addNote("task", "что там?", false, [], "clarify");
    expect(JSON.parse(fetch.mock.calls[0][1].body).kind).toBe("clarify");
  });
});
