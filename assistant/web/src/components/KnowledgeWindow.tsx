import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { getKnowledge } from "../api";
import type { KnowledgeDoc } from "../types";

/** Отдельное окно «Знания обо мне» (T036/T033): открывается по кнопке внизу
 *  слева (как «Подключения»/«Диагностика»). Само грузит содержимое
 *  state/knowledge, показывает список файлов слева и текст — справа. */
export default function KnowledgeWindow({ onClose }: { onClose: () => void }) {
  const [knowledge, setKnowledge] = useState<KnowledgeDoc[]>([]);
  const [sel, setSel] = useState<KnowledgeDoc | null>(null);

  useEffect(() => {
    let closed = false;
    getKnowledge()
      .then((k) => {
        if (closed) return;
        setKnowledge(k);
        if (k[0]) setSel(k[0]);
      })
      .catch(() => {});
    return () => {
      closed = true;
    };
  }, []);

  // окно закрывается по Escape
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      className="pointer-events-auto fixed inset-0 z-[9999] flex items-start justify-center bg-black/50 p-4 sm:p-6"
      onClick={onClose}
    >
      <div
        className="modal-root pointer-events-auto relative w-full max-w-3xl rounded-xl border border-edge bg-panel p-4 shadow-xl max-h-[90vh] flex flex-col min-h-0 overflow-x-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3 shrink-0">
          <div>
            <h3 className="text-base font-semibold">🧠 Знания обо мне</h3>
            <div className="text-xs text-muted">
              {knowledge.length} файл(ов) · state/knowledge/
            </div>
          </div>
          <button
            onClick={onClose}
            className="px-2 py-0.5 rounded-md border border-edge text-xs text-muted hover:text-text hover:border-accent-2/40"
            title="Закрыть"
          >
            ✕
          </button>
        </div>
        <div className="mt-3 grid grid-cols-[220px_1fr] gap-3 min-h-0 flex-1">
          <div className="space-y-1 overflow-auto min-h-0 pr-1">
            {knowledge.map((k) => (
              <button
                key={k.file}
                onClick={() => setSel(k)}
                className={`w-full text-left px-2.5 py-1.5 rounded-lg border text-sm transition-colors ${
                  sel?.file === k.file
                    ? "border-accent bg-panel-2"
                    : "border-edge bg-surface/50 hover:border-accent-2/40"
                }`}
              >
                <span className="truncate block">{k.title || k.file}</span>
                <span className="text-[11px] text-muted truncate block">
                  {k.file}
                </span>
              </button>
            ))}
            {knowledge.length === 0 && (
              <div className="text-xs text-muted px-2">
                Знания появятся после первого harvest
              </div>
            )}
          </div>
          <div className="rounded-lg border border-edge bg-surface p-3 text-xs whitespace-pre-wrap break-words [overflow-wrap:anywhere] overflow-auto min-h-0">
            {sel ? sel.body || "«нет содержимого»" : "Выберите файл слева"}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}
