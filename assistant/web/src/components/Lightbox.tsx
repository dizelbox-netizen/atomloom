/**
 * Полноэкранный просмотрщик изображений (T044): зум колесом и кнопками,
 * перетаскивание, листание галереи (кнопки + стрелки), Esc/клик мимо — закрыть.
 * Открывается событием window: "assistant:lightbox" {srcs: string[], index?: number}.
 */
import React, { useCallback, useEffect, useRef, useState } from "react";

export const LIGHTBOX_EVENT = "assistant:lightbox";

export function openLightbox(srcs: string[], index = 0): void {
  window.dispatchEvent(
    new CustomEvent(LIGHTBOX_EVENT, { detail: { srcs, index } }),
  );
}

export default function PhotoLightbox(): JSX.Element {
  const [srcs, setSrcs] = useState<string[]>([]);
  const [idx, setIdx] = useState(0);
  const [scale, setScale] = useState(1);
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const drag = useRef<{ x: number; y: number; ox: number; oy: number } | null>(
    null,
  );
  const open = srcs.length > 0;

  const close = useCallback(() => {
    setSrcs([]);
    setScale(1);
    setPos({ x: 0, y: 0 });
  }, []);

  useEffect(() => {
    const onOpen = (e: Event) => {
      const d = (e as CustomEvent).detail || {};
      const list: string[] = Array.isArray(d.srcs) ? d.srcs : [];
      if (!list.length) return;
      setSrcs(list);
      setIdx(Math.max(0, Math.min(d.index ?? 0, list.length - 1)));
      setScale(1);
      setPos({ x: 0, y: 0 });
    };
    window.addEventListener(LIGHTBOX_EVENT, onOpen);
    return () => window.removeEventListener(LIGHTBOX_EVENT, onOpen);
  }, []);

  const step = useCallback(
    (d: number) => {
      setIdx((i) => (i + d + srcs.length) % srcs.length);
      setScale(1);
      setPos({ x: 0, y: 0 });
    },
    [srcs.length],
  );

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
      if (e.key === "ArrowRight") {
        e.preventDefault();
        step(1);
      }
      if (e.key === "ArrowLeft") {
        e.preventDefault();
        step(-1);
      }
      if (e.key === "+" || e.key === "=")
        setScale((s) => Math.min(8, s * 1.4));
      if (e.key === "-") setScale((s) => Math.max(0.3, s / 1.4));
      if (e.key === "0") {
        setScale(1);
        setPos({ x: 0, y: 0 });
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, step, close]);

  if (!open) return <></>;

  return (
    <div
      className="fixed inset-0 z-[100] bg-black/90 flex flex-col select-none"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      {/* верхняя панель */}
      <div className="flex items-center gap-2 px-3 py-2 bg-black/60 text-white text-xs">
        <span className="opacity-80">
          {idx + 1} / {srcs.length}
        </span>
        <span className="mx-2 truncate opacity-60 max-w-[40%]">
          {srcs[idx].split("/").pop()}
        </span>
        <div className="ml-auto flex items-center gap-1">
          <button
            onClick={() => setScale((s) => Math.max(0.3, s / 1.4))}
            className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Уменьшить (−)"
          >
            −
          </button>
          <span className="w-12 text-center opacity-80">
            {Math.round(scale * 100)}%
          </span>
          <button
            onClick={() => setScale((s) => Math.min(8, s * 1.4))}
            className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Увеличить (+)"
          >
            +
          </button>
          <button
            onClick={() => {
              setScale(1);
              setPos({ x: 0, y: 0 });
            }}
            className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Сбросить (0)"
          >
            1:1
          </button>
          <button
            onClick={() => step(1)}
            className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Следующее (→)"
          >
            ›
          </button>
          <button
            onClick={close}
            className="px-2 py-1 rounded bg-white/10 hover:bg-white/20"
            title="Закрыть (Esc)"
          >
            ✕
          </button>
        </div>
      </div>

      {/* область просмотра */}
      <div
        className="relative flex-1 overflow-hidden"
        onWheel={(e) => {
          setScale((s) =>
            Math.max(0.3, Math.min(8, s * (e.deltaY < 0 ? 1.15 : 0.87))),
          );
        }}
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) {
            close();
            return;
          }
          drag.current = {
            x: e.clientX,
            y: e.clientY,
            ox: pos.x,
            oy: pos.y,
          };
        }}
        onMouseMove={(e) => {
          if (!drag.current) return;
          setPos({
            x: drag.current.ox + (e.clientX - drag.current.x),
            y: drag.current.oy + (e.clientY - drag.current.y),
          });
        }}
        onMouseUp={() => (drag.current = null)}
        onMouseLeave={() => (drag.current = null)}
      >
        <img
          src={srcs[idx]}
          alt="просмотр"
          draggable={false}
          className="absolute left-1/2 top-1/2 max-w-none rounded shadow-2xl"
          style={{
            transform: `translate(-50%,-50%) translate(${pos.x}px,${pos.y}px) scale(${scale})`,
            maxHeight: "100%",
            maxWidth: "100%",
            transition: drag.current ? "none" : "transform 0.12s ease-out",
            cursor: scale > 1 ? "grab" : "zoom-in",
          }}
          onDoubleClick={() => {
            setScale((s) => (s > 1.05 ? 1 : 2.5));
            setPos({ x: 0, y: 0 });
          }}
        />
        {srcs.length > 1 && (
          <>
            <button
              onClick={() => step(-1)}
              className="absolute left-2 top-1/2 -translate-y-1/2 px-3 py-4
                rounded-full bg-black/50 text-white text-xl hover:bg-black/70"
              title="Предыдущее (←)"
            >
              ‹
            </button>
            <button
              onClick={() => step(1)}
              className="absolute right-2 top-1/2 -translate-y-1/2 px-3 py-4
                rounded-full bg-black/70 hover:bg-black/90 text-white"
              title="Следующее (→)"
            >
              ›
            </button>
          </>
        )}
      </div>
      <div className="text-center text-[0.75rem] text-white/50 pb-2">
        колесо — зум · двойной клик — 1:1/2× · перетаскивание — сдвиг · ←/→ —
        листать · Esc — закрыть
      </div>
    </div>
  );
}
