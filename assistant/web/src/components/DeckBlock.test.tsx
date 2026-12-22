/**
 * Тесты полноценного рендера слайдов картинкой (уточнение владельца 22.12:
 * «отображается с примитивным форматированием и без фона… нужен просмотр
 * полноценный») — слайд с URL картинки рендерится изображением на канве,
 * при ошибке загрузки — фолбэк на текстовый рендер.
 */
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import DeckBlock, { normalizeDeck } from "./DeckBlock";

const IMG_DECK = {
  title: "Демо",
  slides: [
    { title: "Титул", bullets: ["a"], image: "/api/deck-render/abc/slide-0.png" },
    { title: "", bullets: [], image: "/api/deck-render/abc/slide-1.png" },
  ],
};

describe("полноценный рендер слайдов", () => {
  it("normalizeDeck сохраняет image слайда", () => {
    const deck = normalizeDeck(IMG_DECK);
    expect(deck).not.toBeNull();
    expect(deck!.slides[0].image).toBe("/api/deck-render/abc/slide-0.png");
    expect(deck!.slides[1].image).toBe("/api/deck-render/abc/slide-1.png");
  });

  it("normalizeDeck отбрасывает нестроковый image", () => {
    const deck = normalizeDeck({
      title: "Демо",
      slides: [{ image: 42 }, { image: "/ok.png" }],
    });
    expect(deck).not.toBeNull();
    expect(deck!.slides[0].image).toBeNull();
    expect(deck!.slides[1].image).toBe("/ok.png");
  });

  it("слайд с картинкой рендерится <img> на канве без отступов", () => {
    render(<DeckBlock block={{ data: IMG_DECK }} />);
    const canvas = screen.getByTestId("slide-canvas");
    const img = canvas.querySelector("img");
    expect(img).not.toBeNull();
    expect(img!.getAttribute("src")).toBe("/api/deck-render/abc/slide-0.png");
    expect(img!.getAttribute("alt")).toBe("Титул");
  });

  it("ошибка загрузки картинки — текстовый фолбэк слайда", async () => {
    render(<DeckBlock block={{ data: IMG_DECK }} />);
    const img = screen.getByTestId("slide-canvas").querySelector("img");
    expect(img).not.toBeNull();
    img!.dispatchEvent(new Event("error"));
    await waitFor(() => expect(screen.getByText("Титул")).toBeTruthy());
    expect(screen.getByText("a")).toBeTruthy();
  });
});
