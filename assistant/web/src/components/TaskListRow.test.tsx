import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import TaskListRow from "./TaskListRow";
import type { Task } from "../types";

const base: Task = {
  id: "2026-11-14-T967",
  status: "in_progress",
  tags: [],
  text: "переработка интерфейса",
  assignee: "claude#2",
};

describe("TaskListRow (T967: компактный список)", () => {
  it("показывает номер задачи, название и статус-точку", () => {
    const { container } = render(
      <TaskListRow task={base} selected={false} onSelect={() => {}} />,
    );
    expect(container.textContent).toContain("T967");
    expect(container.textContent).toContain("переработка интерфейса");
    expect(container.querySelector("[title='Решается']")).not.toBeNull();
  });

  it("показывает имя агента у решающейся задачи", () => {
    const { container } = render(
      <TaskListRow task={base} selected={false} onSelect={() => {}} />,
    );
    expect(container.textContent).toContain("Claude");
  });

  it("использует title вместо текста, когда сервер прислал короткое название", () => {
    const { container } = render(
      <TaskListRow
        task={{ ...base, title: "Короткое название" } as Task}
        selected={false}
        onSelect={() => {}}
      />,
    );
    expect(container.textContent).toContain("Короткое название");
    expect(container.textContent).not.toContain("переработка интерфейса");
  });

  it("непрочитанный итог, техническая остановка и ожидание ответа различаются", () => {
    const unread = render(
      <TaskListRow
        task={{ ...base, status: "done" } as Task}
        selected={false}
        unread
        onSelect={() => {}}
      />,
    );
    expect(unread.container.textContent).toContain("новое");
    unread.unmount();
    const blocked = render(
      <TaskListRow
        task={{ ...base, status: "blocked", assignee: undefined } as Task}
        selected={false}
        onSelect={() => {}}
      />,
    );
    expect(blocked.container.textContent).toContain("приостановлена");
    expect(blocked.container.textContent).not.toContain("ждёт вас");
    blocked.unmount();
    const owner = render(<TaskListRow task={{ ...base, status: "waits_owner" } as Task}
      selected={false} onSelect={() => {}} />);
    expect(owner.container.textContent).toContain("ждёт ответа");
  });

  it("счётчик подзадач: готово/всего", () => {
    const { container } = render(
      <TaskListRow
        task={{ ...base, children: ["a", "b", "c"] } as Task}
        selected={false}
        subsDone={2}
        onSelect={() => {}}
      />,
    );
    expect(container.textContent).toContain("2/3");
  });

  it("клик по строке открывает задачу", () => {
    const onSelect = vi.fn();
    const { getByRole } = render(
      <TaskListRow task={base} selected={false} onSelect={onSelect} />,
    );
    getByRole("button").click();
    expect(onSelect).toHaveBeenCalledWith("2026-11-14-T967");
  });

  it("избранное (T3530): звезда вызывает toggle и не открывает задачу", () => {
    const onSelect = vi.fn();
    const onToggleFavorite = vi.fn();
    const { getByTitle } = render(
      <TaskListRow
        task={base}
        selected={false}
        onSelect={onSelect}
        onToggleFavorite={onToggleFavorite}
      />,
    );
    fireEvent.click(getByTitle("В избранное"));
    expect(onToggleFavorite).toHaveBeenCalledWith("2026-11-14-T967");
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("избранное (T3530): избранная задача помечена звёздой", () => {
    const { getByTitle } = render(
      <TaskListRow
        task={base}
        selected={false}
        onSelect={() => {}}
        favorite
        onToggleFavorite={() => {}}
      />,
    );
    expect(getByTitle("Убрать из избранного").textContent).toBe("★");
  });
});
