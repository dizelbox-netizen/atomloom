/**
 * Полноэкранный просмотр текстовых файлов (артефакты, вложения) в стиле
 * текстового редактора (Sublime): тёмная тема, моноширинный шрифт,
 * нумерация строк, Esc/клик мимо — закрыть (уточнение владельца 22.12:
 * «просмотр как текстового файла по типу Sublime»).
 */
import React, { useCallback, useEffect, useState } from "react";
import { TEXT_VIEWER_EVENT, TextViewerDetail } from "./textViewerEvent";

/** Больше строк не рендерим: вьюер для чтения, а не для гигантских дампов. */
const MAX_LINES = 5000;

export default function TextViewer(): JSX.Element {
  const [url, setUrl] = useState<string | null>(null);
  const [title, setTitle] = useState<string>("");
  const [text, setText] = useState<string>("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [wrapped, setWrapped] = useState(false);
  const close = useCallback(() => setUrl(null), []);

  useEffect(() => {
    const onOpen = (e: Event) => {
      const d = (e as CustomEvent).detail as TextViewerDetail | undefined;
      if (!d || !d.url) return;
      setUrl(d.url);
      setTitle(d.title || "Просмотр файла");
      setText("");
      setState("loading");
      setWrapped(false);
      let alive = true;
      fetch(d.url)
        .then((res) => {
          if (!res.ok) throw new Error(String(res.status));
          return res.text();
        })
        .then((t) => {
          if (!alive) return;
          setText(t);
          setState("ready");
        })
        .catch(() => {
          if (!alive) return;
          setState("error");
        });
      return () => { alive = false; };
    };
    window.addEventListener(TEXT_VIEWER_EVENT, onOpen);
    return () => window.removeEventListener(TEXT_VIEWER_EVENT, onOpen);
  }, []);

  useEffect(() => {
    if (!url) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [url, close]);

  if (!url) return <></>;

  const lines = text.split("\n");
  const truncated = lines.length > MAX_LINES;
  const shown = truncated ? lines.slice(0, MAX_LINES) : lines;
  const gutterWidth = String(shown.length).length;

  return (
    <div className="fixed inset-0 z-[100] flex flex-col bg-[#1e2127] text-[#d8dee9]"
      data-testid="text-viewer"
      onMouseDown={(e) => { if (e.target === e.currentTarget) close(); }}>
      <div className="flex shrink-0 items-center gap-2 bg-[#181a1f] px-3 py-2 text-xs">
        <span aria-hidden>📝</span>
        <span className="truncate opacity-80">{title}</span>
        <span className="ml-auto tabular-nums opacity-50">
          {state === "ready" ? `${lines.length} строк` : ""}
        </span>
        <button onClick={() => setWrapped((w) => !w)}
          className="rounded bg-white/10 px-2 py-0.5 hover:bg-white/20"
          title="Перенос длинных строк">
          {wrapped ? "Без переноса" : "Перенос"}
        </button>
        <button onClick={close}
          className="rounded bg-white/10 px-2 py-0.5 hover:bg-white/20"
          title="Закрыть (Esc)">✕</button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto px-1 py-2 font-mono text-[0.8125rem] leading-5">
        {state === "loading" && <div className="p-3 opacity-60">Загрузка…</div>}
        {state === "error" && (
          <div role="alert" className="p-3 text-[#e06c75]">Не удалось загрузить файл</div>
        )}
        {state === "ready" && shown.map((line, i) => (
          <div key={i} className="flex">
            <span className="shrink-0 select-none pr-3 text-right tabular-nums text-[#5c6370]"
              style={{ width: `${gutterWidth + 1}ch` }}>{i + 1}</span>
            <span className={wrapped ? "whitespace-pre-wrap break-all" : "whitespace-pre"}>
              {line || " "}
            </span>
          </div>
        ))}
        {state === "ready" && truncated && (
          <div className="p-3 text-[#e5c07b]">
            Показаны первые {MAX_LINES} строк из {lines.length}
          </div>
        )}
      </div>
    </div>
  );
}
