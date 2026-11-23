import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { readContext, searchContext } from "../api";
import SearchPage from "./SearchPage";

vi.mock("../api", () => ({ searchContext: vi.fn(), readContext: vi.fn() }));
vi.mock("./Markdown", () => ({ default: ({ text }: { text: string }) => <div>{text}</div> }));
vi.mock("./ContextSidebar", () => ({
  SEARCH_GROUPS: [["knowledge", "Знания"]],
  cleanMd: (text: string) => text,
  hl: (text: string) => text,
}));
afterEach(() => vi.useRealTimers());

it("поздний предпросмотр не заменяет повторно открытый тот же файл", async () => {
  vi.useFakeTimers();
  vi.mocked(searchContext).mockResolvedValue([{ kind: "knowledge", path: "same.md",
    title: "Документ", score: 1, matched: [], snippet: "Текст" }]);
  let finishFirst!: (value: { content: string }) => void;
  let finishSecond!: (value: { content: string }) => void;
  vi.mocked(readContext)
    .mockImplementationOnce(() => new Promise((resolve) => { finishFirst = resolve; }))
    .mockImplementationOnce(() => new Promise((resolve) => { finishSecond = resolve; }));
  render(<SearchPage seed="документ" onOpenTask={() => {}} onClose={() => {}} />);
  await act(async () => { await vi.advanceTimersByTimeAsync(250); });
  const button = screen.getByRole("button", { name: /Документ/ });
  fireEvent.click(button); // первый медленный запрос
  fireEvent.click(button); // свернуть
  fireEvent.click(button); // открыть, новый запрос того же пути
  await act(async () => finishSecond({ content: "Актуальная версия" }));
  expect(screen.getByText("Актуальная версия")).toBeInTheDocument();
  await act(async () => finishFirst({ content: "Устаревшая версия" }));
  expect(screen.getByText("Актуальная версия")).toBeInTheDocument();
  expect(screen.queryByText("Устаревшая версия")).not.toBeInTheDocument();
});
