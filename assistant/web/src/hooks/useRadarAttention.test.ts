import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useRadarAttention } from "./useRadarAttention";
import { resetTasksEventsForTests } from "../tasksEvents";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(),
  tasksWebSocketUrl: vi.fn(() => "ws://test/ws/tasks"),
}));

class FakeWS {
  static instances: FakeWS[] = [];
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: (() => void) | null = null;
  close = vi.fn();
  constructor(public url: string) { FakeWS.instances.push(this); }
  emit(data: unknown) {
    this.onmessage?.({ data: JSON.stringify(data) } as MessageEvent);
  }
}

const sigEvent = (over: Record<string, unknown> = {}) => ({
  type: "radar:signal",
  signal: {
    signal_id: "S0007",
    source: "monitoring",
    event_type: "alert",
    subject_ref: "oms:errors",
    severity: "urgent",
    evidence_refs: ["error rate 42%"],
    ...over,
  },
});

describe("useRadarAttention — тост urgent-сигнала (ревью T1502, F001)", () => {
  beforeEach(() => { FakeWS.instances = []; vi.stubGlobal("WebSocket", FakeWS); });
  afterEach(() => { resetTasksEventsForTests(); vi.unstubAllGlobals(); });

  it("urgent-сигнал показывает тост с заголовком и первым evidence", () => {
    const { result } = renderHook(() => useRadarAttention());
    act(() => FakeWS.instances[0].emit(sigEvent()));
    expect(result.current.notice?.id).toBe("S0007");
    expect(result.current.notice?.title).toBe("oms:errors");
    expect(result.current.notice?.evidence).toBe("error rate 42%");
  });

  it("informational и needs_investigation не пушатся", () => {
    const { result } = renderHook(() => useRadarAttention());
    act(() => FakeWS.instances[0].emit(sigEvent({ severity: "informational" })));
    act(() => FakeWS.instances[0].emit(sigEvent({ signal_id: "S0008", severity: "needs_investigation" })));
    expect(result.current.notice).toBeNull();
  });

  it("повтор того же сигнала не дребезжит", () => {
    const { result } = renderHook(() => useRadarAttention());
    act(() => FakeWS.instances[0].emit(sigEvent()));
    const first = result.current.notice;
    act(() => FakeWS.instances[0].emit(sigEvent()));
    expect(result.current.notice).toBe(first);
  });

  it("чужой тип события игнорируется", () => {
    const { result } = renderHook(() => useRadarAttention());
    act(() => FakeWS.instances[0].emit({ type: "chief:updated", entry: { id: "x", status: "WAITING_OWNER" } }));
    expect(result.current.notice).toBeNull();
  });

  it("dismissNotice скрывает тост", () => {
    const { result } = renderHook(() => useRadarAttention());
    act(() => FakeWS.instances[0].emit(sigEvent()));
    act(() => result.current.dismissNotice());
    expect(result.current.notice).toBeNull();
  });
});

describe("useRadarAttention — общее WS-соединение (R002, аудит T2212)", () => {
  beforeEach(() => { FakeWS.instances = []; vi.stubGlobal("WebSocket", FakeWS); });
  afterEach(() => { resetTasksEventsForTests(); vi.unstubAllGlobals(); });

  it("два подписчика используют одно соединение, а не дубли", () => {
    const a = renderHook(() => useRadarAttention());
    const b = renderHook(() => useRadarAttention());
    expect(FakeWS.instances).toHaveLength(1);
    act(() => FakeWS.instances[0].emit(sigEvent()));
    expect(a.result.current.notice?.id).toBe("S0007");
    expect(b.result.current.notice?.id).toBe("S0007");
  });

  it("последний отказ от подписки закрывает сокет", () => {
    const a = renderHook(() => useRadarAttention());
    const b = renderHook(() => useRadarAttention());
    expect(FakeWS.instances).toHaveLength(1);
    a.unmount();
    expect(FakeWS.instances[0].close).not.toHaveBeenCalled();
    b.unmount();
    expect(FakeWS.instances[0].close).toHaveBeenCalledOnce();
    expect(FakeWS.instances[0].onmessage).toBeNull();
  });
});
