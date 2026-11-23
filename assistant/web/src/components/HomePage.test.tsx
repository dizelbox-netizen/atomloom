import { describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import HomePage from "./HomePage";
import type { Task } from "../types";

function mk(partial: Partial<Task>): Task {
  return {
    id: "2026-11-14-T001",
    status: "open",
    created: "2026-11-14T10:00:00",
    updated: "2026-11-14T10:00:00",
    text: "тело",
    ...partial,
  } as Task;
}

describe("HomePage (фаза B2)", () => {
  it("показывает заголовок «Чем займёмся?» и сводки по статусам", () => {
    const tasks = [
      mk({ id: "2026-11-14-T011", status: "in_progress", title: "Решается задача", text: "" }),
      mk({ id: "2026-11-14-T012", status: "blocked", title: "Ждёт владельца", text: "" }),
      mk({ id: "2026-11-14-T013", status: "done", title: "Готовый результат", text: "" }),
    ];
    render(
      <HomePage tasks={tasks} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />,
    );
    expect(screen.getByText("Чем займёмся?")).toBeTruthy();
    expect(screen.getByText("В работе")).toBeTruthy();
    expect(screen.getByText("Ждут вашего решения")).toBeTruthy();
    expect(screen.getByText("Недавние результаты")).toBeTruthy();
    expect(screen.getByText("Решается задача")).toBeTruthy();
    expect(screen.getByText("Готовый результат")).toBeTruthy();
  });

  it("клик по задаче из сводки открывает её", () => {
    const onOpen = vi.fn();
    const tasks = [mk({ id: "2026-11-14-T021", status: "done", title: "Готовая", text: "" })];
    render(
      <HomePage tasks={tasks} onOpenTask={onOpen} onOpenTasks={vi.fn()} onCreated={vi.fn()} />,
    );
    fireEvent.click(screen.getByText("Готовая"));
    expect(onOpen).toHaveBeenCalledWith("2026-11-14-T021");
  });
});
