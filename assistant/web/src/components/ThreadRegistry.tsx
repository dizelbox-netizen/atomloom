import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { bridgeExec } from "../api";
import { parseTs } from "../utils";
import Markdown from "./Markdown";

/**
 * Реестр тредов дежурства OMS (скил «дежурство-oms-duty»).
 *
 * Рендерится вместо ```threads-блока в чате задачи. Каждый тред показан как
 * ПОДЗАДАЧА (в том же визуальном языке, что и карточки задач): статусная полоса
 * слева, чип статуса, ссылка на тред, последнее сообщение, своё решение и форма
 * ответа с кнопками «Ответить» / «Решено». Данные читаются живьём из
 * threads.json через мост /api/bridge/exec; встроенный JSON — fallback.
 */

// Два реестра на одном компоненте: дежурство OMS и личные сообщения (T035).
const SCRIPTS = {
  duty: { script: "state/skills/дежурство-oms-duty/scripts/duty.mjs", reg: "state/skills/дежурство-oms-duty/threads.json" },
  personal: { script: "state/skills/chatzone/scripts/personal.mjs", reg: "state/skills/chatzone/threads.json" },
};

type Message = {
  id: string;
  author: string;
  author_id: string;
  at: string;
  text: string;
  files?: { name: string; mime?: string }[];
};

export type DutyThread = {
  id: string;
  channel: string;
  link: string;
  title: string;
  author: string;
  created: string;
  last_at: string;
  last_author: string;
  reply_count: number;
  needs_reply?: boolean;
  status: "active" | "sent" | "answered" | "resolved" | string;
  draft?: string;
  solution?: string;
  /** Двухэтапное формирование ответа (T663): ревью вторым ИИ-агентом. */
  review_verdict?: "ok" | "fail" | null;
  review_feedback?: string;
  review_rounds?: number;
  reviewed_at?: string | null;
  review_requested_at?: string | null;
  sent_at?: string | null;
  resolved_at?: string | null;
  /** Уточнение владельца к подготовленному ответу (уточнение 33, T1188):
   *  агент переформулирует draft с его учётом; снимается после применения. */
  owner_refine?: string;
  owner_refine_at?: string | null;
  owner_refine_done_at?: string | null;
  messages: Message[];
};

type Registry = {
  updated_at?: string | null;
  threads: DutyThread[];
};

/** Chatzone-разметка → markdown: <url|label> и <url> → ссылки. */
function czToMarkdown(text: string): string {
  return (text || "")
    .replace(/<(https?:\/\/[^|>]+)\|([^>]+)>/g, "[$2]($1)")
    .replace(/<(https?:\/\/[^>]+)>/g, "[$1]($1)");
}


/** Визуальный язык карточек задач: chip + dot + акцентная полоса слева. */
const STATUS_STYLE: Record<
  string,
  { label: string; chip: string; dot: string; strip: string }
> = {
  active: {
    label: "🔴 нужен ответ",
    chip: "bg-rose-500/15 text-rose-300 border border-rose-500/30",
    dot: "bg-rose-400 animate-pulse",
    strip: "from-rose-400/80 to-rose-500/30",
  },
  preparing: {
    label: "🤖 ИИ готовит ответ",
    chip: "bg-sky-500/15 text-sky-300 border border-sky-500/30",
    dot: "bg-sky-400 animate-pulse",
    strip: "from-sky-400/80 to-sky-500/30",
  },
  drafted: {
    label: "✅ ответ подготовлен",
    chip: "bg-indigo-500/15 text-indigo-300 border border-indigo-500/30",
    dot: "bg-indigo-400",
    strip: "from-indigo-400/80 to-indigo-500/30",
  },
  ready_send: {
    label: "📨 готов к отправке · ревью ok",
    chip: "bg-emerald-500/15 text-emerald-300 border border-emerald-500/30",
    dot: "bg-emerald-400",
    strip: "from-emerald-400/80 to-emerald-500/30",
  },
  waiting_owner: {
    label: "⏳ черновик готов",
    chip: "bg-indigo-500/15 text-indigo-300 border border-indigo-500/30",
    dot: "bg-indigo-400 animate-pulse",
    strip: "from-indigo-400/80 to-indigo-500/30",
  },
  review: {
    label: "🔍 ИИ-ревью ответа",
    chip: "bg-violet-500/15 text-violet-300 border border-violet-500/30",
    dot: "bg-violet-400 animate-pulse",
    strip: "from-violet-400/80 to-violet-500/30",
  },
  answered: {
    label: "🟡 ждёт нового",
    chip: "bg-amber-500/10 text-amber-300 border border-amber-500/25",
    dot: "bg-amber-400",
    strip: "from-amber-400/80 to-amber-500/30",
  },
  sent: {
    label: "📤 ответ отправлен",
    chip: "bg-accent/15 text-accent-2 border border-accent/30",
    dot: "bg-accent-2",
    strip: "from-accent-2/80 to-accent/30",
  },
  resolved: {
    label: "✅ решён",
    chip: "bg-emerald-500/10 text-emerald-300 border border-emerald-500/25",
    dot: "bg-emerald-400",
    strip: "from-emerald-400/80 to-emerald-500/30",
  },
};


