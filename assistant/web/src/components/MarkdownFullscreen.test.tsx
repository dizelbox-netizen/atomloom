import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import Markdown from "./Markdown";
import MarkdownFullscreen from "./MarkdownFullscreen";
import { MD_FULLSCREEN_EVENT } from "./MdFullscreen";

/** T4040: кнопка «на весь экран» у блоков markdown открывает полноэкранный
 *  просмотрщик (событие MD_FULLSCREEN_EVENT), Esc закрывает. */
describe("MarkdownFullscreen (T4040)", () => {
  it("кнопка на callout-блоке открывает оверлей с содержимым блока", () => {
    render(
      <>
        <Markdown text={":::info\nТестовый блок\n:::"} />
        <MarkdownFullscreen />
      </>,
    );
    const btn = screen.getByTitle("На весь экран");
    fireEvent.click(btn);
    expect(screen.getAllByText(/Тестовый блок/).length).toBeGreaterThan(0);
    // исходник блока передан в оверлей вместе с маркером :::
    expect(screen.getByText(/Блок info/)).toBeTruthy();
  });

  it("Esc закрывает оверлей", () => {
    render(
      <>
        <Markdown text={":::info\nТестовый блок\n:::"} />
        <MarkdownFullscreen />
      </>,
    );
    fireEvent.click(screen.getByTitle("На весь экран"));
    expect(screen.getAllByText(/Тестовый блок/).length).toBeGreaterThan(0);
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByText(/Блок info/)).toBeNull();
  });

  it("событие без текста не открывает оверлей", () => {
    render(<MarkdownFullscreen />);
    window.dispatchEvent(new CustomEvent(MD_FULLSCREEN_EVENT, { detail: {} }));
    expect(screen.queryByText("Markdown")).toBeNull();
  });

  it("клик мимо (по фону) закрывает оверлей", () => {
    render(
      <>
        <Markdown text={":::info\nТестовый блок\n:::"} />
        <MarkdownFullscreen />
      </>,
    );
    fireEvent.click(screen.getByTitle("На весь экран"));
    const backdrop = screen.getByText(/Esc — закрыть/).parentElement;
    expect(backdrop).toBeTruthy();
    fireEvent.mouseDown(backdrop as Element);
    expect(screen.queryByText(/Блок info/)).toBeNull();
  });
});
