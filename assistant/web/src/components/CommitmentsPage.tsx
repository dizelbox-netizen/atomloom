import { SectionHeader } from "./ui/Page";
/** Диспетчер обязательств (промпт 07/30, T1506): кто, что и до какого
 *  срока обещал, из какого источника; фильтр просрочки; черновик
 *  напоминания показывается целиком, кнопки отправки нет — отправка
 *  требует отдельного решения владельца. */
import { useCallback, useEffect, useState } from "react";
import {
  Commitment,
  commitAction, createCommitment,
  getCommitments,
} from "../api";
import { fmtMskShort } from "../utils";

const STATUS_LABEL: Record<Commitment["status"], string> = {
  proposed: "Предложено",
  waiting: "Жду",
  reply_detected: "Ответ обнаружен",
  resolved: "Закрыто",
  cancelled: "Отменено",
};

const STATUS_CLASS: Record<Commitment["status"], string> = {
  proposed: "text-muted",
  waiting: "text-amber-500",
  reply_detected: "text-link",
  resolved: "text-muted",
  cancelled: "text-muted",
};

type Filter = "all" | "proposed" | "waiting" | "overdue";

function isOverdue(c: Commitment): boolean {
  if (c.status !== "waiting" && c.status !== "reply_detected") return false;
  if (!c.due_at) return false;
  if (c.snooze_until && new Date(c.snooze_until) > new Date()) return false;
  return new Date(c.due_at) < new Date();
}

