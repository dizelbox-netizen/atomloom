import { useEffect, useMemo, useState, type ReactNode } from "react";
import { getContext, getHealth, readContext, runHarvest } from "../api";
import type { Health } from "../api";
import type { ContextDoc, Task } from "../types";
import { parseTs } from "../utils";
import { useTheme, type ThemeMode } from "../hooks/useTheme";
import { isRecord, subscribeTasksEvents } from "../tasksEvents";
import { useTextScale, useDensity } from "../hooks/usePrefs";

// T030: штамп сборки (диагностика устаревшего бандла Safari) — только в консоли.
console.info("ассистент: сборка 04.11");

/** Метки времени с сервера — наивный UTC: парсим только через parseTs,
 *  иначе Date.parse примет строку за локальную зону браузера и на МСК
 *  сдвинет момент на −3 ч (бага T347: «решается 3 ч» вместо минуты). */

/** Сколько времени прошло («12 с назад»). */
function relAge(from: Date, to: Date): string {
  const s = Math.max(0, Math.floor((to.getTime() - from.getTime()) / 1000));
  if (s < 5) return "только что";
  if (s < 60) return `${s} с назад`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} мин назад`;
  return `${Math.floor(m / 60)} ч назад`;
}

function fmtAgoSec(s: number): string {
  if (s < 60) return "только что";
  if (s < 3600) return `${Math.floor(s / 60)} мин назад`;
  return `${Math.floor(s / 3600)} ч назад`;
}

const AGENT_LABELS: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "OpenCode",
  "gpt-oss": "GPT-OSS",
};

function fmtClaimDate(raw?: string): string {
  const date = parseTs(raw);
  if (!date) return "время не указано";
  return new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow",
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

function fmtElapsed(raw: string | undefined, now: Date): string {
  const start = parseTs(raw)?.getTime() ?? Number.NaN;
  if (!Number.isFinite(start)) return "длительность неизвестна";
  const elapsedSeconds = Math.max(0, Math.floor((now.getTime() - start) / 1_000));
  if (elapsedSeconds < 60) return "меньше минуты";
  const totalMinutes = Math.floor(elapsedSeconds / 60);
  const days = Math.floor(totalMinutes / 1_440);
  const hours = Math.floor((totalMinutes % 1_440) / 60);
  const minutes = totalMinutes % 60;
  if (days) return `${days} д ${hours} ч`;
  if (hours) return `${hours} ч ${minutes} мин`;
  return `${minutes} мин`;
}

function taskPreview(task?: Task): string {
  const firstLine = (task?.text ?? "").split(/\r?\n/)
    .map((line) => line.trim())
    .find((line) => line && !/^#{1,6}\s/.test(line));
  const preview = cleanMd(firstLine ?? "");
  return preview.length > 105 ? `${preview.slice(0, 102).trimEnd()}…` : preview;
}

function shortTaskId(id: string): string {
  return /T\d+$/.exec(id)?.[0] ?? id;
}

/** Экспортируется для страницы поиска (T407v4). Убрать из сниппета хвосты markdown-разметки («##», «**», «- [ ]»), чтобы
 *  строка-превью поиска читалась как текст, а не как исходник. */
export function cleanMd(s: string): string {
  return s
    .replace(/^#{1,6}\s*/gm, "")
    .replace(/^>\s?/gm, "")
    .replace(/^\[\s*x?\s*\]\s*/gim, "")
    .replace(/(^|\s)[-*+]\s+/g, " ")
    .replace(/\[([^\]]*)]\([^)]*\)/g, "$1")
    .replace(/:::\w+\s*/g, "")
    .replace(/[*_`~$]/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

/** ИА навигации (T967, фаза B3, п.6/7 мастер-промпта): первый уровень —
 *  только ключевые пользовательские направления (Главная, Задачи, Скилы,
 *  Знания, Агенты, Поиск); служебные разделы — в меню «Ещё». «Мои дела» —
 *  на первом уровне (уточнение владельца 20.11, T1314: не прятать за «Ещё»). */
