/**
 * Ссылка на файл презентации (.pptx) в чате задачи: карточка с кнопкой
 * «Просмотр» — слайды читаются роутом /api/inbox/deck/<файл> и открываются
 * в полноэкранном вьюере с листанием (уточнение владельца 22.12), рядом
 * обычная ссылка «Скачать». Подключается в Markdown.tsx вместо обычной <a>
 * для ссылок на .pptx.
 */
import React from "react";
import { openDeckFullscreen } from "./deckFullscreenEvent";
import { normalizeDeck } from "./DeckBlock";
import { normalizeDoc } from "./DocumentBlock";

/** Просматриваемые офисные форматы (уточнение владельца 22.12 21:31:
 *  презентации, документы Windows и таблицы) — слайды страниц отдаёт
 *  /api/inbox/deck (LibreOffice-рендер на сервере). */
const DECK_EXT_RE = /\.(pptx|doc|docx|rtf|odt|xls|xlsx|ods|csv|tsv)(?:[?#]|$)/i;
const TABLE_EXT_RE = /\.(xls|xlsx|ods|csv|tsv)$/i;
const DOC_EXT_RE = /\.(doc|docx|rtf|odt)$/i;

/** Ссылка ведёт на файл презентации? (процент-кодирование кириллицы —
 *  decodeURIComponent, как в комментарии к hrefSafe). */
export function isPresentationHref(href: string): boolean {
  let decoded = href;
  try {
    decoded = decodeURIComponent(href);
  } catch { /* невалидная последовательность — проверяем как есть */ }
  return DECK_EXT_RE.test(decoded);
}

/** Имя файла — презентация? (для списка вложений задачи). */
export function isPresentationFile(name: string): boolean {
  return DECK_EXT_RE.test(name);
}

/** Иконка карточки по типу файла: слайды / таблица / документ. */
export function deckIcon(name: string): string {
  if (TABLE_EXT_RE.test(name)) return "📊";
  if (DOC_EXT_RE.test(name)) return "📄";
  return "🎞";
}

/** Имя файла из ссылки (для подписи карточки). */
function fileName(href: string): string {
  let decoded = href;
  try {
    decoded = decodeURIComponent(href);
  } catch { /* как есть */ }
  return decoded.split("/").pop() || decoded;
}

/** Относительный путь файла для роута /api/inbox/deck: вложения хранятся
 *  как «ГГГГ/ММ/ДД/имя.pptx» — по голому имени роут находит только файлы
 *  в корне inbox, поэтому путь из ссылки сохраняем целиком (уточнение
 *  владельца 22.12: просмотр вложения из блока «Файлы»). */
function deckPath(href: string): string {
  let decoded = href;
  try {
    decoded = decodeURIComponent(href);
  } catch { /* как есть */ }
  const m = decoded.match(/^\/api\/inbox\/(.+)$/);
  if (m) return m[1];
  return decoded.split("/").pop() || decoded;
}

export default function PresentationLink({ href, label }: {
  href: string; label?: string;
}): JSX.Element {
  const [state, setState] = React.useState<"idle" | "loading" | "error">("idle");
  const name = React.useMemo(() => fileName(href), [href]);
  const path = React.useMemo(() => deckPath(href), [href]);

  const open = async () => {
    setState("loading");
    try {
      const res = await fetch(
        `/api/inbox/deck/${path.split("/").map(encodeURIComponent).join("/")}`);
      if (!res.ok) throw new Error(String(res.status));
      const data = await res.json();
      // Презентация — слайды; офисный файл — «живой» документ из блоков
      // (уточнение владельца 23.12: word/excel не картинками).
      if (!normalizeDeck(data) && !normalizeDoc(data)) throw new Error("bad deck");
      openDeckFullscreen({ deck: data, title: data.title || name });
      setState("idle");
    } catch {
      setState("error");
    }
  };

  return (
    <span className="my-1 inline-flex max-w-full items-center gap-2 rounded-lg
      border border-edge bg-panel-2/40 px-2 py-1 text-[0.8125rem]"
      data-testid="presentation-link">
      <span aria-hidden>{deckIcon(name)}</span>
      <span className="truncate" title={name}>{label || name}</span>
      <button onClick={open} disabled={state === "loading"}
        title="Открыть файл на весь экран (листание страниц стрелками)"
        className="shrink-0 rounded border border-accent/40 bg-accent/10 px-2
        py-0.5 hover:bg-accent/20 disabled:opacity-50">
        {state === "loading" ? "…" : "Просмотр"}
      </button>
      <a href={href} target="_blank" rel="noopener noreferrer"
        className="shrink-0 text-accent-2 underline decoration-accent/40
        hover:text-accent-2">
        Скачать
      </a>
      {state === "error" && (
        <span className="text-bad">не удалось открыть</span>
      )}
    </span>
  );
}
