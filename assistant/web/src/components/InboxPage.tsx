/** Универсальный Inbox (промпт 08/30, T1507): единая очередь triage
 *  событий из почты, чатов, документов и задач. Классификация видна сразу
 *  (с обоснованием и связями); решения — за владельцем: классифицировать,
 *  привязать к задаче, создать задачу с трассировкой первоисточника,
 *  архивировать (с undo). uncertain никакие действия не создаёт — карточка
 *  ждёт решения.
 *
 *  Единый центр источников (уточнение владельца 03.12, T2916): список
 *  сгруппирован в блоки по источникам (Почта/Чатзон/JIT/Календарь) с
 *  чипами-фильтрами и выбором блока; у карточки — подсвеченные действия
 *  по типу источника (Решено/Отклонить/Прочитано/Ответить/Создать задачу),
 *  массовые операции включая «Отметить прочитанными» (bulk email-seen). */
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  InboxCollectorSettings,
  InboxItem,
  InboxLinkSuggestion,
  InboxRule,
  InboxSource,
  getInboxItems,
  getInboxLinks,
  getInboxSettings,
  getInboxSources,
  inboxAction,
  addInboxRule,
  deleteInboxRule,
  saveInboxSettings,
  bulkInbox,
  inboxEmailSeen,
  inboxReply,
  inboxSnooze,
} from "../api";
import { fmtMskHM, fmtMskShort } from "../utils";

const CLASS_LABEL: Record<InboxItem["classification"], string> = {
  unclassified: "Неясно",
  task: "Задача",
  idea: "Идея",
  event: "Событие",
  reference: "Справка",
  ignore: "Игнор",
};

const SOURCE_LABEL: Record<string, string> = {
  email: "Почта",
  chatzone: "Чатзон",
  jira: "JIT",
  calendar: "Календарь",
  telegram: "Telegram",
  chat: "Чат",
  document: "Документ",
  task: "Задача",
  manual: "Вручную",
};

const SOURCE_ICON: Record<string, string> = {
  email: "✉️",
  chatzone: "💬",
  jira: "🎫",
  calendar: "📅",
  telegram: "✈️",
  chat: "💬",
  document: "📄",
  task: "🗂️",
  manual: "✍️",
};

/** Порядок блоков: главные источники — сверху, остальное — после. */
const GROUP_ORDER = ["email", "chatzone", "jira", "calendar"];

const CLASS_CLASS: Record<InboxItem["classification"], string> = {
  unclassified: "text-amber-500",
  task: "text-link",
  idea: "text-violet-500",
  event: "text-emerald-500",
  reference: "text-muted",
  ignore: "text-muted",
};

type Filter = "new" | "triaged" | "archived" | "snoozed" | "all";
type Scope = "all" | "personal" | "work";

const CLASSES: InboxItem["classification"][] = [
  "task", "idea", "event", "reference", "ignore",
];

const BTN_PRIMARY = "rounded-lg border border-emerald-500/60 bg-emerald-500/10 px-2.5 py-1 text-emerald-600 hover:bg-emerald-500/20 disabled:opacity-50";
const BTN_DANGER = "rounded-lg border border-red-500/60 bg-red-500/10 px-2.5 py-1 text-red-500 hover:bg-red-500/20 disabled:opacity-50";
const BTN_ACCENT = "rounded-lg border border-accent bg-accent/90 px-2.5 py-1 text-white hover:bg-accent disabled:opacity-50";

const BTN_PLAIN = "rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50";

/** Прямая ссылка на тред чатзона (формат permalink
 * https://chatzone.o3t.ru/ozon/pl/<post_id>, первоисточник:
 * state/knowledge/entries/k-20261116-T1054-ffursov-mr.md, проверено 03.12). */
const CHATZONE_PERMALINK = "https://chatzone.o3t.ru/ozon/pl/";

const czThreadUrl = (it: InboxItem): string | null =>
  it.source === "chatzone" && it.thread_ref
    ? CHATZONE_PERMALINK + it.thread_ref
    : null;

/** Человекопонятные подписи истории (вместо сырых action-кодов). */
const HISTORY_LABEL: Record<string, string> = {
  ingested: "📥 Загружено",
  classified: "🏷 Класс",
  archived: "📦 В архив",
  email_seen: "✉️ Прочитано в ящике",
  task_created: "🗂 Создана задача",
  linked: "🔗 Связано с задачей",
  unlinked: "⛓ Связь снята",
  undo: "↩ Отмена действия",
  snoozed: "⏰ Отложено",
  unsnoozed: "▶ Возвращено",
};

const RULE_ACTION_LABEL: Record<string, string> = {
  seen: "Пометить прочитанным",
  archive: "В архив (скрыть)",
  seen_archive: "Прочитанным и в архив",
};

const RULE_FIELD_LABEL: Record<string, string> = {
  sender: "Отправитель",
  subject: "Тема/текст",
  channel: "Канал",
};

