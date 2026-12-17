import { afterEach, expect, it, vi } from "vitest";
import { listTasks } from "./api";

afterEach(() => vi.unstubAllGlobals());

it("сливает изменения, сохраняет базу для 304 и восстанавливается после рестарта", async () => {
  const board = vi.fn();
  vi.stubGlobal("fetch", board);
  const send = (data: unknown, etag: string) =>
    board.mockResolvedValueOnce(Response.json(data, { headers: { etag } }));
  send([{ id: "old" }, { id: "gone" }, { id: "stable" }], "one");
  const initial = await listTasks();
  send({ base: "one", removed: ["gone"], changed: [{ id: "old", title: "правка" }, { id: "new" }] }, "two");
  const current = await listTasks();
  expect(board.mock.calls[1][1].headers["If-None-Match"]).toBe("one");
  expect(current.map(t => t.id).sort()).toEqual(["new", "old", "stable"]);
  expect(current.find(t => t.id === "stable")).toBe(initial[2]);
  expect(current.find(t => t.id === "old")?.title).toBe("правка");
  board.mockResolvedValueOnce(new Response(null, { status: 304 }));
  expect(await listTasks()).toBe(current);
  send({ base: "wrong", removed: [], changed: [] }, "broken");
  await expect(listTasks()).rejects.toThrow(/сверить/);
  send([], "three");
  expect(await listTasks()).toEqual([]);
  expect(board.mock.calls.at(-1)?.[1].headers["If-None-Match"]).toBe("two");
});
