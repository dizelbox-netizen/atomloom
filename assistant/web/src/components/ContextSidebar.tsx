import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  getContext,
  getHealth,
  getSkill,
  listSkills,
  patchSkill,
  readContext,
  renameSkill,
  runHarvest,
  runSkill,
  searchContext,
  stopTask,
} from "../api";
import type { Health, SkillDoc } from "../api";
import type { ContextDoc, Task } from "../types";
import { fmtMskDate } from "../utils";
import Markdown from "./Markdown";

/** Дата и время с точностью до секунды (МСК): «17.10.2026 12:34:56». */
function fmtDT(d: Date): string {
  return fmtMskDate(d);
}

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
  const [skills, setSkills] = useState<SkillDoc[]>([]);
  const [openSkill, setOpenSkill] = useState<SkillDoc | null>(null);
  // Форма шаблона навыка (T030): тело задачи + настройки запуска
  // (включаемость, режим, расписание). Хранится в skill.md навыка.
  const [skillForm, setSkillForm] = useState<{
    name: string;
    text: string;
    enabled: boolean;
    run_mode: "manual" | "schedule";
    schedule_text: string;
    duration_min: string;
    until: string;
    update_interval_min: string;
  } | null>(null);
  const [savingSkill, setSavingSkill] = useState(false);
  const [skillMsg, setSkillMsg] = useState<string | null>(null);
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
      // типизированные задачи (навыки) — отдельной группой в левой панели
      listSkills()
        .then((s) => {
          if (!closed) setSkills(s);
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
      } else if (e.type === "skill:updated") {
        // навык создан/изменён (композер или PATCH) — сразу обновляем список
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

  useEffect(() => {
    if (!openSkill) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpenSkill(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [openSkill]);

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

  const openSkillDoc = (name: string) => {
    getSkill(name)
      .then((s) => {
        setOpenSkill(s);
        // параметры шаблона (T030) — из skill.md, а не из задачи
        setSkillForm({
          name: s.name,
          text: s.text || "",
          enabled: s.enabled !== false,
          run_mode: s.run_mode === "schedule" ? "schedule" : "manual",
          schedule_text: s.schedule_text || "",
          duration_min: s.duration_min ? String(s.duration_min) : "",
          until: (s.until || "").slice(0, 16),
          update_interval_min: s.update_interval_min
            ? String(s.update_interval_min)
            : "",
        });
      })
      .catch(() => {
        setOpenSkill(null);
        setSkillForm(null);
      });
    setSkillMsg(null);
  };

  const saveSkill = async (name: string) => {
    const f = skillForm;
    if (!f) return;
    setSavingSkill(true);
    setSkillMsg(null);
    try {
      // переименование (T043): изменено имя — сначала переносим навык целиком
      let cur = openSkill;
      const newName = (f.name || "").trim();
      const renamed = Boolean(newName && newName !== name && cur);
      if (renamed) cur = await renameSkill(cur!.name, newName);
      // правка шаблона — уже по актуальному имени
      const sk = await patchSkill((cur ?? openSkill)!.name, {
        text: f.text,
        enabled: f.enabled,
        run_mode: f.run_mode,
        schedule_text: f.run_mode === "schedule" ? f.schedule_text.trim() : "",
        duration_min: f.duration_min ? Number(f.duration_min) : 0,
        until: f.until || "",
        update_interval_min:
          f.run_mode === "schedule" && f.update_interval_min
            ? Number(f.update_interval_min)
            : 0,
      });
      setOpenSkill(sk);
      setSkillForm({
        name: sk.name,
        text: sk.text || "",
        enabled: sk.enabled !== false,
        run_mode: sk.run_mode === "schedule" ? "schedule" : "manual",
        schedule_text: sk.schedule_text || "",
        duration_min: sk.duration_min ? String(sk.duration_min) : "",
        until: (sk.until || "").slice(0, 16),
        update_interval_min: sk.update_interval_min
          ? String(sk.update_interval_min)
          : "",
      });
      setSkillMsg(renamed ? "✓ Сохранено (навык переименован)" : "✓ Сохранено");
      // по уточнению владельца (T050): сохранение закрывает окно редактирования
      setOpenSkill(null);
      setSkillForm(null);
    } catch (e) {
      setSkillMsg("✖ Не удалось сохранить: " + String((e as Error)?.message || e));
    } finally {
      setSavingSkill(false);
    }
  };

  const launchSkill = async (name: string) => {
    setSkillMsg(null);
    try {
      await runSkill(name);
      setSkillMsg("✓ Экземпляр задачи создан");
    } catch (e) {
      setSkillMsg("✖ " + String((e as Error)?.message || e));
    }
  };

  const openCount = tasks.filter(
    (t) => t.status === "open" || t.status === "in_progress",
  ).length;

  // Активные навыки показываем, архивный список скрыт по просьбе владельца (T048).
  const activeSkills = skills.filter((s) => s.enabled !== false);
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
        сборка 20.10 · 23:50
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
        <div className="text-muted">
          движок решений:{" "}
          {health?.engine_ready
            ? `${health.exec_roles} исполнителя`
            : "выключен — всё решает ИИ-агент"}
          {" · "}открыто: <span className="text-accent-2 font-semibold">
            {health?.open_tasks ?? openCount}
          </span>
          {" · "}в работе: <span className="font-semibold">{workInProgress}</span>
          {health && health.agent_last_seen != null && (
            <span className="text-muted/80">
              {" · "}агент: {fmtAgoSec(health.agent_last_seen)}
            </span>
          )}
        </div>
        {health && !health.agent_alive && health.open_tasks > 0 && (
          <div className="text-bad">
            ⚠ есть открытые задачи, но никто их сейчас не берёт
          </div>
        )}
        {/* Кто именно решает задачи прямо сейчас (живые аренды из health) */}
        {(() => {
          const leases = Object.entries(health?.leases ?? {}).filter(
            ([, l]) => l.agent && !l.stale,
          );
          if (!leases.length) return null;
          return (
            <div
              className="text-amber-200"
              title="Задачи в работе прямо сейчас: агент — задача"
            >
              ⚡ решают сейчас:{" "}
              {leases.map(([tid, l]) => `${l.agent} → ${tid}`).join(", ")}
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

      <section>
        <h2 className="text-xs uppercase tracking-wider text-muted mb-2">
          Типизированные (навыки)
        </h2>
        <div className="space-y-1">
          {activeSkills.map((s) => (
            <button
              key={s.name}
              onClick={() => openSkillDoc(s.name)}
              className={`w-full text-left px-2.5 py-2 rounded-lg border text-sm transition-colors ${
                openSkill?.name === s.name
                  ? "border-accent bg-panel-2"
                  : "border-edge bg-surface/50 hover:border-accent-2/40"
              }`}
            >
              <div className="truncate">
                🧩 {s.name}
                <span className="text-xs text-muted ml-1">
                  · {s.runs} прогон{s.runs === 1 ? "" : "ов"}
                </span>
              </div>
              {s.last && (
                <div className="text-xs text-muted line-clamp-1">
                  последний: {s.last}
                </div>
              )}
            </button>
          ))}
          {activeSkills.length === 0 && (
            <div className="text-xs text-muted px-2">
              Нет типизированных задач — создайте через «🧩 Навык»
            </div>
          )}
        </div>
        {openSkill && (
          <div className="mt-2 rounded-lg border border-edge bg-surface p-2 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
            <div className="text-muted mb-1">Контекст «как и что работать»:</div>
            {openSkill.skill}
            <div className="text-muted mt-2 mb-1">Накопленный опыт:</div>
            {openSkill.experience || "пока нет записей"}
          </div>
        )}
      </section>
      {openSkill &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            className="pointer-events-auto fixed inset-0 z-[9999] flex items-start justify-center bg-black/50 p-4 sm:p-6"
            onClick={() => setOpenSkill(null)}
          >
          <div
            className="pointer-events-auto relative w-full max-w-3xl rounded-xl border border-edge bg-panel p-4 shadow-xl max-h-[90vh] overflow-auto"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h3 className="text-base font-semibold">
                  🧩 {openSkill.name}
                </h3>
                <div className="text-xs text-muted">
                  {openSkill.runs} прогон{openSkill.runs === 1 ? "" : "ов"}
                </div>
              </div>
              <button
                onClick={() => setOpenSkill(null)}
                className="px-2 py-0.5 rounded-md border border-edge text-xs text-muted hover:text-text hover:border-accent-2/40"
                title="Закрыть"
              >
                ✕
              </button>
            </div>

            <div className="mt-3 grid gap-3">
              <div className="rounded-lg border border-edge bg-surface p-3 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
                <div className="text-muted mb-1">Контекст «как и что работать»:</div>
                {openSkill.skill}
                <div className="text-muted mt-2 mb-1">Накопленный опыт:</div>
                {openSkill.experience || "пока нет записей"}
              </div>

              {skillForm ? (
                <div className="rounded-lg border border-edge bg-panel-2 p-3 text-xs space-y-2">
                  <div className="text-muted">Шаблон задачи</div>
                  <label className="block">
                    <span className="text-muted">
                      Название навыка (смена имени перенесёт каталог и перепривяжет задачи)
                    </span>
                    <input
                      type="text"
                      spellCheck={false}
                      style={{ caretColor: "var(--color-text)" }}
                      value={skillForm.name}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, name: e.target.value })
                      }
                      placeholder="например «контроль очереди» — пробелы станут дефисами"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text outline-none focus:border-accent"
                    />
                  </label>
                  <label className="block">
                    <span className="text-muted">Что нужно сделать</span>
                    <textarea
                      rows={8}
                      autoFocus
                      spellCheck={false}
                      style={{ caretColor: "var(--color-text)" }}
                      value={skillForm.text}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, text: e.target.value })
                      }
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text outline-none focus:border-accent"
                    />
                  </label>
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={skillForm.enabled}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          enabled: e.target.checked,
                        })
                      }
                    />
                    Включён (планирование/запуск разрешены)
                  </label>
                  <label className="block">
                    <span className="text-muted">Режим запуска</span>
                    <select
                      value={skillForm.run_mode}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          run_mode: e.target.value as "manual" | "schedule",
                        })
                      }
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    >
                      <option value="manual">Вручную</option>
                      <option value="schedule">По расписанию</option>
                    </select>
                  </label>
                  {skillForm.run_mode === "schedule" && (
                    <label className="block">
                      <span className="text-muted">
                        Расписание (свободно: «каждый день в 10:00» или cron)
                      </span>
                      <input
                        type="text"
                        value={skillForm.schedule_text}
                        onChange={(e) =>
                          setSkillForm({
                            ...skillForm,
                            schedule_text: e.target.value,
                          })
                        }
                        placeholder="каждый день в 10:00"
                        className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                      />
                    </label>
                  )}
                  {skillForm.run_mode === "schedule" && (
                    <label className="block">
                      <span className="text-muted">
                        Интервал обновления, мин (фоновый процесс без cron)
                      </span>
                      <input
                        type="number"
                        min={1}
                        value={skillForm.update_interval_min}
                        onChange={(e) =>
                          setSkillForm({
                            ...skillForm,
                            update_interval_min: e.target.value,
                          })
                        }
                        placeholder="например 30"
                        className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                      />
                    </label>
                  )}
                  <label className="block">
                    <span className="text-muted">
                      Сколько должен выполняться, мин (0 — бессрочно)
                    </span>
                    <input
                      type="number"
                      min={0}
                      value={skillForm.duration_min}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          duration_min: e.target.value,
                        })
                      }
                      placeholder="например 1440 (сутки)"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    />
                  </label>
                  <label className="block">
                    <span className="text-muted">
                      Работать до (ГГГГ-ММ-ДД ЧЧ:ММ, пусто — бессрочно)
                    </span>
                    <input
                      type="text"
                      value={skillForm.until}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, until: e.target.value })
                      }
                      placeholder="2026-10-25 12:00"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    />
                  </label>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => saveSkill(openSkill.name)}
                      disabled={savingSkill}
                      className="px-2.5 py-1 rounded-md bg-accent text-white text-xs font-medium hover:bg-accent-2 disabled:opacity-40"
                    >
                      {savingSkill ? "…" : "Сохранить"}
                    </button>
                    <button
                      onClick={() => launchSkill(openSkill.name)}
                      disabled={savingSkill || openSkill.enabled === false}
                      className="px-2.5 py-1 rounded-md border border-edge text-xs font-medium hover:border-accent-2/40 hover:text-text disabled:opacity-40"
                      title="Создать экземпляр задачи из шаблона и решать в текущих процессах"
                    >
                      ▶ Запустить
                    </button>
                    {skillMsg && <span className="text-muted">{skillMsg}</span>}
                    <button
                      onClick={async () => {
                        setSavingSkill(true);
                        try {
                          const sk = await patchSkill(openSkill.name, {
                            enabled: openSkill.enabled === false,
                          });
                          setOpenSkill(sk);
                          setSkillForm((f) =>
                            f ? { ...f, enabled: sk.enabled !== false } : f,
                          );
                          setSkillMsg(
                            sk.enabled === false ? "✓ В архиве" : "✓ Активен",
                          );
                        } catch (e) {
                          setSkillMsg(
                            "✖ " + String((e as Error)?.message || e),
                          );
                        } finally {
                          setSavingSkill(false);
                        }
                      }}
                      disabled={savingSkill}
                      className="ml-auto px-2.5 py-1 rounded-md border border-edge text-muted text-xs font-medium hover:border-accent-2/40 hover:text-text disabled:opacity-40"
                      title={
                        openSkill.enabled === false
                          ? "Вернуть навык из архива"
                          : "Перенести навык в архив"
                      }
                    >
                      {openSkill.enabled === false
                        ? "↩ Из архива"
                        : "🗄 В архив"}
                    </button>
                  </div>
                </div>
              ) : (
                <div className="text-xs text-muted rounded-lg border border-edge bg-panel-2 p-2.5">
                  Не удалось загрузить шаблон навыка.
                </div>
              )}

              {/* Экземпляры навыка (T043): запущенные можно остановить здесь же */}
              {(() => {
                const inst = tasks
                  .filter((t) => t.skill === openSkill.name)
                  .sort(
                    (a, b) =>
                      (b.status === "in_progress" ? 1 : 0) -
                        (a.status === "in_progress" ? 1 : 0) ||
                      (b.created || "").localeCompare(a.created || ""),
                  );
                if (!inst.length) return null;
                const running = inst.filter(
                  (t) => t.status === "in_progress",
                );
                return (
                  <div className="rounded-lg border border-edge bg-panel-2 p-3 text-xs space-y-1.5">
                    <div className="flex items-center justify-between gap-2 text-muted">
                      <span>Задачи по навыку: {inst.length}</span>
                      <button
                        onClick={async () => {
                          setSkillMsg(null);
                          try {
                            await Promise.all(
                              running.map((t) => stopTask(t.id)),
                            );
                            setSkillMsg(
                              "✓ Остановлено: " +
                                running.map((t) => t.id).join(", "),
                            );
                          } catch (e) {
                            setSkillMsg(
                              "✖ " + String((e as Error)?.message || e),
                            );
                          }
                        }}
                        disabled={!running.length}
                        className="text-accent hover:underline disabled:opacity-40"
                        title="Остановить все запущенные экземпляры навыка"
                      >
                        {running.length
                          ? `⏹ остановить все (${running.length})`
                          : "запущенных нет"}
                      </button>
                    </div>
                    {inst.slice(0, 8).map((t) => (
                      <div key={t.id} className="flex items-center gap-2 min-w-0">
                        <span
                          className="flex-1 truncate"
                          title={t.id + "\n" + (t.text || "")}
                        >
                          {t.text?.split("\n")[0] || t.id}
                        </span>
                        <span className="text-muted shrink-0">
                          {t.status === "in_progress"
                            ? "⏳"
                            : t.status === "open"
                              ? "○"
                              : t.status === "done"
                                ? "✓"
                                : "▫"}
                        </span>
                        {t.status === "in_progress" && (
                          <button
                            onClick={async () => {
                              setSkillMsg(null);
                              try {
                                await stopTask(t.id);
                                setSkillMsg("✓ Остановлена: " + t.id);
                              } catch (e) {
                                setSkillMsg(
                                  "✖ " + String((e as Error)?.message || e),
                                );
                              }
                            }}
                            className="shrink-0 px-2 py-0.5 rounded border border-edge text-muted hover:text-text hover:border-bad/50"
                            title="Остановить задачу"
                          >
                            ⏹
                          </button>
                        )}
                      </div>
                    ))}
                    {inst.length > 8 && (
                      <div className="text-muted">
                        … и ещё {inst.length - 8} экземпляр(ов)
                      </div>
                    )}
                  </div>
                );
              })()}
            </div>
          </div>
        </div>,
          document.body,
        )}
      </div>
    </aside>
  );
}
