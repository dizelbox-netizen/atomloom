/**
 * Тесты контролов просмотра у «Результаты и артефакты» (уточнение
 * владельца 22.12): текстовые артефакты открываются в текстовом вьюере,
 * артефакт .pptx — в слайдовом вьюере по роуту deck.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import TaskArtifacts from "./TaskArtifacts";
import { TEXT_VIEWER_EVENT } from "./textViewerEvent";
import { DECK_FULLSCREEN_EVENT } from "./deckFullscreenEvent";

afterEach(() => vi.restoreAllMocks());

describe("TaskArtifacts: контролы просмотра", () => {
  it("текстовый артефакт — кнопка «Просмотр» открывает текстовый вьюер", async () => {
    let event: CustomEvent | null = null;
    const listener = (e: Event) => { event = e as CustomEvent; };
    window.addEventListener(TEXT_VIEWER_EVENT, listener);
    try {
      render(<TaskArtifacts taskId="t1" artifacts={[
        { id: "a-2", type: "text", name: "artifact-report" },
      ]} />);
      await userEvent.click(screen.getByText("Просмотр"));
      await waitFor(() => expect(event).not.toBeNull());
      expect((event as CustomEvent).detail).toEqual({
        url: "/api/tasks/t1/artifacts/a-2?raw=1",
        title: "artifact-report",
      });
    } finally {
      window.removeEventListener(TEXT_VIEWER_EVENT, listener);
    }
  });

  it("артефакт .pptx — «Просмотр» запрашивает слайды роутом deck", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ title: "Демо", slides: [{ title: "Слайд 1" }] }),
    });
    vi.stubGlobal("fetch", fetchMock);
    let event: CustomEvent | null = null;
    const listener = (e: Event) => { event = e as CustomEvent; };
    window.addEventListener(DECK_FULLSCREEN_EVENT, listener);
    try {
      render(<TaskArtifacts taskId="t1" artifacts={[
        { id: "a-7", type: "file", name: "Демо-презентация PPTX",
          path: "/state/inbox/демо.pptx" },
      ]} />);
      await userEvent.click(screen.getByText("Просмотр"));
      await waitFor(() => expect(event).not.toBeNull());
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/tasks/t1/artifacts/a-7/deck");
      const detail = (event as CustomEvent).detail;
      expect(detail.deck.title).toBe("Демо");
      expect(detail.deck.slides).toHaveLength(1);
    } finally {
      window.removeEventListener(DECK_FULLSCREEN_EVENT, listener);
    }
  });

  it("ошибка открытия показывает «не удалось открыть», артефакт остаётся", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 404 }));
    render(<TaskArtifacts taskId="t1" artifacts={[
      { id: "a-7", type: "file", name: "Демо-презентация PPTX",
        path: "/state/inbox/демо.pptx" },
    ]} />);
    await userEvent.click(screen.getByText("Просмотр"));
    await waitFor(() => expect(screen.getByText("не удалось открыть")).toBeTruthy());
    expect(screen.getByTitle("Открыть сохранённый результат").textContent)
      .toContain("Демо-презентация PPTX");
  });

  it("у произвольного файла без типа кнопки «Просмотр» нет", () => {
    render(<TaskArtifacts taskId="t1" artifacts={[
      { id: "a-9", type: "file", name: "archive.zip" },
    ]} />);
    expect(screen.queryByText("Просмотр")).toBeNull();
  });
});
