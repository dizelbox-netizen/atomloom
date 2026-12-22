import type { InboxItem } from "../api";
import { parseTs } from "../utils";

export const STATUS = {
  new: "Новые", snoozed: "Отложенные", triaged: "Разобранные", archived: "Архив", all: "Все",
};
export const SOURCE_LABEL: Record<string, string> = {
  email: "Почта", chatzone: "Чатзон", jira: "JIT", calendar: "Календарь",
  telegram: "Telegram", chat: "Чат", document: "Документ", task: "Задача", manual: "Вручную",
};
export const CLASS_LABEL = {
  unclassified: "Без категории", task: "Задача", idea: "Идея", event: "Событие", reference: "Справка", ignore: "Игнор",
};

export type InboxFilters = {
  status: keyof typeof STATUS;
  scope: "all" | "personal" | "work";
  source: string;
  chat?: "all" | "direct" | "mentions";
  category: "all" | InboxItem["classification"];
  purpose?: keyof typeof PURPOSE | "all";
  query: string;
};
export const DEFAULT_FILTERS: InboxFilters = {
  status: "new", scope: "all", source: "all", chat: "all", category: "all", purpose: "all", query: "",
};

export function senderLabel(item: InboxItem) {
  if (item.source === "chatzone") {
    const labels = item.is_mention ? ["Упоминание"] : [];
    if (item.channel_type === "direct") {
      labels.push("Директ", item.author_name || item.channel || "");
    } else {
      const channel = item.channel_type === "group" ? item.channel || "Групповой чат"
        : item.channel ? "~" + item.channel : "Чатзон";
      labels.push(channel, item.author_name || "");
    }
    return labels.filter(Boolean).join(" · ");
  }
  return item.sender || SOURCE_LABEL[item.source] || item.source;
}

