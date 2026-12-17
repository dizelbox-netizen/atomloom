import { foldInbox, threadKey, purpose, PURPOSE, ruleSuggestions } from "./inboxView";
import { RuleExplanation, RulePreview } from "./InboxRules";
/** Входящие. Загружаем снимок для выбранной области, фильтруем локально.
 * Список и область чтения независимы. Тред запрашивается только при открытии. */
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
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
  getInboxThread,
} from "../api";
import type { InboxThreadMessage } from "../api";
import { fmtMskShort, parseTs, todayMskIso } from "../utils";

import { Button, EmptyState } from "../ui/primitives";
import { Filters, InboxIcon, InboxList, PickBox } from "./InboxList";
import {
  CLASS_LABEL, DEFAULT_FILTERS, SOURCE_LABEL, STATUS, indexInbox, inboxView,
  itemTitle, senderLabel, unescapeCz, type InboxFilters,
} from "./inboxView";

const CLASSES: InboxItem["classification"][] = [
  "task", "idea", "event", "reference", "ignore",
];

const BTN_PRIMARY = "rounded-lg border border-emerald-500/60 bg-emerald-500/10 px-2.5 py-1 text-ok hover:bg-emerald-500/20 disabled:opacity-50";
const BTN_ACCENT = "rounded-lg border border-accent bg-accent/15 px-2.5 py-1 text-accent-2 hover:bg-accent/25 disabled:opacity-50";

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
  email_seen_failed: "✉️ Не отмечено прочитанным в ящике (ошибка ящика)",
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

const snoozeIsoTomorrow9 = () =>
  new Date(Date.parse(todayMskIso() + "T09:00:00+03:00") + 86_400_000).toISOString();

function errorText(e: unknown) {
  const message = e instanceof Error ? e.message : String(e);
  try {
    const detail = JSON.parse(message).detail;
    if (typeof detail === "string") return detail;
  } catch { /* обычное текстовое сообщение */ }
  return message;
}

const isHttpRef = (ref?: string | null) => !!ref && /^https?:\/\//.test(ref);

const cleanCzText = (s: string): string =>
  unescapeCz(s).replace(/<(https?:\/\/[^>\s]+)>/g, "$1");

/** Письма: Exchange отдаёт Text-версию HTML — картинки-логотипы стали
 *  `[logo]<url>`, ссылки — `[текст]<url>`, UTM-трекинг в URL. Те же правила,
 *  что и при сборе (_email_clean_text) — чинит уже собранные письма
 *  (уточнение владельца 03.12 19:33, T2916). */
function stripUtm(url: string) {
  const hash = url.indexOf("#");
  const base = hash < 0 ? url : url.slice(0, hash);
  const index = base.indexOf("?");
  if (index === -1) return url;
  const query = base.slice(index + 1).split("&").filter(p => p && !/^(?:utm_[a-z_]+|mc_[a-z]+)=/i.test(p));
  return base.slice(0, index) + (query.length ? "?" + query.join("&") : "") + (hash < 0 ? "" : url.slice(hash));
}

const EMAIL_ICON_RE =
  /^(?:[^\]\n]*(?:logo|icon|avatar)[^\]\n]*|hand-[^\]\n]*|[^\]\n]*\.(?:png|jpe?g|gif)|[\u2713\u2716\u2714\u2715]+|image[^\]\n]*|img[^\]\n]*)$/i;
const EMAIL_ICON_TOKEN_RE =
  /\[(?:[^\]\n]*(?:logo|icon|avatar)[^\]\n]*|hand-[^\]\n]*|[^\]\n]*\.(?:png|jpe?g|gif)|[\u2713\u2716\u2714\u2715]+|image[^\]\n]*|img[^\]\n]*)\]/gi;

const EMAIL_MD_LINK =
  /\[([^\][\n]*)\][ \t]*<(https?:\/\/[^>\s]+)>/g;
const EMAIL_LINE_LINK = /^(.+?)[ \t]*<(https?:\/\/[^>\s]+)>[ \t]*$/gm;
const EMAIL_AUTOLINK = /<(https?:\/\/[^>\s]+)>/g;

const cleanEmailText = (s: string): string =>
  s
    // «[метка]<url>»: картинка-логотип отбрасывается, текстовая метка
    // становится кликабельной ссылкой
    .replace(EMAIL_MD_LINK, (_m: string, label: string, url: string) => {
      const t = label.trim();
      if (EMAIL_ICON_RE.test(t)) return "";
      return `[${t}](${stripUtm(url)})`;
    })
    .replace(EMAIL_ICON_TOKEN_RE, "")
    // «Текст ссылки<url>» (теги перед ссылкой, как в рассылках Ozon) —
    // текст до URL становится меткой ссылки
    .replace(EMAIL_LINE_LINK, (m: string, head: string, url: string) =>
      head.includes("http") ? m : `[${head.trim()}](${stripUtm(url)})`)
    .replace(EMAIL_AUTOLINK, (_m: string, url: string) => stripUtm(url))
    // Старые письма могут содержать «Имя](url)» после удаления аватара.
    .replace(/^[ \t]*([^\][()\n]+)\]\((https?:\/\/[^\s)]+)\)[ \t]*$/gm, "[$1]($2)")
    .replace(/([\p{L}\p{N}])(?=https?:\/\/)/gu, "$1 ")
    .replace(/\n{3,}/g, "\n\n")
    .trim();

