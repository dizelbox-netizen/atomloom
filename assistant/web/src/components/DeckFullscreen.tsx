/**
 * Полноэкранный просмотрщик презентации (тип deck в result-blocks):
 * слайд занимает максимум свободного места браузера, кнопка «Развернуть» —
 * нативный полноэкранный режим (Fullscreen API), панели управления
 * скрываются при простое мыши; Esc/клик мимо — закрыть, стрелки — листать.
 */
import React, { useCallback, useEffect, useRef, useState } from "react";
import { DECK_FULLSCREEN_EVENT, DeckFullscreenDetail } from "./deckFullscreenEvent";
import { DeckSlideView, SlideCanvas, normalizeDeck } from "./DeckBlock";
import DocumentView, { normalizeDoc } from "./DocumentBlock";

/** Через сколько секунд простоя мыши прятать панели управления. */
const CHROME_HIDE_MS = 3000;

export default function DeckFullscreen(): JSX.Element {
  const [deck, setDeck] = useState<ReturnType<typeof normalizeDeck>>(null);
  const [doc, setDoc] = useState<ReturnType<typeof normalizeDoc>>(null);
  const [title, setTitle] = useState<string>("");
  const [idx, setIdx] = useState(0);
  const [chromeVisible, setChromeVisible] = useState(true);
  const [nativeFs, setNativeFs] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const hideTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const close = useCallback(() => { setDeck(null); setDoc(null); }, []);

  useEffect(() => {
    const onOpen = (e: Event) => {
      const d = (e as CustomEvent).detail as DeckFullscreenDetail | undefined;
      if (!d || !d.deck) return;
      // Офисный файл приходит «живым» документом (уточнение владельца
      // 23.12) — блоки текста и таблиц; презентация — слайдами.
      setDoc(normalizeDoc(d.deck));
      setDeck(normalizeDeck(d.deck));
      setTitle(d.title || "Презентация");
      setIdx(0);
      setChromeVisible(true);
    };
    window.addEventListener(DECK_FULLSCREEN_EVENT, onOpen);
    return () => window.removeEventListener(DECK_FULLSCREEN_EVENT, onOpen);
  }, []);

  useEffect(() => {
    const onFsChange = () => setNativeFs(Boolean(document.fullscreenElement));
    document.addEventListener("fullscreenchange", onFsChange);
    return () => document.removeEventListener("fullscreenchange", onFsChange);
  }, []);

  const pokeChrome = useCallback(() => {
    setChromeVisible(true);
    if (hideTimer.current) clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => setChromeVisible(false), CHROME_HIDE_MS);
  }, []);

  useEffect(() => {
    if (!deck && !doc) return;
    pokeChrome();
    return () => { if (hideTimer.current) clearTimeout(hideTimer.current); };
  }, [deck, doc, pokeChrome]);

  const step = useCallback((d: number) => {
    setDeck((cur) => {
      if (!cur) return cur;
      const total = cur.slides.length;
      if (!total) return cur;
      setIdx((i) => (i + d + total) % total);
      return cur;
    });
  }, []);

  const toggleNative = useCallback(() => {
    const root = rootRef.current;
    if (!root) return;
    if (document.fullscreenElement) {
      void document.exitFullscreen();
    } else {
      void root.requestFullscreen().catch(() => { /* отказ браузера — остаёмся в оверлее */ });
    }
  }, []);

  useEffect(() => {
    if (!deck && !doc) return;
    const onKey = (e: KeyboardEvent) => {
      pokeChrome();
      if (e.key === "Escape") {
        // В нативном полноэкранном режиме Esc сначала выводит из него сам
        // браузер — закрытие вьюера только из обычного режима.
        if (document.fullscreenElement) return;
        close();
      }
      // Стрелки листают только слайды; документ читается прокруткой.
      if (!doc) {
        if (e.key === "ArrowRight") { e.preventDefault(); step(1); }
        if (e.key === "ArrowLeft") { e.preventDefault(); step(-1); }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [deck, doc, step, close, pokeChrome]);

  if (!deck && !doc) return <></>;

  // «Живой» документ: сплошная прокрутка блоков вместо слайдов
  // (уточнение владельца 23.12: word/excel — как текстовые).
  if (doc) {
    return (
      <div ref={rootRef}
        className="fixed inset-0 z-[100] flex flex-col overflow-hidden bg-neutral-800"
        data-testid="deck-fullscreen"
        onMouseDown={(e) => { if (e.target === e.currentTarget) close(); }}>
        <div className="flex shrink-0 items-center gap-2 bg-black/60 px-3 py-2 text-white text-xs">
          <span aria-hidden>📄</span>
          <span className="truncate opacity-80">{title}</span>
          <span className="ml-auto tabular-nums opacity-50">{doc.blocks.length} блоков</span>
          <button onClick={toggleNative}
            className="ml-2 px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title={nativeFs ? "Выйти из полного экрана" : "Развернуть на весь экран браузера"}>
            {nativeFs ? "⤡" : "⛶"}
          </button>
          <button onClick={close} className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Закрыть (Esc)">✕</button>
        </div>
        <div className="min-h-0 flex-1 overflow-auto px-3 py-1">
          <DocumentView doc={doc} />
        </div>
      </div>
    );
  }

  if (!deck) return <></>;
  const total = deck.slides.length;
  const cur = Math.max(0, Math.min(idx, total - 1));
  const slide = deck.slides[cur];
  // Высота, которую резервируем под панели: спрятанный хром почти не занимает
  // места — слайд растягивается на максимум свободного места браузера.
  const reserved = chromeVisible ? 96 : 8;

  return (
    <div ref={rootRef}
      className="fixed inset-0 z-[100] flex flex-col bg-black/95"
      data-testid="deck-fullscreen"
      onMouseMove={pokeChrome}
      onMouseDown={(e) => { if (e.target === e.currentTarget) close(); }}>
      <div className={`flex items-center gap-2 bg-black/60 px-3 text-white text-xs
        transition-opacity ${chromeVisible ? "py-2 opacity-100" : "h-0 overflow-hidden py-0 opacity-0"}`}>
        <span className="truncate opacity-80">{title}</span>
        <span className="ml-auto tabular-nums">{cur + 1} / {total}</span>
        <button onClick={toggleNative}
          className="ml-2 px-2 py-1 rounded bg-white/10 hover:bg-white/20"
          title={nativeFs ? "Выйти из полного экрана" : "Развернуть на весь экран браузера"}>
          {nativeFs ? "⤡" : "⛶"}
        </button>
        <button onClick={close} className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
          title="Закрыть (Esc)">✕</button>
      </div>
      <div className={`min-h-0 flex-1 overflow-auto text-white
        ${chromeVisible ? "px-3 py-2" : "p-0.5"}`}>
        {/* Слайд стандартной канвы 16:9: ширина ограничена и экраном,
            и высотой вьюпорта, чтобы слайд влезал целиком и занимал
            максимум свободного места (уточнение владельца 22.12). */}
        <div className="mx-auto"
          style={{ maxWidth: `min(100%, calc((100vh - ${reserved}px) * 16 / 9))` }}>
          <SlideCanvas padded={!slide.image}>
            <DeckSlideView slide={slide} />
          </SlideCanvas>
        </div>
      </div>
      <div className={`flex items-center justify-center gap-3 text-white/70 text-xs
        transition-opacity ${chromeVisible ? "pb-3 opacity-100" : "h-0 overflow-hidden pb-0 opacity-0"}`}>
        <button onClick={() => step(-1)} disabled={cur === 0}
          className="px-3 py-1 rounded bg-white/10 hover:bg-white/20 disabled:opacity-40"
          title="Предыдущий слайд">‹</button>
        <div className="w-64 h-1.5 rounded-full bg-white/20 overflow-hidden">
          <div className="h-full bg-accent rounded-full transition-all"
               style={{ width: `${((cur + 1) / total) * 100}%` }} />
        </div>
        <button onClick={() => step(1)} disabled={cur >= total - 1}
          className="px-3 py-1 rounded bg-white/10 hover:bg-white/20 disabled:opacity-40"
          title="Следующий слайд">›</button>
      </div>
    </div>
  );
}
