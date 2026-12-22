/**
 * Презентация из блока результата result-blocks (type: "deck").
 * Формат данных: {title, slides: [{title?, subtitle?, bullets?, body?, notes?}]}.
 * Слайды рендерятся канвой фиксированной пропорции 16:9 (SlideCanvas) —
 * как стандартные слайды PowerPoint, с навигацией и полноэкранным режимом
 * (событие из deckFullscreenEvent).
 */
import React from "react";
import { openDeckFullscreen } from "./deckFullscreenEvent";

export type DeckSlide = {
  title?: string | null;
  subtitle?: string | null;
  bullets?: string[];
  body?: string | null;
  notes?: string | null;
  /** URL картинки полноценного рендера слайда (server/pptx_render.py):
   *  вид с реальными стилями и фоном файла (уточнение владельца 22.12). */
  image?: string | null;
};

export type DeckData = {
  title: string;
  slides: DeckSlide[];
};

/** Канва слайда 16:9 в дизайн-пикселях (стандарт PowerPoint с 2013 г.). */
export const SLIDE_W = 960;
export const SLIDE_H = 540;

/**
 * Слайд-канва фиксированной пропорции 16:9: контент верстается в
 * дизайн-размере 960×540 и масштабируется под ширину контейнера, поэтому
 * слайд всегда выглядит как стандартный слайд презентации, а не адаптивный
 * блок (уточнение владельца 22.12).
 */
