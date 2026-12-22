import { useCallback, useEffect, useState } from "react";
import {
  Goal,
  GoalTimelineEntry,
  type GoalProgram,
  GoalView,
  createGoal,
  goalAction,
  goalNextIteration,
  goalTimeline,
  goalView,
  listGoals,
  updateGoal,
} from "../api";
import GoalJourney from "./GoalJourney";
import GoalLearningPanel from "./GoalLearningPanel";
import { ProgramSettings, ProgramResults, validProgram } from "./GoalProgram";
import { fmtMskShort } from "../utils";

// Раздел «Цели» (T3490): полноценная страница вместо панели в «Диагностике».
// Формы создания и редактирования — типизированные, поля сгруппированы
// («Что достигаем» / «Метрика» / «Как работать»), валидация живая, с
// подсказками; карточки — с прогресс-баром, русскими статусами, действиями,
// историей и доказательствами. Ядро — автопилот целей (фича 01/30, T1501):
// измеримый критерий, ограниченные итерации, оценка по внешним
// доказательствам. Недоступное измерение — «не подтверждено», никаких
// фиктивных процентов.

const STATUS_LABEL: Record<string, string> = {
  draft: "черновик",
  active: "активна",
  paused: "на паузе",
  achieved: "достигнута",
  not_achieved: "не достигнута",
  cancelled: "отменена",
};

const STATUS_BADGE: Record<string, string> = {
  draft: "border-edge text-muted",
  active: "border-accent bg-accent/10 text-accent",
  paused: "border-warn bg-warn/10 text-warn",
  achieved: "border-ok bg-ok/10 text-ok",
  not_achieved: "border-bad bg-bad/10 text-bad",
  cancelled: "border-edge text-muted",
};

const MAX_ITERATIONS_LIMIT = 20;

// Стадии прогона по-человечески (T3539): владелец должен видеть этап цели,
// не раскрывая карточку — «активна» сама по себе не отвечает «что происходит».
const STAGE_LABEL: Record<string, string> = {
  planned: "готовится следующая итерация",
  executing: "выполняется",
  verifying: "идёт проверка результата",
  needs_owner: "нужен ваш ответ",
  achieved: "достигнута",
  not_achieved: "завершена",
};

/** Короткая формулировка длинного машинного next_action: обрезка по слову,
 * полный текст остаётся в свёртке «подробности». */
function shortReason(s: string | null | undefined, max = 220): string {
  const text = (s || "").trim();
  if (text.length <= max) return text;
  const cut = text.slice(0, max);
  const sp = cut.lastIndexOf(" ");
  return (sp > max * 0.6 ? cut.slice(0, sp) : cut).trimEnd() + "…";
}

type FormValues = {
  title: string;
  scope: string;
  deadline: string;
  direction: string;
  baseline: string;
  target: string;
  unit: string;
  maxIterations: number;
  program: GoalProgram | null;
};

const EMPTY_FORM: FormValues = {
  title: "",
  scope: "",
  deadline: "",
  direction: "increase",
  baseline: "",
  target: "",
  unit: "",
  maxIterations: 8,
  program: null,
};

/** Черновик цели → значения формы (для редактирования). */
function toForm(g: Goal): FormValues {
  return {
    title: g.title,
    scope: g.scope || "",
    deadline: (g.deadline || "").slice(0, 10),
    direction: g.success_metric.direction,
    baseline: String(g.baseline),
    target: String(g.target),
    unit: g.success_metric.unit || "",
    maxIterations: g.max_iterations,
    program: g.program ?? null,
  };
}

/** Живая валидация формы: ошибки по полям, пустой объект — форма валидна. */
function formErrors(v: FormValues): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!v.title.trim()) errors.title = "нужен заголовок — что достигаем";
  const b = Number(v.baseline.replace(",", "."));
  const t = Number(v.target.replace(",", "."));
  if (!v.baseline.trim() || !Number.isFinite(b))
    errors.baseline = "baseline — число: точка отсчёта сейчас";
  if (!v.target.trim() || !Number.isFinite(t))
    errors.target = "target — число: целевое значение";
  if (Number.isFinite(b) && Number.isFinite(t)) {
    if (v.direction === "increase" && t <= b)
      errors.target = "при «увеличить до» target должен быть больше baseline";
    if (v.direction === "decrease" && t >= b)
      errors.target = "при «уменьшить до» target должен быть меньше baseline";
  }
  if (
    !Number.isInteger(v.maxIterations) ||
    v.maxIterations < 1 ||
    v.maxIterations > MAX_ITERATIONS_LIMIT
  )
    errors.maxIterations = "от 1 до " + MAX_ITERATIONS_LIMIT;
  if (!validProgram(v.program)) errors.program = "Проверьте настройки программы";
  return errors;
}

