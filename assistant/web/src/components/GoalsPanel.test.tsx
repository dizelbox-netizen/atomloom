/** Тесты GoalsPanel (промпт 01/30, T1501): loading/empty/error состояния,
 *  карточка цели с прогрессом «не подтверждено», пауза через API-моки. */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import GoalsPanel from "./GoalsPanel";
import type { Goal } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    listGoals: (...a: unknown[]) => listMock(...(a as [])),
    goalAction: (...a: unknown[]) => actionMock(...(a as [])),
  };
});

const GOAL: Goal = {
  schema_version: 1,
  goal_id: "g-abc12345",
  revision: 2,
  title: "Уменьшить p95 latency oms-сервиса на 25%",
  success_metric: { criterion_id: "m1", direction: "decrease", unit: "ms" },
  baseline: 400,
  target: 300,
  max_iterations: 3,
  allowed_actions: ["task.create"],
  status: "active",
  run: {
    run_id: "gr-11111111",
    goal_id: "g-abc12345",
    stage: "executing",
    iteration: 1,
    task_ids: ["2026-12-01-T001"],
    evidence_refs: [],
    last_evaluation: null,
    next_action: "выполнить этап итерации и измерить метрику",
  },
  progress: null,
  last_evaluation: null,
} as unknown as Goal;

beforeEach(() => {
  listMock.mockReset().mockResolvedValue({ goals: [GOAL] });
  actionMock.mockReset().mockResolvedValue({ ...GOAL, status: "paused" });
});

describe("GoalsPanel", () => {
  it("пустой список — подсказка, а не ошибка", async () => {
    listMock.mockResolvedValue({ goals: [] });
    render(<GoalsPanel />);
    await waitFor(() =>
      expect(screen.getByText(/Целей пока нет/i)).toBeTruthy());
  });

  it("ошибка загрузки видна пользователю", async () => {
    listMock.mockRejectedValue(new Error("сеть недоступна"));
    render(<GoalsPanel />);
    await waitFor(() =>
      expect(screen.getByText(/сеть недоступна/)).toBeTruthy());
  });

  it("карточка цели: недоступное измерение — «не подтверждено», не проценты", async () => {
    const { container } = render(<GoalsPanel />);
    await waitFor(() =>
      expect(container.textContent).toContain("p95 latency"));
    expect(container.textContent).toContain("прогресс: не подтверждено");
    expect(container.textContent).not.toMatch(/прогресс: \d+%/);
    expect(container.textContent).toContain("итерация 1/3");
  });

  it("пауза вызывает goalAction и обновляет статус", async () => {
    render(<GoalsPanel />);
    fireEvent.click(await screen.findByText(/p95 latency/i));
    const btn = await screen.findByText("Пауза");
    fireEvent.click(btn);
    await waitFor(() =>
      expect(actionMock).toHaveBeenCalledWith("g-abc12345", "pause"));
    await waitFor(() =>
      expect(screen.getByText(/приостановлена/)).toBeTruthy());
  });
});
