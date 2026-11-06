import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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
  sent_at?: string | null;
  resolved_at?: string | null;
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
  waiting_owner: {
    label: "⏳ черновик готов",
    chip: "bg-indigo-500/15 text-indigo-300 border border-indigo-500/30",
    dot: "bg-indigo-400 animate-pulse",
    strip: "from-indigo-400/80 to-indigo-500/30",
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
  ["active", "preparing", "waiting_owner"].includes(t.status);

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

export default function ThreadRegistry({ json }: { json?: string }): JSX.Element {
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
      setReg({ updated_at: parsed.updated_at ?? null, threads: parsed.threads || [] });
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
    setReg(fallback);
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
        setNotice(out || `${label}: готово`);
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
            setNotice(`Ответ подготовлен (${(fresh?.draft || "").length} симв.) — проверьте и отправьте.`);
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

  const startReply = (t: DutyThread) => {
    setOpenId(t.id);
    setText(t.draft || "");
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
        <span className="text-[11px] text-muted">
          обновлён {fmt(reg.updated_at)} · активных <b className="text-rose-300">{counts.active}</b> ·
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
              className={`px-2 py-0.5 rounded-md text-[11px] border transition-colors ${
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
          {notice && <div className="text-[12px] text-ok break-words">{notice}</div>}
          {error && <div className="text-[12px] text-bad break-words">{error}</div>}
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

        {shown.map((t) => {
          const st = STATUS_STYLE[t.status] || { ...FALLBACK_STYLE, label: t.status };
          const idx = threads.indexOf(t) + 1;
          const msgs = t.messages || [];
          const lastOther = [...msgs].reverse().find((m) => m.author !== "@edudorov") || msgs[msgs.length - 1];
          const isOpen = openId === t.id;
          // Действующий текст формы: редактируемый (если открыта) или черновик
          const effective = openId === t.id ? text : (t.draft || "");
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
                  <span className="text-[11px] text-muted">
                    {t.author} · {msgs.length} сообщ. · последняя {fmt(t.last_at)} ({t.last_author})
                  </span>
                  <span className="ml-auto text-[11px] text-muted tabular-nums" title="Порядковый номер треда в реестре">
                    #{idx}
                  </span>
                </div>

                {/* Название треда = тема подзадачи */}
                <a
                  href={t.link}
                  target="_blank"
                  rel="noreferrer"
                  className="mt-1.5 block text-[15px] leading-snug font-medium text-accent-2 hover:underline break-words"
                  title="Открыть тред в чатзоне"
                >
                  {t.title}
                </a>

                {/* Первичное сообщение — всегда видно (замечание владельца 21.10).
                    Рендер markdown'ом: ссылки и переносы — как в истории треда. */}
                {msgs[0]?.text && (
                  <div className="mt-1.5 text-[12px] text-text/90 border-l-2 border-accent/40 pl-2 break-words">
                    <b>Первичное</b> · {msgs[0].author}:
                    <div className="mt-0.5 [&_p]:my-0.5 [&_pre]:my-1 [&_ul]:my-0.5">
                      <Markdown text={czToMarkdown(short(msgs[0].text, 300))} />
                    </div>
                  </div>
                )}

                {lastOther && lastOther.text && msgs.length > 1 && (
                  <div className="mt-1.5 text-[12px] text-muted border-l-2 border-edge pl-2 break-words">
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
                    <div className="text-[11px] text-muted mb-1">🧵 История: первичное + {Math.min(5, Math.max(0, msgs.length - 1))} последних</div>
                    <div className="space-y-2">
                      {[...msgs.slice(0, 1), ...msgs.slice(-5)]
                        .filter((m, i, a) => a.findIndex((x) => x.id === m.id) === i)
                        .map((m) => (
                          <div key={m.id} className="text-[12px] text-muted border-l-2 border-edge pl-2 break-words">
                            <div>
                              <b className="text-text/80">{m.author}</b>{" "}
                              <span className="text-[10px] tabular-nums">{fmt(m.at)}</span>
                            </div>
                            <div className="mt-0.5 [&_p]:my-0.5 [&_pre]:my-1 [&_ul]:my-0.5">
                              <Markdown text={czToMarkdown(short(m.text, 1500))} />
                            </div>
                            {m.files && m.files.length > 0 && (
                              <div className="mt-1 flex flex-wrap gap-1.5">
                                {m.files.map((f, i) => (
                                  <a key={i} href={t.link} target="_blank" rel="noreferrer"
                                    className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-edge bg-surface text-[11px] text-muted hover:text-text hover:border-accent/60"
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
                  <div className="mt-2 rounded-lg border border-emerald-500/20 bg-emerald-500/5 px-2.5 py-1.5 text-[12px] text-text break-words">
                    💡 <b>Решение:</b> {t.solution}
                  </div>
                )}

                {/* Кнопки подзадачи */}
                <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                  <button
                    onClick={() => (isOpen ? setOpenId("") : startReply(t))}
                    disabled={Boolean(busy) || t.status === "resolved"}
                    className="px-2.5 py-1 rounded-md bg-accent/15 text-accent-2 text-xs
                      hover:bg-accent/25 disabled:opacity-40"
                  >
                    {isOpen
                      ? "✕ Свернуть"
                      : t.status === "waiting_owner"
                        ? "✍ Отредактировать ответ"
                        : t.draft
                          ? "✍ Редактировать ответ"
                          : "✍ Ответить"}
                  </button>
                  {t.status === "resolved" ? (
                    <button
                      onClick={() => reopen(t)}
                      disabled={Boolean(busy)}
                      className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted
                        hover:text-text disabled:opacity-40"
                    >
                      ↩ Вернуть в активные
                    </button>
                  ) : (
                    <button
                      onClick={() => resolve(t)}
                      disabled={Boolean(busy)}
                      className="px-2.5 py-1 rounded-md bg-emerald-500/15 text-emerald-300 text-xs
                        hover:bg-emerald-500/25 disabled:opacity-40"
                    >
                      ✅ Решено
                    </button>
                  )}
                  {t.draft && (
                    <button
                      onClick={() => copyDraft(t)}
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
                  {t.sent_at && <span className="text-[11px] text-muted">отправлено {fmt(t.sent_at)}</span>}
                </div>

                {/* Постоянное превью готового ответа (уточнение владельца 05.11 T438:
                    «пропала возможность смотреть превью») — сворачиваемый блок с
                    markdown-рендером черновика прямо в карточке, без открытия формы. */}
                {Boolean(t.draft) && !isOpen && (
                  <details className="mt-2 rounded-md border border-edge/60 bg-surface/60 px-2 py-1">
                    <summary className="text-[11px] text-muted cursor-pointer select-none">
                      👁 Превью ответа — как увидит тред
                    </summary>
                    <div className="mt-1 text-[13px] [&_p]:my-1 [&_pre]:my-1.5 [&_ul]:my-1 [&_h1]:text-[15px] [&_h2]:text-[14px] [&_h3]:text-[13px]">
                      <Markdown text={czToMarkdown(t.draft || "")} />
                    </div>
                  </details>
                )}

                {/* Форма ответа: видимая всегда, когда есть подготовленный ответ
                    (замечание владельца: не скрываемый блок), и по кнопке «Ответить» */}
                {(isOpen || Boolean(t.draft)) && (
                  <div className="mt-2.5 rounded-lg border border-edge bg-panel-2/70 p-2 space-y-2">
                    <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted">
                      <span>Форма ответа в тред · markdown · уйдёт от имени дежурного (edudorov)</span>
                      {preparing === t.id && (
                        <span className="text-accent-2 animate-pulse">🤖 ИИ-агент готовит ответ…</span>
                      )}
                    </div>
                    <textarea
                      value={effective}
                      onChange={(e) => { if (openId !== t.id) { setOpenId(t.id); setText(e.target.value); } else { setText(e.target.value); } }}
                      /* Автовысота (поручение владельца 05.11 T438): растёт под текст
                         до потолка, уменьшается при коротком тексте. Inline ref
                         пересчитывается на каждом рендере (в т.ч. при вводе и
                         переключении тредов). */
                      ref={(el) => {
                        if (!el) return;
                        el.style.height = "auto";
                        el.style.height = Math.min(TA_MAX_H, Math.max(TA_MIN_H, el.scrollHeight)) + "px";
                      }}
                      placeholder="Текст ответа в тред (markdown). Проверьте и нажмите «Отправить в тред»."
                      style={{ maxHeight: TA_MAX_H }}
                      className="w-full rounded-md border border-edge bg-surface px-2 py-1.5
                        text-[13px] text-text outline-none focus:border-accent/50 resize-y overflow-y-auto"
                    />
                    {/* Превью по ДЕЙСТВУЮЩЕМУ тексту формы (уточнение владельца
                        05.11 T438: черновик без правки тоже должен иметь предпросмотр) */}
                    {effective.trim() && (
                      <details className="rounded-md border border-edge/60 bg-surface/60 px-2 py-1">
                        <summary className="text-[11px] text-muted cursor-pointer select-none">Предпросмотр</summary>
                        <div className="mt-1">
                          <Markdown text={czToMarkdown(effective)} />
                        </div>
                      </details>
                    )}
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        onClick={() => send(t)}
                        disabled={Boolean(busy) || !((openId === t.id ? text : (t.draft || "")) || "").trim()}
                        className="px-3 py-1 rounded-md bg-accent text-white text-xs font-medium
                          hover:bg-accent-2 disabled:opacity-40"
                      >
                        {busy === "Отправка" ? "…" : "📨 Отправить в тред"}
                      </button>
                      <button
                        onClick={() => sendAndResolve(t)}
                        disabled={Boolean(busy) || !((openId === t.id ? text : (t.draft || "")) || "").trim()}
                        className="px-2.5 py-1 rounded-md bg-emerald-500/15 text-emerald-300 text-xs
                          hover:bg-emerald-500/25 disabled:opacity-40"
                        title="Отправить ответ и сразу пометить тред решённым"
                      >
                        📨+✅ Отправить и решить
                      </button>
                      <button
                        onClick={() => prepare(t)}
                        disabled={Boolean(busy) || preparing === t.id}
                        className="px-2.5 py-1 rounded-md border border-edge text-xs text-accent-2
                          hover:border-accent/40 disabled:opacity-40"
                        title="ИИ-агент заново подготовит ответ по истории треда"
                      >
                        {preparing === t.id ? "🤖 Готовит…" : "🤖 Подготовить ответ"}
                      </button>
                      <button
                        onClick={() => setOpenId("")}
                        disabled={Boolean(busy)}
                        className="px-2.5 py-1 rounded-md border border-edge text-xs text-muted hover:text-text disabled:opacity-40"
                      >
                        Отмена
                      </button>
                    </div>
                  </div>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