const inputCls =
  "w-full rounded-lg border border-edge bg-surface px-3 py-2 text-sm outline-none transition-colors focus:border-accent";

function Field({
  label,
  hint,
  error,
  children,
}: {
  label: string;
  hint?: string;
  error?: string;
  children: React.ReactNode;
}) {
  return (
    <label className="block">
      <span className="mb-1 block text-xs font-medium text-muted">{label}</span>
      {children}
      {hint && !error && (
        <span className="mt-0.5 block text-[0.6875rem] text-muted">{hint}</span>
      )}
      {error && (
        <span className="mt-0.5 block text-[0.6875rem] text-bad">{error}</span>
      )}
    </label>
  );
}

/** Прогресс цели: только подтверждённые оценки — без фиктивных процентов. */
function Progress({ g }: { g: Goal }) {
  if (g.progress == null)
    return (
      <span className="text-[0.7rem] text-muted">{g.search ? "Итоговый прогресс пока не подтверждён" : "прогресс: не подтверждено"}</span>
    );
  const pct = Math.round(g.progress * 100);
  return (
    <div className="flex items-center gap-2">
      <div
        className="h-1.5 w-44 overflow-hidden rounded-full bg-edge"
        role="progressbar"
        aria-valuenow={pct}
        aria-valuemin={0}
        aria-valuemax={100}
      >
        <div
          className="h-full rounded-full bg-accent transition-all"
          style={{ width: pct + "%" }}
        />
      </div>
      <span className="text-[0.7rem] tabular-nums text-muted">{pct}%</span>
    </div>
  );
}

/** Стадия прогона рядом со статусом цели: этап виден и на свёрнутой карточке. */
function StageBadge({ g }: { g: Goal }) {
  if (g.status !== "active" || !g.run) return null;
  const label = g.run.stage === "needs_owner" && !!g.run.pending ? "отчёт не засчитан" : g.run.waiting_until ? "ждёт по плану" : g.search?.task_status === "waits_owner" ? "вопрос в задаче"
    : g.search?.task_status === "review" ? "идёт проверка результата"
    : g.run.stage === "executing" && g.search?.task_status === "open" ? "в очереди"
    : STAGE_LABEL[g.run.stage];
  if (!label) return null;
  const warn = g.run.stage === "needs_owner";
  return (
    <span
      data-testid="goal-stage"
      className={`shrink-0 rounded-full border px-2 py-0.5 text-[0.65rem] ${
        warn ? "border-warn bg-warn/10 text-warn" : "border-edge text-muted"
      }`}
    >
      {label}
    </span>
  );
}

