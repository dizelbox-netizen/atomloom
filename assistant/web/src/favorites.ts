import { useCallback, useEffect, useState } from "react";

/** Избранные задачи (T3530): отдельная папка для быстрого доступа — фильтр
 *  «Избранное» на доске задач и секция в сайдбаре. Хранение — localStorage
 *  под прежним ключом assistant.pinned: раньше там жили «закреплённые»
 *  звёздочкой, они автоматически становятся избранными. Синхронизация между
 *  компонентами и вкладками — событие storage + собственное событие
 *  assistant:favorites (в пределах вкладки). */

const KEY = "assistant.pinned";
const EVENT = "assistant:favorites";
/** Разумный потолок: избранное — это «папка», а не архив; новые вытесняют
 *  старые при переполнении. */
export const FAVORITES_MAX = 20;

export function loadFavorites(): string[] {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(KEY) || "[]");
    if (Array.isArray(raw))
      return raw
        .filter((x): x is string => typeof x === "string")
        .slice(0, FAVORITES_MAX);
  } catch {
    /* битый JSON — считаем список пустым */
  }
  return [];
}

function saveFavorites(ids: string[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(ids));
  } catch {
    /* localStorage недоступен — избранное не запомнится, не мешаем */
  }
  // своя вкладка не получает storage-событие — уведомляем явно
  window.dispatchEvent(new CustomEvent(EVENT));
}

export function useFavorites(): {
  favorites: string[];
  toggle: (id: string) => void;
} {
  const [favorites, setFavorites] = useState<string[]>(loadFavorites);
  useEffect(() => {
    const sync = () => setFavorites(loadFavorites());
    window.addEventListener("storage", sync);
    window.addEventListener(EVENT, sync);
    return () => {
      window.removeEventListener("storage", sync);
      window.removeEventListener(EVENT, sync);
    };
  }, []);
  const toggle = useCallback((id: string) => {
    const cur = loadFavorites();
    const next = cur.includes(id)
      ? cur.filter((x) => x !== id)
      : [id, ...cur].slice(0, FAVORITES_MAX);
    saveFavorites(next);
    setFavorites(next);
  }, []);
  return { favorites, toggle };
}
