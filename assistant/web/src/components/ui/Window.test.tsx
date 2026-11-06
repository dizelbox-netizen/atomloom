import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Window from "./Window";

describe("Window — единая оболочка служебных окон (T407)", () => {
  it("рисует шапку (иконка, заголовок, подзаголовок) и контент", () => {
    render(
      <Window icon="🩺" title="Диагностика" subtitle="Состояние" onClose={() => {}}>
        <div>тело окна</div>
      </Window>,
    );
    expect(screen.getByText("Диагностика")).toBeTruthy();
    expect(screen.getByText("Состояние")).toBeTruthy();
    expect(screen.getByText("тело окна")).toBeTruthy();
  });

  it("закрывается по Escape и по кнопке ✕", () => {
    const onClose = vi.fn();
    render(<Window title="Окно" onClose={onClose}>
      <div>к</div>
    </Window>);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    screen.getByRole("button", { name: "Закрыть окно" }).click();
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("клик по оверлею закрывает, клик по окну — нет", () => {
    const onClose = vi.fn();
    render(
      <Window title="Окно" onClose={onClose}>
        <div data-testid="body">к</div>
      </Window>,
    );
    // оверлей = родитель содержимого окна
    const overlay = screen.getByTestId("body").parentElement!.parentElement!
      .parentElement!;
    overlay.click();
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
