import { useEffect, useState, type ReactNode } from "react";
import { getContext, getHealth, readContext, runHarvest } from "../api";
import type { Health } from "../api";
import type { ContextDoc, Task } from "../types";
import { parseTs } from "../utils";
import { useTheme, type ThemeMode } from "../hooks/useTheme";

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

/** Пункты навигации по служебным окнам (T407): раньше это были плавающие
 *  кнопки fixed-оверлеями внизу слева; теперь — регулярный блок навигации
 *  в сайдбаре (и иконки в свёрнутом рейле). Поиск (T417) — тоже пункт меню
 *  вместо прежнего отдельного блока «Поиск по ассистенту…». */
export const WINDOW_NAV: Array<{
  id: "settings" | "diagnostics" | "knowledge" | "skills" | "docs" | "search";
  icon: string;
  label: string;
}> = [
  { id: "search", icon: "🔎", label: "Поиск" },
  { id: "knowledge", icon: "🧠", label: "Знания" },
  { id: "skills", icon: "🧩", label: "Скилы" },
  { id: "settings", icon: "⚙", label: "Подключения" },
  { id: "diagnostics", icon: "🩺", label: "Диагностика" },
  { id: "docs", icon: "📖", label: "Документация" },
];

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
  onOpenTask,
  onOpenWindow,
}: {
  tasks: Task[];
  /** T030: хит поиска-задача открывает просмотр задачи (панель деталей). */
  onOpenTask: (id: string) => void;
  /** T407: открыть служебное окно (Подключения/Диагностика/Знания/Скилы). */
  onOpenWindow: (
    w: "settings" | "diagnostics" | "knowledge" | "skills" | "docs" | "search",
  ) => void;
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
    refresh();    const ws = new WebSocket(`ws://${location.host}/ws/tasks`);
    ws.onopen = () => setWsAlive(true);
    ws.onclose = () => setWsAlive(false);
    ws.onerror = () => setWsAlive(false);
    ws.onmessage = (ev) => {
      const e = JSON.parse(ev.data);
      if (e.type === "harvest:done") {
        setHarvesting(false);
        setHarvestNote(e.ok ? "Обновлено ✓" : "Ошибка сбора (см. лог)");
        refresh();
      } else if (e.type === "context:changed" || e.type === "knowledge:changed") {
        // watcher заметил правку state/context|knowledge — обновляем мгновенно
        refresh();
      }
    };
    // регулярный запасной опрос, если WS-событие потерялось
    const timer = window.setInterval(refresh, 60_000);
    // часовой тик: штамп «обновлено … с назад» двигается каждую секунду
    const ticker = window.setInterval(() => setNow(new Date()), 1_000);
    return () => {
      closed = true;
      ws.close();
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
            {WINDOW_NAV.map((item) => (
              <button
                key={item.id}
                onClick={() => onOpenWindow(item.id)}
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
          <span className="text-[11px] text-muted tabular-nums whitespace-nowrap">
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
          {health && health.agent_last_seen != null && (
            <span className="text-muted/80" title="Когда агент последний раз отправлял heartbeat">
              heartbeat {fmtAgoSec(health.agent_last_seen)}
            </span>
          )}
        </div>
        {health && !health.agent_alive && health.open_tasks > 0 && (
          <div className="text-bad">
            ⚠ есть открытые задачи, но никто их сейчас не берёт
          </div>
        )}
        <div className="pt-1">
          <div className="mb-1 text-[10px] uppercase tracking-wide text-muted/80">
            Запущенные агенты · занято задач
          </div>
          <div className="flex flex-wrap gap-1.5">
            {health ? ["claude", "codex", "opencode"].map((name) => {
              const info = health?.orchestrator?.agents?.[name];
              const count = info?.alive_slots?.length ?? 0;
              const active = info?.active ?? 0;
              return (
                <span
                  key={name}
                  className="inline-flex items-center gap-1 rounded-md border border-edge bg-panel px-2 py-1 text-[11px]"
                  title={`${AGENT_LABELS[name]}: запущено ${count}, решает задач ${active}`}
                >
                  <span className={`h-1.5 w-1.5 rounded-full ${count ? "bg-emerald-400" : "bg-muted/50"}`} />
                  <span className={count ? "text-text" : "text-muted"}>{AGENT_LABELS[name]}</span>
                  <span className="font-semibold tabular-nums">×{count}</span>
                  <span className="text-muted">· {active} занято</span>
                </span>
              );
            }) : <span className="text-[11px] text-muted">Статус циклов недоступен</span>}
          </div>
        </div>

        {/* Активные аренды: агент, задача, время claim и длительность. */}
        {(() => {
          const leases = Object.entries(health?.leases ?? {}).filter(
            ([, l]) => l.agent && !l.stale,
          );
          return (
            <div className="pt-1">
              <div className="mb-1 text-[10px] uppercase tracking-wide text-muted/80">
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
                        <div className="mt-0.5 text-[10px] text-muted min-w-0 truncate">
                          взял {fmtClaimDate(lease.started)} · решается {fmtElapsed(lease.started, now)}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="text-[11px] text-muted">Пока никто не взял задачу.</div>
              )}
            </div>
          );
        })()}
      </div>

      {/* Навигация по служебным окнам + переключатель темы (T407) */}
      <section>
        <h2 className="text-xs uppercase tracking-wider text-muted mb-2">
          Разделы
        </h2>
        <nav className="grid grid-cols-2 gap-1.5" aria-label="Разделы ассистента">
          {WINDOW_NAV.map((item) => (
            <button
              key={item.id}
              onClick={() => onOpenWindow(item.id)}
              title={item.label}
              className="flex min-w-0 items-center gap-2 px-2.5 py-2 rounded-lg border border-edge bg-surface/50 text-sm text-text hover:border-accent-2/40 hover:bg-panel-2 transition-colors"
            >
              <span aria-hidden="true" className="shrink-0">{item.icon}</span>
              <span className="truncate">{item.label}</span>
            </button>
          ))}
        </nav>
        <div
          role="group"
          aria-label="Тема интерфейса"
          className="mt-1.5 grid w-full grid-cols-3 overflow-hidden rounded-lg border border-edge bg-surface/50"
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