export const PRIMARY_NAV: Array<{
  id:
    | "home"
    | null
    | "skills"
    | "knowledge"
    | "agents"
    | "search"
    | "clone"
    | "goals";
  icon: string;
  label: string;
}> = [
  { id: "home", icon: "🏠", label: "Главная" },
  { id: null, icon: "📋", label: "Задачи" },
  { id: "clone", icon: "🗂", label: "Мои дела" },
  { id: "goals", icon: "🎯", label: "Цели" },
  { id: "skills", icon: "🧩", label: "Скилы" },
  { id: "knowledge", icon: "🧠", label: "Знания" },
  { id: "agents", icon: "🤖", label: "Агенты" },
  { id: "search", icon: "🔎", label: "Поиск" },
];

/** Служебные разделы — второй уровень (меню «Ещё»). */
export const MORE_NAV: Array<{
  id: "settings" | "diagnostics" | "digests" | "docs" | "optimization" | "meetings" | "learning" | "radar" | "dayplan" | "contacts" | "commitments" | "inbox" | "compute";
  icon: string;
  label: string;
}> = [
  { id: "settings", icon: "⚙", label: "Подключения" },
  { id: "diagnostics", icon: "🩺", label: "Диагностика" },
  { id: "digests", icon: "📰", label: "Дайджесты" },
  { id: "radar", icon: "📡", label: "Радар" },
  { id: "dayplan", icon: "📅", label: "План дня" },
  { id: "meetings", icon: "🗣", label: "Встречи" },
  { id: "optimization", icon: "♻️", label: "Оптимизация" },
  { id: "docs", icon: "📖", label: "Документация" },
  { id: "learning", icon: "🎓", label: "Чему я научился" },
  { id: "contacts", icon: "👤", label: "Контакты" },
  { id: "commitments", icon: "🤝", label: "Обязательства" },
  { id: "inbox", icon: "📥", label: "Inbox" },
  { id: "compute", icon: "💻", label: "Компьютеры" },
];

/** Совместимость со старым импортам: прежний плоский список разделов. */
export const WINDOW_NAV = [...PRIMARY_NAV.filter((i) => i.id !== null && i.id !== "home" && i.id !== "agents"), ...MORE_NAV] as Array<{
  id: "settings" | "diagnostics" | "knowledge" | "skills" | "docs" | "search";
  icon: string;
  label: string;
}>;

/** Группы результатов поиска в порядке показа (переделка T407): сначала то,
 *  что чаще всего ищет владелец. */
export const SEARCH_GROUPS: [string, string][] = [
  ["task", "Задачи"],
  ["skill", "Скилы"],
  ["knowledge", "Знания"],
  ["context", "Контекст"],
  ["inbox", "Файлы"],
];

function _escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/** Подсветка совпавших токенов в заголовке/сниппете: <mark> вокруг слова —
 *  глаз сразу видит, ПОЧЕМУ этот хит найден (раньше сплошной серый текст). */
export function hl(text: string, matched: string[]): ReactNode {
  const toks = (matched || []).filter((t) => t.length >= 3);
  if (!toks.length || !text) return text;
  let re: RegExp;
  try {
    re = new RegExp("(" + toks.map(_escapeRe).join("|") + ")", "gi");
  } catch {
    return text;
  }
  const parts = text.split(re);
  const lower = new Set(toks.map((t) => t.toLowerCase()));
  return parts.map((p, i) =>
    lower.has(p.toLowerCase()) ? (
      <mark
        key={i}
        className="bg-accent/25 text-text rounded-sm px-0.5"
      >
        {p}
      </mark>
    ) : (
      p
    ),
  );
}

const THEME_LABEL: Record<ThemeMode, string> = {
  dark: "Тёмная тема",
  light: "Светлая тема",
  system: "Системная тема",
};
const THEME_ICON: Record<ThemeMode, string> = { dark: "🌙", light: "☀️", system: "🖥" };
const THEME_NEXT: Record<ThemeMode, string> = {
  dark: "включить светлую",
  light: "включить системную",
  system: "включить тёмную",
};

