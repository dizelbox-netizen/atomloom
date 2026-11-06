import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getTask } from "./api";

// T467: 304 (ETag) должен возвращать закэшированное тело, а не null —
// иначе первое открытие задачи в новой панели навсегда оставалось на
// «Загрузка…» (перезагрузка страницы лечила, инцидент 06.11).
const jsonResponse = (body: unknown, etag: string) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json", ETag: etag },
  });

// Response-конструктор запрещает 304 — имитируем ответ сервера простым объектом
const notModified = () => ({ status: 304, ok: true }) as unknown as Response;

describe("api getTask — ETag-кэш (T442/T467)", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("после 200 повторный GET с неизменным ETag (304) возвращает те же данные, не null", async () => {
    const card = { id: "t1", updated: "2026-11-06T09:00:00", status: "done" };
    const fetchMock = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    fetchMock.mockResolvedValueOnce(jsonResponse(card, 'W/"task-t1-a"'));

    expect(await getTask("t1")).toEqual(card);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    fetchMock.mockResolvedValueOnce(notModified());
    const again = await getTask("t1");
    expect(again).not.toBeNull();
    expect(again).toEqual(card);
    // If-None-Match ушёл с прошлым ETag
    const [, init] = fetchMock.mock.calls[1] as [string, RequestInit];
    expect((init?.headers as Record<string, string>)["If-None-Match"]).toBe('W/"task-t1-a"');
  });

  it("изменившаяся задача (новый ETag, 200) обновляет кэш", async () => {
    const v1 = { id: "t2", updated: "2026-11-06T09:00:00", status: "open" };
    const v2 = { id: "t2", updated: "2026-11-06T10:00:00", status: "done" };
    const fetchMock = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    fetchMock.mockResolvedValueOnce(jsonResponse(v1, 'W/"task-t2-1"'));
    expect(await getTask("t2")).toEqual(v1);

    fetchMock.mockResolvedValueOnce(notModified());
    expect(await getTask("t2")).toEqual(v1); // 304 — прежнее тело

    fetchMock.mockResolvedValueOnce(jsonResponse(v2, 'W/"task-t2-2"'));
    expect(await getTask("t2")).toEqual(v2);

    fetchMock.mockResolvedValueOnce(notModified());
    expect(await getTask("t2")).toEqual(v2); // закэшировалась новая версия
  });
});
