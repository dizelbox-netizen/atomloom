import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DiagnosticsPanel from "./DiagnosticsPanel";
import { getHealth, getQualityDashboard, type Health } from "../api";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(),
  getHealth: vi.fn(),
  getLlmMetrics: vi.fn().mockResolvedValue({}),
  getSystemStatus: vi.fn().mockResolvedValue({
    orchestrator: { enabled: true, autoscale: true, agents: {} },
    cache: { entries: 0 }, learning: { events: 0 },
  }),
  listAgentProfiles: vi.fn().mockResolvedValue({ profiles: {} }),
  listHarness: vi.fn().mockResolvedValue({ adapters: [] }),
  getSettings: vi.fn().mockResolvedValue({}),
  getQualityDashboard: vi.fn().mockResolvedValue(null),
  listTasks: vi.fn().mockResolvedValue([]),
  listGrants: vi.fn().mockResolvedValue({ grants: [] }),
}));

describe("DiagnosticsPanel — готовность моделей", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getQualityDashboard).mockResolvedValue(null as never);
  });

  it("показывает причину недоступности и отличие от настроенной модели", async () => {
    vi.mocked(getHealth).mockResolvedValue({
      ok: true, engine_ready: false, adviser_ready: true,
      llm_readiness: {
        exec: { state: "UNAVAILABLE", reason: "anthropic/m: ANTHROPIC_API_KEY не задан",
          configured: true, available: false, pairs: [] },
        adviser: { state: "DEGRADED", reason: "ollama/m: нет свежих подтверждённых вызовов",
          configured: true, available: true, pairs: [] },
      },
    } as unknown as Health);
    render(<DiagnosticsPanel onClose={() => {}} />);
    const region = await screen.findByRole("region", { name: "Готовность моделей" });
    expect(within(region).getByText("Исполнитель подзадач: Недоступен")).toBeInTheDocument();
    expect(within(region).getByText(/ANTHROPIC_API_KEY не задан/)).toBeInTheDocument();
    expect(within(region).getByText(/нет свежих подтверждённых вызовов/)).toBeInTheDocument();
    expect(within(region).getByText(/Обычные задачи выполняют агенты очереди/)).toBeInTheDocument();
  });

  it("совместим с сервером, который ещё не отдаёт llm_readiness", async () => {
    vi.mocked(getHealth).mockResolvedValue({ ok: true } as Health);
    render(<DiagnosticsPanel onClose={() => {}} />);
    expect(await screen.findByText("Качество очереди (14 дней)")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Готовность моделей" })).not.toBeInTheDocument();
  });

  it("показывает знаменатели, неизвестные попытки и покрытие проверками", async () => {
    vi.mocked(getHealth).mockResolvedValue({ ok: true } as Health);
    vi.mocked(getQualityDashboard).mockResolvedValue({
      window_days: 14, done: 10, reopened: 7, reopened_tasks: 2,
      reopen_denominator: 10, reopen_rate: 0.2,
      first_try_rate: 0.75, first_try_done: 6, first_try_measured: 8,
      first_try_unknown: 2, avg_attempts: 1.5, done_time_estimated: 1,
      blocked: 0, blocked_share: 0, median_solve_s: 120, solved_measured: 8,
      false_completion_rate: null, checked_done: 0, unchecked_done: 10,
      check_coverage: 0, trend: [{ day: "2026-11-17", done: 10 }],
      data_quality: { history_missing_tasks: 2, history_capped_tasks: 1,
        history_invalid_tasks: 0, done_time_unknown: 0, result_read_errors: 0 },
    });
    render(<DiagnosticsPanel onClose={() => {}} />);
    const panel = await screen.findByTestId("diag-quality");
    expect(await within(panel).findByText("20.0 % (2/10 задач)")).toBeInTheDocument();
    expect(within(panel).getByText("75.0 % (6/8)")).toBeInTheDocument();
    expect(within(panel).getByText("0.0 % (0/10)")).toBeInTheDocument();
    expect(within(panel).getByText(/первый запуск неизвестен: 2 завершений/)).toBeInTheDocument();
    expect(within(panel).getByText(/Наличие отчёта и ожидание ревью не считаются проверкой/)).toBeInTheDocument();
    expect(within(panel).getByTitle("2026-11-17 МСК: завершено 10")).toBeInTheDocument();
  });

  it("не превращает отсутствие данных в нулевой процент возвратов", async () => {
    vi.mocked(getHealth).mockResolvedValue({ ok: true } as Health);
    vi.mocked(getQualityDashboard).mockResolvedValue({ window_days: 14,
      done: 0, reopened: 0, reopen_rate: null, blocked: 0, blocked_share: 0,
      median_solve_s: null, solved_measured: 0, trend: [] });
    render(<DiagnosticsPanel onClose={() => {}} />);
    const label = await screen.findByText("Возвраты после завершения");
    expect(within(label.parentElement!).getByText("нет данных")).toBeInTheDocument();
  });
});
