import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import StagesPanel from "./StagesPanel";
import type { StageInfo } from "../types";

// Фаза 12 (T384): прогресс retry-цикла этапа виден в DAG-мониторе —
// узел этапа с retry_count>0 показывает бейдж «↻N/M».

vi.mock("../api", () => ({
  listStages: vi.fn(),
  getQuality: vi.fn().mockResolvedValue({
    task_id: "t1", checks: [], rework_count: 0, max_rework: 3,
    all_passed: false, blocking: [],
  }),
  decideStage: vi.fn(),
  setQualityResult: vi.fn(),
}));

import { listStages } from "../api";

const stage = (extra: Partial<StageInfo>): StageInfo =>
  ({
    id: "s1", name: "реализация", status: "in_progress", deps: [],
    ready: true, type: "agent", ...extra,
  }) as StageInfo;

beforeEach(() => {
  vi.mocked(listStages).mockReset();
});

describe("StagesPanel — retry-прогресс этапа (Фаза 12)", () => {
  it("показывает ↻N/M у этапа с retry_count > 0", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "t1", stages: [stage({ retry_count: 2, max_retries: 3 })],
    });
    render(<StagesPanel taskId="t1" onSelect={vi.fn()} />);
    await screen.findByText(/↻2\/3/);
  });

  it("не показывает бейдж, если повторов не было", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "t1", stages: [stage({ retry_count: 0, max_retries: 3 })],
    });
    render(<StagesPanel taskId="t1" onSelect={vi.fn()} />);
    await screen.findAllByText(/реализация/);
    expect(screen.queryByText(/↻/)).toBeNull();
  });
});

// T508: по этапам видно, что конкретно выполняется — текст этапа
// (listStages → overview text) показан списком под DAG и в подсказке узла.
describe("StagesPanel — текст этапа (T508)", () => {
  it("показывает текст этапа в списке под DAG", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "t1",
      stages: [stage({ text: "Перенести отчёт на новый движок" })],
    });
    render(<StagesPanel taskId="t1" onSelect={vi.fn()} />);
    await screen.findAllByText(/Перенести отчёт на новый движок/);
  });

  it("не ломается, если у этапа нет текста", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "t1", stages: [stage({})],
    });
    render(<StagesPanel taskId="t1" onSelect={vi.fn()} />);
    await screen.findAllByText(/реализация/);
  });
});
