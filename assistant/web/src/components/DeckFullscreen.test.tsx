/**
 * Тесты полноэкранного вьюера презентации: разворот на максимум свободного
 * места, кнопка нативного полного экрана (Fullscreen API), Esc — закрытие
 * из обычного режима (уточнение владельца 22.12).
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import DeckFullscreen from "./DeckFullscreen";
import { openDeckFullscreen } from "./deckFullscreenEvent";

const DECK = {
  title: "Демо",
  slides: [
    { title: "Слайд 1", bullets: ["a"] },
    { title: "Слайд 2", bullets: ["b"] },
  ],
};

afterEach(() => vi.restoreAllMocks());

describe("DeckFullscreen: расширенный экран", () => {
  it("открывается по событию, канва слайда на месте", async () => {
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByTestId("deck-fullscreen")).toBeTruthy());
    expect(screen.getByText("Слайд 1")).toBeTruthy();
    expect(screen.getByText("1 / 2")).toBeTruthy();
  });

  it("кнопка «Развернуть» вызывает requestFullscreen", async () => {
    const requestFullscreen = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(document, "fullscreenElement", {
      configurable: true, get: () => null,
    });
    if (!HTMLElement.prototype.requestFullscreen) {
      Object.defineProperty(HTMLElement.prototype, "requestFullscreen", {
        configurable: true, value: requestFullscreen,
      });
    } else {
      vi.spyOn(HTMLElement.prototype, "requestFullscreen").mockImplementation(requestFullscreen);
    }
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByTestId("deck-fullscreen")).toBeTruthy());
    await userEvent.click(screen.getByTitle(/Развернуть на весь экран браузера/));
    expect(requestFullscreen).toHaveBeenCalled();
  });

  it("Esc закрывает вьюер вне нативного полного экрана", async () => {
    Object.defineProperty(document, "fullscreenElement", {
      configurable: true, get: () => null,
    });
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByTestId("deck-fullscreen")).toBeTruthy());
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByTestId("deck-fullscreen")).toBeNull();
  });

  it("в нативном полном экране Esc не закрывает вьюер", async () => {
    Object.defineProperty(document, "fullscreenElement", {
      configurable: true, get: () => ({ nodeType: 1 }),
    });
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByTestId("deck-fullscreen")).toBeTruthy());
    await userEvent.keyboard("{Escape}");
    expect(screen.getByTestId("deck-fullscreen")).toBeTruthy();
  });

  it("стрелки листают слайды", async () => {
    Object.defineProperty(document, "fullscreenElement", {
      configurable: true, get: () => null,
    });
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByText("Слайд 1")).toBeTruthy());
    await userEvent.keyboard("{ArrowRight}");
    expect(screen.getByText("Слайд 2")).toBeTruthy();
    expect(screen.getByText("2 / 2")).toBeTruthy();
  });
});

describe("DeckFullscreen: живой документ (уточнение владельца 23.12)", () => {
  const DOC = {
    title: "Демо-документ",
    kind: "document",
    blocks: [
      { t: "h", level: 1, text: "Раздел 1" },
      { t: "p", text: "Абзац текста документа." },
      { t: "table", rows: [["Имя", "Сумма"], ["Позиция 1", "200"]] },
    ],
  };

  it("document-JSON открывается сплошным документом без слайдов", async () => {
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DOC, title: "Демо-документ" });
    await waitFor(() => expect(screen.getByTestId("deck-fullscreen")).toBeTruthy());
    expect(screen.getByTestId("document-view")).toBeTruthy();
    expect(screen.getByText("Раздел 1")).toBeTruthy();
    expect(screen.getByText("Абзац текста документа.")).toBeTruthy();
    expect(screen.getByText("Позиция 1")).toBeTruthy();
    expect(screen.queryByText("1 / 1")).toBeNull();
  });

  it("Esc закрывает документ", async () => {
    Object.defineProperty(document, "fullscreenElement", {
      configurable: true, get: () => null,
    });
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DOC, title: "Демо-документ" });
    await waitFor(() => expect(screen.getByTestId("document-view")).toBeTruthy());
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByTestId("deck-fullscreen")).toBeNull();
  });

  it("после документа слайды открываются обычным вьюером", async () => {
    render(<DeckFullscreen />);
    openDeckFullscreen({ deck: DOC, title: "Демо-документ" });
    await waitFor(() => expect(screen.getByTestId("document-view")).toBeTruthy());
    openDeckFullscreen({ deck: DECK, title: "Демо" });
    await waitFor(() => expect(screen.getByText("Слайд 1")).toBeTruthy());
    expect(screen.queryByTestId("document-view")).toBeNull();
  });
});
