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
    expect(screen.getByText(/ищем/)).toBeInTheDocument();
    await act(async () => finishNew([hit("Актуальный результат")]));
    expect(screen.getByRole("button", { name: /Актуальный результат/ })).toBeInTheDocument();
    expect(screen.queryByText(/ищем/)).not.toBeInTheDocument();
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
    expect(searchContext).toHaveBeenLastCalledWith("другой", 30, expect.objectContaining({ signal: expect.any(AbortSignal) }));
  });
});
