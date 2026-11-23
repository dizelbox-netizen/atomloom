import { artifactUrl, type TaskArtifact } from "../api";

/** Saved outputs remain reachable even for legacy tasks without a contract. */
export default function TaskArtifacts({ taskId, artifacts, error, onRetry }: {
  taskId: string;
  artifacts: TaskArtifact[];
  error?: string | null;
  onRetry?: () => void;
}) {
  if (!artifacts.length && !error) return null;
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
          {artifact.note && artifact.note !== artifact.name && <div className="mt-0.5 break-words text-muted">{artifact.note}</div>}
        </li>)}
      </ul>}
    </section>
  );
}