/* Уточнение владельца 19.11 (T1188): кнопки реестра показывали сырой JSON
 * duty.mjs (ok:true, thread:..., status:resolved) в баннере. Скрипт печатает
 * машинный JSON (его парсят агенты/вотч) — человекочитаемый текст собирает
 * UI: JSON с ok:true сворачивается в короткое сообщение по действию,
 * человекочитаемый вывод (draft/sync) проходит как есть. */
export function humanActionOk(label: string, out: string): string {
  if (!out) return "";
  let j: unknown;
  try {
    j = JSON.parse(out);
  } catch {
    return out;
  }
  if (typeof j !== "object" || j === null || (j as { ok?: unknown }).ok !== true) return out;
  if (label === "Решено") return "✅ Тред помечен решённым";
  if (label === "Вернуть") return "Тред возвращён в активные";
  if (label === "Отправка") {
    const parts = (j as { parts?: number }).parts || 1;
    return `📤 Ответ отправлен в тред${parts > 1 ? ` (частей: ${parts})` : ""}`;
  }
  return `${label}: готово`;
}

const FALLBACK_STYLE = {
  label: "•",
  chip: "bg-edge text-text border border-edge",
  dot: "bg-muted",
  strip: "from-slate-500/60 to-slate-500/20",
};

// Уточнение владельца 26.10 08:33: в «Активных» — ВСЕ треды, где требуется
// ответ дежурного (в т.ч. с подготовленным черновиком — legacy waiting_owner
// и preparing). Из активных тред убирает только нажатие «Решено».
/* Границы автовысоты textarea формы ответа (px): ниже — поля не сжимаем,
   выше — включается прокрутка (поручение владельца 05.11 T438). */
const TA_MIN_H = 96;
const TA_MAX_H = 420;
const REPLY_NEEDED = (t: DutyThread) =>
  ["active", "preparing", "review", "waiting_owner"].includes(t.status);

const FILTERS: { key: string; label: string; match: (t: DutyThread) => boolean }[] = [
  { key: "all", label: "Все", match: () => true },
  { key: "active", label: "🔴 Активные", match: REPLY_NEEDED },
  { key: "sent", label: "📤 Отправлено", match: (t) => t.status === "sent" },
  { key: "resolved", label: "✅ Решённые", match: (t) => t.status === "resolved" },
];

function fmt(iso?: string | null): string {
  if (!iso) return "—";
  // T347: серверное время — наивный UTC, парсим через parseTs (не new Date,
  // который примет строку за локальную зону и на МСК сдвинет на −3 ч).
  const d = parseTs(iso);
  if (!d) return String(iso);
  return d.toLocaleString("ru-RU", {
    timeZone: "Europe/Moscow",
    day: "2-digit",
    month: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function b64(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = "";
  bytes.forEach((b) => {
    bin += String.fromCharCode(b);
  });
  return btoa(bin);
}

function short(text: string, n = 320): string {
  // переносы строк СОХРАНЯЕМ (\s+ съедал их, и сообщения шли одной строкой) —
  // схлопываем только пробелы/табуляцию внутри строк
  const s = (text || "").replace(/[^\S\n]+/g, " ").trim();
  return s.length > n ? s.slice(0, n) + "…" : s;
}

/* Умное обновление реестра (уточнение владельца 19.11, T1188 — «обновлять
 * частями, без дёрганья»): карточка треда — memo-компонент. Она перерисовывается
 * только когда изменились ЕЁ данные или её флаги; неизменные треды переиспользуют
 * прежний объект по ссылке (mergeThreads) — ре-рендер всего списка при каждом
 * обновлении threads.json больше не происходит. */

/** Треды реестра → новый массив с переиспользованием НЕизменных тредов по
 *  ссылке. null — список не изменился (ре-рендер не нужен). */
function mergeThreads(prev: DutyThread[], next: DutyThread[]): DutyThread[] | null {
  if (JSON.stringify(prev) === JSON.stringify(next)) return null;
  const byId = new Map(prev.map((t) => [t.id, t]));
  return next.map((nt) => {
    const pt = byId.get(nt.id);
    return pt && JSON.stringify(pt) === JSON.stringify(nt) ? pt : nt;
  });
}

/** Поле формы ответа с автовысотой: высота пересчитывается синхронно до
 *  отрисовки (useLayoutEffect) и ТОЛЬКО при смене текста — ре-рендеры карточки
 *  по другим причинам не трогают макет, scroll anchoring не дёргает позицию. */
function AutoTextarea(props: {
  value: string;
  onChange: (v: string) => void;
  placeholder: string;
}): JSX.Element {
  const ref = useRef<HTMLTextAreaElement | null>(null);
  const measured = useRef<string | null>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || measured.current === props.value) return;
    measured.current = props.value;
    el.style.height = "auto";
    el.style.height = Math.min(TA_MAX_H, Math.max(TA_MIN_H, el.scrollHeight)) + "px";
  }, [props.value]);
  return (
    <textarea
      ref={ref}
      value={props.value}
      onChange={(e) => props.onChange(e.target.value)}
      placeholder={props.placeholder}
      style={{ maxHeight: TA_MAX_H }}
      className="w-full rounded-md border border-edge bg-surface px-2 py-1.5
        text-[0.8125rem] text-text outline-none focus:border-accent/50 resize-y overflow-y-auto"
    />
  );
}
/** Обработчики карточки: читаются из api.current в момент вызова — всегда
 *  свежие замыкания текущего рендера, мемо карточки не ломают. */