export function Consultation({ g, run }: {
  g: Goal;
  run: (fn: () => Promise<unknown>, ok: string) => Promise<void>;
}) {
  const [answer, setAnswer] = useState("");
  const [program, setProgram] = useState<GoalProgram | null>(null);
  const [weekly, setWeekly] = useState(g.max_iterations);
  const [limit, setLimit] = useState(Math.min(g.max_iterations + 3, MAX_ITERATIONS_LIMIT));
  const [pending, setPending] = useState(false);
  if (g.status !== "active" || g.run?.stage !== "needs_owner" || g.search?.task_status === "waits_owner") return null;
  const unverified = !!g.run.pending && g.run.pending.evaluation?.task_id === g.run.task_ids.at(-1);
  const search = g.search;
  const suggestion = !g.program && !unverified && search?.suggestion;
  const atLimit = !program && !g.program && search?.remaining === 0;
  const max = search?.max_iterations ?? MAX_ITERATIONS_LIMIT;
  const expired = !program && search?.window_expired;
  const blockers: string[] = [];
  if (search?.global_remaining === 0) blockers.push("исчерпан общий лимит задач по всем целям");
  if (!answer.trim()) blockers.push("заполните поле ответа выше");
  if (program && !validProgram(program)) blockers.push("проверьте настройки программы (горизонт 1–120 мес, задачи в сутки 1–20, прибыль — пусто или положительная сумма)");
  if (program && (!Number.isInteger(weekly) || weekly < 1 || weekly > max)) blockers.push("задач за 7 дней — целое число от 1 до " + max);
  if (atLimit && (!Number.isInteger(limit) || limit <= g.max_iterations || limit > max)) blockers.push("новый лимит проверок — целое от " + (g.max_iterations + 1) + " до " + max);
  const disabled = !search || pending || blockers.length > 0;
  return (
    <section data-testid="goal-needs-owner" className="mt-4 space-y-2 rounded-xl border border-warn/40 bg-warn/5 p-3">
      <h4 className="font-semibold">{unverified ? "Как возобновить поиск" : "Что нужно от вас"}</h4>
      {!search && <p>Не удалось загрузить вопрос. Обновите страницу.</p>}
      {unverified && <p className="text-sm">Можно поручить ассистенту самому подобрать способ проверки. Это запустит новый шаг в пределах лимита. Прежний отчёт останется без зачёта.</p>}
      {suggestion && <p className="text-sm"><b>Предложение для следующей проверки</b><br />{suggestion}</p>}
      {search && <form className="space-y-2" onSubmit={async (e) => {
        e.preventDefault();
        if (disabled) return;
        setPending(true);
        try {
          await run(() => goalNextIteration(g.goal_id, {
            answer: answer.trim(), revision: g.revision,
            ...(program ? { program, max_iterations: weekly } : {}),
            ...(expired ? { renew_window: true } : {}),
            ...(atLimit ? { max_iterations: limit } : {}),
          }), program ? "Программа запущена. История цели сохранена." : "Ответ сохранён. Поиск продолжится с учётом лимитов.");
        } finally { setPending(false); }
      }}>
        {unverified && <button className="text-xs text-accent hover:underline" type="button"
          onClick={() => setAnswer("Перепроверьте предыдущие измерения по первичным источникам. Выберите и испытайте доступный вариант самостоятельно, сохранив критерии цели. Передайте результат другому агенту на независимую проверку.")}>
          Подставить поручение на самостоятельную проверку
        </button>}
        {suggestion && <button className="text-xs text-accent hover:underline" type="button"
          onClick={() => setAnswer("Проверьте предложенный вариант. " + suggestion)}>
          Вставить предложение в ответ
        </button>}
        <label className="block text-sm font-medium">{unverified ? "Как продолжить без зачёта этого отчёта?" : search.question}
          <textarea className={inputCls + " mt-2 block font-normal"} rows={2} maxLength={2000}
            value={answer} onChange={(e) => setAnswer(e.target.value)}
            placeholder={g.program ? "Укажите решение по причине остановки" : "Уточните условие, предложите источник или выберите вариант"} />
        </label>
        {!g.program && <ProgramSettings value={program} change={setProgram} weekly={weekly} setWeekly={setWeekly} />}
        {search.global_remaining != null && <p className="text-xs text-muted">Общий остаток для всех целей — {search.global_remaining} задач. После исчерпания потребуется пересмотреть общий лимит.</p>}
        {atLimit && g.max_iterations < max && <label className="block text-xs">
          Новый лимит проверок
          <input className="ml-2 w-16 rounded border border-edge bg-surface p-1" type="number"
            value={limit} min={g.max_iterations + 1} max={max}
            onChange={(e) => setLimit(Number(e.target.value))} />
        </label>}
        {atLimit && g.max_iterations >= max && <p className="text-xs">Достигнут предельный лимит проверок.</p>}
        <div className="flex flex-wrap items-center gap-3">
          <button disabled={disabled} className="rounded-lg bg-accent px-3 py-2 text-sm font-medium text-white disabled:opacity-50">
            {pending ? "Передаю ответ…" : program ? "Запустить программу с этим ответом" : expired ? "Продлить срок и продолжить поиск" : "Ответить и продолжить поиск"}
          </button>
          {!pending && disabled && blockers.length > 0 && (
            <p role="alert" className="basis-full text-xs text-bad">Кнопка неактивна: {blockers.join("; ")}.</p>
          )}
          <span className="text-xs text-muted">
            {expired && <>Новый срок — {search.window_hours % 24 === 0 ? search.window_hours / 24 + " дн." : search.window_hours + " ч."} · </>}
            {program ? "Прежние проверки и условия допуска сохранятся" : g.program
              ? "При исчерпанном лимите ответ сохранится до следующего периода"
              : "Осталось проверок — " + (atLimit ? Math.max(0, limit - search.used) : search.remaining)}
          </span>
        </div>
      </form>}
    </section>
  );
}