export default function ContextSidebar({
  tasks,
  selected,
  onOpenTask,
  onOpenPage,
  chiefAttention = 0,
}: {
  tasks: Task[];
  /** Активная задача — для подсветки в «Недавних/Закреплённых» (фаза B4). */
  selected?: string | null;
  /** T030: хит поиска-задача открывает просмотр задачи (панель деталей). */
  onOpenTask: (id: string) => void;
  /** T967 фаза B3: открыть раздел (PageId) или null — вернуться к задачам. */
  onOpenPage: (
    w: "home" | "agents" | "clone" | "settings" | "diagnostics" | "digests" | "radar" | "knowledge" | "skills" | "docs" | "search" | "optimization" | "meetings" | "learning" | "dayplan" | "contacts" | "commitments" | "inbox" | "compute" | null,
  ) => void;
  /** Редизайн реестра (апрув 20.11): дел, ждущих решения владельца. */
  chiefAttention?: number;
}) {
  const { mode: themeMode, setMode: setThemeMode } = useTheme();
  // Сворачивание сайдбара (T033): узкая полоска 44px вместо панели.
  // Состояние запоминается в localStorage — переживает перезагрузку.
  const [collapsed, setCollapsed] = useState(() => {
    try {
      const saved = localStorage.getItem("assistant.sidebarCollapsed");
      if (saved !== null) return saved === "1";
    } catch {
      /* localStorage недоступен — считаем экран */
    }
    // T030: на телефоне поиск нужен тоже — стартуем свёрнутым в полоску,
    // разворот по клику открывает поиск/контекст.
    return typeof window !== "undefined" && window.innerWidth < 768;
  });
  useEffect(() => {
    try {
      localStorage.setItem("assistant.sidebarCollapsed", collapsed ? "1" : "0");
    } catch {
      /* localStorage недоступен — состояние не запомнится, не мешаем */
    }
  }, [collapsed]);
  const [context, setContext] = useState<ContextDoc[]>([]);
  // Блок «Типизированные (скилы)» перенесён в отдельное окно SkillsPanel
  // (кнопка «🧩 Скилы» внизу слева, как «Знания»/«Диагностика»/«Подключения»).
  const [open, setOpen] = useState<ContextDoc | null>(null);
  const [content, setContent] = useState("");
  const [harvesting, setHarvesting] = useState(false);
  const [harvestNote, setHarvestNote] = useState<string | null>(null);
  const [lastUpdate, setLastUpdate] = useState<Date | null>(null);
  const [wsAlive, setWsAlive] = useState(false);
  const [health, setHealth] = useState<Health | null>(null);
  // тикает каждую секунду — «возраст» данных виден в реальном времени
  const [now, setNow] = useState(() => new Date());
  // «Знания обо мне» (T036) убраны из сайдбара и вынесены в отдельное окно —
  // открывается кнопкой «🧠 Знания» внизу слева (компонент KnowledgeWindow).

  useEffect(() => {
    let closed = false;
    // свежая перекачка дайджестов и знаний + штамп времени последнего обновления
    const refresh = () => {
      getContext()
        .then((c) => {
          if (closed) return;
          setContext(c);
          setLastUpdate(new Date());
        })
        .catch(() => {});
    };
    refresh();
    // Общий менеджер /ws/tasks (R002, ревью T1502): одно соединение на
    // страницу вместо личного сокета сайдбара; переподключение — общее.
    const unsubscribe = subscribeTasksEvents(
      (raw) => {
        if (!isRecord(raw)) return;
        if (raw.type === "harvest:done") {
          setHarvesting(false);
          setHarvestNote(raw.ok ? "Обновлено ✓" : "Ошибка сбора (см. лог)");
          refresh();
        } else if (raw.type === "context:changed" || raw.type === "knowledge:changed") {
          // watcher заметил правку state/context|knowledge — обновляем мгновенно
          refresh();
        }
      },
      () => setWsAlive(true),
      () => setWsAlive(false),
    );
    // регулярный запасной опрос, если WS-событие потерялось
    const timer = window.setInterval(refresh, 60_000);
    // часовой тик: штамп «обновлено … с назад» двигается каждую секунду
    const ticker = window.setInterval(() => setNow(new Date()), 1_000);
    return () => {
      closed = true;
      unsubscribe();
      clearInterval(timer);
      clearInterval(ticker);
    };
  }, []);

  // честный статус работы: движок/агент, кто решает и на связи ли агент
  useEffect(() => {
    let closed = false;
    const load = () =>
      getHealth()
        .then((h) => {
          if (!closed) setHealth(h);
        })
        .catch(() => {});
    load();
    const t = window.setInterval(load, 15_000);
    return () => {
      closed = true;
      clearInterval(t);
    };
  }, []);

  const agentAlive = Boolean(health?.agent_alive);
  const workInProgress = health?.in_progress ?? 0;
  // Подозрения на зависание (T623): протухшая/отсутствующая аренда, backoff
  const stuckTotal = health?.stuck_tasks?.total ?? 0;
  const stuckDetail = [
    (health?.stuck_tasks?.expired_lease?.length ?? 0) &&
      `аренда истекла: ${health?.stuck_tasks?.expired_lease?.length}`,
    (health?.stuck_tasks?.no_lease?.length ?? 0) &&
      `без аренды: ${health?.stuck_tasks?.no_lease?.length}`,
    (health?.stuck_tasks?.backoff?.length ?? 0) &&
      `backoff: ${health?.stuck_tasks?.backoff?.length}`,
  ].filter(Boolean).join(" · ");
  // Цвет точки «данные/обновление» — по СВЕЖЕСТИ данных, а не по WebSocket
  // (T049): WS временами отваливается, но данные обновляются опросом каждые
  // 15–60 с; красным точка горит только когда реально устарело.
  const updateAgeSec = lastUpdate
    ? Math.max(0, Math.floor((now.getTime() - lastUpdate.getTime()) / 1000))
    : Infinity;
  const contextStale = updateAgeSec > 600; // 10 мин

  const openDoc = (doc: ContextDoc) => {
    setOpen(doc);
    readContext(doc.file)
      .then((r) => setContent(r.content))
      .catch(() => setContent(""));
  };

  const openCount = tasks.filter(
    (t) => t.status === "open" || t.status === "in_progress",
  ).length;
  // Сводка по агентам для свёрнутой секции (T967, п.7): вместо постоянного
  // списка слотов — одна строка «запущено X · занято Y».
  const agentSlots = health
    ? (health.orchestrator?.agents?.claude?.alive_slots?.length ?? 0) +
      (health.orchestrator?.agents?.codex?.alive_slots?.length ?? 0) +
      (health.orchestrator?.agents?.opencode?.alive_slots?.length ?? 0)
    : 0;
  const agentActive = health
    ? (health.orchestrator?.agents?.claude?.active ?? 0) +
      (health.orchestrator?.agents?.codex?.active ?? 0) +
      (health.orchestrator?.agents?.opencode?.active ?? 0)
    : 0;

  // --- Недавние и закреплённые задачи (T967, фаза B4) ---
  // Недавние пишет App (pushRecent при выборе); закреплённые — звёздочкой
  // прямо здесь. Оба списка — id; названия резолвим из tasks.
  const [recentVersion, setRecentVersion] = useState(0);
  const [pinned, setPinned] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem("assistant.pinned") || "[]");
    } catch {
      return [];
    }
  });
  useEffect(() => {
    // подписка на изменение «Недавних» (тот же таб): перечитать список
    const onStorage = () => setRecentVersion((v) => v + 1);
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);
  const recentIds = (() => {
    try {
      const ids: string[] = JSON.parse(
        localStorage.getItem("assistant.recentTasks") || "[]",
      );
      // зависимость от recentVersion: событие storage / повторный рендер
      void recentVersion;
      return ids;
    } catch {
      return [];
    }
  })();
  const togglePinned = (id: string) =>
    setPinned((p) => {
      const next = p.includes(id) ? p.filter((x) => x !== id) : [id, ...p].slice(0, 12);
      try {
        localStorage.setItem("assistant.pinned", JSON.stringify(next));
      } catch {
        /* не запомнится, не мешаем */
      }
      return next;
    });
  const byId = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);
  const recentTasks = recentIds
    .map((id) => byId.get(id))
    .filter((t): t is Task => Boolean(t))
    .slice(0, 5);
  const pinnedTasks = pinned
    .map((id) => byId.get(id))
    .filter((t): t is Task => Boolean(t));

  // --- Настройки представления (T967, фазы D3/D5/G) ---
  const { scale, setScale } = useTextScale();
  const { density, setDensity } = useDensity();

  return (
    <aside
      className={
        "border-r border-edge bg-panel flex flex-col min-h-0 shrink-0 overflow-hidden " +
        (collapsed ? "w-11 p-2" : "w-72 p-4")
      }
    >
      {/* В свёрнутом рейле навигация остаётся доступной иконками (T407) */}
      {collapsed && (
        <div className="flex flex-1 flex-col items-center gap-1.5 pt-1">
            {PRIMARY_NAV.map((item) => (
              <button
                key={item.label}
                onClick={() => onOpenPage(item.id as Parameters<typeof onOpenPage>[0])}
                title={item.label}
                aria-label={item.label}
                className="relative w-7 h-7 rounded-md border border-edge bg-panel-2/60 text-sm flex items-center justify-center hover:border-accent-2/50 hover:bg-panel-2"
              >
                {item.icon}
                {item.id === "clone" && chiefAttention > 0 && (
                  <span
                    aria-hidden="true"
                    className="absolute -top-1.5 -right-1.5 rounded-full bg-accent-2 px-1 text-[0.625rem] font-semibold leading-4 text-white"
                  >
                    {chiefAttention}
                  </span>
                )}
              </button>
            ))}
            <div className="my-1 h-px w-6 bg-edge" aria-hidden="true" />
            {MORE_NAV.map((item) => (
              <button
                key={item.id}
                onClick={() => onOpenPage(item.id)}
                title={item.label}
                aria-label={item.label}
                className="w-7 h-7 rounded-md border border-edge bg-panel-2/60 text-sm flex items-center justify-center hover:border-accent-2/50 hover:bg-panel-2"
              >
                {item.icon}
              </button>
            ))}
            <button
              onClick={() =>
                setThemeMode(
                  themeMode === "dark" ? "light" : themeMode === "light" ? "system" : "dark",
                )
              }
              title={`Тема: ${THEME_LABEL[themeMode]} (${THEME_NEXT[themeMode]})`}
              aria-label={`Переключить тему (сейчас: ${THEME_LABEL[themeMode]})`}
              className="w-7 h-7 rounded-md border border-edge bg-panel-2/60 text-sm flex items-center justify-center hover:border-accent-2/50 hover:bg-panel-2"
            >
              {THEME_ICON[themeMode]}
            </button>
        </div>
      )}
      <div className={collapsed ? "hidden" : "space-y-4 overflow-y-auto overflow-x-hidden min-h-0 flex-1"}>
      {/* T030: штамп сборки перенесён из UI в console.info (уточнение владельца
          04.11: строка «сборка …» на экране лишняя) — если в консоли не последняя
          дата, Safari держит старый бандл: нужно Cmd+Shift+R. */}
      <div className="flex items-start justify-between gap-2">
        <h1 className="text-lg font-semibold">Личный ассистент</h1>
        <div className="flex items-center gap-1.5 shrink-0">
          {/* Полная дата-время последнего обновления — в подсказке при наведении
              на зелёную пиктограмму статуса; в строке виден только тикающий возраст. */}
          <span
            title={
              contextStale
                ? "Данные устарели: последнее обновление " +
                  (lastUpdate ? relAge(lastUpdate, now) : "неизвестно") +
                  ". Нажмите ⟳, чтобы собрать заново."
                : wsAlive
                  ? "Данные (дайджесты/знания) свежие, обновление по WebSocket."
                  : "Данные свежие, но WebSocket-соединение временно прервано — обновление идёт опросом."
            }
            className={
              "h-2 w-2 rounded-full shrink-0 cursor-help " +
              (contextStale
                ? "bg-rose-400"
                : wsAlive
                  ? "bg-emerald-400"
                  : "bg-amber-400")
            }
          />
          <span className="text-[0.75rem] text-muted tabular-nums whitespace-nowrap">
            {lastUpdate ? relAge(lastUpdate, now) : "…"}
          </span>
          <button
            onClick={async () => {
              setHarvesting(true);
              setHarvestNote(null);
              try {
                await runHarvest();
              } catch {
                setHarvestNote("нет соединения");
                setHarvesting(false);
              }
            }}
            disabled={harvesting}
            title="Собрать дайджесты и знания заново"
            className="ml-1 text-xs hover:text-accent-2 transition-colors disabled:opacity-40"
          >
            {harvesting ? "…" : "⟳"}
          </button>
        </div>
      </div>
      {harvestNote && <div className="text-xs text-muted">{harvestNote}</div>}

      {/* Честный статус: кто и реально ли работает */}
      <div className="rounded-lg border border-edge bg-panel-2/70 px-3 py-2 text-xs space-y-1">
        <div className="flex items-center gap-1.5">
          <span
            className={
              "h-2 w-2 rounded-full shrink-0 " +
              (agentAlive ? "bg-emerald-400 animate-pulse" : "bg-amber-400")
            }
            title={
              health?.agent_last_seen != null
                ? `последняя активность агента: ${fmtAgoSec(health.agent_last_seen)} (на связи — heartbeat моложе 10 мин)`
                : "агент ещё ни разу не проявлялся"
            }
          />
          <span className={agentAlive ? "text-text font-medium" : "text-warn"}>
            {agentAlive
              ? "ИИ-агент на связи — следит за очередью"
              : "ИИ-агент не на связи"}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted">
          <span>открыто: <span className="text-accent-2 font-semibold">
            {health?.open_tasks ?? openCount}
          </span></span>
          <span>в работе: <span className="font-semibold text-text">{workInProgress}</span></span>
        </div>
        {stuckTotal > 0 && (
          <button
            onClick={() => onOpenPage("diagnostics")}
            title={`Подозрения на зависание — ${stuckDetail}. Открыть диагностику`}
            className="flex items-center gap-1.5 rounded-md border border-bad/40 bg-bad/10 px-2 py-1 text-left text-bad transition-colors hover:bg-bad/20"
          >
            <span aria-hidden="true">⏸</span>
            <span className="font-semibold">зависло: {stuckTotal}</span>
            <span className="truncate text-bad/80">{stuckDetail}</span>
          </button>
        )}
        {health && !health.agent_alive && health.open_tasks > 0 && (
          <div className="text-bad">
            ⚠ есть открытые задачи, но никто их сейчас не берёт
          </div>
        )}
        <details className="pt-1">
          <summary
            className="cursor-pointer select-none list-none text-[0.75rem] text-muted hover:text-text"
            title="Запущенные слоты агентов и занятость — раскрыть"
          >
            Агенты · запущено {agentSlots} · занято {agentActive} ▾
          </summary>
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {health ? ["claude", "codex", "opencode", "gpt-oss"].map((name) => {
              const info = health?.orchestrator?.agents?.[name];
              const count = info?.alive_slots?.length ?? 0;
              const active = info?.active ?? 0;
              return (
                <span
                  key={name}
                  className="inline-flex items-center gap-1 rounded-md border border-edge bg-panel px-2 py-1 text-[0.75rem]"
                  title={`${AGENT_LABELS[name]}: запущено ${count}, решает задач ${active}`}
                >
                  <span className={`h-1.5 w-1.5 rounded-full ${count ? "bg-emerald-400" : "bg-muted/50"}`} />
                  <span className={count ? "text-text" : "text-muted"}>{AGENT_LABELS[name]}</span>
                  <span className="font-semibold tabular-nums">×{count}</span>
                  <span className="text-muted">· {active} занято</span>
                </span>
              );
            }) : <span className="text-[0.75rem] text-muted">Статус циклов недоступен</span>}
          </div>
        </details>

        {/* Активные аренды: агент, задача, время claim и длительность. */}
        {(() => {
          const leases = Object.entries(health?.leases ?? {}).filter(
            ([, l]) => l.agent && !l.stale,
          );
          return (
            <div className="pt-1">
              <div className="mb-1 text-[0.6875rem] uppercase tracking-wide text-muted/80">
                Сейчас в работе · {leases.length}
              </div>
              {leases.length ? (
                <div className="space-y-1.5">
                  {leases.map(([tid, lease]) => {
                    const task = tasks.find((item) => item.id === tid);
                    const summary = taskPreview(task);
                    const label = AGENT_LABELS[lease.agent ?? ""] ?? lease.agent;
                    return (
                      <div key={tid} className="rounded-md border border-amber-400/20 bg-amber-400/5 px-2 py-1.5">
                        <div className="flex items-start justify-between gap-2">
                          <button
                            className="min-w-0 text-left text-amber-200 hover:text-amber-100"
                            onClick={() => onOpenTask(tid)}
                            title={`${tid} · открыть задачу`}
                          >
                            <span className="font-semibold">{label}</span>
                            <span className="text-muted"> · {shortTaskId(tid)}</span>
                            {summary && <span className="mt-0.5 block truncate text-text/90">{summary}</span>}
                          </button>
                        </div>
                        <div className="mt-0.5 text-[0.6875rem] text-muted min-w-0 truncate">
                          взял {fmtClaimDate(lease.started)} · решается {fmtElapsed(lease.started, now)}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="text-[0.75rem] text-muted">Пока никто не взял задачу.</div>
              )}
            </div>
          );
        })()}
      </div>

      {/* Основная навигация (фаза B3): ключевые направления — первый уровень,
          служебные разделы — в меню «Ещё»; компактный индикатор агентов (фаза C). */}
      <nav aria-label="Разделы ассистента" className="space-y-1">
        {PRIMARY_NAV.map((item) => (
            <button
              key={item.label}
              onClick={() => onOpenPage(item.id as Parameters<typeof onOpenPage>[0])}
              title={item.label}
              className="flex w-full min-w-0 items-center gap-2.5 px-2.5 py-2 rounded-lg border border-edge bg-surface/50 text-sm text-text transition-colors hover:border-accent-2/40 hover:bg-panel-2"
            >
              <span aria-hidden="true" className="shrink-0">{item.icon}</span>
              <span className="truncate">{item.label}</span>
              {item.id === "clone" && chiefAttention > 0 && (
                <span className="ml-auto shrink-0 rounded-md bg-accent-2/20 px-1.5 text-[0.6875rem] font-semibold tabular-nums text-text">
                  {chiefAttention}
                </span>
              )}
              {item.id === null && openCount > 0 && (
                <span className="ml-auto shrink-0 rounded-md border border-edge bg-panel-2/60 px-1.5 text-[0.6875rem] tabular-nums text-muted">
                  {openCount}
                </span>
              )}
            </button>
        ))}
        {/* «Агенты» — один пункт из PRIMARY_NAV выше (уточнение владельца 15.11,
            T1007: дублирующий индикатор «Агенты: X работают · Y доступно» убран,
            живые счётчики — в статус-блоке и разделе «Агенты») */}
        <details className="pt-0.5">
          <summary
            className="cursor-pointer select-none list-none flex items-center gap-2.5 px-2.5 py-1.5 rounded-lg text-sm text-muted hover:text-text"
            title="Служебные разделы"
          >
            <span aria-hidden="true">⋯</span> Ещё ▾
          </summary>
          <div className="mt-1 space-y-1">
            {MORE_NAV.map((item) => (
              <button
                key={item.id}
                onClick={() => onOpenPage(item.id)}
                title={item.label}
                className="flex w-full min-w-0 items-center gap-2.5 px-2.5 py-2 rounded-lg border border-edge bg-surface/50 text-sm text-text transition-colors hover:border-accent-2/40 hover:bg-panel-2"
              >
                <span aria-hidden="true" className="shrink-0">{item.icon}</span>
                <span className="truncate">{item.label}</span>
              </button>
            ))}
          </div>
        </details>
      </nav>

      {/* Контекстная часть (фаза B4): закреплённые и недавние задачи */}
      {(pinnedTasks.length > 0 || recentTasks.length > 0) && (
        <section aria-label="Закреплённые и недавние задачи" className="space-y-2">
          {pinnedTasks.length > 0 && (
            <div>
              <h2 className="mb-1 text-xs uppercase tracking-wider text-muted">
                Закреплённые
              </h2>
              {pinnedTasks.map((t) => (
                <div key={t.id} className="group flex min-w-0 items-center gap-1">
                  <button
                    onClick={() => onOpenTask(t.id)}
                    className="min-w-0 flex-1 truncate rounded-md px-2 py-1 text-left text-xs text-text hover:bg-panel-2/70"
                    title={t.title || t.text}
                  >
                    📌 {(t.title ?? t.text ?? "").trim().slice(0, 60) || t.id}
                  </button>
                  <button
                    onClick={() => togglePinned(t.id)}
                    title="Открепить"
                    aria-label={`Открепить ${t.id}`}
                    className="shrink-0 px-1 text-xs text-muted hover:text-bad"
                  >
                    ✕
                  </button>
                </div>
              ))}
            </div>
          )}
          {recentTasks.length > 0 && (
            <div>
              <h2 className="mb-1 text-xs uppercase tracking-wider text-muted">
                Недавние
              </h2>
              {recentTasks.map((t) => (
                <div key={t.id} className="group flex min-w-0 items-center gap-1">
                  <button
                    onClick={() => onOpenTask(t.id)}
                    className={
                      "min-w-0 flex-1 truncate rounded-md px-2 py-1 text-left text-xs hover:bg-panel-2/70 " +
                      (selected === t.id ? "text-accent-2" : "text-text")
                    }
                    title={t.title || t.text}
                  >
                    {(t.title ?? t.text ?? "").trim().slice(0, 60) || t.id}
                  </button>
                  <button
                    onClick={() => togglePinned(t.id)}
                    title="Закрепить задачу"
                    aria-label={`Закрепить ${t.id}`}
                    className="shrink-0 px-1 text-xs text-muted opacity-0 transition-opacity group-hover:opacity-100 hover:text-accent-2"
                  >
                    ★
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* Настройки представления (фазы D3/D5/G): масштаб текста и плотность */}
      <section aria-label="Настройки представления" className="space-y-1.5">
        <label className="flex items-center gap-2 text-xs text-muted">
          <span className="shrink-0">Масштаб</span>
          <select
            value={scale}
            onChange={(e) => setScale(Number(e.target.value) as 90 | 100 | 110 | 125)}
            className="min-w-0 flex-1 text-xs"
            title="Масштаб текста интерфейса"
          >
            <option value={90}>90%</option>
            <option value={100}>100%</option>
            <option value={110}>110%</option>
            <option value={125}>125%</option>
          </select>
        </label>
        <div
          role="group"
          aria-label="Плотность списков"
          className="grid w-full grid-cols-2 overflow-hidden rounded-lg border border-edge bg-surface/50"
        >
          {(["comfortable", "compact"] as const).map((d) => (
            <button
              key={d}
              onClick={() => setDensity(d)}
              aria-pressed={density === d}
              title={d === "comfortable" ? "Свободная компоновка" : "Больше задач на экране"}
              className={
                "flex h-8 items-center justify-center text-xs transition-colors " +
                (density === d ? "bg-panel-2 font-medium text-text" : "text-muted hover:text-text")
              }
            >
              {d === "comfortable" ? "Свободно" : "Компактно"}
            </button>
          ))}
        </div>
        <div
          role="group"
          aria-label="Тема интерфейса"
          className="grid w-full grid-cols-3 overflow-hidden rounded-lg border border-edge bg-surface/50"
        >
          {(["dark", "light", "system"] as const).map((m) => (
            <button
              key={m}
              onClick={() => setThemeMode(m)}
              aria-pressed={themeMode === m}
              title={`Тема: ${THEME_LABEL[m]}`}
              className={
                "flex h-9 min-w-0 items-center justify-center gap-1 px-1 text-xs transition-colors " +
                (themeMode === m
                  ? "bg-panel-2 font-medium text-text"
                  : "text-muted hover:text-text")
              }
            >
              <span aria-hidden="true">{THEME_ICON[m]}</span>
              <span className="truncate">{THEME_LABEL[m].replace(" тема", "")}</span>
            </button>
          ))}
        </div>
      </section>

      <section>
        <h2 className="text-xs uppercase tracking-wider text-muted mb-2">
          В курсе (дайджесты)
        </h2>
        <div className="space-y-1">
          {context.map((c) => (
            <button
              key={c.file}
              onClick={() => openDoc(c)}
              className={`w-full text-left px-2.5 py-2 rounded-lg border text-sm transition-colors ${
                open?.file === c.file
                  ? "border-accent bg-panel-2"
                  : "border-edge bg-surface/50 hover:border-accent-2/40"
              }`}
            >
              <div className="truncate">
                {c.title ?? c.file.replace(/\.md$/, "").replace(/-/g, " ")}
              </div>
              <div className="text-xs text-muted line-clamp-2">{c.body}</div>
            </button>
          ))}
          {context.length === 0 && (
            <div className="text-xs text-muted px-2">
              Дайджестов от harvest ещё нет. Запустите сбор кнопкой ⟳ вверху —
              а обзор текущей работы ассистента виден в блоке статуса выше.
            </div>
          )}
        </div>
        {open && (
          <div className="mt-2 rounded-lg border border-edge bg-surface p-2 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
            {content || "…"}
          </div>
        )}
      </section>
      </div>
      {/* Кнопка сворачивания/разворота — в самом низу панели (уточнение
          владельца, T417; была в шапке — T033) */}
      <div className={"flex shrink-0 pt-2 " + (collapsed ? "justify-center" : "justify-end")}>
        <button
          onClick={() => setCollapsed((c) => !c)}
          title={collapsed ? "Развернуть панель контекста" : "Свернуть панель контекста"}
          aria-label={collapsed ? "Развернуть панель контекста" : "Свернуть панель контекста"}
          className="px-1.5 py-0.5 rounded-md border border-edge text-muted hover:text-text hover:border-accent-2/40 text-xs"
        >
          {collapsed ? "»" : "«"}
        </button>
      </div>
    </aside>
  );
}
