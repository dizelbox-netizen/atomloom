import { describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import TaskBoard from "./TaskBoard";
import type { Task } from "../types";

function mk(id: string, partial: Partial<Task>): Task {
  return {
    id,
    status: "open",
    created: "2026-11-14T10:00:00",
    updated: "2026-11-14T10:00:00",
    text: "тело",
    ...partial,
  } as Task;
}

const tasks: Task[] = [
  mk("2026-11-14-T101", { status: "open", title: "Починить композер", text: "" }),
  mk("2026-11-14-T102", { status: "done", title: "Анализ погоды", text: "" }),
];

// Поиск и сортировка по списку убраны (поручение владельца 16.11:
// контролы избыточны) — остался сброс фильтра одной кнопкой.
describe("TaskBoard — фильтры и сброс", () => {
  it("контролы поиска и сортировки не отображаются", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={vi.fn()} />);
    expect(screen.queryByLabelText("Поиск по задачам")).toBeNull();
    expect(screen.queryByLabelText("Сортировка задач")).toBeNull();
  });

  it("сброс возвращает дефолтный фильтр «Актуальные»", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={vi.fn()} />);
    // уходим с дефолтного фильтра на «Все»
    fireEvent.click(screen.getByRole("button", { name: /^Все/ }));
    expect(screen.getByText("Починить композер")).toBeTruthy();
    fireEvent.click(screen.getByText("Сбросить"));
    expect(screen.queryByText("Сбросить")).toBeNull();
  });
});
