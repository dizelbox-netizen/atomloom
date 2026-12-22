import React, { useCallback, useEffect, useState } from "react";
import Markdown from "./Markdown";
import CodeBlock from "./CodeBlock";
import { MD_FULLSCREEN_EVENT, MdFullscreenDetail } from "./MdFullscreen";

export default function MarkdownFullscreen(): JSX.Element {
  const [data, setData] = useState<MdFullscreenDetail | null>(null);
  const close = useCallback(() => setData(null), []);

  useEffect(() => {
    const onOpen = (e: Event) => {
      const d = (e as CustomEvent).detail as MdFullscreenDetail | undefined;
      if (!d || !d.text) return;
      setData(d);
    };
    window.addEventListener(MD_FULLSCREEN_EVENT, onOpen);
    return () => window.removeEventListener(MD_FULLSCREEN_EVENT, onOpen);
  }, []);

  useEffect(() => {
    if (!data) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [data, close]);

  if (!data) return <></>;

  const header = data.title || "Markdown";

  return (
    <div
      className="fixed inset-0 z-[100] bg-black/90 flex flex-col"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <div className="flex items-center gap-2 px-3 py-2 bg-black/60 text-white text-xs">
        <span className="truncate opacity-80">{header}</span>
        <button
          onClick={close}
          className="ml-auto px-2 py-1 rounded bg-white/10 hover:bg-white/20"
          title="Закрыть (Esc)"
        >
          ✕
        </button>
      </div>
      <div className="flex-1 overflow-auto px-3 py-3">
        <div className="mx-auto max-w-6xl rounded-xl bg-surface p-4 md:p-6 shadow-2xl text-sm">
          {data.code ? (
            <CodeBlock lang={data.lang} code={data.text} title={data.title} />
          ) : (
            <Markdown text={data.text} />
          )}
        </div>
      </div>
      <div className="text-center text-[0.75rem] text-white/50 pb-2">
        Esc — закрыть
      </div>
    </div>
  );
}