export default function CommitmentsPage({ onClose }: { onClose: () => void }) {
  const [items, setItems] = useState<Commitment[] | null>(null);
  const [summary, setSummary] = useState({ total: 0, waiting: 0, overdue: 0, proposed: 0 });
  const [filter, setFilter] = useState<Filter>("waiting");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [resolveFor, setResolveFor] = useState<string | null>(null);
  const [resolveText, setResolveText] = useState("");
  const [mine, setMine] = useState(true);
  const [direction, setDirection] = useState("all");
  const visible = items?.filter(c => direction === "all" ||
    (["я", "me", "owner", "self", "владелец"].includes(c.other_party.trim().toLowerCase()) === (direction === "mine")));

  async function add(form: HTMLFormElement) {
    const fields = new FormData(form);
    const due = String(fields.get("due") || "");
    const subject = String(fields.get("subject") || "").trim();
    const who = mine ? "Я" : String(fields.get("who") || "").trim();
    if (!subject || !who) return;
    setBusy("create"); setError(""); setNotice("");
    try {
      const {commitment} = await createCommitment({
        subject, other_party:who, scope:"work", due_at:due ? due + ":00+03:00" : undefined,
        time_zone:"Europe/Moscow", source_refs:[{kind:"manual",ref:"Запись владельца"}],
      });
      if (commitment.status === "proposed") await commitAction(commitment.commitment_id, "confirm", {});
      setNotice(["cancelled","resolved"].includes(commitment.status) ? "Такое обещание уже закрыто." : "Обещание сохранено.");
      setDirection("all"); setFilter("all"); form.reset(); await reload();
    } catch (e) { setError("Не удалось записать обещание. " + String(e)); }
    finally { setBusy(""); }
  }

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const page = await getCommitments(filter);
      setItems(page.items);
      setSummary(page.summary);
    } catch (e) {
      setError("Не удалось загрузить обязательства: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, [filter]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const doAction = async (
    c: Commitment,
    action: "confirm" | "resolve" | "cancel" | "snooze" | "propose-reminder",
    payload: Record<string, unknown> = {},
    ok: string,
  ) => {
    setBusy(c.commitment_id + action);
    setError("");
    setNotice("");
    try {
      const r = await commitAction(c.commitment_id, action, payload);
      const repeated = (r as { repeated?: boolean }).repeated;
      setNotice(repeated ? "Действие уже применено — повтор не нужен" : ok);
      setResolveFor(null);
      setResolveText("");
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const alive = (c: Commitment) =>
    c.status === "proposed" || c.status === "waiting" || c.status === "reply_detected";

  return (
    <div className="section-view" data-section="commitments">
      <SectionHeader id="commitments" onClose={onClose} subtitle={<>Кто что обещал и к какому сроку. Ждём ответа — {summary.waiting}, просрочено — {summary.overdue}.</>}>
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">Обновить</button>
      </SectionHeader>
      <div className="section-feed">
        {loading && <p className="text-muted" role="status">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="alert">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="status">{notice}</p>}

        <details className="mb-4 rounded-xl border border-edge bg-panel p-3 text-sm">
          <summary>Записать обещание</summary>
          <form className="mt-3 flex flex-wrap items-center gap-2 [&_input]:min-w-0 [&_input]:max-w-full [&_input]:rounded-lg [&_input]:border [&_input]:border-edge [&_input]:bg-panel-2 [&_input]:p-2"
            onSubmit={e => { e.preventDefault(); void add(e.currentTarget); }}>
            <select aria-label="Кто обещал" className="rounded-lg border border-edge bg-panel-2 p-2" value={mine ? "me" : "them"} onChange={e => setMine(e.target.value==="me")}>
              <option value="me">Я обещал</option><option value="them">Мне обещали</option>
            </select>
            {!mine && <input name="who" required aria-label="Имя" placeholder="Кто обещал" />}
            <input className="grow" name="subject" required aria-label="Что обещали" placeholder="Что нужно сделать" />
            <label className="text-xs">Срок в Москве <input name="due" type="datetime-local" /></label>
            <button disabled={!!busy} className="rounded-lg bg-accent px-3 py-2 text-white">Записать</button>
          </form>
        </details>
        <section aria-label="Фильтр" className="mt-2 flex flex-wrap items-center gap-2 text-xs">
          <select aria-label="Чьи обещания" className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" value={direction} onChange={e=>setDirection(e.target.value)}>
            <option value="all">Все обещания</option><option value="mine">Я обещал</option><option value="others">Мне обещали</option>
          </select>
          <select aria-label="Показать" value={filter}
            onChange={(e) => setFilter(e.target.value as Filter)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="waiting">Жду ({summary.waiting})</option>
            <option value="overdue">Просрочено ({summary.overdue})</option>
            <option value="proposed">Предложения ({summary.proposed})</option>
            <option value="all">Все ({summary.total})</option>
          </select>
        </section>

        {!loading && visible && visible.length === 0 && (
          <p className="mt-4 text-muted">По этому фильтру обязательств нет. Попробуйте выбрать другой статус.</p>
        )}

        <ul className="mt-3 space-y-3">
          {visible?.map((c) => {
            const overdue = isOverdue(c);
            return (
              <li key={c.commitment_id} className={`rounded-xl border bg-panel p-4 ${overdue ? "border-red-500/50" : "border-edge"}`}>
                <div className="flex flex-wrap items-baseline gap-2">
                  <span className={`text-xs font-semibold ${STATUS_CLASS[c.status]}`}>
                    {STATUS_LABEL[c.status]}
                  </span>
                  {overdue && <span className="text-xs font-semibold text-red-500">просрочено</span>}
                  <span className="font-medium">{c.subject}</span>
                  <span className="ml-auto text-xs text-muted">
                    {c.due_at ? `срок: ${fmtMskShort(c.due_at)}` : "срок не указан"}
                  </span>
                </div>
                <p className="mt-1.5 text-xs text-muted">
                  Кто обещал: <span className="text-text">{c.other_party}</span>
                  {c.owner ? ` · ответственный: ${c.owner}` : ""}
                  {" · "}уверенность: {c.confidence}
                  {c.time_zone ? ` · зона: ${c.time_zone}` : ""}
                </p>
                {c.source_refs.length > 0 && (
                  <p className="mt-1 text-xs text-muted">
                    Источники: {c.source_refs.map((r) => r.ref).join(", ")}
                  </p>
                )}
                {c.related_task_ids && c.related_task_ids.length > 0 && (
                  <p className="mt-1 text-xs text-muted">Связанные задачи: {c.related_task_ids.join(", ")}</p>
                )}
                {c.reminder_draft && (
                  <details className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs" open>
                    <summary className="cursor-pointer font-medium">Черновик напоминания (отправка требует вашего решения)</summary>
                    <p className="mt-1">Кому: {c.reminder_draft.to}</p>
                    <p className="whitespace-pre-wrap">{c.reminder_draft.text}</p>
                    <p className="text-muted">Основание: {c.reminder_draft.reason}</p>
                  </details>
                )}
                <details className="mt-1 text-xs text-muted">
                  <summary>История ({c.history.length})</summary>
                  <ul className="mt-1 space-y-0.5">
                    {c.history.slice().reverse().map((h, i) => (
                      <li key={h.at + h.action + i}>
                        {fmtMskShort(h.at)} — {h.action}
                        {h.was !== undefined ? ` (${h.was} → ${h.became})` : ""}
                        {h.note ? `: ${h.note}` : ""}
                        {h.reason ? `: ${h.reason}` : ""}
                      </li>
                    ))}
                  </ul>
                </details>

                {alive(c) && (
                  <div className="mt-2 flex flex-wrap gap-2 text-xs">
                    {c.status === "proposed" && (
                      <button disabled={busy === c.commitment_id + "confirm"}
                        onClick={() => void doAction(c, "confirm", {}, "Подтверждено — ждём")}
                        className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                        Подтвердить
                      </button>
                    )}
                    {resolveFor === c.commitment_id ? (
                      <span className="flex flex-wrap items-center gap-2">
                        <input value={resolveText} onChange={(e) => setResolveText(e.target.value)}
                          placeholder="Комментарий (необязательно)"
                          className="rounded-lg border border-edge bg-panel-2 px-2 py-1" />
                        <button disabled={busy === c.commitment_id + "resolve"}
                          onClick={() => void doAction(c, "resolve", { note: resolveText }, "Закрыто")}
                          className="rounded-lg border border-accent bg-accent/90 px-2.5 py-1 text-white hover:bg-accent disabled:opacity-50">
                          Закрыть
                        </button>
                        <button onClick={() => setResolveFor(null)}
                          className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2">Отмена</button>
                      </span>
                    ) : (
                      <button disabled={busy === c.commitment_id + "resolve"}
                        onClick={() => { setResolveFor(c.commitment_id); setResolveText(""); }}
                        className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                        Закрыть…
                      </button>
                    )}
                    <button disabled={busy === c.commitment_id + "snooze"}
                      onClick={() => void doAction(c, "snooze", { until_s: 86400 }, "Контроль отложен на сутки")}
                      className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2 disabled:opacity-50">
                      Отложить на сутки
                    </button>
                    <button disabled={busy === c.commitment_id + "propose-reminder"}
                      onClick={() => void doAction(c, "propose-reminder", {}, "Черновик напоминания готов")}
                      className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                      Подготовить напоминание
                    </button>
                    <button disabled={busy === c.commitment_id + "cancel"}
                      onClick={() => void doAction(c, "cancel", {}, "Отменено")}
                      className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2 disabled:opacity-50">
                      Отменить
                    </button>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
