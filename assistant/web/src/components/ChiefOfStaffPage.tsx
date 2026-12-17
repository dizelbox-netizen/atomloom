import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
  addChiefEntry, chiefKinds, decideChiefEntry, editChiefEntry, getChiefBoard, getChiefDetails,
  getChiefHistory, getChiefRules, getChiefUnlinkedTasks, getEmailAccounts, listAgentProfiles,
  listGoals, listSkills, recordChiefFeedback, reworkChiefEntry, type Goal,
  updateChiefPolicy, updateChiefSchedule, verifyChiefEmail, writeChiefRule,
  type ChiefArea, type ChiefBoard, type ChiefCapture, type ChiefDraft, type ChiefEntry,
  type ChiefHistory, type ChiefRule, type ChiefUnlinkedTask, type EmailAccount, type SkillDoc,
} from "../api";
import Page from "./ui/Page";
import { fmtMskShort, parseTs } from "../utils";
import CloneStatusPanel from "./CloneStatusPanel";
import ChiefDayPlan from "./ChiefDayPlan";
import type { AgentProfile } from "../types";

const kinds: Record<string, string> = {
  Task: "Задача", Project: "Проект", Commitment: "Обязательство",
  WaitingFor: "Ожидание ответа", Event: "Событие", Idea: "Идея",
  Decision: "Решение", FollowUp: "Вернуться к вопросу", Routine: "Регулярное дело",
  Reference: "Справка",
};
const status: Record<string, string> = {
  INBOX: "Входящие", NEEDS_CLARIFICATION: "Нужно уточнение", PLANNED: "Запланировано",
  IN_PROGRESS: "В работе", WAITING_EXTERNAL: "Жду ответа", WAITING_OWNER: "Нужно согласование",
  VERIFYING: "На проверке", DONE: "Готово", DEFERRED: "Отложено",
  CANCELLED: "Отменено", ARCHIVED: "В архиве",
};
const categories: Record<string, string> = {
  classify: "Разбор входящих", draft: "Черновики", registry: "Реестр",
  internal_task: "Внутренние задачи", email_send: "Отправка почты",
};
const policyLevels = ["Наблюдение", "Под контролем", "Делегирование", "По исключениям"];
const priorities: Record<string, string> = { low: "Низкий", normal: "Обычный", high: "Высокий", urgent: "Срочный" };
const sections = ["Сегодня", "Требует решения", "Все дела", "Проекты", "Ожидаю других",
  "Идеи", "Переписка", "Обучение", "Автономность", "История", "Снимок источников"] as const;
type Section = (typeof sections)[number];
const pending = new Set(["INBOX", "NEEDS_CLARIFICATION", "WAITING_OWNER", "VERIFYING", "DEFERRED"]);
const terminal = new Set(["DONE", "ARCHIVED", "CANCELLED"]);
const field = "mt-1 w-full rounded-lg border border-edge bg-panel px-3 py-2 text-sm text-text";
const button = "rounded-lg border border-edge px-3 py-2 text-sm hover:bg-panel-2 disabled:opacity-50";
const primary = "rounded-lg bg-accent-2/20 px-3 py-2 text-sm font-semibold text-text hover:bg-accent-2/30 disabled:opacity-50";
const card = "rounded-xl border border-edge bg-panel-2/40 p-4";
const emptyDraft = { account: "", to: "", subject: "", body: "" };
const formatDate = fmtMskShort;

function errorText(error: unknown) {
  const message = error instanceof Error ? error.message : String(error);
  try {
    const detail = JSON.parse(message).detail;
    if (Array.isArray(detail)) return detail.map((item) => item.msg).join(". ");
    return detail || message;
  } catch {
    return message;
  }
}

