/**
 * Событие текстового вьюера (аналог deckFullscreenEvent): отдельный модуль
 * без React-зависимостей, чтобы кнопку «Просмотр» у артефактов и текстовых
 * вложений можно было вызывать из любого места без циклов импорта.
 */
export const TEXT_VIEWER_EVENT = "assistant:text-viewer";

export type TextViewerDetail = {
  /** URL, откуда загрузить текст (артефакт или вложение). */
  url: string;
  /** Подпись в шапке вьюера. */
  title?: string;
};

export function openTextViewer(detail: TextViewerDetail): void {
  window.dispatchEvent(new CustomEvent(TEXT_VIEWER_EVENT, { detail }));
}
