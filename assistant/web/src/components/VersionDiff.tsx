import { useState } from "react";
import { fmtMskShort } from "../utils";

export type Revision = {text:string; at?:string; feedback?:string};
export default function VersionDiff({history, current}: {history:Revision[]; current:string}) {
  const [back,setBack] = useState(1);
  const previous = history.at(-back) ?? history.at(-1);
  if (!previous) return null;
  const before = previous.text.trim().split("\n");
  const after = current.trim().split("\n");
  function highlight(lines:string[], ref:string[], color:string) {
    const counts = new Map<string,number>();
    for (const line of ref) counts.set(line, (counts.get(line) ?? 0)+1);
    return lines.map((line,i) => {
      const count = counts.get(line) ?? 0;
      if (count > 0) counts.set(line, count - 1);
      return <div key={i} className={count ? "" : color}>{line}</div>;
    });
  }
  return <details className="my-2 text-xs">
    <summary className="text-accent-2">Сравнить версии · {history.length+1}</summary>
    <select aria-label="Версия для сравнения" className="my-2 max-w-full rounded border border-edge bg-panel p-1" value={back} onChange={e => setBack(Number(e.target.value))}>
      {history.slice().reverse().map((r,i) => <option key={i} value={i+1}>{r.at ? fmtMskShort(r.at) : "Предыдущая версия"} · {i+1} назад</option>)}
    </select>
    {previous.feedback && <p className="my-2 text-warn">{previous.feedback}</p>}
    {current.trim() === previous.text.trim() ? <p>Текст совпадает. Проверьте, изменились ли доказательства.</p> :
      <div className="grid gap-3 whitespace-pre-wrap [overflow-wrap:anywhere] lg:grid-cols-2">
        <div><b>Было</b>{highlight(before, after, "bg-bad/10")}</div>
        <div><b>Сейчас</b>{highlight(after, before, "bg-ok/10")}</div>
      </div>}
  </details>;
}
