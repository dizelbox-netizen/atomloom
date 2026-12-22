import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import App from "./App";
import { useLiveTasks } from "./hooks/useLiveTasks";
import type { Task } from "./types";

vi.mock("./hooks/useLiveTasks", () => ({ useLiveTasks: vi.fn() }));
vi.mock("./hooks/useTaskNotifications", () => ({ useTaskNotifications: () => {} }));
vi.mock("./components/ContextSidebar", () => ({ default: () => null }));
vi.mock("./components/CommandPalette", () => ({ default: () => null }));
vi.mock("./components/Composer", () => ({ default: () => null }));
vi.mock("./components/ConnectorsPage", () => ({ default: () => <h2>Формулы коннекторов</h2> }));
vi.mock("./components/TaskDetailPanel", () => ({
  default: ({ taskId }: { taskId: string }) => <article aria-label={taskId} />,
}));

const task = {
  id: "2026-11-17-T1128", title: "Проверка карточки", status: "done",
  created: "2026-11-17T10:00:00", text: "Проверка карточки", tags: [],
} as Task;

afterEach(() => {
  window.history.replaceState(null, "", "/");
  localStorage.clear();
});

it("открывает прямую ссылку до получения списка", async () => {
  vi.mocked(useLiveTasks).mockReturnValue([]);
  window.history.replaceState(null, "", `/?task=${task.id}`);
  render(<App />);
  expect(await screen.findByRole("article", { name: task.id })).toBeInTheDocument();
});

it("открывает коннекторы по адресу и показывает их рядом со скилами", async () => {
  vi.mocked(useLiveTasks).mockReturnValue([]);
  window.history.replaceState(null, "", "/?page=connectors");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "Формулы коннекторов" })).toBeVisible();
  const tabs = within(screen.getByRole("navigation", { name: "Смежные разделы" }));
  const current = tabs.getByRole("button", { name: "Коннекторы", current: "page" });
  expect(tabs.getByRole("button", { name: "Скилы" }).nextElementSibling).toBe(current);
});

it("открывает ссылку со старым идентификатором, когда задача появилась в списке", async () => {
  const id = "legacy-task";
  window.history.replaceState(null, "", `/?task=${id}`);
  vi.mocked(useLiveTasks).mockReturnValue([]);
  const view = render(<App />);
  expect(screen.queryByRole("article")).toBeNull();
  vi.mocked(useLiveTasks).mockReturnValue([{ ...task, id }]);
  view.rerender(<App />);
  expect(await screen.findByRole("article", { name: id })).toBeInTheDocument();
});

it("клик по недавнему результату на главной открывает карточку", async () => {
  vi.mocked(useLiveTasks).mockReturnValue([task]);
  window.history.replaceState(null, "", "/?page=home");
  render(<App />);
  const recent = screen.getByRole("region", { name: "Недавние результаты" });
  fireEvent.click(within(recent).getByRole("button", { name: /Проверка карточки/ }));
  expect(await screen.findByRole("article", { name: task.id })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "Чем займёмся?" })).toBeNull();
});

it("сохраняет адрес открытой задачи и восстанавливает раздел по истории браузера", () => {
  vi.mocked(useLiveTasks).mockReturnValue([task]);
  window.history.replaceState(null, "", "/?page=home&theme=light");
  render(<App />);
  fireEvent.click(within(screen.getByRole("region", { name: "Недавние результаты" }))
    .getByRole("button", { name: /Проверка карточки/ }));
  expect(location.search).toBe(`?theme=light&task=${task.id}`);
  window.history.replaceState(null, "", "/?page=home&theme=light");
  fireEvent(window, new PopStateEvent("popstate"));
  expect(screen.getByRole("heading", { name: "Работа агентов" })).toBeInTheDocument();
  expect(screen.queryByRole("article")).toBeNull();
});
