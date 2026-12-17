import type { TaskResultFull } from "../api";
import VersionDiff from "./VersionDiff";
import { fmtMskShort } from "../utils";

export default function ResultReview({contract}: {contract:TaskResultFull}) {
  const {assessment:a,result:r} = contract;
  if (!a) return null;
  return <details className="rounded-lg border border-edge bg-panel p-3 text-sm [overflow-wrap:anywhere]" open={!!a.warnings.length}>
    <summary>Вопрос, доказательства и версии · проверено файлов {a.proof_count}
      {!!a.warnings.length && <span className="text-warn"> · требуют внимания {a.warnings.length}</span>}</summary>
    <div className="mt-3 space-y-2">
      {a.warnings.map((s,i) => <p key={i} className="text-warn">{s}</p>)}
      <h4 className="font-semibold">Исходный вопрос</h4><p>{a.question}</p>
      <h4 className="font-semibold">Ответ</h4><p>{r.summary}</p>
      <h4 className="font-semibold">Доказательства</h4>
      <p>{a.proof_count ? "Подтверждена целостность файлов · " + a.proof_count : "В проверках нет подтверждённых файлов."}
        {!!a.external && " Внешних ссылок без автоматической проверки · " + a.external}</p>
      {a.refs.map(ref => ref.found ? <a key={ref.id} className="mr-2 text-accent-2" href={"?task="+ref.id}>{ref.id}</a> :
        <span key={ref.id} className="text-warn">{ref.id} не найдена</span>)}
      <h4 className="font-semibold">Что осталось неизвестным</h4>
      <p>{r.limitations?.join(" · ") || "Автор не указал ограничения."}</p>
      <h4 className="font-semibold">Следующее действие</h4>
      <p>{r.next_actions?.join(" · ") || "Автор не указал следующий шаг."}</p>
      {contract.rework_log?.map((e,i) => <p key={i}>Замечание от {fmtMskShort(e.at)} · {e.comment}</p>)}
      <VersionDiff history={contract.versions ?? []} current={r.summary ?? ""}/>
    </div>
  </details>;
}
