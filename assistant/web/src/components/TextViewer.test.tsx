/**
 * Тесты текстового вьюера (уточнение владельца 22.12: просмотр текстовых
 * артефактов «как текстового файла по типу Sublime»): загрузка по URL,
 * нумерация строк, Esc — закрытие, ошибка загрузки.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import TextViewer from "./TextViewer";
import { TEXT_VIEWER_EVENT, openTextViewer } from "./textViewerEvent";

afterEach(() => vi.restoreAllMocks());

describe("TextViewer", () => {
  it("по умолчанию не рендерится", () => {
    const { container } = render(<TextViewer />);
    expect(container.querySelector('[data-testid="text-viewer"]')).toBeNull();
  });

  it("загружает текст по URL и показывает нумерацию строк", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({
      ok: true,
      text: async () => "первая\nвторая\nтретья",
    }));
    render(<TextViewer />);
    openTextViewer({ url: "/api/tasks/t/artifacts/a-2?raw=1", title: "Отчёт" });
    await waitFor(() => expect(screen.getByTestId("text-viewer")).toBeTruthy());
    await waitFor(() => expect(screen.getByText("первая")).toBeTruthy());
    expect(screen.getByText("вторая")).toBeTruthy();
    expect(screen.getByText("3")).toBeTruthy();
    expect(screen.getByText("3 строк")).toBeTruthy();
    expect(screen.getByText("Отчёт")).toBeTruthy();
  });

  it("Esc закрывает вьюер", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({
      ok: true, text: async () => "текст",
    }));
    render(<TextViewer />);
    openTextViewer({ url: "/x.txt" });
    await waitFor(() => expect(screen.getByTestId("text-viewer")).toBeTruthy());
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByTestId("text-viewer")).toBeNull();
  });

  it("ошибка загрузки показывает сообщение", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 404 }));
    render(<TextViewer />);
    window.dispatchEvent(new CustomEvent(TEXT_VIEWER_EVENT, {
      detail: { url: "/missing.txt" },
    }));
    await waitFor(() =>
      expect(screen.getByText("Не удалось загрузить файл")).toBeTruthy());
  });
});
