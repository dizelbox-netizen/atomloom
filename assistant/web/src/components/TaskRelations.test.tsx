import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import TaskRelations from "./TaskRelations";
import type { Task } from "../types";

const mk = (id: string, extra: Partial<Task> = {}) =>
  ({ id, text: `Описание ${id}`, status: "done", ...extra } as Task);

describe("Навигация по группе задач", () => {
  it("из ревью открывает исходную задачу и показывает типы связей", () => {
    const root = mk("2026-11-13-T816");
    const review = mk("2026-11-13-T817", { review_of: root.id });
    const child = mk("2026-11-13-T820", { parent: root.id });
    const onSelect = vi.fn();
    render(<TaskRelations task={review} tasks={[root, review, child]} onSelect={onSelect} />);
    expect(screen.getByRole("navigation", { name: "Связанные задачи" })).toBeInTheDocument();
    expect(screen.getByText("Ревью T816")).toBeInTheDocument();
    expect(screen.getByText("Подзадача T816")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /T817 Ревью/ })).toHaveAttribute("aria-current", "page");
    fireEvent.click(screen.getByRole("button", { name: /T816 Исходная задача/ }));
    expect(onSelect).toHaveBeenCalledWith(root.id);
  });

  it("ссылка на исходную работает и без её карточки в списке", () => {
    const onSelect = vi.fn();
    render(<TaskRelations task={mk("review", { review_of: "missing" })} tasks={[]} onSelect={onSelect} />);
    fireEvent.click(screen.getByRole("button", { name: /missing · Проверяемая задача/ }));
    expect(onSelect).toHaveBeenCalledWith("missing");
  });

  it("одиночная задача не получает пустой блок группы", () => {
    render(<TaskRelations task={mk("alone")} tasks={[]} onSelect={() => {}} />);
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
  });

  it("блок группы свёрнут по умолчанию (T846)", () => {
    const root = mk("2026-11-13-T816");
    const child = mk("2026-11-13-T820", { parent: root.id });
    render(<TaskRelations task={child} tasks={[root, child]} onSelect={() => {}} />);
    const details = screen.getByText(/Связанные задачи/).closest("details");
    expect(details).not.toHaveAttribute("open");
  });

  it("флоу зависимостей: подзадачи вложены в исходную (T846)", () => {
    const root = mk("2026-11-13-T816");
    const child = mk("2026-11-13-T820", { parent: root.id });
    const grand = mk("2026-11-13-T821", { parent: child.id });
    render(<TaskRelations task={grand} tasks={[root, child, grand]} onSelect={() => {}} />);
    const rootRow = screen.getByRole("button", { name: /T816 Исходная задача/ });
    const grandRow = screen.getByRole("button", { name: /T821 Подзадача T820/ });
    // этап-внук лежит внутри ветки исходной задачи — дерево, а не плоский список
    expect(rootRow.parentElement).toContainElement(grandRow);
  });
});
