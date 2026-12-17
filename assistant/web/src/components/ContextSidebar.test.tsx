import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import ContextSidebar from "./ContextSidebar";

vi.mock("../api", () => ({
  getContext: vi.fn().mockResolvedValue([]),
  getHealth: vi.fn().mockResolvedValue({
    agent_alive: true,
    stuck_tasks: { total: 3, expired_lease: ["t1"], backoff: ["t2", "t3"], no_lease: [] },
  }),
}));
vi.mock("../tasksEvents", () => ({ subscribeTasksEvents: () => () => {} }));
vi.mock("../hooks/useTheme", () => ({ useTheme: () => ({ mode: "light", setMode: vi.fn() }) }));

it("показывает каждую причину в своей строке и открывает диагностику", async () => {
  const navigate = vi.fn();
  render(<ContextSidebar tasks={[]} page={null} onOpenTask={vi.fn()} onOpenPage={navigate} />);
  const alert = await screen.findByTitle("Открыть диагностику");
  expect(alert).toHaveAccessibleName(/Зависло\s*3.*Открыть диагностику/);
  const rows = within(alert);
  expect(rows.getByText("Аренда истекла").parentElement).toHaveTextContent("1");
  expect(rows.getByText("Повторные попытки").parentElement).toHaveTextContent("2");
  expect(rows.queryByText("Без аренды")).toBeNull();
  fireEvent.click(alert);
  expect(navigate).toHaveBeenCalledWith("diagnostics");
});
