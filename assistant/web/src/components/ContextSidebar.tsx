import { useEffect, useRef, useState } from "react";
import {
  getContext,
  getHealth,
  readContext,
  runHarvest,
  searchContext,
} from "../api";
import type { Health } from "../api";
import type { ContextDoc, Task } from "../types";
import { parseTs } from "../utils";
import Markdown from "./Markdown";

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

/** Убрать из сниппета хвосты markdown-разметки («##», «**», «- [ ]»), чтобы
 *  строка-превью поиска читалась как текст, а не как исходник. */
function cleanMd(s: string): string {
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

export default function ContextSidebar({
  tasks,
  onOpenTask,
}: {
  tasks: Task[];
  /** T030: хит поиска-задача открывает просмотр задачи (панель деталей). */
  onOpenTask: (id: string) => void;
}) {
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
  // Блок «Типизированные (навыки)» перенесён в отдельное окно SkillsPanel
  // (кнопка «🧩 Навыки» внизу слева, как «Знания»/«Диагностика»/«Подключения»).
  const [open, setOpen] = useState<ContextDoc | null>(null);
  const [content, setContent] = useState("");
  const [harvesting, setHarvesting] = useState(false);
  const [harvestNote, setHarvestNote] = useState<string | null>(null);
  const [lastUpdate, setLastUpdate] = useState<Date | null>(null);
  const [wsAlive, setWsAlive] = useState(false);
  const [health, setHealth] = useState<Health | null>(null);
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<Awaited<ReturnType<typeof searchContext>>>([]);
  const [searchBusy, setSearchBusy] = useState(false);
  // Safari/IME: true, пока идёт композиция ввода (см. onCompositionStart обработчик)
  const composingRef = useRef(false);
  // Просмотр содержимого найденного результата (T048): поиск находил файлы,
  // но посмотреть их было негде — по клику на хит открываем preview.
  const [preview, setPreview] = useState<{
    title: string;
    kind: string;
    path: string;
    content: string;
  } | null>(null);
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

  const runSearch = async (q: string) => {
    setQuery(q);
    if (!q.trim()) {
      setHits([]);
      setSearchBusy(false);
      return;
    }
    setSearchBusy(true);
    try {
      setHits(await searchContext(q));
    } catch {
      setHits([]);
    } finally {
      setSearchBusy(false);
    }
  };

  return (
    <aside
      className={
        "border-r border-edge bg-panel flex flex-col min-h-0 shrink-0 overflow-hidden " +
        (collapsed ? "w-11 p-2" : "w-72 p-4")
      }
    >
      {/* Кнопка сворачивания/разворота — всегда видна (T033: сайдбар должен
          скрываться; фиксированная ширина не даёт ему съедать пол-экрана) */}
      <div className={"flex shrink-0 " + (collapsed ? "justify-center" : "justify-end")}>
        <button
          onClick={() => setCollapsed((c) => !c)}
          title={collapsed ? "Развернуть панель контекста" : "Свернуть панель контекста"}
          className="px-1.5 py-0.5 rounded-md border border-edge text-muted hover:text-text hover:border-accent-2/40 text-xs"
        >
          {collapsed ? "»" : "«"}
        </button>
      </div>
      <div className={collapsed ? "hidden" : "space-y-4 overflow-auto min-h-0"}>
      <div className="relative">
      <input
        value={query}
        name="context_search"
        onChange={(e) => {
          // Safari + кириллический IME: ввод идёт через composition, а не посимвольно.
          // Не запускаем поиск и не трогаем value посреди композиции — иначе
          // управляемый input сбрасывает часть набранного текста (T048).
          if (composingRef.current) return;
          runSearch(e.target.value);
        }}
        onCompositionStart={() => {
          composingRef.current = true;
        }}
        onCompositionEnd={(e) => {
          composingRef.current = false;
          runSearch((e.target as HTMLInputElement).value);
        }}
        placeholder="Поиск по задачам, результатам, контексту и знаниям"
        className="w-full rounded-lg border border-edge bg-surface px-2.5 py-1.5 pr-8 text-sm"
        aria-label="Поиск по задачам, результатам, контексту и знаниям"
      />
      {query && (
        <button
          onClick={() => { setQuery(""); setHits([]); }}
          title="Очистить поиск"
          aria-label="Очистить поиск"
          className="absolute right-2 top-1/2 -translate-y-1/2 w-5 h-5 rounded-full border border-edge text-muted hover:text-text hover:border-accent-2/60 flex items-center justify-center text-[10px] leading-none bg-surface"
        >✕</button>
      )}
      </div>
      {/* T030: штамп сборки — если здесь не последняя дата, Safari держит
          старый бандл: нужно Cmd+Shift+R. */}
      <div className="text-[10px] text-muted text-right -mt-3 mb-1 select-none">
        сборка 01.11 · 17:14
      </div>
      {/* Состояния поиска (T048): раньше при отсутствии совпадений ничего не
          показывалось («ничего не происходит») — теперь видно «ищем…»,
          «нужно 2+ символа» и «ничего не нашлось». */}
      {searchBusy && (
        <div className="text-xs text-muted">⏳ ищем по контексту и знаниям…</div>
      )}
      {!searchBusy &&
        query.trim().length > 0 &&
        query.trim().length < 2 && (
          <div className="text-xs text-muted">— нужно не меньше 2 символов —</div>
        )}
      {!searchBusy &&
        query.trim().length >= 2 &&
        hits.length === 0 && (
          <div className="text-xs text-muted rounded-lg border border-edge bg-panel-2/50 p-2">
            — ничего не нашлось в контексте, знаниях, инбоксе и навыках —
          </div>
        )}
      {hits.length > 0 && (
        <section>
          <h2 className="text-xs uppercase tracking-wider text-muted mb-2">
            Релевантный контекст
          </h2>
          <div className="space-y-1">
            {hits.map((hit) => (
              <button
                key={hit.path}
                onClick={() => {
                  // T030: хит-задача — открываем просмотр задачи, а не файл
                  if (hit.kind === "task" && hit.task_id) {
                    onOpenTask(hit.task_id);
                    return;
                  }
                  setPreview({
                    title: hit.title,
                    kind: hit.kind,
                    path: hit.path,
                    content: "⏳ читаю…",
                  });
                  readContext(hit.path)
                    .then((r) =>
                      setPreview((pv) =>
                        pv && pv.path === hit.path
                          ? { ...pv, content: r.content || "«нет содержимого»" }
                          : pv,
                      ),
                    )
                    .catch(() =>
                      setPreview((pv) =>
                        pv && pv.path === hit.path
                          ? { ...pv, content: hit.snippet || "не удалось прочитать" }
                          : pv,
                      ),
                    );
                }}
                title={
                  hit.kind === "task"
                    ? "Клик — открыть просмотр задачи"
                    : "Клик — открыть содержимое"
                }
                className={`block w-full text-left rounded-lg border p-2 transition-colors ${
                  hit.kind === "task"
                    ? "border-sky-400/30 bg-sky-500/10 hover:border-sky-400/60"
                    : preview?.path === hit.path
                      ? "border-accent bg-panel-2"
                      : "border-edge bg-surface/50 hover:border-accent-2/40"
                }`}
              >
                <div className="text-sm truncate">
                  {hit.kind === "task"
                    ? "📋"
                    : hit.kind === "knowledge"
                      ? "🧠"
                      : hit.kind === "skill"
                        ? "🧩"
                        : "📄"}{" "}
                  {hit.title}
                </div>
                {/* Жёсткая высота сниппета: даже если line-clamp не сработает
                    (Safari), длинные URL/строки не разъедут карточки — обрезка
                    по max-h + перенос слов. */}
                {/* T030: сниппет — жёсткий 2-строчный кламп инлайн-стилями
                    (webkit-префиксы работают в Safari всегда, не зависят от
                    сгенерированных классов), нулевые внутренние отступы. */}
                <div
                  className="text-xs text-muted overflow-hidden break-words"
                  style={{
                    display: "-webkit-box",
                    WebkitLineClamp: 2,
                    WebkitBoxOrient: "vertical",
                    maxHeight: "2.7em",
                    lineHeight: "1.35",
                    padding: 0,
                    margin: 0,
                    textAlign: "left",
                    wordBreak: "break-word",
                  }}
                >
                  {cleanMd(hit.snippet) || hit.title}
                </div>
              </button>
            ))}
          </div>
          <div className="text-[11px] text-muted mt-1">
            📋 клик по задаче — открыть её просмотр; остальные — содержимое файла
          </div>
        </section>
      )}
      {preview && (
        <section className="rounded-lg border border-edge bg-panel-2/60 p-2 text-xs">
          <div className="flex items-center justify-between gap-2 text-muted mb-1">
            <span className="truncate">
              {preview.kind === "knowledge"
                ? "🧠"
                : preview.kind === "skill"
                  ? "🧩"
                  : "📄"}{" "}
              {preview.title}
              <span className="text-[10px] ml-1 opacity-70">{preview.path}</span>
            </span>
            <button
              onClick={() => setPreview(null)}
              title="Закрыть предпросмотр"
              className="shrink-0 text-muted hover:text-text"
            >
              ✕
            </button>
          </div>
          {/* Превью T048: контент рендерим настоящим Markdown, а не сырым
              исходником — «##», «**», «- [ ]» больше не видны как кракозябры. */}
          <div className="max-h-96 overflow-auto rounded-md border border-edge/70 bg-surface/60 p-2 text-[13px] text-text">
            <Markdown text={preview.content} />
          </div>
        </section>
      )}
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
          <span>
            движок решений: {health?.engine_ready
              ? <span className="font-semibold text-text">{health.exec_roles} исполнителя</span>
              : <span className="text-warn">выключен</span>}
          </span>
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
                        <div className="mt-0.5 text-[10px] text-muted">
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
                {c.file.replace(/\.md$/, "").replace(/-/g, " ")}
              </div>
              <div className="text-xs text-muted line-clamp-2">{c.body}</div>
            </button>
          ))}
          {context.length === 0 && (
            <div className="text-xs text-muted px-2">
              Пока пусто — дайджесты появятся после сбора (⟳ вверху)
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
    </aside>
  );
}