/** URL в тексте — кликабельные ссылки (в карточках чатзона/почты);
 *  markdown-ссылки `[текст](url)` из чистки письма — кликабельный текст. */
function TextWithLinks({ text }: { text: string }) {
  const parts = text.split(
    /(\[(?:[^\n[\]]|\[[^\n[\]]*\])*\]\(https?:\/\/[^\s)]+\)|https?:\/\/[^\s<>()[\]]+)/g,
  );
  return (
    <>
      {parts.map((p, i) => {
        const md = /^\[((?:[^\n[\]]|\[[^\n[\]]*\])*)\]\((https?:\/\/[^\s)]+)\)$/.exec(p);
        if (md) {
          return (
            <a key={i} href={md[2]} title={md[2]} target="_blank" rel="noreferrer"
              className="text-accent-2 hover:underline break-all">{md[1]}</a>
          );
        }
        return /^https?:\/\//.test(p)
          ? <a key={i} href={p} target="_blank" rel="noreferrer"
              className="text-accent-2 hover:underline break-all">{p}</a>
          : <span key={i}>{p}</span>;
      })}
    </>
  );
}

const withSourceCleaning = (source: string, text: string): string =>
  source === "email" ? cleanEmailText(text) : cleanCzText(text);

/** Тред чатзона в карточке: корневой пост + ответы с именами авторов,
 *  автозагрузка при рендере, «Подгрузить ещё» — более старые страницы
 *  (уточнение владельца 03.12 19:33: по одному сообщению непонятно, что к чему). */
