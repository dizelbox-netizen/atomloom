import { useCallback, useEffect, useState } from "react";
import {
  Goal,
  GoalTimelineEntry,
  GoalView,
  createGoal,
  goalAction,
  goalNextIteration,
  goalTimeline,
  goalView,
  listGoals,
  updateGoal,
} from "../api";
import { fmtMskHMS } from "../utils";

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

type FormValues = {
  title: string;
  scope: string;
  deadline: string;
  direction: string;
  baseline: string;
  target: string;
  unit: string;
  maxIterations: number;
};

const EMPTY_FORM: FormValues = {
  title: "",
  scope: "",
  deadline: "",
  direction: "increase",
  baseline: "",
  target: "",
  unit: "",
  maxIterations: 3,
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
      <span className="text-[0.7rem] text-muted">прогресс: не подтверждено</span>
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
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
          <Field
            label="Лимит итераций"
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

export default function GoalsPage() {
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
      setMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const toggle = async (id: string) => {
    if (open === id) {
      setOpen(null);
      return;
    }
    setOpen(id);
    setTimeline([]);
    setView(null);
    try {
      const out = await goalTimeline(id);
      setTimeline(out.timeline ?? []);
    } catch (e) {
      setMsg(e instanceof Error ? e.message : String(e));
    }
    try {
      setView(await goalView(id));
    } catch {
      // вид прогона недоступен — карточка цели остаётся рабочей
    }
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

  const activeCount = goals.filter((g) => g.status === "active").length;

  return (
    <div className="h-full overflow-y-auto" data-testid="goals-page">
      <div className="mx-auto max-w-3xl p-4 pb-10">
        <div className="mb-4 flex items-start justify-between gap-3">
          <div>
            <h2 className="text-lg font-semibold">
              Цели{" "}{activeCount > 0 && (
                <span className="text-sm font-normal text-muted">
                  — {activeCount} в работе
                </span>
              )}
            </h2>
            <p className="mt-1 max-w-xl text-xs text-muted">
              Долгоживущие цели над задачами: измеримый критерий, ограниченные
              итерации, оценка метрики по внешним доказательствам. При
              исчерпании лимита итераций цель ждёт вашего решения.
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
                className="rounded-xl border border-edge bg-surface/70 p-3"
              >
                <div className="flex items-center justify-between gap-2">
                  <button
                    className="min-w-0 flex-1 truncate text-left text-sm font-medium hover:text-accent"
                    onClick={() => toggle(g.goal_id)}
                    title={isOpen ? "Свернуть" : "Развернуть цель"}
                  >
                    {g.title}
                  </button>
                  <span
                    className={`shrink-0 rounded-full border px-2 py-0.5 text-[0.65rem] ${STATUS_BADGE[g.status] ?? "border-edge text-muted"}`}
                  >
                    {STATUS_LABEL[g.status] ?? g.status}
                  </span>
                </div>
                <div className="mt-2">
                  <Progress g={g} />
                </div>
                <div className="mt-1 text-[0.7rem] text-muted">
                  метрика: {g.baseline} → {g.target} {g.success_metric.unit || ""} ·
                  итерация {g.run?.iteration ?? 0}/{g.max_iterations}
                  {g.run?.stage === "needs_owner" && (
                    <span className="text-warn"> · ждёт вашего решения</span>
                  )}
                </div>
                {isOpen && (
                  <div className="mt-2 space-y-1.5">
                    <div className="text-[0.7rem]">
                      следующий шаг: {g.run?.next_action || "старт цели"}
                    </div>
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
                          ? ` · план v{view.strategy.plan_version}`
                          : ""}
                      </div>
                    )}
                    {view?.budget && (
                      <div className="text-[0.7rem] text-muted">
                        бюджет: итераций {view.budget.iterations_used}/
                        {view.budget.max_iterations}
                        {view.budget.max_tasks
                          ? ` · задач {view.budget.iterations_used}/{view.budget.max_tasks}`
                          : ""}{" "}
                        · время {Math.round(view.budget.elapsed_s / 60)} мин
                        {view.budget.wallclock_limit_s
                          ? ` / {Math.round(view.budget.wallclock_limit_s / 60)} мин`
                          : ""}
                      </div>
                    )}
                    {view?.decisions_needed?.length ? (
                      <div className="text-[0.7rem] text-warn">
                        от вас требуется: {view.decisions_needed[0]}
                      </div>
                    ) : null}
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
                    {view?.failed_attempts?.length ? (
                      <details className="text-[0.7rem]">
                        <summary className="cursor-pointer text-bad">
                          Неудачные гипотезы ({view.failed_attempts.length})
                        </summary>
                        <ul className="ml-4 mt-1 list-disc">
                          {view.failed_attempts.map((f, i) => (
                            <li key={i}>
                              {String(f.observed)} {g.success_metric.unit} против
                              цели {String(f.target)}
                              {f.note ? ` — ${f.note}` : ""}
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
                        ({fmtMskHMS(g.last_evaluation.checked_at)})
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
                      <details className="text-[0.7rem]" open>
                        <summary className="cursor-pointer text-muted">
                          История ({timeline.length})
                        </summary>
                        <ul className="mt-1 space-y-0.5">
                          {timeline
                            .slice()
                            .reverse()
                            .map((t, i) => (
                              <li key={i}>
                                <span className="text-muted">{fmtMskHMS(t.ts)}</span>{" "}
                                {t.event}
                                {t.detail ? ` — ${t.detail}` : ""}
                              </li>
                            ))}
                        </ul>
                      </details>
                    )}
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
                      {g.run?.stage === "planned" && g.status === "active" && (
                        <button
                          className="rounded-lg border border-accent px-2 py-0.5 text-[0.7rem] text-accent"
                          onClick={() =>
                            run(
                              () => goalNextIteration(g.goal_id),
                              "следующая итерация запущена",
                            )
                          }
                        >
                          Следующая итерация
                        </button>
                      )}
                      {g.run?.stage === "needs_owner" && (
                        <>
                          <button
                            className="rounded-lg border border-accent px-2 py-0.5 text-[0.7rem] text-accent"
                            onClick={() =>
                              run(
                                () => goalNextIteration(g.goal_id),
                                "следующая итерация запущена",
                              )
                            }
                          >
                            Ещё попытка
                          </button>
                          <button
                            className="rounded-lg border border-bad px-2 py-0.5 text-[0.7rem] text-bad"
                            onClick={() =>
                              run(() => goalAction(g.goal_id, "cancel"), "цель отменена")
                            }
                          >
                            Закрыть как не достигнутую
                          </button>
                        </>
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
