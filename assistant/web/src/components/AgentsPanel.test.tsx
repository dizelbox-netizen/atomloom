import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import AgentsPanel from "./AgentsPanel";
import { getHealth } from "../api";

vi.mock("../api", () => ({
  getHealth: vi.fn(),
}));

describe("AgentsPanel (фаза C)", () => {
  it("показывает карточки агентов с разделением состояний", async () => {
    vi.mocked(getHealth).mockResolvedValue({
      ok: true,
      orchestrator: {
        enabled: true,
        autoscale: true,
        open_tasks: 1,
        agents: {
          claude: { enabled: true, active: 1, alive_slots: [0, 1], desired_slots: [0], caps: ["mcp"], load: 0.5 },
          opencode: { enabled: false, active: 0, alive_slots: [], desired_slots: [], caps: ["bash"], load: 0 },
        },
      },
    } as never);
    render(<AgentsPanel onClose={vi.fn()} onOpenDiagnostics={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Claude")).toBeTruthy());
    expect(screen.getByText("OpenCode")).toBeTruthy();
    expect(screen.getByText("Решает задачи")).toBeTruthy();
    expect(screen.getByText("Выключен")).toBeTruthy();
    expect(screen.getByText("Новые задачи не берёт")).toBeTruthy();
  });
});

it("открывает текущую задачу по названию", async () => {
  const open = vi.fn();
  vi.mocked(getHealth).mockResolvedValue({ leases: {
    "2026-12-15-T123": { agent: "claude#1", started: "2026-12-15T11:00:00", stale: false },
  }} as never);
  render(<AgentsPanel onClose={vi.fn()} onOpenDiagnostics={vi.fn()} onOpenTask={open}
    tasks={[{ id: "2026-12-15-T123", text: "Сверить данные", status: "in_progress", tags: [] }]} />);
  (await screen.findByRole("button", { name: /Сверить данные/ })).click();
  expect(open).toHaveBeenCalledWith("2026-12-15-T123");
});