export type CardApi = {
  toggle: (t: DutyThread) => void;
  onEdit: (t: DutyThread, v: string) => void;
  onRefineEdit: (t: DutyThread, v: string) => void;
  resolve: (t: DutyThread) => void;
  reopen: (t: DutyThread) => void;
  copyDraft: (t: DutyThread) => void;
  send: (t: DutyThread) => void;
  sendAndResolve: (t: DutyThread) => void;
  prepare: (t: DutyThread) => void;
  refine: (t: DutyThread) => void;
  close: () => void;
};

type CardProps = {
  t: DutyThread;
  open: boolean;
  idx: number;
  busy: string;
  preparingThis: boolean;
  refiningThis: boolean;
  /** Редактируемый текст формы — только у открытой карточки. */
  text?: string;
  refineText?: string;
  api: { current: CardApi };
};

export const ThreadCard = memo(
  function ThreadCard({
    t,
    open,
    idx,
    busy,
    preparingThis,
    refiningThis,
    text,
    refineText,
    api,
  }: CardProps): JSX.Element {

    // Уточнение владельца 19.11 (T1188-39): «Ответ подготовлен» должно быть
    // видно в самой карточке, а не только в доске вотча и временной плашке
    // после кнопки. Черновик без ревью = «ответ подготовлен», с ревью ok =
    // «готов к отправке»; иначе — служебный статус треда как раньше.
    const effStatus =
      !t.draft
        ? t.status
        : t.review_verdict === "ok"
          ? "ready_send"
          : "drafted";
    const st =
      STATUS_STYLE[effStatus] ||
      STATUS_STYLE[t.status] ||
      { ...FALLBACK_STYLE, label: t.status };
    const msgs = t.messages || [];
    const lastOther = [...msgs].reverse().find((m) => m.author !== "@edudorov") || msgs[msgs.length - 1];
    // Действующий текст формы: редактируемый (если открыта) или черновик
    const effective = open ? (text ?? "") : (t.draft || "");
    return (
      // Подзадача-карточка: слева акцентная полоса статуса, как у задач.
      <div
        key={t.id}
        className="relative rounded-xl border border-edge bg-gradient-to-br from-surface/80 to-panel-2/30
          overflow-hidden pl-3"
      >
        <span
          className={`absolute left-0 top-0 bottom-0 w-1 bg-gradient-to-b ${st.strip}`}
          aria-hidden="true"
        />
        <div className="p-3">
          {/* Шапка подзадачи: чип статуса, мета, номер треда */}
          <div className="flex items-start gap-2 flex-wrap">
            <span className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-xs font-medium ${st.chip}`}>
              <span className={`h-1.5 w-1.5 rounded-full ${st.dot}`} />
              {st.label}
            </span>
            <span className="text-[0.75rem] text-muted">
              {t.author} · {msgs.length} сообщ. · последняя {fmt(t.last_at)} ({t.last_author})
            </span>
            <span className="ml-auto text-[0.75rem] text-muted tabular-nums" title="Порядковый номер треда в реестре">
              #{idx}
            </span>
          </div>

          {/* Название треда = тема подзадачи */}
          <a
            href={t.link}
            target="_blank"
            rel="noreferrer"
            className="mt-1.5 block text-[0.9375rem] leading-snug font-medium text-accent-2 hover:underline break-words"
            title="Открыть тред в чатзоне"
          >
            {t.title}
          </a>

          {/* Первичное сообщение — всегда видно (замечание владельца 21.10).
              Рендер markdown'ом: ссылки и переносы — как в истории треда. */}
          {msgs[0]?.text && (
            <div className="mt-1.5 text-[0.75rem] text-text/90 border-l-2 border-accent/40 pl-2 break-words">
              <b>Первичное</b> · {msgs[0].author}:
              <div className="mt-0.5 [&_p]:my-0.5 [&_pre]:my-1 [&_ul]:my-0.5">
                <Markdown text={czToMarkdown(short(msgs[0].text, 300))} />
              </div>
            </div>
          )}

          {lastOther && lastOther.text && msgs.length > 1 && (
            <div className="mt-1.5 text-[0.75rem] text-muted border-l-2 border-edge pl-2 break-words">
              {lastOther.author}:
              <div className="mt-0.5 [&_p]:my-0.5 [&_pre]:my-1 [&_ul]:my-0.5">
                <Markdown text={czToMarkdown(short(lastOther.text))} />
              </div>
            </div>
          )}

          {/* История треда: первичное сообщение + 5 последних — всегда раскрыта.
              Сообщения рендерятся markdown'ом (ссылки, переносы, код); картинки —
              плашкой с именем файла (chatzone не отдаёт прямых ссылок на файлы). */}
          {msgs.length > 0 && (
            <div className="mt-1.5 rounded-md border border-edge/60 bg-surface/50 px-2 py-1.5">
              <div className="text-[0.75rem] text-muted mb-1">🧵 История: первичное + {Math.min(5, Math.max(0, msgs.length - 1))} последних</div>
              <div className="space-y-2">
                {[...msgs.slice(0, 1), ...msgs.slice(-5)]
                  .filter((m, i, a) => a.findIndex((x) => x.id === m.id) === i)
                  .map((m) => (
                    <div key={m.id} className="text-[0.75rem] text-muted border-l-2 border-edge pl-2 break-words">
                      <div>
                        <b className="text-text/80">{m.author}</b>{" "}
                        <span className="text-[0.6875rem] tabular-nums">{fmt(m.at)}</span>
                      </div>
                      <div className="mt-0.5 [&_p]:my-0.5 [&_pre]:my-1 [&_ul]:my-0.5">
                        <Markdown text={czToMarkdown(short(m.text, 1500))} />
                      </div>
                      {m.files && m.files.length > 0 && (
                        <div className="mt-1 flex flex-wrap gap-1.5">
                          {m.files.map((f, i) => (
                            <a key={i} href={t.link} target="_blank" rel="noreferrer"
                              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-edge bg-surface text-[0.75rem] text-muted hover:text-text hover:border-accent/60"
                              title={(f.mime || "") + " — открыть в чатзоне"}>
                              {(f.mime || "").startsWith("image/") ? "🖼" : "📎"} {f.name} ↗
                            </a>
                          ))}
                        </div>
                      )}
                    </div>
                  ))}
              </div>
            </div>
          )}

          {t.solution && (
            <div className="mt-2 rounded-lg border border-emerald-500/20 bg-emerald-500/5 px-2.5 py-1.5 text-[0.75rem] text-text break-words">
              💡 <b>Решение:</b> {t.solution}
            </div>
          )}

          {/* Двухэтапное формирование ответа (T663): этап ревью вторым
              ИИ-агентом — виден в карточке всегда, пока цикл не завершён.
              Статус review — ревью идёт; review_feedback — замечания
              прошлого раунда, ответ дорабатывается. */}
          {(t.status === "review" || Boolean(t.review_feedback)) && (
            <div className="mt-2 rounded-lg border border-violet-500/20 bg-violet-500/5 px-2.5 py-1.5 text-[0.75rem] text-text break-words">
              {t.review_feedback ? (
                <>
                  🔎 <b>Замечания ревью</b>
                  {t.review_rounds ? ` (раунд ${t.review_rounds})` : ""}:{" "}
                  <span className="text-text/85">{short(t.review_feedback || "", 400)}</span>{" "}
                  — ответ дорабатывается с их учётом.
                </>
              ) : (
                <>
                  🔍 <b>Ревью:</b> второй ИИ-агент критически проверяет ответ
                  {t.review_rounds ? ` (раунд ${t.review_rounds + 1})` : ""} — после
                  подтверждения ответ готов к отправке.
                </>
              )}
            </div>
          )}

          {/* Кнопки подзадачи */}
          <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
            <button
              onClick={() => api.current.toggle(t)}
              disabled={Boolean(busy) || t.status === "resolved"}
              className="px-2.5 py-1 rounded-md bg-accent/15 text-accent-2 text-xs
                hover:bg-accent/25 disabled:opacity-40"
            >
              {open
                ? "✕ Свернуть"
                : t.status === "waiting_owner"
                  ? "✍ Отредактировать ответ"
                  : t.draft
                    ? "✍ Редактировать ответ"
                    : "✍ Ответить"}
            </button>
            {t.status === "resolved" ? (
              <button
                onClick={() => api.current.reopen(t)}
                disabled={Boolean(busy)}
                className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted
                  hover:text-text disabled:opacity-40"
              >
                ↩ Вернуть в активные
              </button>
            ) : (
              <button
                onClick={() => api.current.resolve(t)}
                disabled={Boolean(busy)}
                className="px-2.5 py-1 rounded-md bg-emerald-500/15 text-emerald-300 text-xs
                  hover:bg-emerald-500/25 disabled:opacity-40"
              >
                ✅ Решено
              </button>
            )}
            {t.draft && (
              <button
                onClick={() => api.current.copyDraft(t)}
                disabled={Boolean(busy)}
                className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted
                  hover:text-text disabled:opacity-40"
              >
                📋 Копировать
              </button>
            )}
            <a
              href={t.link}
              target="_blank"
              rel="noreferrer"
              className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted hover:text-text"
            >
              🔗 Открыть тред
            </a>
            {t.sent_at && <span className="text-[0.75rem] text-muted">отправлено {fmt(t.sent_at)}</span>}
          </div>

          {/* Форма ответа: видимая всегда, когда есть подготовленный ответ
              (замечание владельца: не скрываемый блок), и по кнопке «Ответить».
              Отдельный блок «Превью ответа» убран (уточнение владельца 19.11,
              T1188: дубль — предпросмотр есть внутри формы и показывает
              тот же текст черновика). */}
          {(open || Boolean(t.draft)) && (
            <div className="mt-2.5 rounded-lg border border-edge bg-panel-2/70 p-2 space-y-2">
              <div className="flex flex-wrap items-center gap-2 text-[0.75rem] text-muted">
                <span>Форма ответа в тред · markdown · уйдёт от имени дежурного (edudorov)</span>
                {preparingThis && (
                  <span className="text-accent-2 animate-pulse">🤖 ИИ-агент готовит ответ…</span>
                )}
              </div>
              {/* Автовысота (поручение владельца 05.11 T438): растёт под текст
                  до потолка; пересчёт — в useLayoutEffect AutoTextarea и только
                  при смене текста (T1188: без «auto → измерить» на каждом
                  рендере список не дёргается при прокрутке). */}
              <AutoTextarea
                    value={effective}
                    onChange={(v) => api.current.onEdit(t, v)}
                    placeholder="Текст ответа в тред (markdown). Проверьте и нажмите «Отправить в тред»."
                  />
              {/* Превью по ДЕЙСТВУЮЩЕМУ тексту формы (уточнение владельца
                  05.11 T438: черновик без правки тоже должен иметь предпросмотр) */}
              {effective.trim() && (
                <details className="rounded-md border border-edge/60 bg-surface/60 px-2 py-1">
                  <summary className="text-[0.75rem] text-muted cursor-pointer select-none">Предпросмотр</summary>
                  <div className="mt-1">
                    <Markdown text={czToMarkdown(effective)} />
                  </div>
                </details>
              )}
              <div className="flex flex-wrap items-center gap-2">
                <button
                  onClick={() => api.current.send(t)}
                  disabled={Boolean(busy) || !effective.trim()}
                  className="px-3 py-1 rounded-md bg-accent text-white text-xs font-medium
                    hover:bg-accent-2 disabled:opacity-40"
                >
                  {busy === "Отправка" ? "…" : "📨 Отправить в тред"}
                </button>
                <button
                  onClick={() => api.current.sendAndResolve(t)}
                  disabled={Boolean(busy) || !effective.trim()}
                  className="px-2.5 py-1 rounded-md bg-emerald-500/15 text-emerald-300 text-xs
                    hover:bg-emerald-500/25 disabled:opacity-40"
                  title="Отправить ответ и сразу пометить тред решённым"
                >
                  📨+✅ Отправить и решить
                </button>
                <button
                  onClick={() => api.current.prepare(t)}
                  disabled={Boolean(busy) || preparingThis}
                  className="px-2.5 py-1 rounded-md border border-edge text-xs text-accent-2
                    hover:border-accent/40 disabled:opacity-40"
                  title="ИИ-агент заново подготовит ответ по истории треда"
                >
                  {preparingThis ? "🤖 Готовит…" : "🤖 Подготовить ответ"}
                </button>
                <button
                  onClick={() => api.current.close()}
                  disabled={Boolean(busy)}
                  className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted hover:text-text disabled:opacity-40"
                >
                  Отмена
                </button>
              </div>
              {/* Уточнение к подготовленному ответу (уточнение 33, T1188):
                  владелец пишет, что переформулировать, — агент подхватывает
                  owner_refine и присылает новую версию в эту же карточку. */}
              <div className="rounded-md border border-edge/60 bg-surface/60 px-2 py-1.5 space-y-1.5">
                <div className="text-[0.75rem] text-muted">
                  📝 Уточнение к ответу — что изменить в подготовленном тексте (агент переформулирует с учётом уточнения)
                </div>
                {t.owner_refine && (
                  <div className="text-[0.75rem] text-accent-2">
                    Уточнение у агента: «{short(t.owner_refine, 160)}» — готовится новая версия ответа.
                  </div>
                )}
                <textarea
                  value={open ? (refineText ?? "") : ""}
                  onChange={(e) => api.current.onRefineEdit(t, e.target.value)}
                  placeholder="Например: «добавь, что окно дежурства до 20:00 МСК» или «короче, без нумерованных пунктов»"
                  rows={2}
                  className="w-full rounded-md border border-edge bg-surface px-2 py-1.5
                    text-[0.8125rem] text-text outline-none focus:border-accent/50 resize-y"
                />
                <div>
                  <button
                    onClick={() => api.current.refine(t)}
                    disabled={Boolean(busy) || refiningThis || !(open ? (refineText ?? "").trim() : "")}
                    className="px-2.5 py-1 rounded-md border border-edge text-xs text-accent-2
                      hover:border-accent/40 disabled:opacity-40"
                    title="ИИ-агент переформулирует подготовленный ответ с учётом уточнения"
                  >
                    {refiningThis ? "🤖 Переформулирует…" : "🤖 Переформулировать с уточнением"}
                  </button>
                </div>
              </div>
            </div>
          )}
        </div>
      </div>
    );

  },
  // Перерисовать карточку только при изменении её собственных данных/флагов.
  (a, b) =>
    a.t === b.t &&
    a.open === b.open &&
    a.idx === b.idx &&
    a.busy === b.busy &&
    a.preparingThis === b.preparingThis &&
    a.refiningThis === b.refiningThis &&
    a.text === b.text &&
    a.refineText === b.refineText,
);

// Дёрганье при обновлении (уточнение владельца 19.11, T1188) устранено на
// двух уровнях: сам реестр — memo по json (перерендер родителя на каждом
// WS-событии не трогает его), а внутри — ThreadCard memo + переиспользование
// неизменных тредов по ссылке (см. mergeThreads выше).
const ThreadRegistry = memo(function ThreadRegistry({ json }: { json?: string }): JSX.Element {
  const source: "duty" | "personal" = useMemo(() => {
    try {
      return JSON.parse(json || "{}").registry === "personal" ? "personal" : "duty";
    } catch {
      return "duty";
    }
  }, [json]);
  const SCRIPT = SCRIPTS[source].script;
  const REG = SCRIPTS[source].reg;
  const fallback = useMemo<Registry>(() => {
    try {
      const r = JSON.parse(json || "{}");
      return { updated_at: r.updated_at ?? null, threads: Array.isArray(r.threads) ? r.threads : [] };
    } catch {
      return { threads: [] };
    }
  }, [json]);
  const [reg, setReg] = useState<Registry>(fallback);
  // Время обновления реестра — отдельно от списка: перезапись updated_at
  // в threads.json (каждый шаг duty.mjs) не перерисовывает карточки (T1188).
  const [updatedAt, setUpdatedAt] = useState<string | null>(fallback.updated_at ?? null);
  const [busy, setBusy] = useState<string>("");
  const [error, setError] = useState<string>("");
  const [notice, setNotice] = useState<string>("");
  const [openId, setOpenId] = useState<string>("");
  const [text, setText] = useState<string>("");
  // По умолчанию — «🔴 Активные» (поручение владельца 22.10): нерешённые треды
  // сразу в лицо, «Все» и прочее — по клику.
  const [filter, setFilter] = useState<string>("active");

  const reload = useCallback(async (silent = false) => {
    if (!silent) setError("");
    try {
      const res = await bridgeExec(`cat '${REG}'`, 30);
      if (res.exit_code !== 0) throw new Error(res.stderr || res.error || "cat: ошибка");
      const parsed = JSON.parse(res.stdout || "{}");
      const nextThreads: DutyThread[] = parsed.threads || [];
      const nextUpdated = parsed.updated_at ?? null;
      // Без дёрганья (уточнение владельца 19.11, T1188): перезапись updated_at
      // не перерисовывает список; треды сравниваем отдельно, неизменные
      // переиспользуем по ссылке — memo карточек бейлаутит их без рендера.
      setUpdatedAt((u) => (u === nextUpdated ? u : nextUpdated));
      setReg((prev) => {
        const merged = mergeThreads(prev.threads, nextThreads);
        return merged ? { updated_at: nextUpdated, threads: merged } : prev;
      });
    } catch (e) {
      if (!silent)
        setError(`Не удалось прочитать реестр: ${String((e as Error).message || e)}`);
    }
  }, []);

  useEffect(() => {
    reload();
  }, [reload]);

  // Живое обновление реестра (баг 29.10: при работе скила «дежурство OMS»
  // открытая задача показывала устаревший реестр до перезагрузки страницы).
  // 1) агент репаблишит заметку-реестр (registry_tag) → у заметки новый json →
  //    берём встроенный снимок сразу и тихо перечитываем threads.json. Без
  //    этого смонтированный экземпляр молчал: когда заметка-реестр остаётся
  //    последней в «Уточнениях», её индекс (и key в ленте чата) не меняется —
  //    компонент НЕ перемонтируется, а useState не следует за props.
  // 2) threads.json меняется и БЕЗ репаблиша заметки (sync/черновики/статусы
  //    от агента) → мягкий опрос раз в 20 с, пока вкладка видима, плюс
  //    перечитывание при возврате на вкладку; фоновые сбои ошибку не показывают.
  const jsonRef = useRef(json);
  useEffect(() => {
    if (jsonRef.current === json) return;
    jsonRef.current = json;
    // Регрессия T317: при лежащем мосте встроенный снимок — единственный
    // свежий источник, подменяем. Без дёрганья (уточнение владельца 19.11,
    // T1188): подмена только если снимок отличается от показанного (при
    // успешном reload файл уже совпадает с заметкой — перерисовки нет).
    setUpdatedAt(fallback.updated_at ?? null);
    setReg((prev) => {
      const merged = mergeThreads(prev.threads, fallback.threads);
      return merged ? { updated_at: fallback.updated_at ?? null, threads: merged } : prev;
    });
    void reload(true);
  }, [json, fallback, reload]);

  useEffect(() => {
    const iv = setInterval(() => {
      if (document.visibilityState !== "hidden") void reload(true);
    }, 20000);
    const onVis = () => {
      if (document.visibilityState === "visible") void reload(true);
    };
    document.addEventListener("visibilitychange", onVis);
    return () => {
      clearInterval(iv);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [reload]);

  const run = useCallback(
    async (label: string, cmd: string) => {
      setBusy(label);
      setError("");
      setNotice("");
      try {
        const res = await bridgeExec(cmd, 120);
        if (res.exit_code !== 0) {
          throw new Error((res.stderr || res.stdout || res.error || "команда завершилась с ошибкой").slice(0, 500));
        }
        const out = (res.stdout || "").trim();
        setNotice(humanActionOk(label, out) || `${label}: готово`);
        await reload();
        return true;
      } catch (e) {
        setError(`${label}: ${String((e as Error).message || e)}`);
        return false;
      } finally {
        setBusy("");
      }
    },
    [reload],
  );

  const resolve = (t: DutyThread) => run("Решено", `node '${SCRIPT}' resolve '${t.id}'`);
  const reopen = (t: DutyThread) => run("Вернуть", `node '${SCRIPT}' reopen '${t.id}'`);
  const sync = () => run("Синхронизация", `node '${SCRIPT}' sync`);

  // Запрос ответа ИИ-агентом (замечание владельца 21.10 17:18): тред → preparing,
  // экземпляр скила → в очередь (open) — агент подхватывает задачу и ищет
  // решения по всем запрошенным тредам. Модели движка из UI не вызываются:
  // UI только ставит флаг и опрашивает реестр до появления черновика.
  const [preparing, setPreparing] = useState("");

  const prepare = useCallback(
    async (t: DutyThread): Promise<boolean> => {
      setPreparing(t.id);
      setError("");
      setNotice("");
      try {
        const res = await bridgeExec(`node '${SCRIPT}' request '${t.id}'`, 60);
        if (res.exit_code !== 0) {
          throw new Error((res.stderr || res.stdout || res.error || "запрос не удался").slice(0, 500));
        }
        await reload();
        setNotice("Запрос принят: ИИ-агент готовит ответ по всем запрошенным тредам (обычно до пары минут).");
        // опрашиваем реестр, пока тред в preparing (черновик появится от агента/вотча)
        for (let i = 0; i < 40; i++) {
          await new Promise((r) => setTimeout(r, 15000));
          await reload();
          const r2 = await bridgeExec(`cat '${REG}'`, 30);
          const parsed = JSON.parse(r2.stdout || "{}");
          const fresh = (parsed.threads || []).find((x: DutyThread) => x.id === t.id);
          if (fresh && fresh.status !== "preparing") {
            if (fresh.draft) setText(fresh.draft);
            setNotice(
              fresh.status === "review"
                ? `Ответ подготовлен (${(fresh?.draft || "").length} симв.) и передан на ревью второму ИИ-агенту.`
                : `Ответ подготовлен (${(fresh?.draft || "").length} симв.) — проверьте и отправьте.`,
            );
            return true;
          }
        }
        return true;
      } catch (e) {
        setError(`Запрос ответа: ${String((e as Error).message || e)}`);
        return false;
      } finally {
        setPreparing("");
      }
    },
    [reload],
  );

  // Уточнение владельца к подготовленному ответу (уточнение 33, T1188
  // 19.11): текст → duty.mjs refine (owner_refine + preparing + экземпляр
  // скила в очередь) — агент переформулировал черновик, готовый вариант
  // появится в карточке (опрос, как у «Подготовить ответ»).
  const [refineText, setRefineText] = useState("");
  const [refining, setRefining] = useState("");
  const refine = useCallback(
    async (t: DutyThread): Promise<boolean> => {
      const body = refineText.trim();
      if (!body) return false;
      setRefining(t.id);
      setError("");
      setNotice("");
      try {
        const piped = `printf '%s' '${b64(body)}' | base64 -D | node '${SCRIPT}'`;
        const res = await bridgeExec(`${piped} refine '${t.id}'`, 60);
        if (res.exit_code !== 0) {
          throw new Error((res.stderr || res.stdout || res.error || "уточнение не передано").slice(0, 500));
        }
        setRefineText("");
        await reload();
        setNotice("Уточнение передано: ИИ-агент переформулирует ответ (обычно до пары минут), готовый вариант появится в карточке.");
        for (let i = 0; i < 40; i++) {
          await new Promise((r) => setTimeout(r, 15000));
          await reload();
          const r2 = await bridgeExec(`cat '${REG}'`, 30);
          const parsed = JSON.parse(r2.stdout || "{}");
          const fresh = (parsed.threads || []).find((x: DutyThread) => x.id === t.id);
          if (fresh && !fresh.owner_refine && fresh.status !== "preparing") {
            if (fresh.draft) setText(fresh.draft);
            setNotice("Ответ переформулирован с учётом уточнения — проверьте и отправьте.");
            return true;
          }
        }
        return true;
      } catch (e) {
        setError(`Уточнение: ${String((e as Error).message || e)}`);
        return false;
      } finally {
        setRefining("");
      }
    },
    [refineText, reload],
  );

  const startReply = (t: DutyThread) => {
    setOpenId(t.id);
    setText(t.draft || "");
    setRefineText("");
    setNotice("");
    setError("");
    // Любая попытка ответить — запрос решения ИИ-агентом по треду (замечание
    // владельца 21.10 18:34): тред → preparing, экземпляр скила → в очередь.
    // Существующий черновик не стирается — агент обновит его по итогам поиска.
    if (t.status !== "resolved" && t.status !== "preparing" && !preparing) {
      void prepare(t);
    }
  };

  const send = async (t: DutyThread) => {
    const body = (openId === t.id ? text : (t.draft || "")).trim();
    if (!body) {
      setError("Пустой ответ — отправлять нечего.");
      return;
    }
    // Сначала фиксируем черновик в реестре (замечание владельца 05.11 T438:
    // при неудачной отправке черновик треда @antilchenko потерялся) — даже
    // если отправка упадёт (сеть/шлюз), текст останется в карточке треда.
    const piped = `printf '%s' '${b64(body)}' | base64 -D | node '${SCRIPT}'`;
    const saved = await run("Черновик", `${piped} draft '${t.id}'`);
    if (!saved) return false;
    const ok = await run("Отправка", `${piped} send '${t.id}'`);
    if (ok) setOpenId("");
    return ok;
  };

  const sendAndResolve = async (t: DutyThread) => {
    const ok = await send(t);
    if (ok) await run("Решено", `node '${SCRIPT}' resolve '${t.id}'`);
  };

  const copyDraft = async (t: DutyThread) => {
    try {
      await navigator.clipboard.writeText(t.draft || "");
      setNotice(`Ответ треда «${short(t.title, 40)}» скопирован.`);
    } catch {
      setError("Не удалось скопировать в буфер обмена.");
    }
  };

  // Обработчики карточек: api.current перезаписывается каждым рендером
  // (свежие замыкания), сама ссылка стабильна — memo ThreadCard не ломается.
  const api = useRef<CardApi>({} as CardApi);
  api.current = {
    toggle: (t) => (openId === t.id ? setOpenId("") : startReply(t)),
    onEdit: (t, v) => {
      if (openId !== t.id) {
        setOpenId(t.id);
        setText(v);
      } else {
        setText(v);
      }
    },
    onRefineEdit: (t, v) => {
      if (openId !== t.id) {
        setOpenId(t.id);
        setRefineText(v);
      } else {
        setRefineText(v);
      }
    },
    resolve: (t) => void resolve(t),
    reopen: (t) => void reopen(t),
    copyDraft: (t) => void copyDraft(t),
    send: (t) => void send(t),
    sendAndResolve: (t) => void sendAndResolve(t),
    prepare: (t) => void prepare(t),
    refine: (t) => void refine(t),
    close: () => setOpenId(""),
  };

  // Прямой хронологический порядок по последнему обновлению (владелец 22.10):
  // старые сверху, тред с новым сообщением — внизу списка.
  const threads = useMemo(
    () =>
      [...reg.threads].sort((a, b) =>
        String(a.last_at || "").localeCompare(String(b.last_at || "")),
      ),
    [reg.threads],
  );

  const counts = useMemo(() => {
    // Активные = требуется ответ дежурного, до отправки или «Решено»
    // (уточнение владельца 26.10 08:33). Отправленные = sent/answered.
    const c: Record<string, number> = { active: 0, sent: 0, resolved: 0 };
    for (const t of threads) {
      if (REPLY_NEEDED(t)) c.active += 1;
      else if (t.status === "resolved") c.resolved += 1;
      else c.sent += 1;
    }
    return c;
  }, [threads]);

  const shown = useMemo(() => {
    const f = FILTERS.find((x) => x.key === filter) || FILTERS[0];
    return threads.filter(f.match);
  }, [threads, filter]);

  return (
    <div className="rounded-xl border border-edge bg-panel-2/40 overflow-hidden">
      {/* Шапка реестра */}
      <div className="flex flex-wrap items-center gap-2 px-3 py-2 border-b border-edge bg-panel-2/70">
        <span className="text-sm font-semibold text-text">
          {source === "personal" ? "💬 Личные сообщения · реестр тредов" : "🧵 Дежурство OMS · реестр тредов"}
        </span>
        <span className="text-[0.75rem] text-muted">
          обновлён {fmt(updatedAt)} · активных <b className="text-rose-300">{counts.active}</b> ·
          отправлено {counts.sent} · решено {counts.resolved}
        </span>
        <button
          onClick={sync}
          disabled={Boolean(busy)}
          className="ml-auto px-2.5 py-1 rounded-md border border-edge text-xs text-muted
            hover:text-text hover:border-accent-2/40 disabled:opacity-40"
          title="Перечитать чатзон и обновить реестр"
        >
          {busy === "Синхронизация" ? "…" : "🔄 Синхронизировать"}
        </button>
      </div>

      {/* Фильтры по статусу */}
      <div className="flex flex-wrap items-center gap-1.5 px-3 py-2 border-b border-edge/60">
        {FILTERS.map((f) => {
          const n = threads.filter(f.match).length;
          const on = filter === f.key;
          return (
            <button
              key={f.key}
              onClick={() => setFilter(f.key)}
              className={`px-2 py-0.5 rounded-md text-[0.75rem] border transition-colors ${
                on
                  ? "bg-accent/20 text-accent-2 border-accent/40"
                  : "bg-surface text-muted border-edge hover:text-text"
              }`}
            >
              {f.label} <span className="tabular-nums opacity-70">{n}</span>
            </button>
          );
        })}
      </div>

      {(notice || error) && (
        <div className="px-3 py-1.5 border-b border-edge/60">
          {notice && <div className="text-[0.75rem] text-ok break-words">{notice}</div>}
          {error && <div className="text-[0.75rem] text-bad break-words">{error}</div>}
        </div>
      )}

      <div className="p-3 space-y-2.5">
        {shown.length === 0 && (
          <div className="text-sm text-muted">
            {threads.length === 0
              ? "Тредов нет — нажмите «Синхронизировать»."
              : "В этой группе тредов нет."}
          </div>
        )}

        {shown.map((t) => (
          <ThreadCard
            key={t.id}
            t={t}
            open={openId === t.id}
            idx={threads.indexOf(t) + 1}
            busy={busy}
            preparingThis={preparing === t.id}
            refiningThis={refining === t.id}
            text={openId === t.id ? text : undefined}
            refineText={openId === t.id ? refineText : undefined}
            api={api}
          />
        ))}
      </div>
    </div>
  );
  },
  (a, b) => a.json === b.json,
);

export default ThreadRegistry;
