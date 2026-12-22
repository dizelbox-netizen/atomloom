import RobotLab, { roles, type Role } from "./RobotLab";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { fmtMskHMS } from "../utils";

export interface ActivityLine {
  /** время показа (МСК «HH:MM:SS»), пусто для исторических строк */
  t: string;
  /** абсолютный epoch-ms момента строки (0 — неизвестно) */
  ms: number;
  line: string;
}

type StepKind =
  | "tool"
  | "thought"
  | "done"
  | "warn"
  | "action"
  | "other";

function kindOf(line: string): StepKind {
  if (line.startsWith("🔧")) return "tool";
  if (line.startsWith("💭")) return "thought";
  if (line.startsWith("✔")) return "done";
  if (line.startsWith("⏱") || line.startsWith("✖") || line.startsWith("⚠")) return "warn";
  if (line.startsWith("▶") || line.startsWith("→")) return "action";
  return "other";
}

// Classify the operation recorded by the worker, never free text about
// planned work. A check here may fail or still be running.
export function operation(line: string): Role | null {
  const kind = kindOf(line);
  if (kind === "thought") return "compute";
  if (kind === "done" || kind === "warn") return "check";
  if (kind !== "tool") return null;
  const name = line.slice(2).split(":", 1)[0].trim().toLowerCase();
  if (/^(read|grep|glob|search|websearch|webfetch|поиск|чтение|файл|просмотр|запрос)/.test(name)) return "scan";
  if (/^(test|verify|проверка|тест)/.test(name)) return "check";
  if (/^(bash|shell|exec_command|terminal)$/.test(name)) {
    const command = toolEssence(line.slice(line.indexOf(":") + 1).trim());
    if (/^(?:go test|pytest|npm (?:run )?(?:lint|test)|python[\d.]* -m pytest)(?:\s|$)/.test(command)) return "check";
    if (/^(?:rg|ls|cat|grep|find|head|tail|sed -n|git (?:status|diff|log|show))(?:\s|$)/.test(command)) return "scan";
    return "build";
  }
  return /^(edit|write|apply_patch|notebookedit|команда|запись|изменение)/.test(name) ? "build" : null;
}

const pulseColors: Record<StepKind,string> = {
  tool: "#69ceff", thought: "#bd93ff", done: "#52ffae", warn: "#ff993e", action: "#80a4ff", other: "#e6edff",
};
const STRIP_LEN = 32;
const DETAILS_LEN = 12;
const SUMMARY_MAX = 110;
const PACE_BUCKETS = 24;
const PACE_MIN_MS = 120_000;

const oneLine = (s: string) => s.replace(/\s+/g, " ").trim();

/** Ключевые поля инструментов, чьё значение — суть вызова (как в ToolStep). */
const TOOL_MAIN_KEYS = [
  "command", "file_path", "notebook_path", "url", "sql", "query",
  "pattern", "text", "prompt", "path", "conn",
];

/** Суть вызова инструмента: значение ключевого поля JSON-аргументов
 *  (усечённый JSON достраиваем), иначе — плоский однострочный хвост. */
function toolEssence(raw: string): string {
  let args: Record<string, unknown> | null = null;
  if (raw.charCodeAt(0) === 123) {
    try {
      const parsed: unknown = JSON.parse(raw);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        args = parsed as Record<string, unknown>;
      }
    } catch {
      // усечённый/нестрогий JSON — достраиваем хвост и пробуем снова
    }
    if (!args) {
      const trimmed = raw.replace(/…\s*$/, "");
      for (const suffix of ['"}', '"}}', '"}]}', '"}}"}']) {
        try {
          const p: unknown = JSON.parse(trimmed + suffix);
          if (p && typeof p === "object" && !Array.isArray(p)) {
            args = p as Record<string, unknown>;
            break;
          }
        } catch {
          // пробуем следующую достройку
        }
      }
    }
    if (args) {
      for (const key of TOOL_MAIN_KEYS) {
        const val = args[key];
        if (typeof val === "string" && val.trim()) return oneLine(val);
        if (Array.isArray(val) && val.length) return oneLine(val.map(String).join(" "));
      }
    }
  }
  // Нестрогий JSON: только значение ключевого поля, без шелухи ключа
  const mm = new RegExp("\"(command|file_path|notebook_path|url|sql|query|pattern|text|prompt|path|conn)\"\\s*:\\s*\"([\\s\\S]*)$").exec(raw);
  if (mm) return oneLine(mm[2]);
  return oneLine(raw);
}

