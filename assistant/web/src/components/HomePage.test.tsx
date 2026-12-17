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

describe("Главная", () => {
  it("показывает задачи и результаты без формы создания", () => {
    const tasks = [
      mk({ id: "2026-11-14-T011", status: "in_progress", title: "Решается задача", text: "" }),
      mk({ id: "2026-11-14-T012", status: "blocked", title: "Ждёт владельца", text: "" }),
      mk({ id: "2026-11-14-T013", status: "done", title: "Готовый результат", text: "" }),
    ];
    render(
      <HomePage tasks={tasks} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />,
    );
    expect(screen.getByRole("heading", { name: "Работа агентов" })).toBeVisible();
    expect(screen.queryByText("Чем займёмся?")).toBeNull();
    expect(screen.getByText("В работе")).toBeTruthy();
    expect(screen.getByText("На паузе")).toBeVisible();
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

it("различает проверку и выполнение, находит результаты после освобождения аренды", () => {
  const tasks = [
    mk({ id: "t1", status: "in_progress", title: "Сейчас", assignee: "claude#1" }),
    mk({ id: "t2", status: "review", title: "Проверяют", result_agent: "claude" }),
    mk({ id: "t3", status: "done", title: "Готово", result_agent: "claude#2", runner: "any", assignee: "", result: "**Ответ** агента" }),
    mk({ id: "t4", status: "done", title: "Другой ответ", result_agent: "opencode" }),
    mk({ id: "t5", status: "open", title: "В очереди Claude", runner: "claude" }),
  ];
  const view = <HomePage tasks={tasks} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />;
  render(view);
  expect(screen.getByRole("button", { name: "В работе 1" })).toBeInTheDocument();
  expect(screen.queryByText("Проверяют")).toBeNull();
  fireEvent.change(screen.getByLabelText("Исполнитель"), { target: { value: "claude" } });
  expect(screen.queryByText("Другой ответ")).toBeNull();
  expect(screen.getByText("Ответ агента")).toBeVisible();
  fireEvent.click(screen.getByText("На проверке"));
  expect(screen.queryByText("Сейчас")).toBeNull();
  expect(screen.getByText("Проверяют")).toBeVisible();
  fireEvent.click(screen.getByText("В очереди"));
  expect(screen.getByText("В очереди Claude")).toBeVisible();
});

it("при возврате сохраняет выбранный список и скрывает прочитанный результат", () => {
  const snapshot = { current: null };
  const task = mk({ id: "abc", status: "done", title: "Итог", result_agent: "codex" });
  const view = <HomePage tasks={[task]} snapshot={snapshot} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />;
  const { unmount } = render(view);
  fireEvent.change(screen.getByLabelText("Исполнитель"), { target: { value: "codex" } });
  fireEvent.click(screen.getByText("Не просмотрены"));
  fireEvent.click(screen.getByText("Итог"));
  unmount();
  localStorage.setItem("assistant.viewed", JSON.stringify({ abc: task.updated }));
  render(view);
  expect(screen.getByLabelText("Исполнитель")).toHaveValue("codex");
  expect(screen.getByText("Вы просмотрели все результаты.")).toBeVisible();
  localStorage.removeItem("assistant.viewed");
});

it("на старом сервере берёт автора из реестра результатов один раз на снимок", async () => {
  const tasks = [
    mk({ id: "known", status: "done", brief: true, runner: "any", title: "Автор известен" }),
    mk({ id: "other", status: "done", brief: true, runner: "claude", title: "Без автора" }),
  ];
  const request = vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify({
    results: [{ task_id: "known", saved_by: "claude#1" }],
  })));
  try {
    const props = { onOpenTask: vi.fn(), onOpenTasks: vi.fn(), onCreated: vi.fn() };
    const { rerender } = render(<HomePage tasks={tasks} {...props} />);
    await screen.findByRole("option", { name: "Claude" });
    rerender(<HomePage tasks={[...tasks]} {...props} />);
    fireEvent.change(screen.getByLabelText("Исполнитель"), { target: { value: "claude" } });
    expect(screen.getByText("Автор известен")).toBeVisible();
    expect(screen.queryByText("Без автора")).toBeNull();
    expect(request).toHaveBeenCalledTimes(1);
    expect(request.mock.calls[0][0]).toEqual("/api/results");
  } finally {
    request.mockRestore();
  }
});

it("отделяет проверки от итогов, сохраняет выбор и не скрывает текущую работу", () => {
  const tasks = [
    mk({ id: "job", status: "done", title: "Итог заказа" }),
    mk({ id: "review", status: "done", review_of: "job", title: "Проверка заказа" }),
    mk({ id: "running", status: "in_progress", review_of: "job", title: "Проверяют документы" }),
  ];
  const view = <HomePage tasks={tasks} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />;
  const { unmount } = render(view);
  expect(screen.getByText("Проверяют документы")).toBeVisible();
  expect(screen.getByText("Итог заказа")).toBeVisible();
  expect(screen.queryByText("Проверка заказа")).toBeNull();
  expect(screen.getByRole("button", { name: "Не просмотрены 1" })).toBeVisible();
  fireEvent.click(screen.getByLabelText("Показывать проверки"));
  expect(screen.getByRole("button", { name: "Не просмотрены 2" })).toBeVisible();
  unmount();
  render(view);
  expect(screen.getByText("Проверка заказа")).toBeVisible();
  expect(screen.getByLabelText("Показывать проверки")).toBeChecked();
  localStorage.removeItem("assistant.home.includeReviews");
});
