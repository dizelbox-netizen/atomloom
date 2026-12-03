import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import ComputePanel from "./ComputePanel";
import { getComputeJobs, getComputeOperations, getComputeStatus } from "../api";

vi.mock("../api", () => ({
  getComputeStatus: vi.fn(),
  getComputeJobs: vi.fn(),
  getComputeOperations: vi.fn(),
}));

describe("ComputePanel (фича 24, T1521)", () => {
  it("показывает узлы, операции, очередь и пустые состояния", async () => {
    vi.mocked(getComputeStatus).mockResolvedValue({
      workers: [
        {
          id: "win-1", host: "192.168.1.5", os_name: "Windows 11",
          work_types: ["calc", "data"], caps: [], max_jobs: 1, active: 1,
          last_seen: 0, registered: 0, online: true,
        },
      ],
      jobs_by_status: { queued: 1 },
      jobs_total: 2,
      limits: { jobs_per_worker: 4, payload_max_bytes: 1048576, artifact_max_bytes: 8388608, worker_stale_s: 90 },
      work_types: ["calc", "data"],
    });
    vi.mocked(getComputeJobs).mockResolvedValue({
      jobs: [
        {
          id: "j1", type: "data", status: "running", operation: "statistics.summary",
          worker: "win-1", progress: { value: 0.5, message: "половина" }, created: 0,
        },
        {
          id: "j2", type: "data", status: "failed", operation: "statistics.summary",
          worker: "win-1", error: "timeout", created: 0,
        },
      ],
    });
    vi.mocked(getComputeOperations).mockResolvedValue({
      operations: {
        "math.calculate": { version: "1", required: ["expression"] },
        "statistics.summary": { version: "1", required: ["numbers"] },
      },
    });

    render(<ComputePanel onClose={vi.fn()} />);

    await waitFor(() => expect(screen.getAllByText("win-1").length).toBeGreaterThan(0));
    expect(screen.getByText("Windows 11")).toBeTruthy();
    expect(screen.getByText("на связи")).toBeTruthy();
    expect(screen.getAllByText("1 / 1").length).toBeGreaterThan(0); // слоты
    expect(screen.getByText("math.calculate v1")).toBeTruthy();
    expect(screen.getByText("statistics.summary v1")).toBeTruthy();
    expect(screen.getByText("выполняется")).toBeTruthy();
    expect(screen.getByText("ошибка")).toBeTruthy();
    expect(screen.getByText("половина")).toBeTruthy(); // прогресс от воркера
    expect(screen.getByText("Payload задания")).toBeTruthy();
  });

  it("пустой кластер — empty state без фиктивных данных", async () => {
    vi.mocked(getComputeStatus).mockResolvedValue({
      workers: [], jobs_by_status: {}, jobs_total: 0,
      limits: { jobs_per_worker: 4, payload_max_bytes: 1, artifact_max_bytes: 1, worker_stale_s: 90 },
      work_types: [],
    });
    vi.mocked(getComputeJobs).mockResolvedValue({ jobs: [] });
    vi.mocked(getComputeOperations).mockResolvedValue({ operations: {} });

    render(<ComputePanel onClose={vi.fn()} />);

    await waitFor(() => expect(screen.getByText("Вычислительных узлов нет")).toBeTruthy());
    expect(screen.getByText("Заданий нет")).toBeTruthy();
    expect(screen.getByText("Реестр операций пуст.")).toBeTruthy();
  });

  it("ошибка загрузки — понятное состояние ошибки", async () => {
    vi.mocked(getComputeStatus).mockRejectedValue(new Error("backend down"));
    render(<ComputePanel onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
    expect(screen.getByText(/backend down/)).toBeTruthy();
  });
});
