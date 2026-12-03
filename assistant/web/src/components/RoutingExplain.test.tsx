import { render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import RoutingExplain from "./RoutingExplain";
import { getTaskRouting, type TaskRoutingDecision } from "../api";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(),
  getTaskRouting: vi.fn(),
}));

const decision: TaskRoutingDecision = {
  schema_version: 1,
  task_id: "t1",
  mode: "shadow",
  policy_version: "routing-policy-1",
  task_class: "code",
  selected: { provider: "local", model: "m", score: 1.5 },
  reason: "класс code; выбран local/m — лучший score",
  candidates: [
    { provider: "local", model: "m", score: 1.5 },
    { provider: "ext", model: "m", score: null, blocked: ["data_policy: внешнему провайдеру нельзя"] },
  ],
};

beforeEach(() => {
  vi.mocked(getTaskRouting).mockReset();
});

describe("RoutingExplain", () => {
  it("показывает выбор модели, reason и отсеянных скрывает до раскрытия", async () => {
    vi.mocked(getTaskRouting).mockResolvedValue(decision);
    render(<RoutingExplain taskId="t1" />);
    await waitFor(() => {
      expect(screen.getAllByText(/local\/m/).length).toBeGreaterThanOrEqual(1);
      expect(screen.getByText(/класс code/)).toBeInTheDocument();
      expect(screen.getByText(/shadow/)).toBeInTheDocument();
    });
    expect(screen.getByText(/Отсеяно фильтрами: 1/)).toBeInTheDocument();
    expect(screen.queryByText(/data_policy/)).not.toBeInTheDocument();
  });

  it("нет записи (404) — блок не рисуется", async () => {
    vi.mocked(getTaskRouting).mockRejectedValue(
      new Error("нет записи маршрутизации для задачи"));
    const container = render(<RoutingExplain taskId="t1" />).container;
    await waitFor(() => expect(container.firstChild).toBeNull());
  });

  it("ошибка загрузки — понятное состояние с текстом", async () => {
    vi.mocked(getTaskRouting).mockRejectedValue(new Error("boom"));
    const container = render(<RoutingExplain taskId="t1" />).container;
    await waitFor(() => {
      expect(screen.getByText(/ошибка загрузки/)).toBeInTheDocument();
    });
    expect(container.firstChild).not.toBeNull();
  });
});