export const unescapeCz = (s: string) => s.replace(/\\([\\`*_{}[\]()#+\-.!<>])/g, "$1");

function linkTitle(it: InboxItem) {
  const link = (it.body || it.preview || it.title).match(/https?:\/\/[^\s<>]+/i)?.[0];
  if (!link) return "";
  try {
    const url = new URL(link);
    const mr = url.pathname.match(/^\/([\w./-]+)\/-\/merge_requests\/([1-9][0-9]*)(?:\/.*)?$/);
    if (url.hostname === "gitlab.ozon.ru" && mr) return ("MR !" + mr[2] + " · " + mr[1]).slice(0, 120);
    return ("Ссылка · " + url.hostname).slice(0, 120);
  } catch { return ""; }
}

export function itemTitle(it: InboxItem) {
  if (it.source !== "chatzone") return it.title || "(без темы)";
  let t = it.title;
  if (it.channel && t.endsWith(" · ~" + it.channel)) t = t.slice(0, -(it.channel.length + 4));
  const title = unescapeCz(t.replace(/<?https?:\/\/\S*>?/g, "").trim());
  if (!title || title === "(без текста)") return linkTitle(it) || title || "(без темы)";
  return title;
}

function normalize(text: string) {
  return text.toLowerCase().replace(/ё/g, "е").replace(/\s+/g, " ").trim();
}

// Совпадает с server.inbox._direct_key. Отображаемое имя не идентифицирует автора.
function directKey(item: InboxItem) {
  return item.source === "chatzone" && item.channel_type === "direct" &&
    typeof item.sender === "string" && item.sender.trim()
    ? JSON.stringify([item.scope || "work", item.account || "", item.sender]) : null;
}

// Тексты писем могут быть длинными. Готовим их один раз на ответ сервера.
export function indexInbox(items: InboxItem[]) {
  return items.map(item => ({
    item,
    dialog: directKey(item),
    until: parseTs(item.snoozed_until)?.getTime() || 0,
    text: normalize([itemTitle(item), item.sender, item.channel, item.account, item.author_name,
      item.preview, item.body].join(" ")),
  }));
}

export function newInboxCount(index: ReturnType<typeof indexInbox>, now: number) {
  const dialogs = new Set<string>();
  let singles = 0;
  for (const { item, until, dialog } of index) {
    if (item.processing_status !== "new" || until > now) continue;
    if (dialog) dialogs.add(dialog);
    else singles++;
  }
  return singles + dialogs.size;
}

export function inboxView(index: ReturnType<typeof indexInbox>, filters: InboxFilters, now: number) {
  const counts = { all: 0, new: 0, snoozed: 0, triaged: 0, archived: 0 };
  const sourceCounts = new Map<string, number>();
  const groups = new Map<string, InboxItem[]>();
  const bySender = new Map<string, InboxItem[]>();
  const directGroups = new Map<string, InboxItem[]>();
  const terms = normalize(filters.query).split(" ").filter(Boolean);
  for (const { item, text, until, dialog } of index) {
    if (filters.scope !== "all" && (item.scope || "work") !== filters.scope) continue;
    if (!sourceCounts.has(item.source)) sourceCounts.set(item.source, 0);
    if (filters.source === "chatzone" && item.source === "chatzone") {
      if (filters.chat === "direct" && item.channel_type !== "direct") continue;
      if (filters.chat === "mentions" && !item.is_mention) continue;
    }
    if (filters.category !== "all" && item.classification !== filters.category) continue;
    if (filters.purpose && filters.purpose !== "all" && purpose(item) !== filters.purpose) continue;
    if (!terms.every(term => text.includes(term))) continue;

    // У каждого счётчика учитываем все остальные фильтры, кроме его собственного.
    const status = until > now ? "snoozed" : item.processing_status;
    // Сервер отдаёт новые сверху. Объединяем только прошедшие фильтры посты,
    // чтобы поиск находил ранние сообщения и не захватывал скрытые в архив.
    if (dialog && status === "new") {
      const messages = bySender.get(dialog);
      if (messages) {
        messages.push(item);
        directGroups.set(messages[0].item_id, messages);
        continue;
      }
      bySender.set(dialog, [item]);
    }
    const matchesSource = filters.source === "all" || filters.source === item.source;
    if (matchesSource) {
      counts[status]++;
      counts.all++;
    }
    if (filters.status !== "all" && status !== filters.status) continue;
    sourceCounts.set(item.source, (sourceCounts.get(item.source) || 0) + 1);
    if (!matchesSource) continue;
    const group = groups.get(item.source) || [];
    group.push(item);
    groups.set(item.source, group);
  }
  const sources = Object.keys(SOURCE_LABEL).filter(s => sourceCounts.has(s) || filters.source === s);
  for (const source of sourceCounts.keys()) if (!sources.includes(source)) sources.push(source);
  if (filters.source !== "all" && !sources.includes(filters.source)) sources.push(filters.source);
  return { counts, sourceCounts, sources, directGroups, groups: sources.flatMap(source => {
    const items = groups.get(source);
    return items ? [{ source, items }] : [];
  }) };
}

export const PURPOSE = { reply: "Требует ответа", task: "Задача", alert: "Уведомление", info: "Информация" };
export function purpose(item: InboxItem): keyof typeof PURPOSE {
  const text = [item.title, item.preview].join(" ");
  if (item.classification === "task" || item.linked_task_ids?.length) return "task";
  if (item.source === "calendar" || /no-?reply|notification/i.test(item.sender ?? "")) return "alert";
  if (/[?]|подскажите|нужен ответ|прошу ответить|согласуйте|уточните/i.test(text)) return "reply";
  if (/уведомлени|заявка одобрена|завершен|назначен|alert\b/i.test(text)) return "alert";
  return "info";
}

export function threadKey(item: InboxItem) {
  // В «Все» у новой группы и архивных ответов может быть общий корень.
  if (item.source === "chatzone" && item.channel_type === "direct") return item.item_id;
  const subject = item.title.trim().replace(/^(?:(?:re|fw|fwd|ответ|пересылка)\s*:\s*)+/i, "").toLowerCase();
  const ref = item.thread_ref || (item.source === "email" && subject.length >= 8 && item.sender
    ? [item.sender.toLowerCase(), subject] : item.item_id);
  return JSON.stringify([item.source, item.scope, item.account, item.channel_type, item.channel_id || item.channel, ref]);
}

export function foldInbox(view: ReturnType<typeof inboxView>, expanded: Set<string>) {
  const threads = new Map<string, { key: string; size: number; open: boolean }>();
  const groups = view.groups.map(group => {
    const chains = new Map<string, InboxItem[]>();
    for (const item of group.items) {
      const key = threadKey(item);
      if (!chains.has(key)) chains.set(key, []);
      chains.get(key)!.push(item);
    }
    const items = [...chains].flatMap(([key, chain]) => {
      // Equal subjects alone can be independent automated notifications.
      if (!chain[0].thread_ref && !chain.some(item => /^(re|fw|fwd|ответ|пересылка)\s*:/i.test(item.title))) return chain;
      const open = expanded.has(key);
      if (chain.length > 1) threads.set(chain[0].item_id, { key, open, size: chain.length });
      return open ? chain : [chain[0]];
    });
    return { ...group, items };
  });
  return { ...view, groups, threads };
}

export function ruleSuggestions(items: InboxItem[]) {
  const counts = new Map<string, number>();
  for (const item of items) {
    if (item.source === "email" && item.sender && item.processing_status === "archived" &&
        item.history.some(h => h.action === "archived" && h.by === "owner" && !h.rule_ids)) {
      counts.set(item.sender, (counts.get(item.sender) ?? 0) + 1);
    }
  }
  return [...counts].filter(([, n]) => n >= 3).sort((a,b) => b[1]-a[1]).slice(0, 3);
}
