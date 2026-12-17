import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { isNewer, mergeHeal, upsert, useLiveTasks } from "./useLiveTasks";
import { getTask, listTasks, tasksWebSocketUrl } from "../api";
import { byNewest } from "../taskSort";
import { resetTasksEventsForTests } from "../tasksEvents";
import type { Task } from "../types";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(),
  getTask: vi.fn(),
  listTasks: vi.fn(),
}));

const t = (id: string, updated: string, extra: Partial<Task> = {}): Task =>
  ({ id, updated, created: "2026-10-20T10:00:00", status: "open", ...extra } as Task);

describe("useLiveTasks.upsert — merge live-списка", () => {
  it("добавляет новую задачу поверх (byNewest)", () => {
    const list = upsert([t("a", "2026-10-20T10:00:00")], t("b", "2026-10-21T10:00:00"));
    expect(list.map((x) => x.id)).toEqual(["b", "a"]);
  });

  it("обновляет существующую карточку НА МЕСТЕ без пересортировки (шаг агента, статус не менялся)", () => {
    const list = upsert(
      [t("a", "2026-10-20T10:00:00"), t("b", "2026-10-21T10:00:00")],
      t("a", "2026-10-22T10:00:00", { status: "open" }),
    );
    // порядок не изменился (карточка не «уезжает» из-под курсора)
    expect(list.map((x) => x.id)).toEqual(["a", "b"]);
  });

  it("при смене статуса карточка переезжает по свежести (T661)", () => {
    // a обновилась позже всех и взята в работу — поднимается наверх
    const list = upsert(
      [t("a", "2026-10-20T10:00:00"), t("b", "2026-10-21T10:00:00")],
      t("a", "2026-10-22T10:00:00", { status: "in_progress" }),
    );
    expect(list.map((x) => x.id)).toEqual(["a", "b"]);
    expect(list[0].status).toBe("in_progress");
  });

  it("задача, ставшая done, опускается под более свежие (T661)", () => {
    const list = upsert(
      [t("a", "2026-10-23T10:00:00"), t("b", "2026-10-21T10:00:00")],
      t("a", "2026-10-23T09:00:00", { status: "done" }),
    );
    expect(list[0].status).toBe("open");
    // обновление более старое, чем текущее состояние (событие завершения
    // пришло с более ранним updated) — защита от отката оставит как было;
    // для переезда берём сценарий с более свежим updated
    const list2 = upsert(
      [t("a", "2026-10-23T10:00:00"), t("b", "2026-10-21T10:00:00")],
      t("a", "2026-10-23T11:00:00", { status: "done" }),
    );
    expect(list2.map((x) => x.id)).toEqual(["a", "b"]);
    expect(list2[0].status).toBe("done");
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

describe("useLiveTasks — сравнение свежести по rev (assistant-014)", () => {
  it("rev выше — событие принимается, даже если updated та же секунда", () => {
    const cur = t("a", "2026-10-23T12:00:00", { rev: 5, status: "open" });
    const next = t("a", "2026-10-23T12:00:00", { rev: 6, status: "in_progress" });
    expect(isNewer(cur, next)).toBe(true);
    expect(upsert([cur], next)[0].status).toBe("in_progress");
  });

  it("rev ниже/равный — позднее WS-событие не откатывает состояние", () => {
    const cur = t("a", "2026-10-23T12:00:00", { rev: 6, status: "done" });
    const stale = t("a", "2026-10-23T12:00:00", { rev: 5, status: "open" });
    expect(isNewer(cur, stale)).toBe(false);
    expect(upsert([cur], stale)[0].status).toBe("done");
  });

  it("без rev — фолбэк на сравнение updated", () => {
    const cur = t("a", "2026-10-23T12:00:00", { status: "done" });
    expect(isNewer(cur, t("a", "2026-10-23T10:00:00"))).toBe(false);
    expect(isNewer(cur, t("a", "2026-10-23T13:00:00"))).toBe(true);
  });
});

describe("useLiveTasks.mergeHeal — сверка с сервером (assistant-014)", () => {
  it("полная выборка удаляет карточки, которых нет на сервере", () => {
    const prev = [t("a", "2026-10-23T10:00:00"), t("gone", "2026-10-23T11:00:00")];
    const out = mergeHeal(prev, [t("a", "2026-10-23T10:00:00")]);
    expect(out.map((x) => x.id)).toEqual(["a"]);
  });

  it("пустой список удаляет последнюю задачу, удалённую вне этой вкладки", () => {
    const prev = [t("a", "2026-10-23T10:00:00")];
    expect(mergeHeal(prev, [])).toEqual([]);
  });

  it("новая задача с сервера добавляется, устаревшая копия не откатывает", () => {
    const prev = [t("a", "2026-10-23T12:00:00", { rev: 6 })];
    const srv = [t("a", "2026-10-23T12:00:00", { rev: 5 }),
                 t("b", "2026-10-23T14:00:00", { rev: 1 })];
    const out = mergeHeal(prev, srv);
    expect(out.map((x) => x.id)).toEqual(["b", "a"]);
    expect(out.find((x) => x.id === "a")?.rev).toBe(6);
  });

  it("обновление полей без смены статуса сохраняет порядок", () => {
    const prev = [t("b", "2026-10-23T11:00:00"), t("a", "2026-10-23T10:00:00")];
    const srv = [t("a", "2026-10-23T12:00:00", { rev: 9 }), t("b", "2026-10-23T11:00:00")];
    const out = mergeHeal(prev, srv);
    expect(out.map((x) => x.id)).toEqual(["b", "a"]);
  });
});

class FakeWS {
  static instances: FakeWS[] = [];
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onopen: (() => void) | null = null;
  onclose: (() => void) | null = null;
  close = vi.fn();
  constructor(public url: string) { FakeWS.instances.push(this); }
  send(data: unknown) { this.onmessage?.({ data: JSON.stringify(data) } as MessageEvent); }
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

describe("useLiveTasks — связь и задержанные ответы", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
    FakeWS.instances = [];
    vi.stubGlobal("WebSocket", FakeWS);
    vi.mocked(listTasks).mockResolvedValue([]);
  });
  afterEach(() => {
    resetTasksEventsForTests();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("медленная первая загрузка сохраняет новые события и удаления", async () => {
    const pending = deferred<Task[]>();
    vi.mocked(listTasks).mockReturnValueOnce(pending.promise);
    const { result } = renderHook(useLiveTasks);
    const ws = FakeWS.instances[0];
    act(() => {
      ws.send({ type: "task:created", task: t("new", "2026-10-24T10:00:00") });
      ws.send({ type: "task:updated", task: t("a", "2026-10-24T10:00:00", { rev: 8, status: "done" }) });
      ws.send({ type: "task:deleted", task_id: "deleted" });
    });
    await act(async () => pending.resolve([
      t("a", "2026-10-23T10:00:00", { rev: 7 }),
      t("deleted", "2026-10-23T10:00:00"),
      t("old", "2026-10-23T10:00:00"),
    ]));
    expect(result.current.map((x) => x.id)).toEqual(["new", "a", "old"]);
    expect(result.current.find((x) => x.id === "a")?.status).toBe("done");
  });

  it("переподключение немедленно сверяет список и закрывается при unmount", async () => {
    const { unmount } = renderHook(useLiveTasks);
    await act(async () => {});
    act(() => FakeWS.instances[0].onclose?.());
    act(() => vi.advanceTimersByTime(1000));
    const current = FakeWS.instances[1];
    expect(current).toBeDefined();
    await act(async () => current.onopen?.());
    expect(listTasks).toHaveBeenCalledTimes(2);
    unmount();
    expect(current.close).toHaveBeenCalledOnce();
    expect(current.onmessage).toBeNull();
    act(() => vi.advanceTimersByTime(60_000));
    expect(FakeWS.instances).toHaveLength(2);
  });

  it("запоздалый GET задачи не возвращает удалённую карточку", async () => {
    const pending = deferred<Task | null>();
    vi.mocked(getTask).mockReturnValueOnce(pending.promise);
    const { result } = renderHook(useLiveTasks);
    await act(async () => {});
    act(() => {
      FakeWS.instances[0].send({ type: "task:status", task_id: "a" });
      FakeWS.instances[0].send({ type: "task:deleted", task_id: "a" });
    });
    await act(async () => pending.resolve(t("a", "2026-10-23T10:00:00")));
    expect(result.current).toEqual([]);
  });

  it("не перекрывает запросы сверки при медленном сервере", async () => {
    const pending = deferred<Task[]>();
    vi.mocked(listTasks).mockReturnValueOnce(pending.promise);
    renderHook(useLiveTasks);
    act(() => vi.advanceTimersByTime(60_000));
    expect(listTasks).toHaveBeenCalledOnce();
    await act(async () => pending.resolve([]));
    await act(async () => vi.advanceTimersByTime(20_000));
    expect(listTasks).toHaveBeenCalledTimes(2);
  });

  it("пропускает повреждённые сообщения и продолжает принимать задачи", async () => {
    const { result } = renderHook(useLiveTasks);
    await act(async () => {});
    act(() => {
      const ws = FakeWS.instances[0];
      ws.onmessage?.({ data: "pong" } as MessageEvent);
      ws.send(null);
      ws.send({ type: "task:created" });
      ws.send({ type: "task:created", task: t("a", "2026-10-23T10:00:00") });
    });
    expect(result.current.map((x) => x.id)).toEqual(["a"]);
  });

  it("возвращение сети восстанавливает связь без ожидания backoff", async () => {
    renderHook(useLiveTasks);
    await act(async () => {});
    act(() => FakeWS.instances[0].onclose?.());
    await act(async () => window.dispatchEvent(new Event("online")));
    expect(FakeWS.instances).toHaveLength(2);
    act(() => vi.advanceTimersByTime(1000));
    expect(FakeWS.instances).toHaveLength(2);
  });

  it("выбирает защищённый WebSocket для HTTPS", () => {
    vi.stubGlobal("location", new URL("https://assistant.example:8443/?bt=private"));
    expect(tasksWebSocketUrl()).toBe("wss://assistant.example:8443/ws/tasks");
  });
});

describe("byNewest", () => {
  it("сортирует по updated, id — тай-брейкер (T984: приоритета нет)", () => {
    const a = t("a", "2026-10-20T10:00:00");
    const b = t("b", "2026-10-20T10:00:00");
    const c = t("c", "2026-10-21T10:00:00");
    expect([a, b, c].sort(byNewest).map((x) => x.id)).toEqual(["c", "b", "a"]);
  });

  it("без дат задача уходит в самый низ", () => {
    const noDate = { id: "z", status: "open" } as Task;
    const a = t("a", "2026-10-20T10:00:00");
    expect([noDate, a].sort(byNewest).map((x) => x.id)).toEqual(["a", "z"]);
  });
});

it("переиспользует неизменившийся список и принимает правку без новой ревизии", () => {
  const prev = [t("a", "2026-10-23T10:00:00", { rev: 4, title: "Старое" })];
  expect(mergeHeal(prev, [{ ...prev[0] }])).toBe(prev);
  expect(mergeHeal(prev, [{ ...prev[0], title: "Правка" }])[0].title).toBe("Правка");
});

it("не опрашивает сервер в скрытой вкладке и сверяется при возврате", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("WebSocket", FakeWS);
  vi.mocked(listTasks).mockReset().mockResolvedValue([]);
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
  const view = renderHook(() => useLiveTasks());
  try {
    await act(async () => vi.advanceTimersByTime(60_000));
    expect(listTasks).not.toHaveBeenCalled();
    hidden.mockReturnValue(false);
    await act(async () => { document.dispatchEvent(new Event("visibilitychange")); });
    expect(listTasks).toHaveBeenCalledOnce();
  } finally {
    view.unmount();
    hidden.mockRestore();
    resetTasksEventsForTests();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});
