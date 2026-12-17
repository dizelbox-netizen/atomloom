import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { readContext, searchContext } from "../api";
import SearchPage from "./SearchPage";

vi.mock("../api", () => ({ searchContext: vi.fn(), readContext: vi.fn() }));
vi.mock("./Markdown", () => ({ default: ({ text }: { text: string }) => <div>{text}</div> }));
vi.mock("./ContextSidebar", () => ({
  SEARCH_GROUPS: [["task", "Задачи"], ["knowledge", "Знания"]],
  cleanMd: (text: string) => text,
  hl: (text: string) => text,
}));

const hit = (title: string) => ({ kind: "task", path: title, title, task_id: title,
  score: 1, matched: [], snippet: title });
const advance = async () => { await act(async () => { await vi.advanceTimersByTimeAsync(250); }); };

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(searchContext).mockReset().mockResolvedValue([]);
  vi.mocked(readContext).mockReset().mockResolvedValue({ content: "Содержимое файла" });
});
afterEach(() => vi.useRealTimers());

describe("SearchPage request order", () => {
  it("old results cannot replace a newer query or clear its loading state", async () => {
    let finishOld!: (value: ReturnType<typeof hit>[]) => void;
    let finishNew!: (value: ReturnType<typeof hit>[]) => void;
    vi.mocked(searchContext)
      .mockImplementationOnce(() => new Promise((resolve) => { finishOld = resolve; }))
      .mockImplementationOnce(() => new Promise((resolve) => { finishNew = resolve; }));
    render(<SearchPage seed="старый" onOpenTask={() => {}} onClose={() => {}} />);
    await advance();
    const firstSignal = vi.mocked(searchContext).mock.calls[0][2]?.signal;
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "новый" } });
    await advance();
    expect(firstSignal?.aborted).toBe(true);
    await act(async () => finishOld([hit("Устаревший результат")]));
    expect(screen.queryByText("Устаревший результат")).not.toBeInTheDocument();
    expect(screen.getByText(/ищем/i)).toBeInTheDocument();
    await act(async () => finishNew([hit("Актуальный результат")]));
    expect(screen.getByRole("button", { name: /Актуальный результат/ })).toBeInTheDocument();
    expect(screen.queryByText(/ищем/i)).not.toBeInTheDocument();
  });

  it("late errors stay hidden after clearing the query", async () => {
    let rejectOld!: (error: Error) => void;
    vi.mocked(searchContext).mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectOld = reject; }));
    render(<SearchPage seed="старый" onOpenTask={() => {}} onClose={() => {}} />);
    await advance();
    fireEvent.click(screen.getByRole("button", { name: "Очистить поиск" }));
    await act(async () => rejectOld(new Error("Старая ошибка")));
    expect(screen.queryByText(/Старая ошибка/)).not.toBeInTheDocument();
    expect(screen.getByText(/Начните набирать/)).toBeInTheDocument();
  });

  it("a new query closes old file content and a new seed is applied", async () => {
    vi.mocked(searchContext).mockResolvedValueOnce([{ ...hit("Документ"), kind: "knowledge" }]);
    const props = { onOpenTask: () => {}, onClose: () => {} };
    const { rerender } = render(<SearchPage seed="документ" {...props} />);
    await advance();
    fireEvent.click(screen.getByRole("button", { name: /Документ/ }));
    await act(async () => {});
    expect(screen.getByText("Содержимое файла")).toBeInTheDocument();
    rerender(<SearchPage seed="другой" {...props} />);
    expect(screen.getByRole("textbox")).toHaveValue("другой");
    expect(screen.queryByText("Содержимое файла")).not.toBeInTheDocument();
    await advance();
    expect(searchContext).toHaveBeenLastCalledWith("другой", 50, expect.objectContaining({ signal: expect.any(AbortSignal) }));
  });
});

