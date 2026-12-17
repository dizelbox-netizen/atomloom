import { useEffect, useRef } from "react";

/** Фоновая вкладка получает события по WebSocket. Опрос возобновляем сразу
 * при возвращении и не запускаем параллельные копии медленного запроса. */
export function useVisiblePoll<T>(
  load: () => Promise<T>, apply: (data: T) => void, interval: number,
  onError?: () => void,
) {
  const callbacks = useRef({ apply, onError });
  callbacks.current = { apply, onError };
  useEffect(() => {
    let closed = false;
    let pending = false;
    const refresh = async () => {
      if (document.hidden || pending) return;
      pending = true;
      try {
        const value = await load();
        if (!closed) callbacks.current.apply(value);
      } catch {
        if (!closed) callbacks.current.onError?.();
      } finally {
        pending = false;
      }
    };
    void refresh();
    const timer = window.setInterval(refresh, interval);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      closed = true;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [load, interval]);
}
