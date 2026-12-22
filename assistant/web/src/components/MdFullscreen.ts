/**
 * Событие полноэкранного просмотра markdown (T4040): отдельный модуль без
 * React-зависимостей, чтобы кнопки «на весь экран» могли вызывать и
 * Markdown.tsx, и CodeBlock.tsx, и панель задачи без циклов импорта
 * (просмотрщик MarkdownFullscreen.tsx импортирует Markdown, Markdown —
 * только этот модуль).
 */
export const MD_FULLSCREEN_EVENT = "assistant:md-fullscreen";

export type MdFullscreenDetail = {
  /** markdown-текст (или код, если code=true). */
  text: string;
  /** подпись в шапке оверлея. */
  title?: string;
  /** текст — исходный код: рендерить код-блоком, а не markdown. */
  code?: boolean;
  /** язык код-блока (при code=true). */
  lang?: string;
};

export function openMarkdownFullscreen(detail: MdFullscreenDetail): void {
  window.dispatchEvent(new CustomEvent(MD_FULLSCREEN_EVENT, { detail }));
}
