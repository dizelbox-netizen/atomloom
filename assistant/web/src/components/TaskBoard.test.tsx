import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, beforeEach } from "vitest";
import TaskBoard from "./TaskBoard";
import type { Task } from "../types";

const mk = (id: string, status: string, created: string, extra = {}): Task =>
  ({ id, status, created, updated: created, kind: "normal", priority: 0.5,
     text: `текст задачи ${id}`, tags: [], notes: [], attachments: [],
     children: [], ...extra } as Task);

const now = Date.now();
const fresh = (id: string, status = "open", extra = {}) =>
  mk(id, status, new Date(now - 3600_000).toISOString(), extra); // час назад
const old = (id: string, status = "open") =>
  mk(id, status, new Date(now - 72 * 3600_000).toISOString()); // 3 суток назад
const oldUpdated = (id: string, status = "open") => {
  const created = new Date(now - 72 * 3600_000).toISOString();
  return mk(id, status, created, { updated: new Date(now - 3600_000).toISOString() });
}; // создана 3 суток назад, обновлена час назад

describe("TaskBoard — фильтры вкладок", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  // id в реальном формате сервера: бейдж карточки показывает короткий номер
  // (shortTaskNo), поэтому фикстуры не должны конфликтовать с текстом
  const tasks = [
    fresh("2026-10-23-T1"), fresh("2026-10-23-T2", "done"),
    old("2026-10-21-T3"), oldUpdated("2026-10-21-T6"), fresh("2026-10-23-T4", "archived"),
    fresh("2026-10-23-T5", "done", { skill: "дежурство-oms-duty" }),
  ];

  it("«Актуальные» по умолчанию: свежие задачи, без архива", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T1/)).toBeInTheDocument();
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T2/)).toBeInTheDocument();
    expect(screen.queryByText(/задачи 2026-10-2[0-9]-T3/)).not.toBeInTheDocument(); // старая
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T6/)).toBeInTheDocument(); // обновлена недавно
    expect(screen.queryByText(/задачи 2026-10-2[0-9]-T4/)).not.toBeInTheDocument(); // архив
  });

  it("вкладка «Все» показывает всё, кроме удалённого", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: /все/i }));
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T3/)).toBeInTheDocument();
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T4/)).toBeInTheDocument();
  });

  it("вкладка «✨ Новые»: готовые, но не просмотренные задачи", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: /новые/i }));
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T2/)).toBeInTheDocument(); // done, не открывали
    expect(screen.queryByText(/задачи 2026-10-2[0-9]-T1/)).not.toBeInTheDocument(); // открыта
  });

  it("клик по карточке выбирает задачу", () => {
    const selected: string[] = [];
    render(<TaskBoard tasks={tasks} selected={null}
                      onSelect={(id) => selected.push(id)} />);
    fireEvent.click(screen.getByText(/задачи 2026-10-2[0-9]-T1/));
    expect(selected).toEqual(["2026-10-23-T1"]);
  });
});
