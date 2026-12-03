/** Тесты RadarPanel (промпт 03/30, T1502): loading/empty/error состояния,
 *  список сигналов с важностью, degraded-источник виден явно, действия. */
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import RadarPanel from "./RadarPanel";
import type { RadarSignal, RadarStatus } from "../api";

const signalsMock = vi.fn();
const statusMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    getRadarSignals: (...a: unknown[]) => signalsMock(...(a as [])),
    getRadarStatus: () => statusMock(),
    postRadarDetect: vi.fn().mockResolvedValue({ created: [], ran_at: "" }),
    dismissRadarSignal: vi.fn(),
    snoozeRadarSignal: vi.fn(),
    createTaskFromRadarSignal: vi.fn(),
  };
});

const SIGNAL: RadarSignal = {
  schema_version: "1",
  signal_id: "S0001",
  source: "metrics",
  source_event_id: "",
  event_type: "metric_anomaly",
  category: "anomaly",
  subject_ref: "oms:errors",
  severity: "needs_investigation",
  observed_at: "2026-11-30T12:00:00Z",
  detected_at: "2026-11-30T12:00:00Z",
  evidence_refs: ["error rate=95 при baseline mean=10.00 std=2.00"],
  confidence: 0.6,
  permission_scope: "read",
  dedupe_key: "metrics:abc",
  status: "open",
  task_id: "",
  snooze_until: "",
  count: 3,
  route: "suggest_task",
  decisions: [],
};

const STATUS: RadarStatus = {
  schema_version: "1",
  detectors: [
    { source: "tasks", scope: "waits_owner", threshold: 24, cooldown_s: 3600, enabled: true },
  ],
  sources: [
    { source: "chatzone", last_event_at: "2026-11-30T12:00:00Z", age_s: 60, degraded: true },
  ],
  checked_at: "2026-11-30T12:00:00Z",
};

beforeEach(() => {
  signalsMock.mockReset().mockResolvedValue({ schema_version: "1", total: 1, items: [SIGNAL] });
  statusMock.mockReset().mockResolvedValue(STATUS);
});

describe("RadarPanel", () => {
  it("показывает сигнал: важность, источник, свидетельство, кратность", async () => {
    render(<RadarPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/error rate=95/)).toBeTruthy());
    expect(screen.getByText("нужно проверить")).toBeTruthy();
    expect(screen.getByText(/×3/)).toBeTruthy();
  });

  it("показывает degraded-источник явно, а не «всё в порядке»", async () => {
    render(<RadarPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/● degraded/)).toBeTruthy());
    expect(screen.getByText(/chatzone/)).toBeTruthy();
  });

  it("empty-состояние: сигналов нет", async () => {
    signalsMock.mockResolvedValue({ schema_version: "1", total: 0, items: [] });
    render(<RadarPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Сигналов нет/)).toBeTruthy());
  });

  it("error-состояние при сбое загрузки", async () => {
    signalsMock.mockRejectedValue(new Error("boom"));
    render(<RadarPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Не удалось загрузить радар/)).toBeTruthy());
  });

  it("таблица детекторов с порогами", async () => {
    render(<RadarPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Детекторы")).toBeTruthy());
    expect(screen.getByText("waits_owner")).toBeTruthy();
  });
});