function ChatzoneThread({ itemId, body }: { itemId: string; body?: string }) {
  const root = useRef(false);
  const [msgs, setMsgs] = useState<InboxThreadMessage[] | null>(null);
  const [next, setNext] = useState("");
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async (cursor: string) => {
    setLoading(true);
    setError("");
    try {
      const r = await getInboxThread(itemId, cursor);
      const page = r.root && !cursor ? [r.root, ...r.replies] : r.replies;
      if (!cursor) root.current = !!r.root;
      setMsgs(prev => {
        if (!cursor || !prev) return page;
        const existing = new Set(prev.map(m => m.id));
        const older = page.filter(m => !existing.has(m.id));
        return root.current ? [prev[0], ...older, ...prev.slice(1)] : [...older, ...prev];
      });
      setNext(r.next_cursor || "");
      if (!cursor) {
        setTotal(r.reply_count + Number(!!r.root));
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setLoading(false);
    }
  }, [itemId]);

  useEffect(() => {
    setMsgs(null);
    setNext("");
    void load("");
  }, [itemId, load]);

  if (error && msgs === null) {
    return (
      <div className="mt-1.5 text-xs">
        <p className="text-muted">Тред недоступен. {error}</p>
        <button className="mt-1 text-accent-2" onClick={() => void load("")}>Попробовать снова</button>
        {body && (
          <div className="mt-1.5 whitespace-pre-wrap rounded-lg border border-edge bg-panel-2 p-3 text-[13px] leading-relaxed">
            <TextWithLinks text={cleanCzText(body)} />
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="mt-1.5 rounded-lg border border-edge bg-panel-2 p-3 text-[13px]">
      {!msgs?.length ? (
        <p className="whitespace-pre-wrap"><TextWithLinks text={cleanCzText(body || "")} /></p>
      ) : (
        <ol className="space-y-2.5">
          {msgs.map((m, i) => (
            <li key={m.id || i} className={i > 0 ? "border-t border-edge/40 pt-2.5" : ""}>
              <div className="flex flex-wrap items-baseline gap-2 text-xs text-muted">
                <span className="font-medium text-text">{m.author || "неизвестный"}</span>
                {m.at && <span>{fmtMskShort(m.at)}</span>}
              </div>
              <p className="mt-0.5 whitespace-pre-wrap"><TextWithLinks text={cleanCzText(m.text)} /></p>
            </li>
          ))}
        </ol>
      )}
      <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
        {error && <span role="alert">{error}</span>}
        {next && (
          <button disabled={loading} onClick={() => void load(next)} className={BTN_PLAIN}>
            Подгрузить ещё
          </button>
        )}
        {loading && <span className="text-muted">Загрузка…</span>}
        {!loading && msgs !== null && msgs.length > 0 && (
          <span className="text-muted">
            {msgs.length} из {Math.max(total, msgs.length)} сообщений треда
          </span>
        )}
      </div>
    </div>
  );
}

export type InboxSnapshot = { items: InboxItem[]; at: number };

export default function InboxPage({ onClose, onCount, snapshot }: {
  onClose: () => void;
  onCount?: (count: number) => void;
  snapshot?: { current: InboxSnapshot | null };
}) {
  const container = useRef<HTMLDivElement>(null);
  const [compact, setCompact] = useState(() => window.innerWidth < 780);
  const linked = useRef(new URLSearchParams(location.search).get("item"));
  const [activeId, setActiveId] = useState(linked.current || "");
  const [position, setPosition] = useState(0);
  const [filters, setFilters] = useState<InboxFilters>(() => linked.current ? {...DEFAULT_FILTERS, status:"all", scope:"work"} : DEFAULT_FILTERS);
  const [items, setItems] = useState<InboxItem[] | null>(null);
  const [now, setNow] = useState(Date.now);
  const [revision, setRevision] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [progress, setProgress] = useState("");
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [sources, setSources] = useState<InboxSource[]>([]);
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

  useEffect(() => {
    if (!container.current || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => setCompact(entry.contentRect.width < 780));
    observer.observe(container.current);
    return () => observer.disconnect();
  }, []);

  const reload = () => {
    if (snapshot) snapshot.current = null;
    setRevision(n => n + 1);
  };

  useEffect(() => {
    let current = true;
    setLoading(true);
    setLoadError("");
    // Пока сверяемся с сервером, при возврате можно читать недавний снимок.
    // Хранится только в этой вкладке, только для «Все области».
    const previous = snapshot?.current;
    if (filters.scope === "all" && !revision && previous && Date.now() - previous.at < 120_000) {
      setItems(previous.items);
    }
    getInboxItems("all", filters.scope).then(page => {
      if (!current) return;
      if (snapshot && filters.scope === "all") snapshot.current = { items: page.items, at: Date.now() };
      setItems(page.items);
      setNow(Date.now());
    }).catch(e => {
      if (current) setLoadError("Не удалось загрузить очередь. " + errorText(e));
    }).finally(() => { if (current) setLoading(false); });
    return () => { current = false; };
  }, [filters.scope, revision, snapshot]);

  // Статус сбора может измениться, пока владелец читает письмо.
  // Обновляем только лёгкий реестр, без перечитывания архива и треда.
  useEffect(() => {
    let current = true;
    const check = () => {
      getInboxSources().then(r => {
        if (current) setSources(r.sources);
      }).catch(() => { /* сохраняем последний известный статус */ });
    };
    check();
    const timer = window.setInterval(() => {
      if (!document.hidden) check();
    }, 60_000);
    return () => { current = false; window.clearInterval(timer); };
  }, [revision]);

  const index = useMemo(() => indexInbox(items || []), [items]);
  useEffect(() => {
    let next = Infinity;
    for (const { until } of index) if (until > now) next = Math.min(next, until);
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(() => setNow(Date.now()), Math.min(next - Date.now() + 1, 2_147_483_647));
    return () => window.clearTimeout(timer);
  }, [index, now]);

  const [expanded, setExpanded] = useState(() => new Set<string>());
  useEffect(() => {
    if (!items || !linked.current || loading) return;
    const target = items.find(t => t.item_id === linked.current);
    linked.current = null;
    if (target) {
      setExpanded(new Set([threadKey(target)]));
      setActiveId(target.item_id);
    } else setNotice("Сообщения больше нет в рабочей области.");
  }, [items, loading]);
  const view = useMemo(() => foldInbox(inboxView(index, filters, now), expanded), [index, filters, now, expanded]);
  const suggestions = useMemo(() => ruleSuggestions(items || []).filter(([sender]) =>
    !rules.some(rule => rule.field === "sender" && rule.value.toLowerCase() === sender.toLowerCase())), [items, rules]);
  const visible = useMemo(() => view.groups.flatMap(g => collapsed.has(g.source) ? [] : g.items), [view, collapsed]);
  useEffect(() => {
    setPicked(prev => {
      if (!prev.size) return prev;
      const next = new Set(visible.filter(i => prev.has(i.item_id)).map(i => i.item_id));
      return next.size === prev.size ? prev : next;
    });
  }, [visible]);
  const selected = visible.filter(i => picked.has(i.item_id));
  const pickedEmails = selected.filter(i => i.source === "email");
  const active = visible.find(i => i.item_id === activeId)
    || (compact ? undefined : visible[Math.min(position, visible.length - 1)]);
  const reading = compact && !!active;
  const degraded = sources.filter(s => !s.ok);
  const rateLimited = degraded.every(s => /HTTP (?:Error )?429\b/i.test(s.error));
  const readOnly = loading || !!loadError || !!busy;

  useEffect(() => {
    if (items && filters.scope === "all" && !loading && !loadError) {
      onCount?.(index.filter(({ item, until }) => item.processing_status === "new" && until <= now).length);
    }
  }, [filters.scope, index, items, now, onCount, loading, loadError]);

  function changeFilters(patch: Partial<InboxFilters>) {
    linked.current = null;
    if (patch.scope && patch.scope !== filters.scope) setItems(null);
    setFilters(prev => ({ ...prev, ...patch }));
    setPosition(0);
    setActiveId("");
    setCollapsed(new Set());
    setPicked(new Set());
    setNotice("");
    setError("");
  }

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
      reload();
    } catch (e) {
      setError("Действие не удалось: " + errorText(e));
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
      setNotice("Отклонено. Сообщение в архиве с категорией «Игнор».");
      reload();
    } catch (e) {
      setError("Не удалось отклонить: " + errorText(e));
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
      setError("Подсказки не получены: " + errorText(e));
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
      reload();
    } catch (e) {
      setError("Не удалось пометить прочитанным: " + errorText(e));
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
      reload();
    } catch (e) {
      setError("Ответ не отправлен: " + errorText(e));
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
        ? "Отложено до " + fmtMskShort(until) + " МСК — вернётся в «Новые»."
        : "Отложение снято — карточка снова в «Новых».");
      setSnoozeFor(null);
      setSnoozeCustom("");
      reload();
    } catch (e) {
      setError("Не удалось отложить: " + errorText(e));
    } finally {
      setBusy("");
    }
  };

  const openSettings = async () => {
    const next = !showSettings;
    setShowSettings(next);
    setError("");
    setNotice("");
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
        setShowSettings(false);
        setError("Настройки не получены: " + errorText(e));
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
      setNotice("Настройки сохранены. Они вступят в силу при следующем сборе.");
    } catch (e) {
      setError("Настройки не сохранены: " + errorText(e));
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
      setError("Правило не добавлено: " + errorText(e));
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
      setError("Правило не удалено: " + errorText(e));
    } finally {
      setBusy("");
    }
  };

  function toggle(items: InboxItem[]) {
    setPicked(prev => {
      const next = new Set(prev);
      const remove = items.every(item => prev.has(item.item_id));
      for (const item of items) {
        if (remove) next.delete(item.item_id);
        else next.add(item.item_id);
      }
      return next;
    });
  }

  function toggleGroup(source: string) {
    const next = new Set(collapsed);
    if (next.has(source)) next.delete(source);
    else next.add(source);
    setCollapsed(next);
  }

  async function doBulk(action: "archive" | "classify" | "email-seen", value = "") {
    const ids = (action === "email-seen" ? pickedEmails : selected).map(i => i.item_id);
    if (!ids.length || readOnly) return;
    setBusy("bulk");
    setError("");
    setNotice("");
    const remaining = new Set(ids);
    let failure = "";
    let notMarked = 0;
    try {
      // Лимит server.inbox.bulk. Не повторяем уже выполненные запросы.
      const limit = 100;
      for (let offset = 0; offset < ids.length; offset += limit) {
        setProgress(`Обрабатываю ${offset + 1}–${Math.min(offset + limit, ids.length)} из ${ids.length}`);
        const result = await bulkInbox(ids.slice(offset, offset + limit), action, value);
        for (const row of result.results) {
          if (row.mailbox_seen === false) notMarked++;
          if (row.ok) remaining.delete(row.item_id);
          else if (!failure) failure = row.error || "Не удалось обработать часть сообщений.";
        }
      }
    } catch (e) {
      failure = errorText(e);
    } finally {
      setProgress("");
      setBusy("");
      const succeeded = new Set(ids.filter(id => !remaining.has(id)));
      setPicked(prev => new Set([...prev].filter(id => !succeeded.has(id))));
      const mailWarning = notMarked ? ` Почтовый сервер не подтвердил отметку «Прочитано» у ${notMarked} из них.` : "";
      if (remaining.size) {
        setError(`Обработано ${ids.length - remaining.size} из ${ids.length}. Осталось обработать ${remaining.size}. ${failure}${mailWarning}`);
      } else {
        setNotice(`Массовое действие выполнено. Обработано ${ids.length} из ${ids.length}.${mailWarning}`);
      }
      reload();
    }
  }

  function reader(it: InboxItem) {
    const ref = it.content_ref || "";
    const alreadyRead = it.history.some(event => event.action === "email_seen");
    const threadUrl = czThreadUrl(it);
    const isNew = it.processing_status === "new";
    const uncertain = it.classification === "unclassified";
    const snoozedUntil = (parseTs(it.snoozed_until)?.getTime() || 0) > now ? it.snoozed_until : null;
    const category = CLASS_LABEL[it.classification];
    const confidence = ({ high: "высокая", medium: "средняя", low: "низкая" } as Record<string, string>)[it.confidence];
    return (
      <article key={it.item_id} aria-label="Просмотр сообщения"
        className="min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain bg-panel [overflow-wrap:anywhere]">
        <div className="mx-auto max-w-[58rem]">
          <div className={compact ? "p-4" : "px-6 py-5"}>
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted">
              <span className="flex items-center gap-1.5 font-medium text-accent-2">
                <InboxIcon name={it.source} /> {SOURCE_LABEL[it.source] || it.source}
              </span>
              <span>·</span>
              <span>{it.scope === "personal" ? "Личное" : "Работа"}</span>
              <span className={`rounded-md bg-panel-2 px-2 py-1 ${uncertain ? "text-warn" : ""}`}>{category}</span>
              <span>{PURPOSE[purpose(it)]}</span>
              {snoozedUntil ? (
                <span className="text-warn">До {fmtMskShort(snoozedUntil)} МСК</span>
              ) : filters.status === "all" && <span>{STATUS[it.processing_status]}</span>}
              <time className="ml-auto tabular-nums">{fmtMskShort(it.received_at)} МСК</time>
            </div>
            <h3 className="mt-3 text-lg font-semibold leading-snug">{itemTitle(it)}</h3>
            <RuleExplanation key={it.version + filters.scope} id={it.item_id} scope={filters.scope} />
            <div className="mt-2 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-[0.8125rem] text-muted">
              {(it.channel || (it.sender && it.source !== "chatzone")) && <span>{senderLabel(it)}</span>}
              {threadUrl && <a href={threadUrl} target="_blank" rel="noreferrer" className="text-accent-2 hover:underline">Открыть тред ↗</a>}
              {isHttpRef(ref) && <a href={ref} target="_blank" rel="noreferrer" className="text-accent-2 hover:underline">Открыть источник ↗</a>}
              {it.source === "jira" && !isHttpRef(ref) && /^[A-Z][A-Z0-9_]+-\d+$/.test(it.external_id) && (
                <a href={"https://jit.o3.ru/browse/" + it.external_id} target="_blank" rel="noreferrer" className="text-accent-2 hover:underline">Открыть в JIT ↗</a>
              )}
            </div>
          </div>
          <fieldset disabled={readOnly} className="min-w-0 border-y border-edge bg-surface/40 px-4 py-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              {isNew && (
                <>
                  <button onClick={() => void doAction(it, "archive", {}, "Решено — в архиве")}
                    title="Убрать в архив. Письмо будет отмечено прочитанным." className={BTN_PRIMARY}>Решено</button>
                  {it.source === "email" && (
                    <button disabled={alreadyRead} onClick={() => void markSeen(it)} className={BTN_PLAIN}
                      title="Отметить в почтовом ящике и оставить во входящих">Прочитано</button>
                  )}
                  {it.source === "chatzone" && (
                    <button aria-expanded={replyFor === it.item_id}
                      onClick={() => {
                        if (replyFor !== it.item_id) setReplyText("");
                        setReplyFor(replyFor === it.item_id ? null : it.item_id);
                      }} className={BTN_ACCENT}>Ответить</button>
                  )}
                  {!it.created_task_id && (
                    <button onClick={() => void doAction(it, "create-task", {}, "Задача создана со ссылкой на источник")}
                      className={BTN_PLAIN}>Создать задачу</button>
                  )}
                  <button onClick={() => { setSnoozeFor(snoozeFor === it.item_id ? null : it.item_id); setSnoozeCustom(""); }}
                    aria-expanded={snoozeFor === it.item_id} className={BTN_PLAIN}>Отложить ▾</button>
                  {snoozedUntil && <button onClick={() => void doSnooze(it, "")} className={BTN_ACCENT}>Вернуть сейчас</button>}
                  <button onClick={() => void dismiss(it)} title="Пометить как «Игнор» и отправить в архив"
                    className="rounded-lg px-2 py-1 text-muted hover:bg-bad/10 hover:text-bad">Отклонить</button>
                </>
              )}
              {it.processing_status === "archived" && (
                <button onClick={() => void doAction(it, "undo", {}, "Вернуто из архива")} className={BTN_ACCENT}>Вернуть из архива</button>
              )}
              {it.processing_status === "triaged" && (
                <button onClick={() => void doAction(it, "archive", {}, "В архиве")} className={BTN_PLAIN}>В архив</button>
              )}
            </div>
            {snoozeFor === it.item_id && (
              <div className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs">
                <p className="text-muted">Когда вернуть в «Новые» (МСК)</p>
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
                  <button disabled={!snoozeCustom || Date.parse(snoozeCustom + ":00+03:00") <= Date.now() || busy === it.item_id + "snooze"}
                    onClick={() => void doSnooze(it, snoozeCustom + ":00+03:00")}
                    className={BTN_PLAIN}>
                    Отложить до даты
                  </button>
                </div>
              </div>
            )}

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

          </fieldset>
          <div className={compact ? "p-4" : "px-6 py-5"}>
            {it.source === "chatzone" ? (
              <ChatzoneThread key={revision} itemId={it.item_id} body={it.body || it.preview} />
            ) : (
              <div className="whitespace-pre-wrap text-sm leading-6">
                <TextWithLinks text={withSourceCleaning(it.source, it.body || it.preview || "")} />
              </div>
            )}
            {it.linked_task_ids && it.linked_task_ids.length > 0 && (
              <div className="mt-3 flex flex-wrap gap-2 text-xs">
                Связанные задачи
                {it.linked_task_ids.map(id => (
                  <a key={id} className="text-accent-2 hover:underline" href={"?task=" + encodeURIComponent(id)}>{id}</a>
                ))}
              </div>
            )}
            <div className="mt-5 space-y-3 border-t border-edge pt-3 text-xs text-muted">
              {uncertain && isNew && <span className="text-warn">Неясное событие. Выберите категорию вручную.</span>}
              <details open={uncertain && isNew}>
                <summary className="cursor-pointer font-medium hover:text-text">Категория и действия</summary>
                <fieldset disabled={readOnly} className="mt-2 min-w-0 space-y-2">
                  <div className="flex flex-wrap gap-2">
                    {CLASSES.map(c => (
                      <button key={c} disabled={it.classification === c && it.processing_status === "triaged"}
                        className={it.classification === c ? BTN_ACCENT : BTN_PLAIN}
                        onClick={() => void doAction(it, "classify", { classification: c }, "Класс: " + CLASS_LABEL[c])}>
                        {CLASS_LABEL[c]}
                      </button>
                    ))}
                  </div>
                  {it.rationale && <p>Почему так: {it.rationale.replace(/«(task|reference|event|idea|ignore)»/g,
                    (_, c: InboxItem["classification"]) => "«" + CLASS_LABEL[c] + "»")}</p>}
                  {confidence && <p>Уверенность в категории {confidence}</p>}
                  {ref && !isHttpRef(ref) && <p>Первоисточник: {ref}</p>}
                  <div className="flex flex-wrap gap-2">
                    <button onClick={() => void showLinks(it)} className={BTN_PLAIN}>Связи…</button>
                    <button disabled={![...it.history].reverse().find(h => h.undo || h.action === "undo")?.undo} onClick={() => void doAction(it, "undo", {}, "Последнее действие отменено")} className={BTN_PLAIN}>
                      Отменить действие
                    </button>
                  </div>
                </fieldset>
              </details>
              {linksFor === it.item_id && links !== null && (
                <details className="mt-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs" open>
                  <summary className="cursor-pointer font-medium">Предлагаемые связи</summary>
                  {links.length === 0 && <p className="mt-1 text-muted">Похожих открытых задач не найдено.</p>}
                  <ul className="mt-1 space-y-1">
                    {links.map((l) => (
                      <li key={l.task_id} className="flex flex-wrap items-center gap-2">
                        <span className="text-muted">{l.task_id}</span>
                        <span>{l.task_title}</span>
                        <button disabled={readOnly}
                          onClick={() => void doAction(it, "link", { task_id: l.task_id }, "Связано с задачей " + l.task_id)}
                          className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">
                          Привязать
                        </button>
                      </li>
                    ))}
                  </ul>
                </details>
              )}
              <details className="text-xs">
                <summary className="cursor-pointer text-muted hover:text-accent-2">
                  История ({it.history.length})
                </summary>
                <ol className="mt-2 space-y-1.5 border-l border-edge pl-3">
                  {it.history.slice().reverse().map((h, i) => (
                    <li key={h.at + h.action + i} className="relative">
                      <span className="absolute -left-[17px] top-1 h-1.5 w-1.5 rounded-full bg-accent/70" aria-hidden />
                      <span className="font-medium">{HISTORY_LABEL[h.action] || h.action}</span>
                      {h.action === "email_seen_failed" && typeof h.error === "string" && <p className="text-warn">{h.error}</p>}
                      {h.action === "snoozed" && (h as Record<string, unknown>).until
                        ? " до " + fmtMskShort(String((h as Record<string, unknown>).until)) + " МСК"
                        : ""}
                      <span className="text-muted"> · {fmtMskShort(h.at)} · {h.by}</span>
                    </li>
                  ))}
                </ol>
              </details>


            </div>
          </div>
        </div>
      </article>
    );
  }

  const status = progress || notice;
  return (
    <div ref={container} className="flex h-full min-w-0 flex-col overflow-hidden text-sm"
      onKeyDown={e => {
        if (e.key !== "Escape" || (e.target as HTMLElement).matches("input, textarea, select")) return;
        e.stopPropagation();
        if (showSettings) setShowSettings(false);
        else if (reading) setActiveId("");
        else onClose();
      }}>
      <header className={`flex shrink-0 flex-wrap items-center gap-2 bg-panel ${compact ? "p-3" : "px-5 pt-4 pb-2"}`}>
        {reading || showSettings ? (
          <Button variant="ghost" size="sm" onClick={() => showSettings ? setShowSettings(false) : setActiveId("")}>
            <InboxIcon name="back" /> {showSettings ? "К входящим" : "К списку"}
          </Button>
        ) : (
          <h2 className="mr-3 flex items-center gap-2 text-lg font-semibold">
            <span className="text-accent-2"><InboxIcon name="inbox" size={22} /></span>Входящие
          </h2>
        )}
        {!reading && !showSettings && (
          <label className={`flex min-w-0 items-center gap-2 rounded-lg border border-edge bg-panel-2 px-3 text-muted focus-within:border-accent ${compact
            ? "order-last w-full" : "mr-auto max-w-lg flex-1"}`}>
            <InboxIcon name="search" />
            <input aria-label="Поиск во входящих" type="search" placeholder={compact ? "Поиск во входящих" : "Тема, отправитель или текст"}
              value={filters.query} onChange={e => changeFilters({ query: e.target.value })}
              className="h-9 w-full text-sm" style={{ padding: 0, background: "transparent", border: 0 }} />
          </label>
        )}
        <div className="ml-auto flex items-center gap-2">
          {!reading && !showSettings && (
            <Button variant="ghost" aria-label="Настройки сбора" title="Настройки сбора" onClick={() => void openSettings()}>
              <InboxIcon name="settings" />{!compact && "Настройки сбора"}
            </Button>
          )}
          {!showSettings && <Button variant="outline" disabled={loading || !!busy} aria-label="Обновить" title="Обновить" onClick={reload}>
            <InboxIcon name="refresh" />{!compact && "Обновить"}
          </Button>}
        </div>
      </header>
      {!reading && !showSettings && <Filters filters={filters} view={view} compact={compact} hasData={items !== null} onChange={changeFilters} />}
      {degraded.length > 0 && (
        <details role="alert" className="max-h-28 shrink-0 overflow-y-auto border-b border-warn/25 bg-warn/10 px-4 py-1.5 text-xs text-warn">
          <summary className="cursor-pointer">
            {rateLimited
              ? `Достигнут лимит запросов к источнику «${degraded.map(s => SOURCE_LABEL[s.source] || s.source).join("», «")}». Повторим автоматически.`
              : `${degraded.length === 1 ? "Источник недоступен" : "Источники недоступны"} — ${degraded.map(s => SOURCE_LABEL[s.source] || s.source).join(", ")}.`
            } Показаны сохранённые сообщения.
          </summary>
          {degraded.map(s => <p key={s.source} className="mt-1 break-words">{SOURCE_LABEL[s.source] || s.source} — {s.error}</p>)}
        </details>
      )}
      {(loadError || error) && (
        <div role="alert" className="flex max-h-28 shrink-0 items-center gap-3 overflow-y-auto bg-bad/10 px-4 py-2 text-xs text-bad">
          <span className="min-w-0 [overflow-wrap:anywhere]">{loadError || error}</span>
          {loadError && <button className={BTN_PLAIN} onClick={reload}>Повторить</button>}
          {!loadError && <button aria-label="Скрыть ошибку" onClick={() => setError("")}>✕</button>}
        </div>
      )}
      {status && (
        <div role="status" className="flex items-center gap-3 bg-accent/10 px-4 py-2 text-xs text-accent-2">
          {status}
          {!progress && <button aria-label="Скрыть уведомление" onClick={() => setNotice("")}>✕</button>}
        </div>
      )}
      {showSettings ? (
        <div className="inbox-settings min-h-0 flex-1 overflow-auto p-4">
          {!draft && <p role="status">Загружаю настройки…</p>}
          {settings && draft && (
            <section aria-label="Настройки сбора" className="mt-2 rounded-xl border border-edge bg-panel-2 p-3 text-xs">
              <h3 className="text-sm font-semibold">Настройки сбора</h3>
              <p className="mt-1 text-muted">
                Перечислите каналы Чатзона через запятую. Для каналов с фильтром упоминаний сохраняются сообщения с вашим ником и ваши треды.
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

              <h3 className="mt-5 border-t border-edge pt-4 text-sm font-semibold">Правила входящих</h3>
              <p className="mt-1 text-muted">
                Правила действуют при сборе во всех областях. Проверка на истории учитывает выбранную область и ничего не меняет.
              </p>
              {rules.length === 0 ? (
                <p className="mt-1.5 text-muted">Правил пока нет.</p>
              ) : (
                <table className="inbox-rules mt-3 w-full text-xs" aria-label="Правила входящих">
                  <thead>
                    <tr className="border-b border-edge text-left text-muted">
                      <th className="py-1 pr-2 font-medium">Источник</th>
                      <th className="py-1 pr-2 font-medium">Поле</th>
                      <th className="py-1 pr-2 font-medium">Условие</th>
                      <th className="py-1 pr-2 font-medium">Действие</th>
                      <th className="py-1"><span className="sr-only">Управление</span></th>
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
                        <td className="py-1 pr-2">{RULE_ACTION_LABEL[r.action] || r.action}
                          {r.enabled === false && <span className="block text-warn">Отключено</span>}
                        </td>
                        <td className="inbox-rule-actions">
                          <RulePreview key={JSON.stringify([r,filters.scope])} rule={r} scope={filters.scope} reload={reload} readOnly={readOnly} />
                          <button disabled={busy === "rule-" + r.id}
                            onClick={() => { if (window.confirm("Удалить правило «" + r.value + "»?")) void removeRule(r.id); }}
                            className="text-bad hover:underline">
                            Удалить
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              <h4 className="mt-4 font-semibold">Новое правило</h4>
              <div className="inbox-new-rule mt-2 flex flex-wrap items-center gap-2">
                <select aria-label="Источник правила" value={newRule.source} onChange={(e) => setNewRule({ ...newRule, source: e.target.value })}
                  className="rounded-lg border border-edge bg-panel px-2 py-1">
                  <option value="email">Почта</option>
                  <option value="chatzone">Чатзон</option>
                  <option value="any">Любой источник</option>
                </select>
                <select aria-label="Поле правила" value={newRule.field} onChange={(e) => setNewRule({ ...newRule, field: e.target.value })}
                  className="rounded-lg border border-edge bg-panel px-2 py-1">
                  <option value="sender">Отправитель</option>
                  <option value="subject">Тема/текст</option>
                  <option value="channel">Канал</option>
                </select>
                <select aria-label="Условие правила" value={newRule.op} onChange={(e) => setNewRule({ ...newRule, op: e.target.value })}
                  className="rounded-lg border border-edge bg-panel px-2 py-1">
                  <option value="contains">содержит</option>
                  <option value="equals">=</option>
                  <option value="starts">начинается с</option>
                </select>
                <input aria-label="Значение правила" value={newRule.value} placeholder="Введите значение"
                  onChange={(e) => setNewRule({ ...newRule, value: e.target.value })}
                  className="w-56 rounded-lg border border-edge bg-panel px-2 py-1" />
                <select aria-label="Действие правила" value={newRule.action} onChange={(e) => setNewRule({ ...newRule, action: e.target.value })}
                  className="rounded-lg border border-edge bg-panel px-2 py-1">
                  <option value="seen_archive">Прочитанным и в архив</option>
                  <option value="seen">Пометить прочитанным</option>
                  <option value="archive">В архив (скрыть)</option>
                </select>
                <button disabled={busy === "rule-add" || !newRule.value.trim()}
                  onClick={() => void addRule()} className={BTN_PRIMARY}>
                  + Добавить правило
                </button>
                <RulePreview key={JSON.stringify([newRule,filters.scope])} rule={{...newRule, enabled:true}} scope={filters.scope} reload={reload} readOnly={readOnly} />
              </div>
              {suggestions.map(([sender, n]) => <div key={sender} className="mt-3 text-xs">
                Вы вручную отправили в архив {n} писем от {sender}.{" "}
                <button className="text-accent-2" onClick={() => setNewRule({source:"email", field:"sender", op:"equals", value:sender, action:"archive"})}>
                  Подставить отправителя в правило
                </button>
              </div>)}
            </section>
          )}

          <details className="mt-3 rounded-lg border border-edge bg-panel p-3 text-sm">
            <summary className="cursor-pointer">Как пользоваться входящими</summary>
            <ul className="mt-2 list-disc space-y-2 pl-5 text-muted">
              <li>Выберите сообщение, чтобы прочитать его целиком. На компьютере для перехода между сообщениями работают стрелки ↑ и ↓.</li>
              <li>«Решено» отправит сообщение в архив. «Отклонить» ещё и присвоит категорию «Игнор».</li>
              <li>«Прочитано» отмечает письмо в ящике. Массовая отметка также отправляет выбранные письма в архив.</li>
              <li>«Отложить» скроет сообщение до указанного срока. Письмо при этом будет отмечено прочитанным.</li>
              <li>«Ответить» отправит текст в Чатзон от вашего имени после нажатия «Отправить».</li>
            </ul>
          </details>
        </div>
      ) : (
        <>
          {selected.length > 0 && !reading && (
            <fieldset disabled={readOnly}
              className="flex max-h-36 min-w-0 shrink-0 flex-wrap items-center gap-2 overflow-y-auto border-b border-edge bg-accent/10 px-4 py-2 text-xs">
              <span className="font-medium">Выбрано: {selected.length}</span>
              {pickedEmails.length > 0 && (
                <button className={BTN_PRIMARY} onClick={() => void doBulk("email-seen")}>
                  Отметить прочитанными и в архив ({pickedEmails.length})
                </button>
              )}
              <button className={BTN_PLAIN} onClick={() => void doBulk("archive")}>Архивировать выбранное</button>
              <button className={BTN_PLAIN} onClick={() => void doBulk("classify", "ignore")}>Пометить «Игнор»</button>
              <button className="text-accent-2 hover:underline" onClick={() => setPicked(new Set())}>Снять выделение</button>
            </fieldset>
          )}
          <div className="flex min-h-0 flex-1">
            <div className={`${reading ? "hidden" : "flex"} min-h-0 min-w-0 flex-col bg-surface ${compact || !view.groups.length
              ? "flex-1" : "w-[38%] min-w-[19rem] max-w-[30rem] border-r border-edge"}`}>
              {view.groups.length > 0 && (
                <div className="flex items-center gap-2 px-4 py-2 text-xs text-muted">
                  <label className="flex cursor-pointer items-center gap-3">
                    <PickBox label="Выделить все" items={visible} picked={picked} toggle={toggle} />
                    Выделить все
                  </label>
                  <span className="ml-auto tabular-nums" aria-live="polite">Показано {visible.length}</span>
                </div>
              )}
              <InboxList onThread={key => setExpanded(prev => {
                const next = new Set(prev);
                if (next.has(key)) next.delete(key); else next.add(key);
                return next;
              })} key={JSON.stringify(filters)} view={view} picked={picked} activeId={active?.item_id}
                collapsed={collapsed} toggle={toggle} onCollapse={toggleGroup} onOpen={item => {
                  setPosition(visible.indexOf(item));
                  setActiveId(item.item_id);
                }}>
                {loading && <p role="status" className="px-4 py-3 text-xs text-muted">
                  {items ? "Обновляю входящие…" : "Загружаю входящие…"}
                </p>}
                {loading && !items && <div className="inbox-loading" aria-hidden="true">
                  {[1, 2, 3, 4].map(i => <div key={i}><span /><span /><span /></div>)}
                </div>}
                {!loading && items && !view.groups.length && !loadError && (
                  <EmptyState title="Сообщений нет"
                    hint={filters.status === "new" && filters.source === "all" && filters.category === "all" && !filters.query.trim()
                      ? "Новых сообщений нет. Разобранные письма и сообщения можно найти во вкладке «Все»."
                      : items.length ? "Попробуйте другой запрос или измените фильтры." : "В этой области пока нет сообщений."}>
                    <Button size="sm" onClick={() => changeFilters({ ...DEFAULT_FILTERS, status: "all" })}>Показать все сообщения</Button>
                  </EmptyState>
                )}
              </InboxList>
            </div>
            {active ? reader(active) : !compact && view.groups.length > 0 && (
              <div className="flex-1 bg-panel"><EmptyState title="Все группы свёрнуты" hint="Разверните группу слева, чтобы выбрать сообщение." /></div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