function EntryForm({ area, entry, projects, task, onSave, onClose }: {
  area: ChiefArea; entry: ChiefEntry | null; projects: ChiefEntry[]; task: ChiefUnlinkedTask | null;
  onSave: (data: ChiefCapture, state: string) => Promise<void>; onClose: () => void;
}) {
  const [accounts, setAccounts] = useState<EmailAccount[]>([]);
  const [skills, setSkills] = useState<SkillDoc[]>([]);
  const [profiles, setProfiles] = useState<Record<string, AgentProfile>>({});
  const [data, setData] = useState<ChiefCapture>(() => entry ? { ...entry, confirmed: true } : ({
    title: task?.title || "", area, type: "Task",
    event_id: task ? "task:" + task.id : Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-"),
    description: "", due_at: null, next_action: "", priority: "normal",
    task_id: task?.id || null, project_id: null,
    source_url: "", assignee: "", action: "none", draft: {}, confirmed: true,
    skill: null, profile: null,
  }));
  const [state, setState] = useState(entry?.status || "PLANNED");
  const [due, setDue] = useState(entry?.due_at?.replace(/Z$/, "+00:00") || "");
  const [contacts, setContacts] = useState((entry?.contacts || []).join("\n"));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const set = <K extends keyof ChiefCapture>(key: K, value: ChiefCapture[K]) =>
    setData((old) => ({ ...old, [key]: value }));
  const hasDraft = Object.keys(data.draft).length > 0;
  const draft = hasDraft ? data.draft as ChiefDraft : emptyDraft;

  useEffect(() => {
    listSkills().then((list) => setSkills(list.filter((s) => s.enabled))).catch(() => {});
    listAgentProfiles().then((data) => setProfiles(data.profiles)).catch(() => {});
    if (area === "work")
      getEmailAccounts().then(({ accounts: list }) => setAccounts(list.filter((a) => a.send && a.smtp_host)))
        .catch(() => {});
  }, [area]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setError("");
    setBusy(true);
    try {
      await onSave({ ...data, due_at: due.trim() || null,
        contacts: contacts.split("\n").map((contact) => contact.trim()).filter(Boolean) }, state);
    }
    catch (err) { setError(errorText(err)); }
    finally { setBusy(false); }
  }

  return <form className={card} onSubmit={submit}>
    <h3 className="mb-3 font-semibold">{entry ? "Редактировать дело" : "Добавить дело"}</h3>
    <div className="grid gap-3 sm:grid-cols-2">
      <label className="text-sm">Название<input className={field} required maxLength={250}
        value={data.title} onChange={(e) => set("title", e.target.value)} /></label>
      <label className="text-sm">Тип<select className={field} value={data.type}
        onChange={(e) => set("type", e.target.value as ChiefCapture["type"])}>
        {chiefKinds.map((kind) => <option key={kind} value={kind}>{kinds[kind]}</option>)}
      </select></label>
      <label className="text-sm">Описание<textarea className={field} maxLength={4000} value={data.description}
        onChange={(e) => set("description", e.target.value)} /></label>
      <label className="text-sm">Следующее действие<textarea className={field} maxLength={1500} value={data.next_action}
        onChange={(e) => set("next_action", e.target.value)} /></label>
      <label className="text-sm">План работ (чек-лист)<textarea className={field} rows={4} maxLength={8000}
        value={data.plan || ""} onChange={(e) => set("plan", e.target.value)} /></label>
      <label className="text-sm">Подготовленный ответ<textarea className={field} rows={4} maxLength={8000}
        value={data.answer || ""} onChange={(e) => set("answer", e.target.value)} /></label>
      <label className="text-sm">Вопрос владельцу<textarea className={field} maxLength={1000}
        value={data.question || ""} onChange={(e) => set("question", e.target.value)} /></label>
      <label className="text-sm">Срок с часовым поясом<input className={field} placeholder="2026-11-25T16:00:00+03:00"
        value={due} onChange={(e) => setDue(e.target.value)} /></label>
      <label className="text-sm">Ответственный<input className={field} value={data.assignee}
        onChange={(e) => set("assignee", e.target.value)} /></label>
      <label className="text-sm">Контакты, по одному на строку<textarea className={field} value={contacts}
        onChange={(e) => setContacts(e.target.value)} /></label>
      <label className="text-sm">Приоритет<select className={field} value={data.priority}
        onChange={(e) => set("priority", e.target.value as ChiefCapture["priority"])}>
        {Object.entries(priorities).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
      </select></label>
      <label className="text-sm">Проект<select className={field} value={data.project_id || ""}
        onChange={(e) => set("project_id", e.target.value || null)}>
        <option value="">Без проекта</option>
        {projects.filter((p) => p.id !== entry?.id).map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}
      </select></label>
      <label className="text-sm">ID существующей задачи<input className={field} value={data.task_id || ""}
        onChange={(e) => set("task_id", e.target.value.trim() || null)} /></label>
      {entry ? <label className="text-sm">Статус<select className={field} value={state}
        onChange={(e) => setState(e.target.value)} disabled={Boolean(data.task_id)}>
        {Object.entries(status).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
      </select></label> : <label className="text-sm">Ссылка на источник<input className={field} type="url"
        value={data.source_url} onChange={(e) => set("source_url", e.target.value)} /></label>}
      <label className="text-sm">При подтверждении<select className={field} value={data.action}
        onChange={(e) => set("action", e.target.value as ChiefCapture["action"])}>
        <option value="none">Сохранить в реестре</option>
        <option value="internal_task">Поставить задачу в очередь</option>
        {area === "work" && <option value="email_send">Согласовать отправку письма</option>}
      </select></label>
      {data.action === "internal_task" && !data.task_id &&
        <label className="text-sm">Навык<select className={field} value={data.skill || ""}
          onChange={(e) => set("skill", e.target.value || null)}>
          <option value="">Обычная задача</option>
          {skills.map((skill) => <option key={skill.name} value={skill.name}>{skill.title}</option>)}
        </select></label>}
      {data.action === "internal_task" && !data.skill && !data.task_id &&
        <label className="text-sm">Профиль исполнителя<select className={field} value={data.profile || ""}
          onChange={(e) => set("profile", e.target.value || null)}>
          <option value="">По возможностям агента</option>
          {Object.entries(profiles).map(([name, profile]) => <option key={name} value={name}>{profile.title || name}</option>)}
        </select></label>}
    </div>
    {(data.action === "email_send" || hasDraft) && <fieldset className="mt-4 grid gap-3 sm:grid-cols-2">
      <legend className="mb-2 text-sm font-semibold">Черновик письма</legend>
      <label className="text-sm">Аккаунт<select className={field} value={draft.account}
        onChange={(e) => set("draft", { ...draft, account: e.target.value })}>
        <option value="">Выберите аккаунт</option>
        {accounts.map((a) => <option key={a.id} value={a.id}>{a.label || a.login}</option>)}
      </select></label>
      <label className="text-sm">Адресат<input className={field} type="email" value={draft.to}
        onChange={(e) => set("draft", { ...draft, to: e.target.value })} /></label>
      <label className="text-sm sm:col-span-2">Тема<input className={field} value={draft.subject}
        onChange={(e) => set("draft", { ...draft, subject: e.target.value })} /></label>
      <label className="text-sm sm:col-span-2">Текст<textarea className={field} rows={5} value={draft.body}
        onChange={(e) => set("draft", { ...draft, body: e.target.value })} /></label>
      {data.action !== "email_send" && <button type="button" className={button} onClick={() => set("draft", {})}>
        Убрать черновик
      </button>}
    </fieldset>}
    {error && <p className="mt-3 text-sm text-danger" role="alert">{error}</p>}
    <div className="mt-4 flex gap-2">
      <button type="submit" className={primary} disabled={busy}>Сохранить</button>
      <button type="button" className={button} onClick={onClose}>Отмена</button>
    </div>
  </form>;
}

function Timeline({ items }: { items: ChiefHistory[] }) {
  const titles: Record<string, string> = {
    source_new: "Добавлено из источника", source_update: "Данные источника обновлены",
    source_reply: "Получен ответ", approve: "Подтверждено", reject: "Отклонено", defer: "Отложено",
    edited: "Изменено", clarify: "Запрошено уточнение", task_linked: "Связано с задачей",
    task_status: "Статус задачи обновлён", feedback: "Записана обратная связь",
    policy_changed: "Политика обновлена", send_reserved: "Начата отправка",
    send_result: "Получен результат SMTP", send_verified: "Отправка проверена",
    execution_blocked: "Требуется уточнение для запуска", approval_invalid: "Требуется новое согласование",
    delegated: "Запуск разрешён политикой",
  };
  return <ul className="space-y-2">
    {items.map((item, i) => <li key={`${item.at}-${i}`} className="border-l border-edge pl-3 text-sm">
      <strong>{item.title || titles[item.event] || item.event}</strong>
      <span className="ml-2 text-muted">{formatDate(item.at)}</span>
      {item.entry_title && <div>{item.entry_title}</div>}
      {item.observed && <div>{status[item.observed]}</div>}
      {(item.reason || item.evidence) && <div>{item.reason || item.evidence}</div>}
      {item.outcome === "edited" && item.proposal && <div className="whitespace-pre-wrap">Предложение · {item.proposal}</div>}
      {item.corrected && <div className="whitespace-pre-wrap">Правка владельца · {item.corrected}</div>}
      {item.counts && <div>В работе {item.counts.active} · Решения {item.counts.waiting_owner} ·
        Ожидания {item.counts.waiting_external} · Просрочено {item.counts.overdue}</div>}
      {item.highlights && <ul className="mt-1">
        {item.highlights.map((entry) => <li key={entry.id}>
          {entry.title} · {status[entry.status]}{entry.due_at && ` · ${formatDate(entry.due_at)}`}
          {entry.next_action && <div className="text-muted">{entry.next_action}</div>}
        </li>)}
      </ul>}
    </li>)}
  </ul>;
}

function EntryCard({ entry, onOpenTask, onEdit, onRefresh }: {
  entry: ChiefEntry; onOpenTask: (id: string) => void; onEdit: () => void;
  onRefresh: () => Promise<void>;
}) {
  const [history, setHistory] = useState<ChiefHistory[] | null>(null);
  const [feedback, setFeedback] = useState(false);
  const [outcome, setOutcome] = useState("edited");
  const [reason, setReason] = useState("");
  const [corrected, setCorrected] = useState("");
  const [repeatable, setRepeatable] = useState(false);
  const [evidence, setEvidence] = useState("");
  const [rework, setRework] = useState(false);
  const [reworkNote, setReworkNote] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const dispatchUncertain = entry.dispatch === "unknown" || entry.dispatch === "sending";
  const hasProduct = Boolean(entry.plan || entry.answer);

  async function run(operation: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try { await operation(); await onRefresh(); setHistory(null); }
    catch (err) { setError(errorText(err)); }
    finally { setBusy(false); }
  }

  return <article className={card}>
    <div className="flex flex-wrap items-start justify-between gap-2">
      <div>
        <p className="text-xs text-muted">{kinds[entry.type]} · {status[entry.status]}</p>
        <h3 className="mt-1 font-semibold">{entry.title}</h3>
      </div>
      <div className="text-right text-xs text-muted">
        {entry.due_at && <time dateTime={entry.due_at}>{formatDate(entry.due_at)}</time>}
        {entry.assignee && <div>{entry.assignee}</div>}
      </div>
    </div>
    {entry.description && <p className="mt-2 whitespace-pre-wrap text-sm">{entry.description}</p>}
    {entry.next_action && <p className="mt-2 text-sm">Следующий шаг · {entry.next_action}</p>}
    {entry.question && pending.has(entry.status) && <p className="mt-2 font-semibold">{entry.question}</p>}
    {!!entry.contacts?.length && <p className="mt-2 text-sm text-muted">{entry.contacts.join(", ")}</p>}
    {entry.plan && <div className="mt-3 rounded-lg border border-edge bg-panel p-3 text-sm">
      <div className="font-semibold">План работ</div>
      <p className="mt-1 whitespace-pre-wrap">{entry.plan}</p>
    </div>}
    {entry.answer && <div className="mt-3 rounded-lg border border-edge bg-panel p-3 text-sm">
      <div className="font-semibold">Подготовленный ответ</div>
      <p className="mt-1 whitespace-pre-wrap">{entry.answer}</p>
    </div>}
    {entry.review && <p className="mt-2 text-xs text-muted">
      🔍 Ревью: {entry.review.verdict === "fail" ? "есть замечания" : "проверено"}
      {entry.review.by && ` · ${entry.review.by}`}{entry.review.note && ` · ${entry.review.note}`}
    </p>}
    {entry.rework && <p className="mt-2 rounded-lg border border-edge bg-panel px-3 py-2 text-sm">
      🤖 Владелец просил переформулировать: {entry.rework.reason}
    </p>}
    {!!Object.keys(entry.draft).length && <div className="mt-3 rounded-lg border border-edge bg-panel p-3 text-sm">
      <div className="text-muted">{entry.draft.to}</div>
      <div className="mt-1 font-semibold">{entry.draft.subject}</div>
      <p className="mt-2 whitespace-pre-wrap">{entry.draft.body}</p>
    </div>}
    <div className="mt-3 flex flex-wrap gap-2 text-xs">
      {entry.task_id && <button className="text-accent-2 underline" onClick={() => onOpenTask(entry.task_id!)}>
        {entry.task_id} {entry.task_title}
      </button>}
      {entry.sources.map((src) => src.url ? <a key={`${src.source}:${src.event_id}`} className="text-accent-2 underline"
        href={src.url} target="_blank" rel="noreferrer">{src.source} · {src.event_id}</a>
        : <span className="text-muted" key={`${src.source}:${src.event_id}`}>{src.source === "owner" ? "Добавлено вручную" : src.source}</span>)}
    </div>
    <div className="mt-3 flex flex-wrap gap-2">
      {pending.has(entry.status) && !entry.task_id && !dispatchUncertain && <>
        <button className={primary} disabled={busy} onClick={() => void run(() =>
          decideChiefEntry(entry.id, entry.revision, "approve"))}>
          {entry.action === "email_send" ? "Утвердить и отправить" :
            entry.action === "internal_task" ? "Подтвердить запуск" :
              entry.status === "VERIFYING" ? "Подтвердить результат" :
                hasProduct ? "Апрувить" : "Подтвердить"}
        </button>
        {hasProduct && <button className={button} disabled={busy} onClick={() =>
          setRework((open) => !open)}>🤖 Переформулировать</button>}
        <button className={button} disabled={busy} onClick={() => void run(() =>
          decideChiefEntry(entry.id, entry.revision, "defer"))}>Отложить</button>
        <button className={button} disabled={busy} onClick={() => void run(() =>
          decideChiefEntry(entry.id, entry.revision, "reject"))}>Отклонить</button>
      </>}
      {!entry.dispatch && <button className={button} onClick={onEdit}>Изменить</button>}
      <button className={button} onClick={() => {
        if (history) { setHistory(null); return; }
        getChiefDetails(entry.id).then((res) => setHistory(res.history)).catch((err) => setError(errorText(err)));
      }}>История</button>
      <button className={button} onClick={() => setFeedback((open) => !open)}>Оценить</button>
    </div>
    {rework && <form className="mt-3 space-y-2" onSubmit={(e) => {
      e.preventDefault();
      void run(async () => {
        await reworkChiefEntry(entry.id, entry.revision, reworkNote);
        setRework(false); setReworkNote("");
      });
    }}>
      <label className="block text-sm">Что переформулировать<textarea className={field} rows={3}
        value={reworkNote} onChange={(e) => setReworkNote(e.target.value)} /></label>
      <button className={primary} disabled={!reworkNote.trim() || busy}>Попросить агента переделать</button>
    </form>}
    {dispatchUncertain && <div className="mt-3 space-y-2 text-sm">
      <label>Доказательство проверки отправки<input className={field} value={evidence}
        onChange={(e) => setEvidence(e.target.value)} /></label>
      <div className="flex gap-2">
        <button className={primary} disabled={!evidence.trim() || busy} onClick={() => void run(() =>
          verifyChiefEmail(entry.id, entry.revision, true, evidence))}>Подтвердить отправку</button>
        <button className={button} disabled={!evidence.trim() || busy} onClick={() => void run(() =>
          verifyChiefEmail(entry.id, entry.revision, false, evidence))}>Подтвердить сбой</button>
      </div>
    </div>}
    {feedback && <form className="mt-3 space-y-2" onSubmit={(e) => {
      e.preventDefault();
      void run(async () => {
        await recordChiefFeedback(entry.id, entry.revision, outcome, reason, corrected, repeatable);
        setFeedback(false);
      });
    }}>
      <label className="block text-sm">Решение<select className={field} value={outcome}
        onChange={(e) => setOutcome(e.target.value)}>
        {Object.entries({ approved: "Подходит", edited: "Исправлено", rejected: "Отклонено",
          misinterpreted: "Неверно понято", insufficient: "Нужны данные", always_ask: "Всегда спрашивать",
          delegated: "Можно делегировать" }).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      <label className="block text-sm">Причина<input className={field} value={reason}
        onChange={(e) => setReason(e.target.value)} /></label>
      <label className="block text-sm">Исправленный вариант<textarea className={field} value={corrected}
        onChange={(e) => setCorrected(e.target.value)} /></label>
      <label className="block text-sm"><input type="checkbox" checked={repeatable}
        onChange={(e) => setRepeatable(e.target.checked)} /> Пример повторяется</label>
      <button className={primary} disabled={busy}>Сохранить оценку</button>
    </form>}
    {history && <div className="mt-3"><Timeline items={history} /></div>}
    {error && <p className="mt-3 text-sm text-danger" role="alert">{error}</p>}
  </article>;
}

function Autonomy({ board, onRefresh }: { board: ChiefBoard; onRefresh: () => Promise<void> }) {
  const [policy, setPolicy] = useState(board.policy);
  const [schedule, setSchedule] = useState({ zone: "Europe/Moscow", times: {}, telegram: false,
    pilot_minutes: 0, ...board.schedule });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const reviewNames: Record<string, string> = { morning: "Утро", day: "День", evening: "Вечер", weekly: "Понедельник" };

  async function save(fn: () => Promise<unknown>) {
    setError(""); setBusy(true);
    try { await fn(); await onRefresh(); }
    catch (err) { setError(errorText(err)); }
    finally { setBusy(false); }
  }

  return <div className="grid gap-4 lg:grid-cols-2">
    <form className={card} onSubmit={(e) => {
      e.preventDefault(); void save(async () => setPolicy(await updateChiefPolicy(policy)));
    }}>
      <h3 className="font-semibold">Полномочия</h3>
      <label className="mt-3 block text-sm"><input type="checkbox" checked={policy.paused}
        onChange={(e) => setPolicy((old) => ({ ...old, paused: e.target.checked }))} /> Пауза автономных запусков</label>
      {Object.entries(categories).filter(([key]) => key === "internal_task" || key === "email_send")
        .map(([key, name]) => <label className="mt-3 block text-sm" key={key}>{name}
          <select className={field} value={policy.levels[key]} onChange={(e) =>
            setPolicy((old) => ({ ...old, levels: { ...old.levels, [key]: Number(e.target.value) } }))}>
            {policyLevels.slice(0, key === "email_send" ? 2 : 4).map((label, i) =>
              <option key={label} value={i + 1}>{label}</option>)}
          </select>
        </label>)}
      <div className="mt-3 flex flex-wrap gap-2">
        <button className={primary} disabled={busy}>Сохранить полномочия</button>
        {!board.policy.paused && <button className={button} type="button" disabled={busy} onClick={() =>
          void save(async () => setPolicy(await updateChiefPolicy({ ...board.policy, paused: true })))}>
          Поставить на паузу
        </button>}
      </div>
    </form>
    <form className={card} onSubmit={(e) => {
      e.preventDefault(); void save(async () => setSchedule(await updateChiefSchedule(schedule)));
    }}>
      <h3 className="font-semibold">Расписание обзоров</h3>
      <label className="mt-3 block text-sm">Часовой пояс<input className={field} required value={schedule.zone}
        onChange={(e) => setSchedule((old) => ({ ...old, zone: e.target.value }))} /></label>
      <div className="mt-3 grid grid-cols-2 gap-3">
        {Object.entries(reviewNames).map(([key, name]) => <label className="block text-sm" key={key}>{name}
          <input className={field} type="time" value={schedule.times[key] || ""} onChange={(e) => {
            const value = e.target.value;
            setSchedule((old) => {
              const times = { ...old.times };
              if (value) times[key] = value; else delete times[key];
              return { ...old, times };
            });
          }} />
        </label>)}
      </div>
      <label className="mt-3 block text-sm"><input type="checkbox" checked={schedule.telegram}
        onChange={(e) => setSchedule((old) => ({ ...old, telegram: e.target.checked }))} />
        {" "}Отправлять сводки и срочные сигналы в Telegram</label>
      <label className="mt-3 block text-sm">Интервал рабочего пилота, минут (0 выключает)
        <input className={field} type="number" min={0} max={1440} value={schedule.pilot_minutes}
          onChange={(e) => setSchedule((old) => ({ ...old, pilot_minutes: Number(e.target.value) }))} /></label>
      {Object.entries(board.sync || {}).map(([source, info]) => <p key={source} className="mt-2 text-xs text-muted">
        {source} · {{ ok: "Получено", partial: "Частичный снимок", unavailable: "Недоступен" }[info.status]}
        {" · "}{formatDate(info.checked_at)}
      </p>)}
      <button className={`${primary} mt-3`} disabled={busy}>Сохранить расписание</button>
    </form>
    {error && <p className="text-sm text-danger" role="alert">{error}</p>}
  </div>;
}

function Learning({ area }: { area: ChiefArea }) {
  const [rules, setRules] = useState<ChiefRule[]>([]);
  const [conflicts, setConflicts] = useState<string[]>([]);
  const [selected, setSelected] = useState<ChiefRule | null>(null);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [source, setSource] = useState("");
  const [category, setCategory] = useState("draft");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(() => getChiefRules(area).then((result) => {
    setRules(result.history); setConflicts(result.conflicts);
  }).catch((err) => setError(errorText(err))), [area]);
  useEffect(() => { void load(); }, [load]);

  async function save(retire = false) {
    setError(""); setBusy(true);
    try {
      await writeChiefRule({ title, body, source, category, area, retire,
        id: selected?.id, version: selected?.version });
      setSelected(null); setTitle(""); setBody(""); setSource("");
      await load();
    } catch (err) { setError(errorText(err)); }
    finally { setBusy(false); }
  }

  return <div className="grid gap-4 lg:grid-cols-2">
    <form className={card} onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <h3 className="font-semibold">{selected ? "Обновить версию правила" : "Добавить правило"}</h3>
      <label className="mt-3 block text-sm">Категория<select disabled={!!selected} className={field} value={category}
        onChange={(e) => setCategory(e.target.value)}>
        {Object.entries(categories).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
      </select></label>
      <label className="mt-3 block text-sm">Название<input className={field} required value={title}
        onChange={(e) => setTitle(e.target.value)} /></label>
      <label className="mt-3 block text-sm">Правило<textarea className={field} required value={body}
        onChange={(e) => setBody(e.target.value)} /></label>
      <label className="mt-3 block text-sm">Источник решения<input className={field} required value={source}
        onChange={(e) => setSource(e.target.value)} /></label>
      <div className="mt-3 flex gap-2">
        <button className={primary} disabled={busy}>Сохранить</button>
        {!!selected && <button className={button} disabled={busy} type="button" onClick={() => void save(true)}>
          Отозвать правило
        </button>}
        {!!selected && <button className={button} type="button" onClick={() => {
          setSelected(null); setTitle(""); setBody(""); setSource("");
        }}>Отмена</button>}
      </div>
    </form>
    <section className={card}>
      <h3 className="font-semibold">Правила владельца</h3>
      {!!conflicts.length && <p className="mt-2 text-sm text-danger">Требуется решение по правилам: {conflicts.join(", ")}</p>}
      {!rules.length && <p className="mt-2 text-sm text-muted">В этой области пока нет правил.</p>}
      {rules.map((rule) => <button key={rule.id} className="mt-3 block w-full border-t border-edge pt-2 text-left text-sm"
        onClick={() => {
          setSelected(rule); setTitle(rule.title); setBody(rule.body); setSource(rule.source);
          setCategory(rule.applies_to[0]);
        }}>
        <strong>{rule.title}</strong> · версия {rule.version} · {rule.status === "validated" ? "Действует" : "Отозвано"}
        <span className="mt-1 block text-muted">{rule.body}</span>
      </button>)}
    </section>
    {error && <p className="text-sm text-danger" role="alert">{error}</p>}
  </div>;
}

export default function ChiefOfStaffPage({ onClose, onOpenTask, onOpenGoals, chiefSignal = 0 }: {
  onOpenGoals?: () => void;
  onClose: () => void; onOpenTask: (id: string) => void;
  /** Редизайн реестра (апрув 20.11): счётчик WS-событий реестра —
   *  каждое событие мгновенно освежает доску без ожидания опроса. */
  chiefSignal?: number;
}) {
  const [area, setArea] = useState<ChiefArea>("work");
  const [section, setSection] = useState<Section>("Сегодня");
  const [board, setBoard] = useState<ChiefBoard | null>(null);
  const [queue, setQueue] = useState<ChiefUnlinkedTask[]>([]);
  const [goals, setGoals] = useState<Goal[]>([]);
  const [partial, setPartial] = useState(false);
  useEffect(() => {
    if (!board || !["Сегодня", "Требует решения"].includes(section)) return;
    let closed = false;
    Promise.allSettled([getChiefUnlinkedTasks(area),
      area === "work" && onOpenGoals ? listGoals() : Promise.resolve({ goals: [] as Goal[] }),
    ]).then(([tasks, active]) => {
      if (closed) return;
      setPartial(tasks.status === "rejected" || active.status === "rejected");
      setQueue(tasks.status === "fulfilled" && Array.isArray(tasks.value) ? tasks.value : []);
      setGoals(active.status === "fulfilled" ? (active.value.goals ?? []).filter((g) => g.status === "active") : []);
    });
    return () => { closed = true; };
  }, [area, board, section, onOpenGoals]);
  const [history, setHistory] = useState<ChiefHistory[]>([]);
  const [form, setForm] = useState<ChiefEntry | "new" | null>(null);
  // Форма рендерится над доской: при открытии из прокрученного списка скроллим
  // контейнер к ней, иначе кнопка «Изменить» выглядит нерабочей (T1322)
  const formAnchor = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (form) formAnchor.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  }, [form]);
  const [linkedTask, setLinkedTask] = useState<ChiefUnlinkedTask | null>(null);
  const [unlinked, setUnlinked] = useState<ChiefUnlinkedTask[] | null>(null);
  const [error, setError] = useState("");
  const currentArea = useRef(area);
  currentArea.current = area;
  const requestBoard = useCallback(async () => {
    const next = await getChiefBoard(area);
    if (currentArea.current === area) { setBoard(next); setError(""); }
  }, [area]);

  useEffect(() => {
    let cancelled = false;
    getChiefBoard(area).then((next) => {
      if (!cancelled) { setBoard(next); setError(""); }
    }).catch((err) => { if (!cancelled) setError(errorText(err)); });
    const periodic = window.setInterval(() => {
      if (!document.hidden) void requestBoard().catch(() => {});
    }, 20000);
    return () => { cancelled = true; window.clearInterval(periodic); };
  }, [area, requestBoard]);

  // Событие реестра по WS — освежаем доску сразу (бейдж и карточки без опроса)
  useEffect(() => {
    if (chiefSignal > 0) void requestBoard().catch(() => {});
  }, [chiefSignal, requestBoard]);

  useEffect(() => {
    if (section !== "История") return;
    let cancelled = false;
    getChiefHistory(area).then((items) => {
      if (!cancelled) setHistory(items);
    }).catch((err) => {
      if (!cancelled) setError(errorText(err));
    });
    return () => { cancelled = true; };
  }, [area, section]);

  if (section === "Снимок источников") return <CloneStatusPanel onClose={() => setSection("Сегодня")} />;
  const entries = board?.entries || [];
  const needsOwner = entries.filter((entry) => !entry.task_id && pending.has(entry.status) &&
    entry.status !== "DEFERRED" && (entry.status !== "INBOX" || entry.type !== "Idea"));
  const working = entries.filter((entry) => entry.status === "IN_PROGRESS" ||
    (entry.status === "VERIFYING" && entry.task_id));
  const now = parseTs(board?.now) ?? new Date();
  const dayKey = (date: Date) => date.toLocaleDateString("sv-SE", { timeZone: "Europe/Moscow" });
  const today = dayKey(now);
  const openEntries = entries.filter((e) => !terminal.has(e.status) && e.status !== "DEFERRED");
  const overdue = openEntries.filter((e) => {
    const due = parseTs(e.due_at);
    return due && dayKey(due) < today && !needsOwner.includes(e) && !working.includes(e);
  });
  const important = openEntries.filter((e) => {
    const due = parseTs(e.due_at);
    return !overdue.includes(e) && (e.priority === "urgent" || e.priority === "high" ||
      (due && dayKey(due) === today));
  });
  const waitingGoals = goals.filter((g) => g.run?.stage === "needs_owner" || g.search?.warning);
  const responding = new Set(["WAITING_OWNER", "NEEDS_CLARIFICATION"]);
  const linkedQuestions = entries.filter((e) => e.task_id && responding.has(e.status));
  const linked = new Set([...entries.map((e) => e.task_id), ...waitingGoals.map((g) => g.run?.task_ids.at(-1))]);
  const live = queue.filter((t) => !linked.has(t.id) && t.source_status !== "scheduled" &&
    t.source_status !== "beta" && t.title);
  const questions = live.filter((t) => responding.has(t.status));
  const activeTasks = live.filter((t) => !responding.has(t.status));
  const decisions = [...needsOwner, ...linkedQuestions];
  const decisionCount = decisions.length + questions.length + waitingGoals.length;
  const groups: Partial<Record<Section, ChiefEntry[]>> = {
    "Сегодня": Array.from(new Map([...decisions, ...important, ...working].map((e) => [e.id, e])).values()),
    "Требует решения": decisions, "Все дела": entries,
    "Проекты": entries.filter((e) => e.type === "Project"),
    "Ожидаю других": entries.filter((e) => e.status === "WAITING_EXTERNAL" ||
      (e.type === "WaitingFor" && e.status === "VERIFYING")),
    "Идеи": entries.filter((e) => e.type === "Idea"),
    "Переписка": entries.filter((e) => ["email", "chatzone"].includes(e.source) || Object.keys(e.draft).length),
  };

  async function save(data: ChiefCapture, state: string) {
    const fields = {
      title: data.title, type: data.type, description: data.description, due_at: data.due_at,
      next_action: data.next_action, priority: data.priority, assignee: data.assignee,
      task_id: data.task_id, project_id: data.project_id, action: data.action, draft: data.draft,
      skill: data.skill, profile: data.profile, question: data.question, contacts: data.contacts,
      plan: data.plan || "", answer: data.answer || "",
    };
    if (form && form !== "new") await editChiefEntry(form.id, form.revision, { ...fields, status: state });
    else await addChiefEntry({ ...fields, area, event_id: data.event_id,
      source_url: data.source_url, confirmed: true });
    setForm(null);
    if (linkedTask) {
      setUnlinked((list) => list?.filter((task) => task.id !== linkedTask.id) ?? null);
      setLinkedTask(null);
    }
    await requestBoard();
  }

  return <Page id="clone" onClose={onClose}>
    <div className="mx-auto max-w-5xl space-y-4 px-4 py-5 sm:px-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex gap-1" aria-label="Область">
          {(["work", "personal"] as const).map((next) => <button className={next === area ? primary : button}
            aria-pressed={next === area} key={next} onClick={() => {
              if (next !== area) {
                setArea(next); setQueue([]); setGoals([]); setPartial(false); setBoard(null); setHistory([]); setForm(null); setLinkedTask(null); setUnlinked(null);
              }
            }}>{next === "work" ? "Работа" : "Личное"}</button>)}
        </div>
        <div className="flex items-center gap-2">
          <button className={button} onClick={() => requestBoard().catch((err) => setError(errorText(err)))}>Обновить</button>
          <button className={primary} onClick={() => { setLinkedTask(null); setForm("new"); }}>Добавить дело</button>
        </div>
      </div>
      <nav className="flex flex-wrap gap-1 border-b border-edge pb-3" aria-label="Мои дела">
        {sections.slice(0, 5).map((name) =>
          <button key={name} aria-pressed={section === name} className={section === name ? primary : button}
            onClick={() => setSection(name)}>{name}</button>)}
        <select className={button + " bg-panel"} aria-label="Другие разделы дел"
          value={sections.slice(5).includes(section) ? section : ""}
          onChange={(e) => setSection(e.target.value as Section)}>
          <option value="" disabled>Ещё</option>
          {sections.slice(5).filter((name) => area === "work" || name !== "Снимок источников")
            .map((name) => <option key={name}>{name}</option>)}
        </select>
      </nav>
      {error && <p className="text-sm text-danger" role="alert">{error}</p>}
      {!error && !board && <p className="text-sm text-muted">Загрузка дел…</p>}
      {form && <div ref={formAnchor}>
        <EntryForm key={form === "new" ? linkedTask?.id || "new" : form.id} area={area}
          entry={form === "new" ? null : form} projects={groups["Проекты"] || []} task={linkedTask}
          onSave={save} onClose={() => { setForm(null); setLinkedTask(null); }} />
      </div>}
      {board && (section === "Сегодня" || section === "Требует решения") && <>
        {partial && <p className="text-sm text-warn">Часть источников недоступна. Сводка неполная.</p>}
        <section className={card + " space-y-3"}>
          <h3 className="font-semibold">{decisionCount ? "Нужно ваше внимание · " + decisionCount :
            partial ? "Доступные дела" : "Вопросов к вам сейчас нет"}</h3>
          {waitingGoals.map((g) => <button key={g.goal_id} className="block w-full text-left text-sm"
            onClick={onOpenGoals}>
            <span className="font-medium text-accent">{g.title} ↗</span>
            <span className="mt-1 block text-muted">{g.search?.reason || g.search?.warning || "Цель ждёт решения"}</span>
            {g.search?.question && <span className="block">{g.search.question}</span>}
          </button>)}
          {questions.map((t) => <button key={t.id} className="block text-left text-sm hover:text-accent"
            onClick={() => onOpenTask(t.id)}><span className="text-warn">{status[t.status]} · </span>
            {t.question || t.title} ↗</button>)}
          {section === "Сегодня" && !!activeTasks.length && <details open={activeTasks.length <= 5}>
            <summary className="cursor-pointer text-sm font-medium">Задачи ассистента ({activeTasks.length})</summary>
            {activeTasks.map((t) => <button key={t.id} className="mt-2 block text-left text-sm hover:text-accent"
              onClick={() => onOpenTask(t.id)}><span className="text-muted">{status[t.status]} · </span>{t.title} ↗</button>)}
          </details>}
        </section>
      </>}
      {board && groups[section] && <div className="space-y-3">
        {!groups[section]?.length && section !== "Сегодня" && section !== "Требует решения" && <p className="text-sm text-muted">В этом представлении пока нет дел.</p>}
        {groups[section]?.map((entry) => <EntryCard key={entry.id} entry={entry} onOpenTask={onOpenTask}
          onEdit={() => { setLinkedTask(null); setForm(entry); }} onRefresh={requestBoard} />)}
      </div>}
      {board && section === "Сегодня" && !!overdue.length && <details className={card}>
        <summary className="cursor-pointer text-sm">Срок прошёл · {overdue.length}</summary>
        {overdue.map((entry) => <EntryCard key={entry.id} entry={entry} onOpenTask={onOpenTask}
          onEdit={() => { setLinkedTask(null); setForm(entry); }} onRefresh={requestBoard} />)}
      </details>}
      {board && section === "Сегодня" && <ChiefDayPlan key={area + today} area={area}
        today={today} onOpenTask={onOpenTask} />}
      {board && section === "Все дела" && <section className={card}>
        <button className={button} onClick={() => {
          if (unlinked) { setUnlinked(null); return; }
          getChiefUnlinkedTasks(area).then((tasks) => {
            if (currentArea.current === area) setUnlinked(tasks);
          }).catch((err) => setError(errorText(err)));
        }}>{unlinked ? "Скрыть задачи без привязки" : "Показать задачи без привязки"}</button>
        {unlinked?.length === 0 && <p className="mt-3 text-sm text-muted">Активных задач без привязки нет.</p>}
        {unlinked?.map((task) => <div key={task.id} className="mt-3 flex items-center justify-between gap-3 border-t border-edge pt-2 text-sm">
          <button className="text-left underline" onClick={() => onOpenTask(task.id)}>{task.title || task.id}</button>
          <button className={button} onClick={() => { setLinkedTask(task); setForm("new"); }}>Связать</button>
        </div>)}
      </section>}
      {section === "Обучение" && <Learning key={area} area={area} />}
      {board && section === "Автономность" && <Autonomy board={board} onRefresh={requestBoard} />}
      {section === "История" && (history.length ? <Timeline items={history} /> :
        <p className="text-sm text-muted">История пока пуста.</p>)}
    </div>
  </Page>;
}
