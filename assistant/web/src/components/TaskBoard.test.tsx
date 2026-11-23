import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, beforeEach, vi } from "vitest";
import { useState } from "react";
import TaskBoard from "./TaskBoard";
import type { Task } from "../types";

const mk = (id: string, status: string, created: string, extra = {}): Task =>
  ({ id, status, created, updated: created, kind: "normal",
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

  it("агрегат «В работе» (T967): открытые + решающиеся в одном фильтре", () => {
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: /в работе/i }));
    expect(screen.getByText(/задачи 2026-10-2[0-9]-T1/)).toBeInTheDocument(); // open
    expect(screen.queryByText(/задачи 2026-10-2[0-9]-T2/)).not.toBeInTheDocument(); // done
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

describe("TaskBoard — визуальные группы", () => {
  beforeEach(() => localStorage.clear());

  it("объединяет ревью с исходной, группа всегда раскрыта (уточнение владельца)", () => {
    const root = fresh("2026-11-13-T816", "done");
    const review = fresh("2026-11-13-T817", "open", { review_of: root.id });
    const onSelect = vi.fn();
    render(<TaskBoard tasks={[review, root]} selected={null} onSelect={onSelect} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    const group = screen.getByLabelText("Группа T816");
    // дети видны сразу, без клика по шапке
    expect(group).not.toHaveAttribute("open");
    expect(group.tagName).not.toBe("DETAILS");
    expect(screen.getByText("Ревью T816")).toBeInTheDocument();
    expect(screen.getByText("2 из 2 в фильтре")).toBeInTheDocument();
    fireEvent.click(screen.getByTitle(`Открыть исходную задачу ${root.id}`));
    fireEvent.click(screen.getByText(`Текст задачи ${review.id}`));
    expect(onSelect.mock.calls).toEqual([[root.id], [review.id]]);
  });

  it("фильтр скрывает старую исходную, но сохраняет её в шапке группы", () => {
    const root = old("2026-11-10-T816", "done");
    const review = fresh("2026-11-13-T817", "open", { review_of: root.id });
    const onSelect = vi.fn();
    render(<TaskBoard tasks={[review, root]} selected={null} onSelect={onSelect} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    expect(screen.getByText("1 из 2 в фильтре")).toBeInTheDocument();
    expect(screen.queryByText(`Текст задачи ${root.id}`)).not.toBeInTheDocument();
    fireEvent.click(screen.getByTitle(`Открыть исходную задачу ${root.id}`));
    expect(onSelect).toHaveBeenCalledWith(root.id);
    fireEvent.click(screen.getByRole("button", { name: /все/i }));
    expect(screen.getByText("2 из 2 в фильтре")).toBeInTheDocument();
  });

  it("обычная сетка доступна, выбор вида сохраняется в ключе v2", () => {
    const tasks = [fresh("root"), fresh("review", "open", { review_of: "root" })];
    const view = render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Карточки" }));
    expect(screen.queryByLabelText("Группа root")).not.toBeInTheDocument();
    expect(localStorage.getItem("assistant.taskGroups.v2")).toBe("cards");
    view.unmount();
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    expect(screen.getByRole("button", { name: "Карточки" })).toHaveAttribute("aria-pressed", "true");
  });

  it("старое сохранённое значение вида (assistant.taskGroups) не глушит дефолт «Список»", () => {
    localStorage.setItem("assistant.taskGroups", "cards");
    const tasks = [fresh("2026-10-23-T1")];
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    expect(screen.getByRole("button", { name: "Список" })).toHaveAttribute("aria-pressed", "true");
  });
});

describe("TaskBoard — просмотр группы (T1048)", () => {
  beforeEach(() => localStorage.clear());

  /** Обёртка с состоянием, как в App: selected возвращается в доску. */
  function Board({ tasks }: { tasks: Task[] }) {
    const [sel, setSel] = useState<string | null>(null);
    return <TaskBoard tasks={tasks} selected={sel} onSelect={setSel} />;
  }

  const group = () => {
    const root = fresh("2026-11-16-T1", "done");
    const review = fresh("2026-11-16-T2", "done", { review_of: root.id });
    const child = fresh("2026-11-16-T3", "done", { parent: root.id });
    const alone = fresh("2026-11-16-T4", "done");
    return { root, review, child, alone, tasks: [root, review, child, alone] };
  };

  const unreadBadge = () => screen.queryByText(/готово, не просмотрено/);

  it("открытие основной задачи группы помечает просмотренными все связанные", () => {
    const { tasks } = group();
    render(<Board tasks={tasks} />);
    expect(unreadBadge()).toHaveTextContent("4 готово");
    fireEvent.click(screen.getByText(/задачи 2026-11-16-T1/));
    // корень + ревью + подзадача просмотрены, одиночная задача осталась
    expect(unreadBadge()).toHaveTextContent("1 готово");
  });

  it("открытие задачи из другого места (selected снаружи) работает так же", () => {
    const { root, tasks } = group();
    render(<TaskBoard tasks={tasks} selected={root.id} onSelect={() => {}} />);
    expect(unreadBadge()).toHaveTextContent("1 готово");
  });

  it("открытие одиночной задачи не трогает чужие группы", () => {
    const { tasks } = group();
    render(<Board tasks={tasks} />);
    expect(unreadBadge()).toHaveTextContent("4 готово");
    fireEvent.click(screen.getByText(/задачи 2026-11-16-T4/));
    expect(unreadBadge()).toHaveTextContent("3 готово");
  });
});

describe("TaskBoard — лимит группы при открытом чате (T1242)", () => {
  beforeEach(() => localStorage.clear());

  /** Группа из корня и 7 подзадач с заданными статусами (по порядку). */
  const bigGroup = (statuses: string[]) => {
    const root = fresh("2026-11-19-T1", statuses[0]);
    const kids = statuses.slice(1).map((s, i) =>
      fresh(`2026-11-19-T${i + 2}`, s, { parent: root.id }));
    return { root, kids, tasks: [root, ...kids] };
  };

  it("чат открыт: в группе не более 4 задач, активные вперёд, готовые скрыты", () => {
    const { root, tasks } = bigGroup([
      "open", "done", "done", "done", "done", "open", "open", "open",
    ]);
    render(<TaskBoard tasks={tasks} selected={root.id} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    expect(screen.getByText("4 из 8 в фильтре")).toBeInTheDocument();
    // активные (корень + 3 открытых подзадачи) видны; текст корня дублируется
    // в шапке группы — считаем через getAllByText
    expect(screen.getAllByText(/задачи 2026-11-19-T1/).length).toBeGreaterThan(0);
    expect(screen.getByText(/задачи 2026-11-19-T6/)).toBeInTheDocument();
    // готовые за пределами лимита не показываются
    expect(screen.queryByText(/задачи 2026-11-19-T2/)).not.toBeInTheDocument();
    expect(screen.queryByText(/задачи 2026-11-19-T5/)).not.toBeInTheDocument();
  });

  it("чат закрыт: группа разворачивается полностью", () => {
    const { tasks } = bigGroup([
      "open", "done", "done", "done", "done", "open", "open", "open",
    ]);
    render(<TaskBoard tasks={tasks} selected={null} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    expect(screen.getByText("8 из 8 в фильтре")).toBeInTheDocument();
    expect(screen.getByText(/задачи 2026-11-19-T2/)).toBeInTheDocument();
  });

  it("текущая задача группы всегда видна, даже если она готовая", () => {
    const { root, kids, tasks } = bigGroup([
      "done", "done", "done", "done", "done", "done", "done", "open",
    ]);
    // открыли готовую подзадачу T7 — без подмены она выпала бы за лимит
    render(<TaskBoard tasks={tasks} selected={kids[5].id} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    expect(screen.getByText("4 из 8 в фильтре")).toBeInTheDocument();
    expect(screen.getByText(/задачи 2026-11-19-T7/)).toBeInTheDocument();
    expect(screen.queryByText(/задачи 2026-11-19-T4/)).not.toBeInTheDocument();
    void root;
  });

  it("лимит не трогает группы из четырёх задач и меньше", () => {
    const { root, tasks } = bigGroup(["open", "done", "done", "done"]);
    render(<TaskBoard tasks={tasks} selected={root.id} onSelect={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Группы" }));
    expect(screen.getByText("4 из 4 в фильтре")).toBeInTheDocument();
  });
});