const PROGRESS_KIND: Record<string, string> = {
  improved: "Показатель улучшился", finding: "Новый вывод с источником",
  flat: "Нет подтверждённого продвижения", legacy: "Замер",
};

function PilotHistory({g}:{g:Goal}) {
  const s=g.search;
  if(!s?.pilot)return null;
  return <details className="mt-3 text-sm">
    <summary className="cursor-pointer font-medium">Архив лаборатории · {s.pilot.start} — {s.pilot.end}</summary>
    <div className="rounded-lg bg-panel-2/50 p-3">
      <p>{s.pilot.empty ? `За ${s.pilot.days} отчётных дней на этапах S3, S4 и S5 не зарегистрировано ни одной модели.`
        : `В последнем отчёте зарегистрировано моделей на S3, S4, S5 соответственно — ${s.pilot.counts.join(", ")}.`}</p>
      {s.pilot.recheck && <p className="mt-1">В последнем отчёте результат сменил знак у {s.pilot.recheck.changed} вариантов после исправления учёта позиций. Для повторной проверки отобраны {s.pilot.recheck.candidates.join(" и ")}.</p>}
      <details className="mt-1 text-xs text-muted"><summary className="cursor-pointer">Источники данных</summary>
        {s.pilot.recheck && <p className="break-all">{s.pilot.recheck.source}</p>}
        <p className="break-all">{s.pilot.source}</p>
      </details>
    </div>
  </details>;
}

/** Типизированная форма цели: создание и редактирование черновика. */
function GoalForm({
  initial,
  editing,
  busy,
  onSubmit,
  onCancel,
}: {
  initial?: FormValues;
  editing: boolean;
  busy: boolean;
  onSubmit: (v: FormValues) => void;
  onCancel: () => void;
}) {
  const [v, setV] = useState<FormValues>(initial ?? EMPTY_FORM);
  const [attempted, setAttempted] = useState(false);
  const errors = formErrors(v);
  // живая валидация: непустые неверные поля ругаемся сразу, пустые —
  // только после первой попытки отправки (иначе форма встречает владельца
  // стеной ошибок)
  const errFor = (key: string, filled: boolean) =>
    errors[key] && (attempted || filled) ? errors[key] : undefined;
  const set = (key: string, val: string | number) =>
    setV((prev) => ({ ...prev, [key]: val }));
  const submit = () => {
    setAttempted(true);
    if (Object.keys(errors).length) return;
    onSubmit(v);
  };
  return (
    <div
      className="mb-4 space-y-4 rounded-xl border border-edge bg-panel-2/30 p-4"
      data-testid="goal-form"
    >
      <div>
        <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-muted">
          Что достигаем
        </h3>
        <div className="space-y-3">
          <Field
            label="Заголовок"
            error={errFor("title", Boolean(v.title.trim()))}
          >
            <input
              className={inputCls}
              placeholder="Например: допустить 2 рабочие торговые стратегии"
              value={v.title}
              onChange={(e) => set("title", e.target.value)}
            />
          </Field>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <Field label="Область (необязательно)" hint="проект, система, среда">
              <input
                className={inputCls}
                placeholder="stg / oms / tradertip"
                value={v.scope}
                onChange={(e) => set("scope", e.target.value)}
              />
            </Field>
            <Field
              label="Срок (необязательно)"
              hint="после истечения цель ждёт вашего решения"
            >
              <input
                type="date"
                className={inputCls}
                value={v.deadline}
                onChange={(e) => set("deadline", e.target.value)}
              />
            </Field>
          </div>
        </div>
      </div>
      <div>
        <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-muted">
          Метрика
        </h3>
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
          <Field label="Направление" hint="куда должна двинуться цифра">
            <select
              className={inputCls}
              value={v.direction}
              onChange={(e) => set("direction", e.target.value)}
            >
              <option value="increase">увеличить до</option>
              <option value="decrease">уменьшить до</option>
            </select>
          </Field>
          <Field
            label="Сейчас (baseline)"
            error={errFor("baseline", Boolean(v.baseline.trim()))}
          >
            <input
              inputMode="decimal"
              className={inputCls}
              placeholder="0"
              value={v.baseline}
              onChange={(e) => set("baseline", e.target.value)}
            />
          </Field>
          <Field
            label="Цель (target)"
            error={errFor("target", Boolean(v.target.trim()))}
          >
            <input
              inputMode="decimal"
              className={inputCls}
              placeholder="2"
              value={v.target}
              onChange={(e) => set("target", e.target.value)}
            />
          </Field>
          <Field label="Единица" hint="мс, стратегии, %">
            <input
              className={inputCls}
              placeholder="стратегии"
              value={v.unit}
              onChange={(e) => set("unit", e.target.value)}
            />
          </Field>
        </div>
      </div>
      <div>
        <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-muted">
          Как работать
        </h3>
        <ProgramSettings value={v.program} change={program => setV({ ...v, program })} />
        <div className="mt-3 grid grid-cols-2 gap-3 md:grid-cols-4">
          <Field
            label={v.program ? "Задач за 7 дней" : "Лимит итераций"}
            hint={"каждая итерация — задача в очереди (1–" + MAX_ITERATIONS_LIMIT + ")"}
            error={errFor("maxIterations", true)}
          >
            <input
              type="number"
              min={1}
              max={MAX_ITERATIONS_LIMIT}
              className={inputCls}
              value={v.maxIterations}
              onChange={(e) => set("maxIterations", Number(e.target.value) || 1)}
            />
          </Field>
        </div>
      </div>
      <div className="flex items-center gap-2">
        <button
          disabled={busy || Object.keys(errors).length > 0}
          onClick={submit}
          className="rounded-xl bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent-2 disabled:cursor-not-allowed disabled:opacity-40"
        >
          {editing ? "Сохранить" : "Создать цель"}
        </button>
        <button
          onClick={onCancel}
          className="rounded-xl border border-edge px-4 py-2 text-sm text-muted hover:text-text"
        >
          Отмена
        </button>
        {editing && (
          <span className="text-xs text-muted">
            редактировать можно только черновик — после запуска метрика
            зафиксирована
          </span>
        )}
      </div>
    </div>
  );
}

