/** Центр «Нужен ты» (промпт 09/30, T1505): единый список блокирующих
 *  решений владельца — уточнения задач, blocked, гейты качества, гранты.
 *  Одна карточка = одна понятная просьба с последствиями; ответ не требует
 *  знания ID задачи; оценка ранжирования раскрывается по желанию. */
import { useCallback, useEffect, useState } from "react";
import {
  AttentionItem,
  attentionAct,
  attentionSnooze,
  getAttention,
  getAttentionDigest,
  getAttentionCount,
} from "../api";

const ORIGIN_LABEL: Record<string, string> = {
  task_clarify: "Ждёт ответа",
  task_blocked: "Приостановлена",
  quality_gate: "Гейт качества",
  policy_grant: "Запрос разрешения",
};

const ORIGIN_CLASS: Record<string, string> = {
  task_clarify: "text-amber-500",
  task_blocked: "text-muted",
  quality_gate: "text-muted",
  policy_grant: "text-red-500",
};

type Filter = "pending" | "urgent" | "all";

export default function AttentionCenter({
  onClose,
  onOpenTask,
}: {
  onClose: () => void;
  onOpenTask: (id: string) => void;
}) {
  const [items, setItems] = useState<AttentionItem[] | null>(null);
  const [pending, setPending] = useState(0);
  const [filter, setFilter] = useState<Filter>("pending");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [answerFor, setAnswerFor] = useState("");
  const [answerText, setAnswerText] = useState("");
  const [digest, setDigest] = useState<{ text: string; count: number } | null>(null);

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [page, count] = await Promise.all([getAttention(filter), getAttentionCount()]);
      setItems(page.items);
      setPending(count.pending);
    } catch (e) {
      setError("Не удалось загрузить центр: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, [filter]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const act = async (item: AttentionItem, choice: string, note = "", ok: string) => {
    setBusy(item.attention_id);
    setNotice("");
    setError("");
    try {
      const r = await attentionAct(item.attention_id, choice, note, item.origin_revision);
      setNotice(r.repeated ? "Действие уже было применено ранее — повтор не нужен" : ok);
      setAnswerFor("");
      setAnswerText("");
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const snooze = async (item: AttentionItem, untilS: number) => {
    setBusy(item.attention_id);
    setError("");
    try {
      await attentionSnooze(item.attention_id, untilS);
      setNotice("Отложено");
      await reload();
    } catch (e) {
      setError("Не удалось отложить: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const showDigest = async () => {
    setBusy("digest");
    try {
      setDigest(await getAttentionDigest());
    } catch (e) {
      setError("Дайджест не удался: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Нужен ты</h2>
          <p className="text-xs text-muted">
            Все решения, без которых работа стоит: вопросы, приостановки, гейты, разрешения.
            {pending > 0 && ` Ждут решения: ${pending}.`}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void showDigest()} disabled={busy === "digest"}
            className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
            Подборка для Telegram
          </button>
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">Обновить</button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {loading && <p className="text-muted" role="status">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="alert">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="status">{notice}</p>}
        {digest && (
          <details className="mt-2 rounded-xl border border-edge bg-panel p-3" open>
            <summary className="cursor-pointer text-xs font-medium">Подборка для Telegram ({digest.count})</summary>
            <pre className="mt-2 whitespace-pre-wrap text-xs text-muted">{digest.text}</pre>
          </details>
        )}

        <section aria-label="Фильтр" className="mt-2 flex items-center gap-2 text-xs">
          <select aria-label="Показать" value={filter}
            onChange={(e) => setFilter(e.target.value as Filter)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="pending">Ждут решения</option>
            <option value="urgent">Только блокирующие</option>
            <option value="all">Все открытые</option>
          </select>
        </section>

        {!loading && items && items.length === 0 && (
          <p className="mt-4 text-muted">Пусто — все решения приняты, ничего не ждёт.</p>
        )}

        <ul className="mt-3 space-y-3">
          {items?.map((it) => (
            <li key={it.attention_id} className="rounded-xl border border-edge bg-panel p-4">
              <div className="flex flex-wrap items-baseline gap-2">
                <span className={`text-xs font-semibold ${ORIGIN_CLASS[it.origin_type] || ""}`}>
                  {ORIGIN_LABEL[it.origin_type] || it.origin_type}
                </span>
                <span className="font-medium">{it.title}</span>
                <span className="ml-auto text-xs text-muted" title={it.ranking.explanation}>
                  приоритет {it.ranking.score}
                </span>
              </div>
              <p className="mt-1.5 whitespace-pre-wrap">{it.reason}</p>
              <p className="mt-1 text-xs text-muted">Что делать: {it.recommended_action}.</p>
              <details className="mt-1 text-xs text-muted">
                <summary>Почему такой приоритет</summary>
                <p>{it.ranking.explanation}</p>
                <p>срочность {it.urgency}, блокировка {it.blocking}, риск {it.risk}, ожидание {it.ranking.waiting_hours} ч</p>
              </details>
              <div className="mt-2 flex flex-wrap gap-2 text-xs">
                {it.choices.map((c) =>
                  c.requires_text && answerFor !== it.attention_id + ":" + c.id ? (
                    <button key={c.id} disabled={busy === it.attention_id}
                      onClick={() => { setAnswerFor(it.attention_id + ":" + c.id); setAnswerText(""); }}
                      className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                      {c.title}…
                    </button>
                  ) : c.requires_text ? null : (
                    <button key={c.id} disabled={busy === it.attention_id}
                      onClick={() => void act(it, c.id, "", c.title + " — готово")}
                      className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                      {c.title}
                    </button>
                  ),
                )}
                {it.task_id && (
                  <button onClick={() => onOpenTask(it.task_id)}
                    className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2">
                    Открыть задачу
                  </button>
                )}
                <button disabled={busy === it.attention_id}
                  onClick={() => void snooze(it, 3600)}
                  className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2 disabled:opacity-50">
                  Отложить на час
                </button>
              </div>
              {it.choices.filter((c) => c.requires_text).map((c) =>
                answerFor === it.attention_id + ":" + c.id ? (
                  <div key={c.id} className="mt-2 space-y-2">
                    <textarea aria-label={c.title} value={answerText}
                      onChange={(e) => setAnswerText(e.target.value)}
                      placeholder={it.origin_type === "task_clarify" ? "Ответ владельца" : "Причина (обязательно)"}
                      className="min-h-16 w-full rounded-lg border border-edge bg-panel-2 p-2 text-sm" />
                    <div className="flex gap-2 text-xs">
                      <button disabled={busy === it.attention_id || !answerText.trim()}
                        onClick={() => void act(it, c.id, answerText, c.title + " — готово")}
                        className="rounded-lg border border-accent bg-accent/90 px-2.5 py-1 font-medium text-white hover:bg-accent disabled:opacity-50">
                        {c.title}
                      </button>
                      <button onClick={() => setAnswerFor("")}
                        className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2">Отмена</button>
                    </div>
                  </div>
                ) : null,
              )}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
