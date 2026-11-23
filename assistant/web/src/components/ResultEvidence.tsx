import { artifactUrl, type TaskArtifact, type TaskResultFull } from "../api";

const checkLabels: Record<string, string> = {
  passed: "Пройдена", failed: "Не пройдена", skipped: "Пропущена", pending: "Ожидает проверки",
};

export default function ResultEvidence({ contract, artifacts }: {
  contract: TaskResultFull;
  artifacts: TaskArtifact[];
}) {
  const checks = contract.result.checks ?? [];
  const findings = contract.result.findings ?? [];
  if (!checks.length && !findings.length)
    return <p className="text-muted">В результате не указано, какие проверки провёл исполнитель.</p>;
  const names = new Map(artifacts.map((a) => [a.id, a.name || a.id]));

  function files(refs?: string[]) {
    if (!refs?.length) return <span className="text-muted">Материалы не приложены</span>;
    return <ul className="space-y-0.5">{[...new Set(refs)].map((id) => {
      const state = contract.evidence?.artifacts?.[id];
      const name = names.get(id) || id;
      if (state === "missing") return <li key={id} className="text-amber-300">{id} · Файл не зарегистрирован</li>;
      if (state === "invalid") return <li key={id} className="text-amber-300">{name} · Целостность файла не подтверждена</li>;
      return <li key={id}>
        <a href={artifactUrl(contract.task_id, id)} target="_blank" rel="noreferrer"
          className="text-accent-2 underline break-all">{name}</a>
        <span className="text-muted">{state === "intact" ? " · Контрольная сумма совпала" : " · Целостность ещё не проверена"}</span>
      </li>;
    })}</ul>;
  }

  return <div className="space-y-2">
    {checks.length > 0 && <section aria-label="Проверки результата">
      <h4 className="font-medium mb-1">Проверки результата</h4>
      <ul className="space-y-1.5">{checks.map((c, i) => <li key={i}>
        <div>{c.name || "Проверка"} · {checkLabels[c.status || "pending"] || "Статус неизвестен"}</div>
        {files(c.evidence_refs)}
      </li>)}</ul>
    </section>}
    {findings.length > 0 && <details>
      <summary className="cursor-pointer">Выводы и материалы ({findings.length})</summary>
      <ul className="mt-1.5 space-y-1.5">{findings.map((f, i) => <li key={i}>
        <div>{f.id} · {f.title}</div>
        {files(f.evidence_refs)}
      </li>)}</ul>
    </details>}
  </div>;
}