export function SlideCanvas({ children, className = "", padded = true }: {
  children: React.ReactNode; className?: string; padded?: boolean;
}): JSX.Element {
  const ref = React.useRef<HTMLDivElement | null>(null);
  const [scale, setScale] = React.useState(1);

  React.useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => {
      const w = el.clientWidth;
      if (w > 0) setScale(w / SLIDE_W);
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  return (
    <div ref={ref} data-testid="slide-canvas" className={`w-full ${className}`}
      style={{ height: SLIDE_H * scale }}>
      <div
        style={{
          width: SLIDE_W,
          height: SLIDE_H,
          transform: `scale(${scale})`,
          transformOrigin: "top left",
        }}
        className="overflow-hidden rounded-lg bg-white text-neutral-900 shadow-lg"
      >
        <div className={padded ? "flex h-full flex-col px-14 py-11" : "h-full w-full"}>{children}</div>
      </div>
    </div>
  );
}

const INLINE_BOLD_RE = /\*\*(.+?)\*\*/g;
const INLINE_CODE_RE = /`([^`]+)`/g;

/** Простейший рендер **жирного** и `кода` — без внешнего markdown-парсера. */
function renderInline(text: string): React.ReactNode {
  const parts: React.ReactNode[] = [];
  let last = 0;
  let key = 0;
  for (const m of text.matchAll(INLINE_BOLD_RE)) {
    const before = text.slice(last, m.index);
    if (before) parts.push(before);
    parts.push(<strong key={`b${key++}`}>{m[1]}</strong>);
    last = m.index + m[0].length;
  }
  for (const m of text.slice(last).matchAll(INLINE_CODE_RE)) {
    const idx = last + (m.index || 0);
    const before = text.slice(last, idx);
    if (before) parts.push(before);
    parts.push(<code key={`c${key++}`} className="rounded bg-neutral-100 px-1.5 py-0.5 text-[0.8em]">{m[1]}</code>);
    last = idx + m[0].length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return parts;
}

/**
 * Слайд презентации: заголовок, подзаголовок, буллеты, текст, заметки.
 * Типографика — в дизайн-пикселях канвы 960×540 (внутри SlideCanvas).
 */
export function DeckSlideView({ slide }: { slide: DeckSlide }): JSX.Element {
  const title = slide.title || "";
  const subtitle = slide.subtitle || "";
  const bullets = Array.isArray(slide.bullets) ? slide.bullets : [];
  const body = slide.body || "";
  const notes = slide.notes || "";
  // Полноценный рендер слайда картинкой (стили и фон из файла) — без
  // текстовой вёрстки поверх; текст остаётся фолбэком, если картинка
  // не догрузилась (onError снимает флаг).
  const [imgOk, setImgOk] = React.useState(true);
  React.useEffect(() => { setImgOk(true); }, [slide.image]);
  if (slide.image && imgOk) {
    return (
      <img src={slide.image} alt={title || "Слайд"}
        onError={() => setImgOk(false)}
        className="block h-full w-full object-fill" draggable={false} />
    );
  }
  return (
    <>
      {title && (
        <h3 className="shrink-0 font-semibold leading-tight text-[40px]">
          {renderInline(title)}
        </h3>
      )}
      {subtitle && (
        <p className="shrink-0 text-[22px] leading-snug text-neutral-500">{renderInline(subtitle)}</p>
      )}
      {bullets.length > 0 && (
        <ul className="min-h-0 flex-1 list-disc space-y-2.5 overflow-y-auto pl-9 pt-1 marker:text-neutral-400">
          {bullets.map((b, i) => (
            <li key={i} className="text-[26px] leading-snug">{renderInline(b)}</li>
          ))}
        </ul>
      )}
      {!bullets.length && body && (
        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pt-1 text-[26px] leading-snug">
          {body.split(/\n{2,}/).map((p, i) => (
            <p key={i}>{renderInline(p)}</p>
          ))}
        </div>
      )}
      <div className="shrink-0" />
      {notes && (
        <p className="shrink-0 border-t border-neutral-200 pt-3 text-[16px] text-neutral-500">
          {renderInline(notes)}
        </p>
      )}
    </>
  );
}

export function normalizeDeck(data: unknown): DeckData | null {
  if (!data || typeof data !== "object") return null;
  const d = data as Record<string, unknown>;
  const title = typeof d.title === "string" ? d.title.trim() : "";
  const slidesRaw = Array.isArray(d.slides) ? d.slides : [];
  if (!title || !slidesRaw.length) return null;
  const slides: DeckSlide[] = [];
  for (const s of slidesRaw) {
    if (!s || typeof s !== "object") continue;
    const raw = s as Record<string, unknown>;
    slides.push({
      title: typeof raw.title === "string" ? raw.title : null,
      subtitle: typeof raw.subtitle === "string" ? raw.subtitle : null,
      bullets: Array.isArray(raw.bullets)
        ? raw.bullets.filter((x): x is string => typeof x === "string")
        : [],
      body: typeof raw.body === "string" ? raw.body : null,
      notes: typeof raw.notes === "string" ? raw.notes : null,
      image: typeof raw.image === "string" ? raw.image : null,
    });
  }
  return slides.length ? { title, slides } : null;
}

export default function DeckBlock({ block }: { block: { data: unknown } }): JSX.Element {
  const deck = React.useMemo(() => normalizeDeck(block.data), [block.data]);
  const [idx, setIdx] = React.useState(0);
  const [copied, setCopied] = React.useState(false);

  React.useEffect(() => { setIdx(0); }, [block.data]);

  if (!deck) {
    return (
      <div className="my-1 rounded-lg border border-bad/40 bg-panel-2/50 p-2 text-[0.8125rem] text-muted">
        ⚠️ Презентация не отрисовалась — данные не потеряны, чат продолжается.
      </div>
    );
  }

  const total = deck.slides.length;
  const cur = Math.max(0, Math.min(idx, total - 1));
  const slide = deck.slides[cur];

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(JSON.stringify(deck, null, 2));
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch { /* clipboard недоступен — молча */ }
  };

  return (
    <div className="my-1 rounded-lg border border-edge bg-panel-2/40 p-2" data-testid="result-deck">
      <div className="flex items-center gap-2 pb-1 text-[0.75rem] text-muted">
        <span className="truncate">{deck.title}</span>
        <span className="shrink-0 rounded border border-edge px-1" title="Формат слайда">16:9</span>
        <div className="ml-auto flex items-center gap-1">
          <button onClick={copy} className="rounded border border-edge px-1.5 py-0.5
            hover:text-text" title="Скопировать JSON презентации">
            {copied ? "✓" : "⧉"}
          </button>
          <button
            onClick={() => openDeckFullscreen({ deck, title: deck.title })}
            className="rounded border border-edge px-1.5 py-0.5 hover:text-text"
            title="Открыть на весь экран"
          >
            ⛶
          </button>
        </div>
      </div>
      <SlideCanvas padded={!slide.image}>
        <DeckSlideView slide={slide} />
      </SlideCanvas>
      <div className="mt-1.5 flex items-center gap-2 text-[0.75rem] text-muted">
        <button
          disabled={cur === 0}
          onClick={() => setIdx(cur - 1)}
          className="rounded border border-edge px-1.5 py-0.5 disabled:opacity-40"
          title="Предыдущий слайд"
        >‹</button>
        <span className="tabular-nums">{cur + 1} / {total}</span>
        <button
          disabled={cur >= total - 1}
          onClick={() => setIdx(cur + 1)}
          className="rounded border border-edge px-1.5 py-0.5 disabled:opacity-40"
          title="Следующий слайд"
        >›</button>
        <div className="ml-2 flex-1 h-1.5 rounded-full bg-panel-2 overflow-hidden">
          <div className="h-full bg-accent rounded-full transition-all"
               style={{ width: `${((cur + 1) / total) * 100}%` }} />
        </div>
      </div>
    </div>
  );
}
