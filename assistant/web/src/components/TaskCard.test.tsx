
import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import TaskCard from "./TaskCard";
import type { Task } from "../types";

const base: Task = {
  id: "2026-11-05-T442",
  status: "open",
  priority: 0.7,
  tags: [],
  text: "проверка",
};

describe("TaskCard (T442: лёгкая карточка)", () => {
  it("показывает счётчик заметок из notes_count, когда notes нет", () => {
    const { container } = render(
      <TaskCard
        task={{ ...base, notes_count: 48, notes_tail: ["x"] } as Task}
        selected={false}
        onSelect={() => {}}
      />,
    );
    expect(container.textContent).toContain("💬 48");
  });

  it("fallback на длину notes, если notes_count не пришёл (старый сервер)", () => {
    const { container } = render(
      <TaskCard
        task={{ ...base, notes: ["a", "b"] } as Task}
        selected={false}
        onSelect={() => {}}
      />,
    );
    expect(container.textContent).toContain("💬 2");
  });
});

describe("TaskCard (T442: memo)", () => {
  it("обёрнут в React.memo — WS-события не перерисовывают все карточки", () => {
    // T442 (второй раунд): без memo каждое WS-событие (новый массив tasks)
    // перерисовывало ~100 видимых карточек; контракт — memo-элемент
    expect((TaskCard as unknown as { $$typeof: symbol }).$$typeof).toBe(
      Symbol.for("react.memo"),
    );
  });
});
