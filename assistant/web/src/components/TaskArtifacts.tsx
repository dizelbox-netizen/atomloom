import React from "react";
import { artifactUrl, type TaskArtifact } from "../api";
import { openDeckFullscreen } from "./deckFullscreenEvent";
import { openTextViewer } from "./textViewerEvent";

/** Текстовые типы артефактов — просмотр в текстовом вьюере (Sublime-стиль). */
const TEXT_TYPES = new Set(["text", "json", "log"]);
const TEXT_EXT_RE = /\.(txt|log|json|md|ya?ml|py|ts|tsx|js|jsx|go|sh|toml|ini|cfg|html|css|sql)$/i;
/** Слайдовый вьюер: презентации и офисные документы/таблицы (уточнение
 *  владельца 22.12 21:31) — страницы рендерит /deck-роут артефакта. */
const DECK_EXT_RE = /\.(pptx|doc|docx|rtf|odt|xls|xlsx|ods|csv|tsv)$/i;

function isTextArtifact(a: TaskArtifact): boolean {
  if (a.type && TEXT_TYPES.has(a.type)) return true;
  const name = a.name || "";
  return !a.type || a.type === "file" ? TEXT_EXT_RE.test(name) : false;
}

/** Saved outputs remain reachable even for legacy tasks without a contract. */
export default function TaskArtifacts({ taskId, artifacts, error, onRetry }: {
  taskId: string;
  artifacts: TaskArtifact[];
  error?: string | null;
  onRetry?: () => void;
}) {
  if (!artifacts.length && !error) return null;

  const open = async (a: TaskArtifact) => {
    const name = a.name || a.note || a.id;
    if (DECK_EXT_RE.test(name) || DECK_EXT_RE.test(a.path || "")) {
      // Презентация/документ/таблица — единый слайдовый вьюер (роут читает
      // слайды .pptx или страницы офисного файла).
      const res = await fetch(
        `/api/tasks/${encodeURIComponent(taskId)}/artifacts/${encodeURIComponent(a.id)}/deck`);
      if (!res.ok) throw new Error(String(res.status));
      const data = await res.json();
      // Презентация — слайды; офисный файл — «живой» документ из блоков
      // (уточнение владельца 23.12: word/excel не картинками).
      if (!data || !(Array.isArray(data.slides) || Array.isArray(data.blocks))) {
        throw new Error("bad deck");
      }
      openDeckFullscreen({ deck: data, title: data.title || name });
      return;
    }
    openTextViewer({
      url: artifactUrl(taskId, a.id),
      title: name,
    });
  };

  return (
    <section aria-label="Результаты и артефакты" className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">
      <div className="mb-2 font-medium text-text">Результаты и артефакты ({artifacts.length})</div>
      {error && <div role="alert" className="mb-2 flex items-center gap-2 text-bad">
        <span>{error}</span>
        {onRetry && <button className="text-accent-2 hover:underline" onClick={onRetry}>Повторить</button>}
      </div>}
      {artifacts.length > 0 && <ul className="space-y-2">
        {artifacts.map((artifact) => <li key={artifact.id}>
          <a href={artifactUrl(taskId, artifact.id)} target="_blank" rel="noreferrer"
            className="break-all text-accent-2 hover:underline"
            title={artifact.origin ? `Источник: ${artifact.origin}` : "Открыть сохранённый результат"}>
            📄 {artifact.name || artifact.note || artifact.id}
          </a>
          {artifact.version != null && <span className="ml-2 text-muted">версия {artifact.version}</span>}
          {(TEXT_TYPES.has(artifact.type || "") || isTextArtifact(artifact)
            || DECK_EXT_RE.test(artifact.name || "") || DECK_EXT_RE.test(artifact.path || "")) && (
            <ArtifactViewButton artifact={artifact} onOpen={open} />
          )}
          {artifact.note && artifact.note !== artifact.name && <div className="mt-0.5 break-words text-muted">{artifact.note}</div>}
        </li>)}
      </ul>}
    </section>
  );
}

function ArtifactViewButton({ artifact, onOpen }: {
  artifact: TaskArtifact;
  onOpen: (a: TaskArtifact) => Promise<void>;
}): JSX.Element {
  const [state, setState] = React.useState<"idle" | "loading" | "error">("idle");
  const open = async () => {
    setState("loading");
    try {
      await onOpen(artifact);
      setState("idle");
    } catch {
      setState("error");
    }
  };
  return (
    <span className="ml-2 inline-flex items-center gap-1">
      <button onClick={open} disabled={state === "loading"}
        title="Просмотр (текстовый редактор, живой документ или слайды)"
        className="rounded border border-accent/40 bg-accent/10 px-1.5 py-0.5
        hover:bg-accent/20 disabled:opacity-50">
        {state === "loading" ? "…" : "Просмотр"}
      </button>
      {state === "error" && <span className="text-bad">не удалось открыть</span>}
    </span>
  );
}
