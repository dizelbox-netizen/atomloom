/**
 * Событие полноэкранного просмотра презентации из блока результата
 * (аналог MarkdownFullscreen): отдельный модуль без React-зависимостей,
 * чтобы кнопку «на весь экран» можно было вызывать из чата задачи
 * без циклов импорта.
 */
export const DECK_FULLSCREEN_EVENT = "assistant:deck-fullscreen";

export type DeckFullscreenDetail = {
  /** данные блока deck из result-blocks. */
  deck: unknown;
  /** подпись в шапке оверлея. */
  title?: string;
};

export function openDeckFullscreen(detail: DeckFullscreenDetail): void {
  window.dispatchEvent(new CustomEvent(DECK_FULLSCREEN_EVENT, { detail }));
}
