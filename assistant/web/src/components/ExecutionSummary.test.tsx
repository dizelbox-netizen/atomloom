import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ExecutionSummary from "./ExecutionSummary";
import { setExecutionBudget, type TaskCost } from "../api";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(), setExecutionBudget: vi.fn(),
}));

const cost = (extra = {}): TaskCost => ({
  task_id: "task", ok: true, status: "open", budget: {},
  time: { queue_s: 10, work_s: 5, owner_wait_s: 0, model_s: 0, tool_and_other_s: 5 },
  coverage: { proxy_requests: 0, unattributed_requests: 0, engine_usage_known: false,
    cli_usage_complete: false, history_available: true },
  execution: { source: "engine", run_count: 1, usage_known: false, runs: [],
    totals: { model_calls: 2, tool_calls: 3, input: 10, output: 5, blocked_repeats: 1 } },
  recovery: { pending_count: 1, verified_count: 2 }, ...extra,
} as TaskCost);

beforeEach(() => vi.clearAllMocks());

describe("ExecutionSummary", () => {
  it("показывает неизвестные затраты и действия, требующие сверки", () => {
    render(<ExecutionSummary cost={cost()} />);
    expect(screen.getByText(/Нет атрибутированных данных/)).toBeInTheDocument();
    expect(screen.getByText(/Токены части вызовов движка неизвестны/)).toBeInTheDocument();
    expect(screen.getByText(/подтверждено 2, требуют сверки 1/)).toBeInTheDocument();
    expect(screen.getByText(/остановлено повторов: 1/)).toBeInTheDocument();
  });

  it("сохраняет выбранные лимиты для следующей попытки", async () => {
    vi.mocked(setExecutionBudget).mockResolvedValue({ task_id: "task", budget: { max_llm_calls: 4 }, budget_scope: "engine" });
    render(<ExecutionSummary cost={cost()} />);
    fireEvent.click(screen.getByText("Лимиты встроенного движка"));
    fireEvent.change(screen.getByLabelText("Вызовы модели"), { target: { value: "4" } });
    fireEvent.click(screen.getByRole("button", { name: "Сохранить лимиты" }));
    await waitFor(() => expect(setExecutionBudget).toHaveBeenCalledWith("task", { max_llm_calls: 4 }));
    expect(await screen.findByRole("status")).toHaveTextContent("Лимиты сохранены");
  });

  it("не меняет лимиты работающей попытки", () => {
    render(<ExecutionSummary cost={cost({ status: "in_progress" })} />);
    fireEvent.click(screen.getByText("Лимиты встроенного движка"));
    expect(screen.getByRole("button", { name: "Сохранить лимиты" })).toBeDisabled();
    expect(setExecutionBudget).not.toHaveBeenCalled();
  });

  it("сохраняет введённые значения и показывает отказ API", async () => {
    vi.mocked(setExecutionBudget).mockRejectedValue(new Error("Попытка уже запущена"));
    render(<ExecutionSummary cost={cost()} />);
    fireEvent.click(screen.getByText("Лимиты встроенного движка"));
    fireEvent.change(screen.getByLabelText("Вызовы модели"), { target: { value: "4" } });
    fireEvent.click(screen.getByRole("button", { name: "Сохранить лимиты" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Попытка уже запущена");
    expect(screen.getByLabelText("Вызовы модели")).toHaveValue(4);
  });
});