it("сохраняет источник, сортировку и подгруженные страницы после возврата", async () => {
  const first = { ...hit("Найдено 1"), task_id: "T1" };
  const second = { ...hit("Найдено 2"), task_id: "T2" };
  vi.mocked(searchContext).mockImplementation(async (_q, _limit, options) => ({
    items: options?.offset ? [first, second] : [first], counts: { task: 2 }, next_offset: options?.offset ? null : 1,
  }));
  const snapshot = { current: null };
  const onOpenTask = vi.fn();
  const view = <SearchPage seed="docindex" onOpenTask={onOpenTask} onClose={vi.fn()} snapshot={snapshot} />;
  const { unmount } = render(view);
  await advance();
  fireEvent.click(screen.getByRole("button", { name: /Задачи/ }));
  await advance();
  fireEvent.change(screen.getByLabelText("Сортировка"), { target: { value: "newest" } });
  await advance();
  fireEvent.click(screen.getByText("Показать ещё"));
  await advance();
  expect(searchContext).toHaveBeenLastCalledWith("docindex", 50, expect.objectContaining({
    kind: "task", order: "newest", offset: 1,
  }));
  expect(screen.getAllByText("Найдено 1")).toHaveLength(1);
  fireEvent.click(screen.getByText("Найдено 2"));
  expect(onOpenTask).toHaveBeenCalledWith("T2");
  unmount();
  render(view);
  await advance();
  expect(screen.getByLabelText("Сортировка")).toHaveValue("newest");
  expect(screen.getByRole("button", { name: /Задачи/ })).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText("Найдено 2")).toBeVisible();
  expect(searchContext).toHaveBeenCalledTimes(4);
});

const cachedTasks = [
  { id: "2026-12-15-T3758", title: "Дежурство OMS", text: "Проверить срок", status: "done" as const,
    result: "Подробности есть в docindex", tags: [], updated: "2026-12-15" },
  { id: "2026-12-15-T3759", title: "Docindex отчёт", text: "Сводка", status: "done" as const,
    tags: [], updated: "2026-12-15" },
];

it("показывает локальные задачи до ответа сервера и заменяет их полной выдачей", async () => {
  let finish!: (value: ReturnType<typeof hit>[]) => void;
  vi.mocked(searchContext).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  render(<SearchPage seed="docindex" tasks={cachedTasks} onOpenTask={vi.fn()} onClose={vi.fn()} />);
  await advance();
  expect(screen.getByText("В загруженных задачах")).toBeVisible();
  expect(screen.getByText("Дежурство OMS")).toBeVisible();
  expect(screen.getByText("Docindex отчёт")).toBeVisible();
  await act(async () => finish([hit("Ответ сервера")]));
  expect(screen.queryByText("В загруженных задачах")).toBeNull();
  expect(screen.queryByText("Дежурство OMS")).toBeNull();
  expect(screen.getByRole("button", { name: /Ответ сервера/ })).toBeVisible();
});

it("открывает задачу по короткому номеру сразу и завершает поиск после возврата", async () => {
  const open = vi.fn();
  const snapshot = { current: null };
  vi.mocked(searchContext).mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce([hit("Полная выдача")]);
  const view = <SearchPage seed="T3758" tasks={cachedTasks} snapshot={snapshot} onOpenTask={open} onClose={vi.fn()} />;
  const { unmount } = render(view);
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" });
  expect(open).toHaveBeenCalledWith("2026-12-15-T3758");
  expect(screen.queryByText("Docindex отчёт")).toBeNull();
  unmount();
  vi.mocked(searchContext).mockReset().mockResolvedValue([hit("Полная выдача")]);
  render(view);
  await advance();
  expect(screen.getByRole("button", { name: /Полная выдача/ })).toBeVisible();
});

it("не показывает быстрые задачи в результатах другого источника", async () => {
  vi.mocked(searchContext).mockImplementation(() => new Promise(() => {}));
  render(<SearchPage seed="docindex" tasks={cachedTasks} onOpenTask={vi.fn()} onClose={vi.fn()} />);
  await advance();
  fireEvent.click(screen.getByRole("button", {name:"Знания"}));
  expect(screen.queryByText("В загруженных задачах")).toBeNull();
  expect(screen.queryByText("Дежурство OMS")).toBeNull();
});

it("локальный режим не запрашивает полный индекс", async () => {
  render(<SearchPage seed="" onOpenTask={() => {}} onClose={() => {}} tasks={[
    {id:"T101",title:"Сводка docindex",status:"done",text:"",created:"2026-12-15"} as import("../types").Task]}/>);
  fireEvent.click(screen.getByLabelText("Только загруженные задачи"));
  fireEvent.change(screen.getByRole("search").querySelector("input")!,{target:{value:"docindex"}});
  await advance();
  expect(screen.getByText("Сводка docindex")).toBeVisible();
  expect(searchContext).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Искать в полном тексте и журналах"));
  await advance();
  expect(searchContext).toHaveBeenCalledTimes(1);
});
