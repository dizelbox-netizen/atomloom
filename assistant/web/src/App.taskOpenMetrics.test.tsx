import { StrictMode } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import App from "./App";
import { useLiveTasks } from "./hooks/useLiveTasks";
import { beginDirectTaskOpen, beginTaskOpen, cancelTaskOpen } from "./taskOpenMetrics";
import type { Task } from "./types";

vi.mock("./taskOpenMetrics", () => ({ beginDirectTaskOpen: vi.fn(), beginTaskOpen: vi.fn(), cancelTaskOpen: vi.fn(), installTaskOpenMetrics: vi.fn() }));
vi.mock("./hooks/useLiveTasks", () => ({ useLiveTasks: vi.fn() }));
vi.mock("./hooks/useTaskNotifications", () => ({ useTaskNotifications: () => {} }));
vi.mock("./components/CommandPalette", () => ({ default: () => null }));
vi.mock("./components/ContextSidebar", () => ({ default: ({ onOpenPage, onOpenTask }: { onOpenPage: (page: string) => void; onOpenTask: (id: string) => void }) => <>
  <button onClick={() => onOpenPage("search")}>Открыть поиск</button>
  <button onClick={() => onOpenTask("T-nav")}>Недавняя задача</button>
</> }));
vi.mock("./components/TaskBoard", () => ({ default: ({ onSelect }: { onSelect: (id: string) => void }) => <>
  <button onClick={() => onSelect("T-list")}>Задача списка</button>
  <button onClick={() => onSelect("T-second")}>Вторая задача</button>
</> }));
vi.mock("./components/SearchPage", () => ({ default: ({ onOpenTask }: { onOpenTask: (id: string) => void }) => <button onClick={() => onOpenTask("T-search")}>Найденная задача</button> }));
vi.mock("./components/TaskDetailPanel", () => ({ default: ({ taskId, onClose }: { taskId: string; onClose: () => void }) => <article aria-label={taskId}><button onClick={onClose}>Закрыть карточку</button></article> }));
vi.mock("./components/Composer", () => ({ default: ({ onCreated }: { onCreated: (id: string) => void }) => <button onClick={() => onCreated("T-created")}>Создать тестовую задачу</button> }));
vi.mock("./components/DiagnosticsPanel", () => ({ default: () => null }));

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(useLiveTasks).mockReturnValue([]);
  window.history.replaceState(null, "", "/");
});
afterEach(() => { window.history.replaceState(null, "", "/"); localStorage.clear(); });

it("records list selection once and cancels it when closed", async () => {
  window.history.replaceState(null, "", "/?page=tasks");
  render(<App />);
  fireEvent.click(screen.getByRole("button", { name: "Задача списка" }));
  expect(beginTaskOpen).toHaveBeenCalledWith("T-list", "list");
  fireEvent.click(screen.getByRole("button", { name: "Задача списка" }));
  expect(beginTaskOpen).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "Вторая задача" }));
  expect(beginTaskOpen).toHaveBeenLastCalledWith("T-second", "list");
  fireEvent.click(await screen.findByRole("button", { name: "Закрыть карточку" }));
  expect(cancelTaskOpen).toHaveBeenCalledTimes(1);
});

it("identifies search, navigation and creation separately", async () => {
  render(<App />);
  fireEvent.click(screen.getByRole("button", { name: "Открыть поиск" }));
  fireEvent.click(screen.getByRole("button", { name: "Найденная задача" }));
  expect(beginTaskOpen).toHaveBeenLastCalledWith("T-search", "search");
  fireEvent.click(screen.getByRole("button", { name: "Недавняя задача" }));
  expect(beginTaskOpen).toHaveBeenLastCalledWith("T-nav", "navigation");
  fireEvent.click(await screen.findByRole("button", { name: "Закрыть карточку" }));
  fireEvent.click(screen.getByRole("button", { name: "Создать тестовую задачу" }));
  expect(beginTaskOpen).toHaveBeenLastCalledWith("T-created", "created");
});

it("keeps a direct link separate under StrictMode and includes legacy list waiting", async () => {
  window.history.replaceState(null, "", "/?task=legacy-task");
  const view = render(<StrictMode><App /></StrictMode>);
  expect(beginDirectTaskOpen).toHaveBeenCalledExactlyOnceWith("legacy-task");
  expect(screen.queryByRole("article")).toBeNull();
  vi.mocked(useLiveTasks).mockReturnValue([{ id: "legacy-task", status: "done", text: "Старая задача", title: "Старая задача" } as Task]);
  view.rerender(<StrictMode><App /></StrictMode>);
  expect(await screen.findByRole("article", { name: "legacy-task" })).toBeInTheDocument();
  expect(beginDirectTaskOpen).toHaveBeenCalledTimes(1);
  expect(beginTaskOpen).not.toHaveBeenCalled();
});

it("не записывает поиск со ссылкой возврата как медленное открытие задачи", () => {
  window.history.replaceState(null, "", "/?page=search&q=docindex&task=2026-12-15-T3758");
  render(<App />);
  expect(screen.getByRole("button", { name: "Найденная задача" })).toBeVisible();
  expect(beginDirectTaskOpen).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "К задаче" }));
  expect(beginTaskOpen).toHaveBeenCalledWith("2026-12-15-T3758", "navigation");
});