const snoozeIsoIn = (minutes: number): string =>
  new Date(Date.now() + minutes * 60_000).toISOString();

const snoozeIsoTomorrow9 = (): string => {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  d.setHours(9, 0, 0, 0);
  return d.toISOString();
};

const isHttpRef = (ref?: string | null) => !!ref && /^https?:\/\//.test(ref);

export default function InboxPage({ onClose }: { onClose: () => void }) {
  const [items, setItems] = useState<InboxItem[] | null>(null);
  const [summary, setSummary] = useState({ total: 0, new: 0, triaged: 0, archived: 0, snoozed: 0, unclassified: 0 });
  const [filter, setFilter] = useState<Filter>("new");
  const [scope, setScope] = useState<Scope>("all");
  const [sourceFilter, setSourceFilter] = useState<string>("all");
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [sources, setSources] = useState<InboxSource[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [links, setLinks] = useState<InboxLinkSuggestion[] | null>(null);
  const [linksFor, setLinksFor] = useState<string | null>(null);
  const [replyFor, setReplyFor] = useState<string | null>(null);
  const [replyText, setReplyText] = useState("");
  const [snoozeFor, setSnoozeFor] = useState<string | null>(null);
  const [snoozeCustom, setSnoozeCustom] = useState("");
  const [showSettings, setShowSettings] = useState(false);
  const [settings, setSettings] = useState<InboxCollectorSettings | null>(null);
  const [rules, setRules] = useState<InboxRule[]>([]);
  const [draft, setDraft] = useState<{ channels: string; mention: string; owner_handle: string; jit_jql: string; jit_limit: number; jit: boolean; calendar: boolean } | null>(null);
  const [newRule, setNewRule] = useState({ source: "email", field: "sender", op: "contains", value: "", action: "seen_archive" });

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const page = await getInboxItems(filter, scope);
      setItems(page.items);
      setSummary(page.summary);
    } catch (e) {
      setError("Не удалось загрузить очередь: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, [filter, scope]);

  useEffect(() => {
    void reload();
  }, [reload]);

  useEffect(() => {
    getInboxSources()
      .then((r) => setSources(r.sources))
      .catch(() => setSources(null));
  }, []);

  const doAction = async (
    it: InboxItem,
    action: "classify" | "link" | "unlink" | "create-task" | "archive" | "undo",
    payload: Record<string, unknown> = {},
    ok: string,
  ) => {
    setBusy(it.item_id + action);
    setError("");
    setNotice("");
    try {
      await inboxAction(it.item_id, action, payload);
      setNotice(ok);
      setLinksFor(null);
      setLinks(null);
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  /** «Отклонить»: класс «Игнор» + в архив — одно решение, два шага. */
  const dismiss = async (it: InboxItem) => {
    setBusy(it.item_id + "dismiss");
    setError("");
    setNotice("");
    try {
      await inboxAction(it.item_id, "classify", { classification: "ignore" });
      await inboxAction(it.item_id, "archive", {});
      setNotice("Отклонено: класс «Игнор», элемент в архиве (undo доступен).");
      await reload();
    } catch (e) {
      setError("Не удалось отклонить: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const showLinks = async (it: InboxItem) => {
    setBusy(it.item_id + "links");
    setError("");
    try {
      const r = await getInboxLinks(it.item_id);
      setLinks(r.suggestions);
      setLinksFor(it.item_id);
    } catch (e) {
      setError("Подсказки не получены: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const markSeen = async (it: InboxItem) => {
    setBusy(it.item_id + "seen");
    setError("");
    setNotice("");
    try {
      await inboxEmailSeen(it.item_id);
      setNotice("Письмо помечено прочитанным.");
      await reload();
    } catch (e) {
      setError("Не удалось пометить прочитанным: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const sendReply = async (it: InboxItem) => {
    const text = replyText.trim();
    if (!text) return;
    setBusy(it.item_id + "reply");
    setError("");
    setNotice("");
    try {
      const r = await inboxReply(it.item_id, text);
      setNotice("Ответ отправлен" + (r.channel ? " в ~" + r.channel : "") + ".");
      setReplyFor(null);
      setReplyText("");
      await reload();
    } catch (e) {
      setError("Ответ не отправлен: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const doSnooze = async (it: InboxItem, until: string) => {
    setBusy(it.item_id + "snooze");
    setError("");
    setNotice("");
    try {
      await inboxSnooze(it.item_id, until);
      setNotice(until
        ? "Отложено до " + fmtMskHM(until) + " МСК — вернётся в «Новые»."
        : "Отложение снято — карточка снова в «Новых».");
      setSnoozeFor(null);
      setSnoozeCustom("");
      await reload();
    } catch (e) {
      setError("Не удалось отложить: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const openSettings = async () => {
    const next = !showSettings;
    setShowSettings(next);
    if (next && !settings) {
      try {
        const r = await getInboxSettings();
        setSettings(r.settings);
        setRules(r.rules);
        setDraft({
          channels: (r.settings.chatzone?.channels || []).join(", "),
          mention: (r.settings.chatzone?.mention_only_in || []).join(", "),
          owner_handle: r.settings.owner_handle || "",
          jit_jql: r.settings.jit_jql || "",
          jit_limit: r.settings.jit_limit || 50,
          jit: r.settings.jit !== false,
          calendar: r.settings.calendar !== false,
        });
      } catch (e) {
        setError("Настройки не получены: " + (e instanceof Error ? e.message : String(e)));
      }
    }
  };

  const saveSettings = async () => {
    if (!draft) return;
    setBusy("settings");
    setError("");
    setNotice("");
    try {
      const r = await saveInboxSettings({
        owner_handle: draft.owner_handle,
        jit: draft.jit,
        jit_jql: draft.jit_jql,
        jit_limit: draft.jit_limit,
        calendar: draft.calendar,
        chatzone: {
          enabled: settings?.chatzone?.enabled !== false,
          channels: draft.channels.split(",").map((s) => s.trim().replace(/^~/, "")).filter(Boolean),
          mention_only_in: draft.mention.split(",").map((s) => s.trim().replace(/^~/, "")).filter(Boolean),
          poll_s: settings?.chatzone?.poll_s || 300,
        },
      });
      setSettings(r.settings);
      setNotice("Настройки сохранены — коллектор подхватит их на следующем проходе (без рестарта).");
    } catch (e) {
      setError("Настройки не сохранены: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const addRule = async () => {
    if (!newRule.value.trim()) return;
    setBusy("rule-add");
    setError("");
    setNotice("");
    try {
      const r = await addInboxRule({ ...newRule, enabled: true });
      setRules((prev) => [...prev, r.rule]);
      setNewRule({ ...newRule, value: "" });
      setNotice("Правило добавлено: применяется при сборе новых писем и постов.");
    } catch (e) {
      setError("Правило не добавлено: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const removeRule = async (id: string) => {
    setBusy("rule-" + id);
    setError("");
    try {
      await deleteInboxRule(id);
      setRules((prev) => prev.filter((r) => r.id !== id));
    } catch (e) {
      setError("Правило не удалено: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const togglePick = (id: string) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleBlock = (source: string, blockItems: InboxItem[]) => {
    setPicked((prev) => {
      const next = new Set(prev);
      const allPicked = blockItems.every((i) => next.has(i.item_id));
      for (const i of blockItems) {
        if (allPicked) next.delete(i.item_id);
        else next.add(i.item_id);
      }
      return next;
    });
  };

  const doBulk = async (action: "archive" | "classify" | "email-seen", value = "") => {
    if (picked.size === 0) return;
    setBusy("bulk");
    setError("");
    setNotice("");
    try {
      const r = await bulkInbox([...picked], action, value);
      setNotice("Массовое действие выполнено: " + r.ok_count + " из " + r.results.length
        + (action === "email-seen" ? " письма помечены прочитанными." : ". Undo — кнопкой отмены на карточке."));
      setPicked(new Set());
      await reload();
    } catch (e) {
      setError("Массовое действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const visible = useMemo(
    () => (items || []).filter((i) => sourceFilter === "all" || i.source === sourceFilter),
    [items, sourceFilter],
  );

  const groups = useMemo(() => {
    const map = new Map<string, InboxItem[]>();
    for (const it of visible) {
      const arr = map.get(it.source) || [];
      arr.push(it);
      map.set(it.source, arr);
    }
    const keys = [...map.keys()].sort((a, b) => {
      const ia = GROUP_ORDER.indexOf(a);
      const ib = GROUP_ORDER.indexOf(b);
      if (ia !== -1 && ib !== -1) return ia - ib;
      if (ia !== -1) return -1;
      if (ib !== -1) return 1;
      return a.localeCompare(b);
    });
    return keys.map((k) => ({ source: k, items: map.get(k) || [] }));
  }, [visible]);

  const sourceCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const i of items || []) {
      if (i.processing_status !== "new") continue;
      m.set(i.source, (m.get(i.source) || 0) + 1);
    }
    return m;
  }, [items]);

  const presentSources = useMemo(() => {
    const set = new Set<string>((items || []).map((i) => i.source));
    return [...set].sort((a, b) => {
      const ia = GROUP_ORDER.indexOf(a);
      const ib = GROUP_ORDER.indexOf(b);
      if (ia !== -1 && ib !== -1) return ia - ib;
      if (ia !== -1) return -1;
      if (ib !== -1) return 1;
      return a.localeCompare(b);
    });
  }, [items]);

  const pickedEmails = useMemo(
    () => [...picked].filter((id) => (items || []).some((i) => i.item_id === id && i.source === "email")),
    [picked, items],
  );

  const degraded = (sources || []).filter((s) => !s.ok);

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-start justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">📥 Входящие — единый центр</h2>
          <p className="text-xs text-muted">
            Почта, чатзон, JIT и календарь в одной очереди триажа.
            Новых: {summary.new}, неясных: {summary.unclassified}.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void openSettings()}
            className={`rounded-lg border px-3 py-1.5 text-xs hover:bg-panel-2 ${showSettings ? "border-accent text-accent" : "border-edge"}`}>
            ⚙ Настройки сбора
          </button>
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">Обновить</button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {loading && <p className="text-muted" role="status">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="alert">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="status">{notice}</p>}
        {degraded.length > 0 && (
          <p className="mt-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-600" role="alert">
            Источник недоступен (сбор приостановлен):{" "}
            {degraded.map((s) => `${SOURCE_LABEL[s.source] || s.source} — ${s.error || "без деталей"}`).join("; ")}
          </p>
        )}

        <details className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs text-muted">
          <summary className="cursor-pointer font-medium">Как пользоваться</summary>
          <ul className="mt-1.5 list-disc space-y-1 pl-4">
            <li>Просмотрите карточку: полный текст письма/поста — «Полный текст», обоснование классификации — «Почему так».</li>
            <li><b className="text-emerald-500">Решено</b> — вопрос закрыт, карточка уходит в архив (можно вернуть).</li>
            <li><b className="text-red-500">Отклонить</b> — мусор/рассылка: класс «Игнор» + архив.</li>
            <li><b>Прочитано</b> (почта) — письмо помечается прочитанным в ящике; работает и массово: выделите галочками и нажмите «Отметить прочитанными».</li>
            <li><b>Ответить</b> (чатзон) — ответ уйдёт в тот же тред/канал от вашего имени; ссылка «Открыть тред ↗» — прямо в чатзон.</li>
            <li><b>⏰ Отложить</b> — спрятать карточку из «Новых» на 30 мин / час / 4 часа / до завтра 09:00 / до даты; вернётся автоматически (фильтр «Отложенные»).</li>
            <li><b>Создать задачу</b> — задача в ассистенте со ссылкой на первоисточник.</li>
            <li><b>⚙ Настройки сбора</b> — каналы чатзона, фильтр упоминаний, JQL/лимит JIT-задач и правила «как в Outlook» (типовые письма — сразу прочитанными и в архив).</li>
            <li>Галочка «выделить блок» над секцией выбирает весь блок (все письма, все посты) — для массовых действий.</li>
            <li>Ошиблись — «Отменить действие» на карточке (undo последнего шага).</li>
          </ul>
        </details>

        {showSettings && settings && draft && (
          <section aria-label="Настройки сбора" className="mt-2 rounded-xl border border-edge bg-panel-2 p-3 text-xs">
            <h3 className="text-sm font-semibold">⚙ Настройки сбора</h3>
            <p className="mt-1 text-muted">
              Сохраняются в settings.json (ключ «inbox»), коллектор подхватывает без рестарта.
              Каналы чатзона — через запятую; в каналах из «только упоминания» собираются посты с @владелец и его треды.
            </p>
            <div className="mt-2 grid gap-2 md:grid-cols-2">
              <label className="block">
                <span className="text-muted">Каналы чатзона (список «Пабликов»)</span>
                <textarea value={draft.channels} rows={2}
                  onChange={(e) => setDraft({ ...draft, channels: e.target.value })}
                  className="mt-1 w-full resize-y rounded-lg border border-edge bg-panel p-2" />
              </label>
              <label className="block">
                <span className="text-muted">Только упоминания (каналы через запятую)</span>
                <textarea value={draft.mention} rows={2}
                  onChange={(e) => setDraft({ ...draft, mention: e.target.value })}
                  className="mt-1 w-full resize-y rounded-lg border border-edge bg-panel p-2" />
              </label>
              <label className="block">
                <span className="text-muted">Ник владельца (для упоминаний)</span>
                <input value={draft.owner_handle}
                  onChange={(e) => setDraft({ ...draft, owner_handle: e.target.value })}
                  className="mt-1 w-full rounded-lg border border-edge bg-panel p-2" />
              </label>
              <label className="block">
                <span className="text-muted">JIT: JQL выборки задач</span>
                <input value={draft.jit_jql}
                  onChange={(e) => setDraft({ ...draft, jit_jql: e.target.value })}
                  className="mt-1 w-full rounded-lg border border-edge bg-panel p-2" />
              </label>
              <label className="block">
                <span className="text-muted">JIT: лимит задач</span>
                <input type="number" min={1} max={200} value={draft.jit_limit}
                  onChange={(e) => setDraft({ ...draft, jit_limit: Number(e.target.value) || 50 })}
                  className="mt-1 w-full rounded-lg border border-edge bg-panel p-2" />
              </label>
              <div className="flex items-end gap-4">
                <label className="flex items-center gap-1.5">
                  <input type="checkbox" checked={draft.jit}
                    onChange={(e) => setDraft({ ...draft, jit: e.target.checked })} />
                  JIT-коллектор
                </label>
                <label className="flex items-center gap-1.5">
                  <input type="checkbox" checked={draft.calendar}
                    onChange={(e) => setDraft({ ...draft, calendar: e.target.checked })} />
                  Календарь
                </label>
              </div>
            </div>
            <div className="mt-2 flex items-center gap-2">
              <button disabled={busy === "settings"} onClick={() => void saveSettings()} className={BTN_PRIMARY}>
                Сохранить настройки
              </button>
            </div>

            <h3 className="mt-4 text-sm font-semibold">Правила входящих (как в Outlook)</h3>
            <p className="mt-1 text-muted">
              Правило применяется при сборе: типовое письмо/пост автоматически помечается
              прочитанным, уходит в архив или и то и другое — в «Новых» не показывается.
            </p>
            {rules.length === 0 ? (
              <p className="mt-1.5 text-muted">Правил пока нет.</p>
            ) : (
              <table className="mt-1.5 w-full text-xs">
                <thead>
                  <tr className="border-b border-edge text-left text-muted">
                    <th className="py-1 pr-2 font-medium">Источник</th>
                    <th className="py-1 pr-2 font-medium">Поле</th>
                    <th className="py-1 pr-2 font-medium">Условие</th>
                    <th className="py-1 pr-2 font-medium">Действие</th>
                    <th className="py-1" />
                  </tr>
                </thead>
                <tbody>
                  {rules.map((r) => (
                    <tr key={r.id} className="border-b border-edge/50">
                      <td className="py-1 pr-2">{SOURCE_LABEL[r.source] || r.source}</td>
                      <td className="py-1 pr-2">{RULE_FIELD_LABEL[r.field] || r.field}</td>
                      <td className="py-1 pr-2">
                        {r.op === "equals" ? "=" : r.op === "starts" ? "начинается с" : "содержит"} «{r.value}»
                      </td>
                      <td className="py-1 pr-2">{RULE_ACTION_LABEL[r.action] || r.action}</td>
                      <td className="py-1 text-right">
                        <button disabled={busy === "rule-" + r.id}
                          onClick={() => void removeRule(r.id)}
                          className="text-red-500 hover:underline">
                          удалить
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <select value={newRule.source} onChange={(e) => setNewRule({ ...newRule, source: e.target.value })}
                className="rounded-lg border border-edge bg-panel px-2 py-1">
                <option value="email">Почта</option>
                <option value="chatzone">Чатзон</option>
                <option value="any">Любой источник</option>
              </select>
              <select value={newRule.field} onChange={(e) => setNewRule({ ...newRule, field: e.target.value })}
                className="rounded-lg border border-edge bg-panel px-2 py-1">
                <option value="sender">Отправитель</option>
                <option value="subject">Тема/текст</option>
                <option value="channel">Канал</option>
              </select>
              <select value={newRule.op} onChange={(e) => setNewRule({ ...newRule, op: e.target.value })}
                className="rounded-lg border border-edge bg-panel px-2 py-1">
                <option value="contains">содержит</option>
                <option value="equals">=</option>
                <option value="starts">начинается с</option>
              </select>
              <input value={newRule.value} placeholder="значение…"
                onChange={(e) => setNewRule({ ...newRule, value: e.target.value })}
                className="w-56 rounded-lg border border-edge bg-panel px-2 py-1" />
              <select value={newRule.action} onChange={(e) => setNewRule({ ...newRule, action: e.target.value })}
                className="rounded-lg border border-edge bg-panel px-2 py-1">
                <option value="seen_archive">Прочитанным и в архив</option>
                <option value="seen">Пометить прочитанным</option>
                <option value="archive">В архив (скрыть)</option>
              </select>
              <button disabled={busy === "rule-add" || !newRule.value.trim()}
                onClick={() => void addRule()} className={BTN_PRIMARY}>
                + Добавить правило
              </button>
            </div>
          </section>
        )}

        <section aria-label="Фильтры" className="mt-2 flex flex-wrap items-center gap-2 text-xs">
          <select aria-label="Показать" value={filter}
            onChange={(e) => setFilter(e.target.value as Filter)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="new">Новые ({summary.new})</option>
            <option value="snoozed">Отложенные ({summary.snoozed})</option>
            <option value="triaged">Разобранные ({summary.triaged})</option>
            <option value="archived">Архив ({summary.archived})</option>
            <option value="all">Все ({summary.total})</option>
          </select>
          <select aria-label="Область" value={scope}
            onChange={(e) => setScope(e.target.value as Scope)}
            className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
            <option value="all">Все области</option>
            <option value="work">Работа</option>
            <option value="personal">Личное</option>
          </select>
          <span className="flex flex-wrap items-center gap-1.5" aria-label="Источник">
            <button onClick={() => setSourceFilter("all")}
              className={`rounded-full border px-2.5 py-1 ${sourceFilter === "all" ? "border-accent bg-accent/10 text-accent" : "border-edge hover:bg-panel-2"}`}>
              Все
            </button>
            {presentSources.map((s) => (
              <button key={s} onClick={() => setSourceFilter(s)}
                className={`rounded-full border px-2.5 py-1 ${sourceFilter === s ? "border-accent bg-accent/10 text-accent" : "border-edge hover:bg-panel-2"}`}>
                {SOURCE_ICON[s] || "•"} {SOURCE_LABEL[s] || s}
                {sourceCounts.get(s) ? ` (${sourceCounts.get(s)})` : ""}
              </button>
            ))}
          </span>
          {picked.size > 0 && (
            <span className="flex flex-wrap items-center gap-2">
              <span className="text-muted">Выбрано: {picked.size}</span>
              {pickedEmails.length > 0 && (
                <button disabled={busy === "bulk"} onClick={() => void doBulk("email-seen")}
                  title="Пометить выбранные письма прочитанными в ящике (EWS IsRead)"
                  className="rounded-lg border border-emerald-500/60 bg-emerald-500/10 px-2.5 py-1 text-emerald-500 hover:bg-emerald-500/20 disabled:opacity-50">
                  Отметить прочитанными ({pickedEmails.length})
                </button>
              )}
              <button disabled={busy === "bulk"} onClick={() => void doBulk("archive")}
                className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                Архивировать выбранное
              </button>
              <button disabled={busy === "bulk"} onClick={() => void doBulk("classify", "ignore")}
                className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                Пометить «Игнор»
              </button>
              <button onClick={() => setPicked(new Set())}
                className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2">Сброс</button>
            </span>
          )}
        </section>

        {!loading && items && items.length === 0 && (
          <p className="mt-4 text-muted">Пусто — событий с этим фильтром нет.</p>
        )}

        {groups.map((g) => {
          const isCollapsed = collapsed.has(g.source);
          const allPicked = g.items.every((i) => picked.has(i.item_id));
          const newCount = g.items.filter((i) => i.processing_status === "new").length;
          return (
            <section key={g.source} aria-label={SOURCE_LABEL[g.source] || g.source} className="mt-4">
              <div className="flex items-center gap-2 border-b border-edge pb-1.5 text-xs">
                <button
                  aria-label={isCollapsed ? "Развернуть блок" : "Свернуть блок"}
                  onClick={() => setCollapsed((prev) => {
                    const next = new Set(prev);
                    if (next.has(g.source)) next.delete(g.source);
                    else next.add(g.source);
                    return next;
                  })}
                  className="font-semibold hover:text-link">
                  {isCollapsed ? "▸" : "▾"} {SOURCE_ICON[g.source] || "•"} {SOURCE_LABEL[g.source] || g.source}
                </button>
                <span className="text-muted">
                  {g.items.length}{newCount > 0 ? ` · новых: ${newCount}` : ""}
                </span>
                <label className="ml-auto flex items-center gap-1.5 text-muted">
                  <input type="checkbox"
                    aria-label={"Выбрать весь блок " + (SOURCE_LABEL[g.source] || g.source)}
                    checked={g.items.length > 0 && g.items.every((i) => picked.has(i.item_id))}
                    onChange={() => toggleBlock(g.source, g.items)} />
                  выделить блок
                </label>
              </div>
              {!isCollapsed && (
                <ul className="mt-2 space-y-3">
                  {g.items.map((it) => {
                    const uncertain = it.classification === "unclassified";
                    const isNew = it.processing_status === "new";
                    const ref = it.content_ref || "";
                    const threadUrl = czThreadUrl(it);
                    const snoozedUntil = it.snoozed_until || null;
                    return (
                      <li key={it.item_id}
                        className={`rounded-xl border bg-panel p-4 ${uncertain ? "border-amber-500/50" : "border-edge"} ${isNew && !snoozedUntil ? "border-l-4 border-l-accent" : ""} ${it.processing_status === "archived" ? "opacity-60" : ""}`}>
                        <div className="flex flex-wrap items-baseline gap-2">
                          <input type="checkbox" aria-label={"Выбрать " + it.title}
                            checked={picked.has(it.item_id)} onChange={() => togglePick(it.item_id)}
                            className="mt-0.5" />
                          <span className={`text-xs font-semibold ${CLASS_CLASS[it.classification]}`}>
                            {CLASS_LABEL[it.classification]}
                          </span>
                          <span className="font-medium">{it.title}</span>
                          {snoozedUntil && (
                            <span className="rounded-full border border-sky-500/60 bg-sky-500/10 px-2 py-0.5 text-xs text-sky-500"
                              title="Элемент скрыт из «Новых» до этого срока">
                              ⏰ до {fmtMskHM(snoozedUntil)} МСК
                            </span>
                          )}
                          <span className="ml-auto text-xs text-muted">
                            {it.channel ? "~" + it.channel + " · " : ""}
                            {fmtMskShort(it.received_at)}
                          </span>
                        </div>
                        <p className="mt-1.5 whitespace-pre-wrap text-xs text-muted">{it.preview}</p>
                        <p className="mt-1 text-xs text-muted">
                          {it.sender ? "От: " + it.sender + " · " : ""}
                          уверенность: {it.confidence}
                          {it.linked_task_ids && it.linked_task_ids.length > 0 &&
                            " · задачи: " + it.linked_task_ids.join(", ")}
                          {it.created_task_id ? " · создана задача " + it.created_task_id : ""}
                        </p>
                        {it.body && (
                          <details className="mt-1.5 text-xs">
                            <summary className="cursor-pointer text-muted hover:text-link">Показать полный текст</summary>
                            <div className="mt-1.5 max-h-80 overflow-y-auto whitespace-pre-wrap rounded-lg border border-edge bg-panel-2 p-3 text-[13px] leading-relaxed"
                              style={{ fontFamily: "ui-sans-serif, system-ui, sans-serif" }}>
                              {it.body}
                            </div>
                          </details>
                        )}
                        {it.rationale && (
                          <p className="mt-1 text-xs text-muted">Почему так: {it.rationale}</p>
                        )}
                        {ref && (
                          <p className="mt-1 text-xs text-muted">
                            Первоисточник:{" "}
                            {isHttpRef(ref)
                              ? <a href={ref} target="_blank" rel="noreferrer" className="text-link hover:underline">открыть ↗</a>
                              : ref}
                          </p>
                        )}
                        {linksFor === it.item_id && links !== null && (
                          <details className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs" open>
                            <summary className="cursor-pointer font-medium">Предлагаемые связи</summary>
                            {links.length === 0 && <p className="mt-1 text-muted">Похожих открытых задач не найдено.</p>}
                            <ul className="mt-1 space-y-1">
                              {links.map((l) => (
                                <li key={l.task_id} className="flex flex-wrap items-center gap-2">
                                  <span className="text-muted">{l.task_id}</span>
                                  <span>{l.task_title}</span>
                                  <button disabled={busy === it.item_id + "link"}
                                    onClick={() => void doAction(it, "link", { task_id: l.task_id }, "Связано с задачей " + l.task_id)}
                                    className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                                    Привязать
                                  </button>
                                </li>
                              ))}
                            </ul>
                          </details>
                        )}
                        <details className="mt-2 rounded-lg border border-edge bg-panel-2 px-3 py-2 text-xs">
                          <summary className="cursor-pointer text-muted hover:text-link">
                            История ({it.history.length})
                          </summary>
                          <ol className="mt-2 space-y-1.5 border-l border-edge pl-3">
                            {it.history.slice().reverse().map((h, i) => (
                              <li key={h.at + h.action + i} className="relative">
                                <span className="absolute -left-[17px] top-1 h-1.5 w-1.5 rounded-full bg-accent/70" aria-hidden />
                                <span className="font-medium">{HISTORY_LABEL[h.action] || h.action}</span>
                                {h.action === "snoozed" && (h as Record<string, unknown>).until
                                  ? " до " + fmtMskHM(String((h as Record<string, unknown>).until)) + " МСК"
                                  : ""}
                                <span className="text-muted"> · {fmtMskShort(h.at)} · {h.by}</span>
                              </li>
                            ))}
                          </ol>
                        </details>

                        {isNew && (
                          <div className="mt-2.5 flex flex-wrap gap-2 text-xs">
                            <button disabled={busy === it.item_id + "archive"}
                              onClick={() => void doAction(it, "archive", {}, "Решено — в архиве (undo доступен)")}
                              title="Вопрос закрыт: элемент уходит в архив, можно вернуть"
                              className={BTN_PRIMARY}>
                              Решено
                            </button>
                            <button disabled={busy === it.item_id + "dismiss"}
                              onClick={() => void dismiss(it)}
                              title="Класс «Игнор» + архив: рассылки и шум"
                              className={BTN_DANGER}>
                              Отклонить
                            </button>
                            {!it.created_task_id && (
                              <button disabled={busy === it.item_id + "create-task"}
                                onClick={() => void doAction(it, "create-task", {}, "Задача создана с трассировкой первоисточника")}
                                title="Создать задачу в ассистенте со ссылкой на этот источник"
                                className={BTN_ACCENT}>
                                Создать задачу
                              </button>
                            )}
                            {it.source === "email" && (
                              <button disabled={busy === it.item_id + "seen"}
                                onClick={() => void markSeen(it)}
                                title="Пометить письмо прочитанным в почтовом ящике (EWS IsRead)"
                                className={BTN_PRIMARY}>
                                Прочитано
                              </button>
                            )}
                            {it.source === "chatzone" && (
                              <button disabled={busy === it.item_id + "reply"}
                                onClick={() => { setReplyFor(replyFor === it.item_id ? null : it.item_id); setReplyText(""); }}
                                title="Ответить в этот тред/канал чатзона"
                                className={BTN_ACCENT}>
                                Ответить
                              </button>
                            )}
                            <button disabled={busy === it.item_id + "snooze"}
                              onClick={() => setSnoozeFor(snoozeFor === it.item_id ? null : it.item_id)}
                              title="Скрыть из «Новых» до срока: 30 мин, час, до завтра или до даты"
                              className={BTN_PLAIN}>
                              ⏰ Отложить ▾
                            </button>
                            {snoozedUntil && (
                              <button disabled={busy === it.item_id + "snooze"}
                                onClick={() => void doSnooze(it, "")}
                                title="Вернуть в «Новые» сейчас"
                                className={BTN_PLAIN}>
                                ▶ Вернуть сейчас
                              </button>
                            )}
                            {threadUrl && (
                              <a href={threadUrl} target="_blank" rel="noreferrer"
                                title="Открыть тред в чатзоне"
                                className={BTN_PLAIN}>
                                Открыть тред ↗
                              </a>
                            )}
                            {isHttpRef(ref) && (
                              <a href={ref} target="_blank" rel="noreferrer"
                                className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2">
                                Открыть ↗
                              </a>
                            )}
                            {uncertain && (
                              <span className="self-center text-amber-500">Неясное событие — выберите класс вручную (автоматических действий нет)</span>
                            )}
                          </div>
                        )}
                        {snoozeFor === it.item_id && (
                          <div className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs">
                            <p className="text-muted">Скрыть из «Новых» и вернуть:</p>
                            <div className="mt-1.5 flex flex-wrap items-center gap-2">
                              <button onClick={() => void doSnooze(it, snoozeIsoIn(30))} className={BTN_PLAIN}>через 30 минут</button>
                              <button onClick={() => void doSnooze(it, snoozeIsoIn(60))} className={BTN_PLAIN}>через 1 час</button>
                              <button onClick={() => void doSnooze(it, snoozeIsoIn(4 * 60))} className={BTN_PLAIN}>через 4 часа</button>
                              <button onClick={() => void doSnooze(it, snoozeIsoTomorrow9())} className={BTN_PLAIN}>завтра к 09:00</button>
                            </div>
                            <div className="mt-1.5 flex flex-wrap items-center gap-2">
                              <input type="datetime-local" value={snoozeCustom}
                                onChange={(e) => setSnoozeCustom(e.target.value)}
                                aria-label="Отложить до даты"
                                className="rounded-lg border border-edge bg-panel px-2 py-1" />
                              <button disabled={!snoozeCustom || busy === it.item_id + "snooze"}
                                onClick={() => void doSnooze(it, new Date(snoozeCustom).toISOString())}
                                className={BTN_PLAIN}>
                                Отложить до даты
                              </button>
                            </div>
                          </div>
                        )}

                        {it.processing_status === "archived" && (
                          <div className="mt-2.5 flex flex-wrap gap-2 text-xs">
                            <button disabled={busy === it.item_id + "undo"}
                              onClick={() => void doAction(it, "undo", {}, "Вернуто из архива")}
                              className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                              Вернуть из архива
                            </button>
                          </div>
                        )}

                        <details className="mt-2 text-xs text-muted">
                          <summary className="cursor-pointer">Ещё действия</summary>
                          <div className="mt-1.5 flex flex-wrap gap-2">
                            {isNew && (
                              <button disabled={busy === it.item_id + "archive"}
                                onClick={() => void doAction(it, "archive", {}, "В архиве (undo доступен)")}
                                className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                                В архив
                              </button>
                            )}
                            <button disabled={busy === it.item_id + "links"}
                              onClick={() => void showLinks(it)}
                              className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                              Связи…
                            </button>
                            <button disabled={busy === it.item_id + "undo"}
                              onClick={() => void doAction(it, "undo", {}, "Последнее действие отменено")}
                              className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                              Отменить действие
                            </button>
                            {CLASSES.map((c) => (
                              <button key={c} disabled={busy === it.item_id + "classify" || it.classification === c}
                                onClick={() => void doAction(it, "classify", { classification: c }, "Класс: " + CLASS_LABEL[c])}
                                className="rounded-lg border border-edge px-2 py-0.5 hover:bg-panel-2 disabled:opacity-40">
                                {CLASS_LABEL[c]}
                              </button>
                            ))}
                          </div>
                        </details>

                        {replyFor === it.item_id && (
                          <div className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs">
                            <textarea
                              value={replyText}
                              onChange={(e) => setReplyText(e.target.value)}
                              placeholder={"Ответ в " + (it.thread_ref ? "тред" : "~" + (it.channel || "?")) + " — уйдёт в чатзон от вашего имени"}
                              maxLength={4000}
                              rows={3}
                              aria-label="Текст ответа"
                              className="w-full resize-y rounded-lg border border-edge bg-panel p-2" />
                            <div className="mt-1.5 flex items-center gap-2">
                              <button disabled={busy === it.item_id + "reply" || !replyText.trim()}
                                onClick={() => void sendReply(it)}
                                className={BTN_ACCENT}>
                                Отправить
                              </button>
                              <button onClick={() => { setReplyFor(null); setReplyText(""); }}
                                className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2">
                                Отмена
                              </button>
                              <span className="text-muted">{replyText.length}/4000</span>
                            </div>
                          </div>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          );
        })}
      </div>
    </div>
  );
}