export default function GoalsPage({ onOpenTask }: { onOpenTask?: (id: string) => void } = {}) {
  const [goals, setGoals] = useState<Goal[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [timeline, setTimeline] = useState<GoalTimelineEntry[]>([]);
  const [view, setView] = useState<GoalView | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Goal | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (closed: boolean) => {
    try {
      const out = await listGoals();
      if (!closed) {
        setGoals(out.goals ?? []);
        setError(null);
      }
    } catch (e) {
      if (!closed) setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    let closed = false;
    load(closed);
    const iv = setInterval(() => load(closed), 15000);
    return () => {
      closed = true;
      clearInterval(iv);
    };
  }, [load]);

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      setMsg(ok);
      await load(false);
    } catch (e) {
      const raw = e instanceof Error ? e.message : String(e);
      try { setMsg(JSON.parse(raw).detail?.message || raw); } catch { setMsg(raw); }
      await load(false);
    }
  };

  const revision = goals.find((g) => g.goal_id === open)?.revision;
  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    goalTimeline(open).then((out) => {
      if (!cancelled) setTimeline(out.timeline ?? []);
    }).catch(() => { if (!cancelled) setTimeline([]); });
    goalView(open).then((v) => {
      if (!cancelled) setView(v);
    }).catch(() => { if (!cancelled) setView(null); });
    return () => { cancelled = true; };
  }, [open, revision]);

  const toggle = (id: string) => {
    setOpen(open === id ? null : id);
    setTimeline([]);
    setView(null);
  };

  const submitForm = async (v: FormValues) => {
    setBusy(true);
    try {
      const payload = {
        title: v.title.trim(),
        direction: v.direction,
        baseline: Number(v.baseline.replace(",", ".")),
        target: Number(v.target.replace(",", ".")),
        unit: v.unit.trim(),
        max_iterations: v.maxIterations,
        program: v.program,
        scope: v.scope.trim(),
        deadline: v.deadline,
      };
      if (editing) {
        await updateGoal(editing.goal_id, payload);
        setMsg("цель обновлена");
      } else {
        await createGoal(payload);
        setMsg("цель создана — запустите её");
      }
      setFormOpen(false);
      setEditing(null);
      await load(false);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const startEdit = (g: Goal) => {
    setEditing(g);
    setFormOpen(true);
    setOpen(null);
  };

  const closeForm = () => {
    setFormOpen(false);
    setEditing(null);
  };

  const active = goals.filter((g) => g.status === "active");
  const waiting = active.filter((g) => g.run?.stage === "needs_owner" || g.search?.task_status === "waits_owner").length;
  const scheduled = active.filter(g => !!g.run?.waiting_until && g.run.stage !== "needs_owner" && g.search?.task_status !== "waits_owner").length;
  const activeCount = active.length - waiting - scheduled;

  return (
    <div className="h-full overflow-y-auto" data-testid="goals-page">
      <div className="mx-auto max-w-5xl p-4 pb-10 md:p-6">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="text-lg font-semibold">
              Цели{" "}{activeCount > 0 && (
                <span className="text-sm font-normal text-muted">
                  — {activeCount} в работе
                </span>
              )}
              {scheduled > 0 && <span className="text-sm font-normal text-muted"> · ждут по плану {scheduled}</span>}
              {waiting > 0 && <span className="text-sm font-normal text-warn"> · ждут ответа {waiting}</span>}
            </h2>
            <p className="mt-1 max-w-xl text-xs text-muted">
              Ассистент проверяет гипотезы и выбирает следующий шаг по результатам измерений.
            </p>
          </div>
          <button
            className="shrink-0 rounded-xl border border-accent px-3 py-1.5 text-sm text-accent hover:bg-accent/10"
            onClick={() => (formOpen && !editing ? closeForm() : (setEditing(null), setFormOpen(true)))}
          >
            {formOpen && !editing ? "Отмена" : "＋ Новая цель"}
          </button>
        </div>
        {error && <div className="mb-2 text-sm text-bad">{error}</div>}
        {msg && <div className="mb-2 text-sm text-accent">{msg}</div>}
        {formOpen && (
          <GoalForm
            initial={editing ? toForm(editing) : undefined}
            editing={Boolean(editing)}
            busy={busy}
            onSubmit={submitForm}
            onCancel={closeForm}
          />
        )}
        {goals.length === 0 && !error && !formOpen && (
          <div className="rounded-xl border border-dashed border-edge p-8 text-center">
            <p className="text-sm text-muted">Целей пока нет.</p>
            <p className="mt-1 text-xs text-muted">
              Заведите цель с измеримым критерием — система зафиксирует
              baseline и будет вести итерации до подтверждённого результата.
            </p>
            <button
              className="mt-3 rounded-xl bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent-2"
              onClick={() => setFormOpen(true)}
            >
              ＋ Новая цель
            </button>
          </div>
        )}
        <div className="space-y-2">
          {goals.map((g) => {
            const isOpen = open === g.goal_id;
            return (
              <div
                key={g.goal_id}
                className="rounded-xl border border-edge bg-surface/70 p-4 [overflow-wrap:anywhere]"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <button
                    className="min-w-0 flex-auto basis-64 text-left text-base font-semibold hover:text-accent"
                    aria-expanded={isOpen}
                    onClick={() => toggle(g.goal_id)}
                    title={isOpen ? "Свернуть" : "Развернуть цель"}
                  >
                    {g.title}
                  </button>
                  <StageBadge g={g} />
                  {(g.status !== "active" || !g.search) && <span
                    className={`shrink-0 rounded-full border px-2 py-0.5 text-[0.65rem] ${STATUS_BADGE[g.status] ?? "border-edge text-muted"}`}
                  >
                    {STATUS_LABEL[g.status] ?? g.status}
                  </span>}
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1">
                  <span className="text-sm font-semibold tabular-nums">
                    {g.last_evaluation ? "Последний замер" : "На старте"} · {g.last_evaluation?.observed_value ?? g.baseline} <span className="font-normal text-muted">→ цель {g.target}{g.success_metric.unit && " · " + g.success_metric.unit}</span>
                  </span>
                  <Progress g={g} />
                  <span className="text-xs text-muted">
                    {g.program ? "Всего задач " + (g.search?.used ?? 0) :
                      (g.search ? "Проверок " + g.search.used : "итерация " + (g.run?.iteration ?? 0)) + "/" + g.max_iterations}
                    {g.updated_at && <> · {fmtMskShort(g.updated_at)} МСК</>}
                  </span>
                </div>
                <GoalJourney key={[g.goal_id,g.run?.run_id,g.run?.task_ids.at(-1)].join(":")} g={g} onOpenTask={onOpenTask}/>
                <Consultation key={[g.run?.run_id,g.revision].join(":")} g={g} run={run} />
                {g.program && <details className="mt-4 border-t border-edge pt-3 text-sm">
                  <summary className="cursor-pointer font-medium">Программа и лимиты
                    {g.portfolio?.stats && <span className="text-xs text-muted"> · за сутки {g.portfolio.day_used}/{g.program.daily_tasks} · за 7 дней {g.portfolio.window_used}/{g.max_iterations}</span>}
                  </summary>
                  <ProgramResults g={g} onOpenTask={onOpenTask} />
                </details>}
                <PilotHistory g={g}/>
                {(g.program || g.search?.pilot || /tradertip/i.test(g.title) || /^tradertip/i.test(g.scope ?? "")) &&
                  <GoalLearningPanel id={g.goal_id} revision={g.revision} enrolled={!!g.program} />}
                <button className="mt-3 text-sm font-medium text-accent-2 hover:underline" aria-expanded={isOpen}
                  onClick={() => toggle(g.goal_id)}>{isOpen ? "Свернуть подробности" : "Проверки и управление"}</button>
                {isOpen && (
                  <div className="mt-3 space-y-3 border-t border-edge pt-3">
                    {!!g.search?.history.length && <ol className="space-y-3">
                      {g.search.history.slice().reverse().map((item, index) => <li key={index} className="border-l-2 border-edge pl-3 text-sm">
                        <p className="text-xs text-muted">{fmtMskShort(item.checked_at)} МСК · {PROGRESS_KIND[item.progress_kind]} · {item.observed} {g.success_metric.unit}</p>
                        {item.hypothesis && <p className="mt-1 font-medium">{item.hypothesis}</p>}
                        <p>{item.finding}</p>
                        <div className="mt-1 flex flex-wrap gap-3 text-xs text-accent">
                          {item.task_id && onOpenTask && <button onClick={() => onOpenTask(item.task_id!)}>Открыть задачу</button>}
                          <details className="min-w-0"><summary className="cursor-pointer">Источники ({item.evidence_refs.length})</summary>
                            {item.evidence_refs.map((ref, i) => <p key={i} className="mt-1 break-all text-muted">{ref}</p>)}
                          </details>
                        </div>
                      </li>)}
                    </ol>}
                    <details className="space-y-2 text-xs">
                      <summary className="cursor-pointer text-muted">План и журнал работы</summary>
                    {view && view.strategy && (view.strategy.mode_label || view.strategy.skills?.length) && (
                      <div className="text-[0.7rem] text-muted">
                        стратегия: {view.strategy.mode_label || view.strategy.mode}
                        {view.strategy.skills?.length
                          ? ` · навыки: ${view.strategy.skills.join(", ")}`
                          : ""}
                        {view.strategy.agents?.length
                          ? ` · агенты: ${view.strategy.agents.join(", ")}`
                          : ""}
                        {view.strategy.plan_version
                          ? ` · план v${view.strategy.plan_version}`
                          : ""}
                      </div>
                    )}
                    {view?.iteration?.task_id && (
                      <div className="text-[0.7rem] text-muted">
                        текущая итерация:{" "}
                        <code>{view.iteration.task_id}</code>
                        {view.iteration.status
                          ? ` — статус ${view.iteration.status}`
                          : ""}
                        {view.iteration.result_outcome
                          ? `, результат: ${view.iteration.result_outcome}`
                          : ""}
                        {view.iteration.current_step
                          ? ` · шаг: ${shortReason(view.iteration.current_step, 120)}`
                          : ""}
                      </div>
                    )}
                    {view?.iteration?.blockers?.length ? (
                      <div className="text-[0.7rem] text-warn">
                        блокеры проверки качества:{" "}
                        {view.iteration.blockers.map((b) => b.title).join("; ")}
                      </div>
                    ) : null}
                    {view?.budget && !g.program && (
                      <div className="text-[0.7rem] text-muted">
                        бюджет: итераций {view.budget.iterations_used}/
                        {view.budget.max_iterations}
                        {view.budget.max_tasks
                          ? ` · задач ${view.budget.iterations_used}/${view.budget.max_tasks}`
                          : ""}{" "}
                        · время {Math.round(view.budget.elapsed_s / 60)} мин
                        {view.budget.wallclock_limit_s
                          ? ` / ${Math.round(view.budget.wallclock_limit_s / 60)} мин`
                          : ""}
                      </div>
                    )}
                    {view?.confirmed_results?.length ? (
                      <details className="text-[0.7rem]">
                        <summary className="cursor-pointer text-ok">
                          Подтверждённые результаты ({view.confirmed_results.length})
                        </summary>
                        <ul className="ml-4 mt-1 list-disc">
                          {view.confirmed_results.map((c) => (
                            <li key={c.task_id}>
                              <code>{c.task_id}</code> — {c.summary}
                            </li>
                          ))}
                        </ul>
                      </details>
                    ) : null}
                    {view?.replan_reasons?.length ? (
                      <details className="text-[0.7rem]">
                        <summary className="cursor-pointer text-muted">
                          Причины перепланирования ({view.replan_reasons.length})
                        </summary>
                        <ul className="ml-4 mt-1 list-disc">
                          {view.replan_reasons.map((r, i) => (
                            <li key={i}>
                              {r.kind}: {r.reason} (план v{r.from_version} → v{r.to_version})
                            </li>
                          ))}
                        </ul>
                      </details>
                    ) : null}
                    {g.last_evaluation && (
                      <div className="text-[0.7rem] text-muted">
                        последняя оценка: {String(g.last_evaluation.observed_value)}{" "}
                        {g.success_metric.unit} —{" "}
                        {g.last_evaluation.passed ? "критерий выполнен" : "не выполнен"}{" "}
                        ({fmtMskShort(g.last_evaluation.checked_at)})
                      </div>
                    )}
                    {g.run?.evidence_refs?.length ? (
                      <details className="text-[0.7rem]">
                        <summary className="cursor-pointer text-accent">
                          Показать доказательства ({g.run.evidence_refs.length})
                        </summary>
                        <ul className="ml-4 mt-1 list-disc">
                          {g.run.evidence_refs.map((ref) => (
                            <li key={ref} className="break-all font-mono">
                              {ref}
                            </li>
                          ))}
                        </ul>
                      </details>
                    ) : null}
                    {timeline.length > 0 && open === g.goal_id && (
                      <details className="text-[0.7rem]">
                        <summary className="cursor-pointer text-muted">
                          История ({timeline.length})
                        </summary>
                        <ul className="mt-1 space-y-0.5">
                          {timeline
                            .slice()
                            .reverse()
                            .map((t, i) => (
                              <li key={i}>
                                <span className="text-muted">{fmtMskShort(t.ts)}</span>{" "}
                                {t.event}
                                {t.detail ? ` — ${t.detail}` : ""}
                              </li>
                            ))}
                        </ul>
                      </details>
                    )}
                    </details>
                    <div className="flex flex-wrap gap-1.5 pt-1">
                      {g.status === "draft" && (
                        <>
                          <button
                            className="rounded-lg border border-accent px-2 py-0.5 text-[0.7rem] text-accent"
                            onClick={() =>
                              run(() => goalAction(g.goal_id, "start"), "цель запущена")
                            }
                          >
                            Запустить
                          </button>
                          <button
                            className="rounded-lg border border-edge px-2 py-0.5 text-[0.7rem] text-muted hover:text-text"
                            onClick={() => startEdit(g)}
                            title="Изменить формулировку, метрику и лимиты до запуска"
                          >
                            Редактировать
                          </button>
                        </>
                      )}
                      {g.status === "active" && (
                        <button
                          className="rounded-lg border border-edge px-2 py-0.5 text-[0.7rem]"
                          onClick={() =>
                            run(() => goalAction(g.goal_id, "pause"), "приостановлена")
                          }
                        >
                          Пауза
                        </button>
                      )}
                      {g.status === "paused" && (
                        <button
                          className="rounded-lg border border-ok px-2 py-0.5 text-[0.7rem] text-ok"
                          onClick={() =>
                            run(() => goalAction(g.goal_id, "resume"), "продолжена")
                          }
                        >
                          Продолжить
                        </button>
                      )}
                      {["active", "paused"].includes(g.status) && (
                        <button className="rounded-lg border border-edge px-2 py-1 text-xs text-muted"
                          onClick={() => run(() => goalAction(g.goal_id, "close-not-achieved"), "Цель закрыта без достижения результата")}>
                          Завершить без результата
                        </button>
                      )}
                      {["active", "paused"].includes(g.status) && (
                        <button
                          className="rounded-lg border border-edge px-2 py-0.5 text-[0.7rem]"
                          onClick={() =>
                            run(() => goalAction(g.goal_id, "cancel"), "цель отменена")
                          }
                        >
                          Отменить
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
