import { useEffect, useState } from "react";

/**
 * Управление темой интерфейса: dark | light | system (T407).
 * Состояние переживает перезагрузку (localStorage «assistant.theme»);
 * «system» следит за prefers-color-scheme браузера в реальном времени.
 * Тёмная — базовая тема: класс light на <html> включает светлые токены.
 */
export type ThemeMode = "dark" | "light" | "system";

const KEY = "assistant.theme";

function loadMode(): ThemeMode {
  // Глубокая ссылка: ?theme=light|dark|system имеет приоритет над
  // сохранённой настройкой (удобно делиться скриншотами/проверками).
  try {
    const url = new URLSearchParams(window.location.search).get("theme");
    if (url === "light" || url === "dark" || url === "system") return url;
  } catch {
    /* разбор URL недоступен — берём сохранённое */
  }
  try {
    const v = localStorage.getItem(KEY);
    return v === "light" || v === "dark" || v === "system" ? v : "dark";
  } catch {
    return "dark";
  }
}

/** Применить режим к <html>: убираем/ставим класс light (dark — базовый). */
function applyMode(mode: ThemeMode) {
  const root = document.documentElement;
  const sysLight =
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-color-scheme: light)").matches;
  root.classList.toggle("light", mode === "light" || (mode === "system" && sysLight));
}

export function useTheme(): {
  mode: ThemeMode;
  setMode: (m: ThemeMode) => void;
  /** Цикл для одной кнопки: dark → light → system → dark. */
  cycle: () => void;
  /** Что сейчас реально отрисовано (для подписи кнопки). */
  resolved: "dark" | "light";
} {
  const [mode, setModeState] = useState<ThemeMode>(loadMode);
  const [resolved, setResolved] = useState<"dark" | "light">(() =>
    document.documentElement.classList.contains("light") ? "light" : "dark",
  );

  const setMode = (next: ThemeMode) => {
    window.dispatchEvent(new CustomEvent("assistant:theme", { detail: next }));
  };
  useEffect(() => {
    const sync = (event: Event) => setModeState((event as CustomEvent<ThemeMode>).detail);
    window.addEventListener("assistant:theme", sync);
    return () => window.removeEventListener("assistant:theme", sync);
  }, []);

  useEffect(() => {
    applyMode(mode);
    setResolved(
      document.documentElement.classList.contains("light") ? "light" : "dark",
    );
    try {
      localStorage.setItem(KEY, mode);
    } catch {
      /* localStorage недоступен — тема не запомнится, не мешаем */
    }
    if (mode !== "system") return;
    // system: следим за сменой темы ОС
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    const onChange = () => {
      applyMode("system");
      setResolved(mq.matches ? "light" : "dark");
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [mode]);

  return {
    mode,
    setMode,
    cycle: () => setMode(mode === "dark" ? "light" : mode === "light" ? "system" : "dark"),
    resolved,
  };
}
