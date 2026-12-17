import { useEffect, useState } from "react";
import { getDayOverview, type DailyOverview } from "../api";
import type { PageId } from "../sections";
import type { Task } from "../types";
import { parseTs, fmtMskShort } from "../utils";

export function asMoscow(ts: number) {
  return new Date(ts + 10800000).toISOString().slice(0, 13);
}
export function timeOf(task: Task) {
  return parseTs(task.updated || task.created)?.getTime() || 0;
}
export function groupResults(items: Task[]) {
  const groups = new Map<string,Task[]>();
  for (const task of items) {
    const title = task.title?.trim().toLowerCase().replace(/\s+/g, " ");
    const key = task.schedule_parent || (title && title.length >= 10 ?
      JSON.stringify([task.skill, task.source, title, task.review_of]) : task.id);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(task);
  }
  return [...groups.values()];
}

export default function DayOverview({ tasks, today, onOpen, navigate, now }: {
  tasks: Task[]; today: Task[]; onOpen: (id: string) => void; navigate: (page: PageId) => void; now: number;
}) {
  const [data,setData] = useState<DailyOverview>();
  const [error,setError] = useState(false);
  const [open,setOpen] = useState(false);
  const [choice,setChoice] = useState<boolean>();
  const evening = choice ?? Number(asMoscow(now).slice(-2)) >= 17;
  useEffect(() => {
    let live = true;
    function load() {
      if (document.hidden) return;
      getDayOverview().then(d => {
        if (live && Array.isArray(d?.promises)) { setData(d); setError(false); }
      }).catch(() => { if (live) setError(true); });
    }
    load();
    const timer = window.setInterval(load, 120000);
    document.addEventListener("visibilitychange", load);
    return () => { live = false; clearInterval(timer); document.removeEventListener("visibilitychange",load); };
  }, []);
  const priorities = evening ? today : tasks.filter(t => ["waits_owner","in_progress","open"].includes(t.status));
  return <section className="day-review">
    <button className="day-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
      <strong>{evening ? "Вечерний обзор" : "Утренний обзор"}</strong>
      <span>{data ? "Встречи · " + data.events.length + "　Обещания · " + data.promises.length + "　Без ответа · " + data.waiting_count :
        error ? "Не удалось обновить обзор" : "Собираю данные…"}</span><b>{open ? "Свернуть" : "Открыть"}</b>
    </button>
    {open && <div className="day-body">
      <div className="work-tabs">
        <button aria-pressed={!evening} onClick={() => setChoice(false)}>Утро</button>
        <button aria-pressed={evening} onClick={() => setChoice(true)}>Вечер</button>
        <button onClick={() => navigate("dayplan")}>План дня</button>
        <button onClick={() => navigate("digests")}>Дайджесты</button>
      </div>
      {error && <p role="alert">Сводка может быть неполной. Следующая попытка через две минуты.</p>}
      <div className="day-columns">
        <div><h3>{evening ? "Итоги дня" : "С чего начать"}</h3>
          {groupResults(priorities).slice(0,3).map(([t]) => <button key={t.id} onClick={() => onOpen(t.id)}>{t.title || t.text?.slice(0,120) || t.id}</button>)}
          {!priorities.length && <p>{evening ? "За сегодня нет результатов." : "Активных задач нет."}</p>}
          <h3>Обсуждения без ответа</h3>
          <p>Треды OMS старше двух часов и вопросы во входящих старше суток. Проверьте, нужен ли ответ.</p>
          {data && !data.registry_ok && <p>Не удалось проверить дежурство.</p>}
          {data?.waiting.map((t,i) => t.id && t.source === "duty" ? <a key={i} href={"?page=duty&thread="+encodeURIComponent(t.id)}>{t.title} · {fmtMskShort(t.at)}</a> :
            <a key={i} href={"?page=inbox&item="+encodeURIComponent(t.id || "")}>{t.title} · {fmtMskShort(t.at)}</a>)}
          {data && !data.waiting_count && <p>Таких обсуждений пока нет.</p>}
        </div>
        <div><h3>Подготовка к встречам</h3>
          {data?.events.map((e,i) => {
            const terms = (e.title.toLowerCase().match(/[а-яёa-z0-9-]{4,}/g) || []).filter(x => !["встреча","обсуждение","weekly","статус"].includes(x));
            const related = tasks.filter(t => e.tasks.includes(t.id) || terms.some(s => t.title?.toLowerCase().includes(s))).slice(0,3);
            return <details key={i}><summary>{fmtMskShort(e.at)} · {e.title}</summary>
              {e.host && <p>Организатор · {e.host}</p>}
              {e.history.map(m => <button key={m.at} onClick={() => navigate("meetings")}>Ранее · {m.title} · {fmtMskShort(m.at)} · пунктов {m.findings}</button>)}
              {related.map(t => <button key={t.id} onClick={() => onOpen(t.id)}>{t.title || t.id}</button>)}
              <p>{related.some(t => t.status === "blocked") ? "Кто может снять блокировку и к какому сроку?" :
                e.history.length ? "Какие договорённости с прошлой встречи остались открытыми?" : "Какое решение нужно принять и кто его выполнит?"}</p>
            </details>;
          })}
          {data && !data.events.length && <p>В календаре на ближайшие 36 часов встреч нет.</p>}
          <button onClick={() => navigate("meetings")}>Протоколы встреч →</button>
        </div>
        <div>{[true,false].map(mine => {
          const rows = data?.promises.filter(c => c.mine === mine);
          return <div key={String(mine)}><h3>{mine ? "Я обещал" : "Жду от других"}</h3>
            {rows?.slice(0,5).map((c,i) => <button key={i} onClick={() => navigate("commitments")}>
              {!mine && c.who + " · "}{c.text} {c.due && <b className={(parseTs(c.due)?.getTime() ?? Infinity) < now ? "text-warn" : ""}>{fmtMskShort(c.due)}</b>}
            </button>)}
            {rows && !rows.length && <p>Открытых обещаний нет.</p>}
          </div>;
        })}<button onClick={() => navigate("commitments")}>Все обязательства →</button></div>
      </div>
    </div>}
  </section>;
}
