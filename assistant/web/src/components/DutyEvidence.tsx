import { useState } from "react";
import { artifactUrl } from "../api";
import type { DutyThread } from "./ThreadRegistry";
import VersionDiff from "./VersionDiff";

export default function DutyEvidence({thread:t, preset, insert, disabled}: {
  thread: DutyThread; preset:(v:string)=>void; insert:(text:string)=>void; disabled:boolean;
}) {
  const ev = t.evidence;
  const reply = ev?.artifacts.find(a => a.reply);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);
  async function insertReply() {
    if (!reply || !ev) return;
    setLoading(true);
    setError(false);
    try {
      const res = await fetch(artifactUrl(ev.task, reply.id), {cache:"no-store", redirect:"error"});
      if (!res.ok || !/^text\/(plain|markdown)\b/i.test(res.headers.get("Content-Type") || "")) throw Error();
      const text = (await res.text()).trim();
      if (!text || text.length > 64000) throw Error();
      if (window.confirm("Заменить текст формы уточнённым ответом? Ваши правки в этой вкладке будут потеряны. Черновик в реестре сохранится, в тред ничего не отправится.")) insert(text);
    } catch {
      setError(true);
    } finally {
      setLoading(false);
    }
  }
  const root = t.messages?.[0]?.text ?? t.title;
  const request = root.split(/\n|(?<=[?])\s+/).find(s => /\?|подскажите|проверьте|уточните|просьба/i.test(s));
  return <div className="duty-proof">
    <h4>Вопрос</h4><p>{ev?.question || root.slice(0,700)}</p>
    <h4>Что требуется от OMS</h4><p>{ev?.request || request || "Вопрос к OMS нужно уточнить у автора."}</p>
    <h4>Что удалось установить</h4><p>{ev?.answer || t.solution || "Подтверждённое решение пока не записано."}</p>
    <div className="proof-flow" aria-label={ev ? "Путь данных" : "Ход проверки"}>
      {(ev?.steps ?? ["Запрос в треде", t.facts ? "Данные собраны" : "Нужны факты", t.review_verdict === "ok" ? "Проверено" : "Ожидает проверки"]).map((s,i) =>
        <span key={i}>{s}</span>)}
    </div>
    {ev && <><h4>Что ещё проверить</h4><p>{ev.unknown}</p>
      <div className="flex flex-wrap gap-3 py-2">
        {ev.artifacts.map(a => <a key={a.id} className="text-accent-2" href={artifactUrl(ev.task,a.id)} target="_blank" rel="noreferrer">{a.name} ↗</a>)}
      </div>
      {reply && <>
        <p className="text-warn">Черновик в реестре может отличаться от уточнённого ответа.</p>
        <button type="button" className="mt-2" disabled={loading || disabled} onClick={() => void insertReply()}>
          {loading ? "Загружаю ответ…" : "Вставить уточнённый ответ"}
        </button>
        {error && <p role="alert">Не удалось загрузить текст. Откройте вложение «Уточнённый ответ».</p>}
      </>}
    </>}
    {t.facts && <details><summary>Собранные данные</summary><div className="my-2 max-h-72 overflow-auto whitespace-pre-wrap">{String(t.facts)}</div></details>}
    {t.link_check?.results?.length ? <details><summary>Проверка ссылок · {t.link_check.results.length}</summary>
      {t.link_check.results.map(r => <p key={r.url}>{({ok:"Доступна",auth:"Нужен вход",broken:"Не найдена"} as Record<string,string>)[r.status] || "Не проверена"} · {r.url}</p>)}
    </details> : null}
    <VersionDiff history={t.draft_history ?? []} current={t.draft ?? ""} />
    <div className="flex flex-wrap gap-2 pt-2">
      {Object.entries({
        "Объяснить проще":"Объясни без внутреннего жаргона, что спросили, что проверено и что нужно сделать дальше.",
        "Найти доказательства":"Проверь исходные события и приложи к каждому выводу первоисточник. Отметь, каких данных нет.",
        "Перепроверить":"Сверь ответ с первичными данными другим способом. Разбери противоречия, границы вывода и замечания ревью.",
        "Доработать ответ":"Учти последние реплики и замечания. Подготовь ответ в тред с фактами, схемой и следующим шагом."
      }).map(([label, text]) => <button key={label} onClick={() => preset(text)}>{label}</button>)}
    </div>
  </div>;
}
