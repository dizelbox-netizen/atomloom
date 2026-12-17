import { renderHook, act } from "@testing-library/react";
import { describe, expect, it, beforeEach } from "vitest";
import { useTheme } from "./useTheme";

/** jsdom не умеет matchMedia — минимальная заглушка. */
if (!window.matchMedia) {
  (window as unknown as { matchMedia: unknown }).matchMedia = (q: string) => ({
    matches: false,
    media: q,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
    onchange: null,
  });
}

describe("useTheme", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.className = "";
  });

  it("по умолчанию тёмная тема: класс light не ставится", () => {
    renderHook(() => useTheme());
    expect(document.documentElement.classList.contains("light")).toBe(false);
    expect(localStorage.getItem("assistant.theme")).toBe("dark");
  });

  it("light ставит класс и сохраняется", () => {
    const { result } = renderHook(() => useTheme());
    act(() => result.current.setMode("light"));
    expect(document.documentElement.classList.contains("light")).toBe(true);
    expect(localStorage.getItem("assistant.theme")).toBe("light");
  });

  it("cycle: dark → light → system → dark", () => {
    const { result } = renderHook(() => useTheme());
    act(() => result.current.cycle());
    expect(result.current.mode).toBe("light");
    act(() => result.current.cycle());
    expect(result.current.mode).toBe("system");
    act(() => result.current.cycle());
    expect(result.current.mode).toBe("dark");
    expect(document.documentElement.classList.contains("light")).toBe(false);
  });

  it("восстанавливает сохранённый режим при монтировании", () => {
    localStorage.setItem("assistant.theme", "light");
    const { result } = renderHook(() => useTheme());
    expect(result.current.mode).toBe("light");
    expect(document.documentElement.classList.contains("light")).toBe(true);
  });
});

it("меняет тему одновременно в меню и палитре", () => {
  localStorage.setItem("assistant.theme", "dark");
  const { result } = renderHook(() => [useTheme(), useTheme()]);
  act(() => result.current[0].cycle());
  expect(result.current[1].mode).toBe("light");
  act(() => result.current[1].setMode("dark"));
  expect(result.current[0].mode).toBe("dark");
});