/** Короткая суть шага для строки «текущий шаг»: «Bash · git status…». */
function shortStep(line: string): string {
  const m = /^🔧\s*([^:\n]+):\s*([\s\S]*)$/.exec(line);
  if (m) {
    const tail = toolEssence(m[2]);
    const cut = tail.length > SUMMARY_MAX ? tail.slice(0, SUMMARY_MAX - 1) + "…" : tail;
    return m[1].trim() + " · " + cut;
  }
  const flat = oneLine(line).replace(/^[^\wа-яА-ЯёЁ]+/u, "");
  return flat.length > SUMMARY_MAX ? flat.slice(0, SUMMARY_MAX - 1) + "…" : flat;
}

function fmtDur(sec: number): string {
  if (sec < 60) return String(Math.max(1, Math.round(sec))) + " с";
  const m = Math.floor(sec / 60);
  if (m < 60) return String(m) + " мин";
  return String(Math.floor(m / 60)) + " ч " + String(m % 60) + " мин";
}

/** Статическая подпись состояния для неактивных прогонов (задача не in_progress). */
const IDLE_LABEL: Record<string, string> = {
  blocked: "прогон остановлен",
  review: "прогон на ревью",
  waits_owner: "ждёт ответа владельца",
  open: "в очереди",
};

export default function AgentActivity({
  lines,
  status,
  renderStep,
}: {
  lines: ActivityLine[];
  status: string;
  /** рендер строки шага в деталях (чип инструмента/лог-строка) */
  renderStep?: (text: string) => ReactNode;
}) {
  const live = status === "in_progress";
  const [open, setOpen] = useState(false);
  const [frozen, setFrozen] = useState(false);
  // Тик раз в секунду, пока прогон жив: пересчёт «тишина N» и длительности.
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!live) return;
    setNow(Date.now());
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [live]);

  const steps = useMemo(() => lines.filter((l) => Boolean(l.line.trim())), [lines]);

  const [selected, select] = useState<ActivityLine | null>(null);
  const [hover, preview] = useState<ActivityLine | null>(null);
  const [inspect, setInspect] = useState<ActivityLine | null>(null);
  const [filter, filterBy] = useState<Role | null>(null);
  const groups = useMemo(() => {
    const byRole = new Map<ActivityLine, Role | null>();
    const counts = {scan: 0, compute: 0, build: 0, check: 0};
    for (const step of steps) {
      const role = operation(step.line);
      byRole.set(step, role);
      if (role) counts[role]++;
    }
    return {byRole, counts};
  }, [steps]);
  const matching = useMemo(() => filter ? steps.filter(step => groups.byRole.get(step) === filter) : steps,
    [steps, filter, groups]);
  const current = matching.at(-1);
  const strip = matching.slice(-STRIP_LEN);
  const details = matching.slice(-DETAILS_LEN);
  const clear = () => { select(null); preview(null); filterBy(null); setInspect(null); };
  const choose = (role: Role) => { clear(); filterBy(role === filter ? null : role); };

  // Длительность и «давность» — по меткам строк (исторические без времени не мешают).
  const lastMs = steps.reduce((acc, s) => Math.max(acc, s.ms || 0), 0);
  const firstMs = steps.reduce((acc, s) => (s.ms && (!acc || s.ms < acc) ? s.ms : acc), 0);
  const sinceLast = lastMs ? Math.max(0, (now - lastMs) / 1000) : 0;
  const endMs = live ? now : lastMs || Date.now();
  const runDur = firstMs ? (endMs - firstMs) / 1000 : 0;

  // Темп работы: нормированная гистограмма шагов по бакетам времени прогона.
  // Осмысленна, только когда прогон идёт достаточно долго; без меток времени — пусто.
  const pace = useMemo(() => {
    if (!steps.length || !firstMs) return [];
    const span = Math.max(PACE_MIN_MS, endMs - firstMs);
    const bucketMs = span / PACE_BUCKETS;
    const counts = new Array<number>(PACE_BUCKETS).fill(0);
    for (const s of steps) {
      if (!s.ms) continue;
      const idx = Math.min(PACE_BUCKETS - 1, Math.floor((s.ms - firstMs) / bucketMs));
      counts[idx] += 1;
    }
    const max = Math.max(...counts);
    return max > 0 ? counts.map((c) => c / max) : [];
  }, [steps, firstMs, endMs]);

  if (!steps.length && !live) return null;

  const stateLabel = live ? "Агент работает" : IDLE_LABEL[status] ?? "прогон завершён";
  const pinned = selected && strip.includes(selected) ? selected : null;
  const focus = hover && strip.includes(hover) ? hover : pinned;
  const shown = focus ?? current;
  const quiet = !!lastMs && sinceLast >= 30;
  // A freshly opened task has no timestamps in its log snapshot. The scene
  // follows the run, while only a recent, timestamped event can send a pulse.
  const moving = live && !frozen;
  const latest = steps.at(-1);
  const fresh = live && latest?.ms && !quiet ? latest : null;
  const pausedView = !!(pinned || filter);
  const selectedIndex = pinned ? strip.indexOf(pinned) : strip.length - 1;
  function shift(n: number) {
    const next = strip[selectedIndex + n];
    if (!next) return;
    select(next === current ? null : next);
    preview(null);
  }
  const active = filter || (shown && (focus || fresh) ? groups.byRole.get(shown) ?? null : null);
  const text = shown ? shortStep(shown.line) || shown.line : filter ? "Таких шагов пока нет" : "Ждём первый шаг агента";
  const roleLabel = filter ? roles[filter] + " · " + matching.length
    : focus ? "Шаг " + (steps.indexOf(focus) + 1) : active ? roles[active]
    : shown && !fresh ? "Последняя запись" : stateLabel;
  const toggle = () => setOpen(v => !v);

  return (
    <section className={"aa-panel" + (live ? " aa-panel--live" : "")}
      data-testid="agent-activity" data-moving={moving} aria-label="Активность агента"
      onKeyDown={event => {
        if (event.key === "Escape" && (pausedView || open || inspect)) {
          event.stopPropagation();
          clear(); setOpen(false); setInspect(null);
        }
      }}>
      {live && <RobotLab active={active} counts={groups.counts} filter={filter} choose={choose}
        open={open} toggle={toggle} moving={moving}
        color={pulseColors[fresh ? kindOf(fresh.line) : "other"]}
        step={fresh ? fresh.ms + "-" + steps.length : ""}/>}
      <div className="aa-head">
        <h4>{live ? "Агенты работают" : stateLabel}</h4>
        {live && quiet && !filter && !focus && <span>нет обновлений {fmtDur(sinceLast)}</span>}
        {pausedView ? <button type="button" onClick={clear}>К последнему</button> :
          runDur >= 1 && !quiet && <span>{fmtDur(runDur)}</span>}
        {live && <button type="button" className="aa-motion"
          aria-label={frozen ? "Включить анимацию" : "Приостановить анимацию"}
          title={frozen ? "Включить анимацию" : "Приостановить анимацию"}
          onClick={() => setFrozen(v => !v)}>
          <svg viewBox="0 0 16 16" width="14" height="14" fill="currentColor" aria-hidden="true">
            <path d={frozen ? "M4 2 14 8 4 14Z" : "M4 3h3v10H4zm5 0h3v10H9z"}/>
          </svg>
        </button>}
        <button type="button" aria-expanded={open} onClick={toggle} className="aa-toggle"
          aria-label={open ? "Скрыть последние шаги" : "Показать последние шаги"}>
          <span>шагов {steps.length}</span>
          <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.5">
            <path d="M3 5 7 9 11 5"/>
          </svg>
        </button>
      </div>
      <div className="aa-preview">
        {live && shown && roleLabel !== stateLabel && <span className="aa-operation">{roleLabel}</span>}
        {shown ? <button type="button" className="aa-description" title="Показать запись целиком"
          aria-expanded={inspect === shown} onClick={() => setInspect(inspect === shown ? null : shown)}>
          {text}
        </button> : <span className="aa-description">{text}</span>}
        {pausedView && strip.length > 1 && <div className="aa-nav">
          <button type="button" aria-label="Предыдущий шаг" disabled={selectedIndex < 1} onClick={() => shift(-1)}>‹</button>
          <button type="button" aria-label="Следующий шаг" disabled={selectedIndex >= strip.length - 1} onClick={() => shift(1)}>›</button>
        </div>}
      </div>
      {inspect && inspect === shown && <div className="aa-record">
        {inspect.t && <time>{inspect.t} · </time>}
        {renderStep ? renderStep(inspect.line) : inspect.line}
      </div>}
      {strip.length > 0 && <div className="aa-grid-frame">
        <div className={"aa-cubes" + (live ? " aa-cubes--live" : "")}
          role="group" aria-label="Последние шаги агента" onMouseLeave={() => preview(null)}
          onPointerMove={event => {
            if (event.pointerType !== "touch" || !event.buttons) return;
            const rect = event.currentTarget.getBoundingClientRect();
            const index = Math.floor((event.clientX - rect.left) / rect.width * STRIP_LEN);
            if (strip[index]) {
              preview(null);
              select(strip[index] === current ? null : strip[index]);
            }
          }}>
          {Array.from({length: STRIP_LEN}, (_, i) => {
            const item = strip[i];
            if (!item) return <i key={i} className="aa-space" aria-hidden="true" />;
            const latest = item === current;
            const title = "Шаг " + (steps.indexOf(item) + 1) + (item.t ? " · " + item.t : "") + " · " + shortStep(item.line);
            return (
              <button type="button" key={i}
                className={"aa-cube aa-cube--" + kindOf(item.line) + (latest ? " aa-current" : "")}
                aria-label={title} aria-pressed={item === pinned}
                title={title} tabIndex={item === (pinned ?? current) ? 0 : -1}
                onPointerEnter={event => { if (event.pointerType === "mouse") preview(item); }} onFocus={() => preview(item)} onBlur={() => preview(null)}
                onClick={() => { select(item === pinned || latest ? null : item); preview(null); }}
                onKeyDown={(event) => {
                  const moves: Record<string, number> = {ArrowLeft: -1, ArrowRight: 1, Home: -i, End: strip.length - 1 - i};
                  if (event.key === "Escape") { select(null); preview(null); event.currentTarget.blur(); return; }
                  const move = moves[event.key];
                  if (!move) return;
                  event.preventDefault();
                  const next = event.currentTarget.parentElement?.children[i + move];
                  if (next instanceof HTMLButtonElement) next.focus();
                }}
              />
            );
          })}
        </div>
      </div>}
      <div hidden={!open} className="aa-details">
        <div className="aa-summary">
          <span className="w-full">По последним записям журнала. Нажмите на робота, чтобы выбрать действия.</span>
          {Object.entries(roles).map(([role, label]) =>
            <button type="button" key={role} onClick={() => choose(role as Role)}
              aria-pressed={filter === role}>{label} · {groups.counts[role as Role]}</button>)}
          {pace.length > 0 && (
            <div className="aa-pace" role="img" aria-label="Темп работы" title="Частота шагов за время работы">
              {pace.map((height, i) => <i key={i} className="aa-pace-bar"
                style={{ height: Math.max(8, height * 100) + "%", opacity: height ? 1 : .32 }}/>)}
            </div>
          )}
        </div>
        {open && <div className="mt-2 space-y-1">
              {details.map((s, i) => {
                const rowTs = s.t || (s.ms ? fmtMskHMS(new Date(s.ms).toISOString()) : "");
                return (
                  <div key={String(s.ms) + "-" + String(i)} className="flex items-start gap-2 min-w-0">
                    <span className="shrink-0 font-mono text-[0.6875rem] text-muted/50 w-[52px] pt-0.5 text-right tabular-nums select-none">
                      {rowTs}
                    </span>
                    <span className="flex-1 min-w-0 leading-snug break-words whitespace-pre-wrap">
                      {renderStep ? renderStep(s.line) : s.line}
                    </span>
                  </div>
                );
              })}
        </div>}
      </div>
    </section>
  );
}
