import { useEffect, useState } from "react";
import ActionPlansPanel from "./ActionPlansPanel";
import TestFactoryPanel from "./TestFactoryPanel";
import BugReproPanel from "./BugReproPanel";
import Page from "./ui/Page";
import TaskOpenPerformance from "./TaskOpenPerformance";
import ReqMetricsPanel from "./ReqMetricsPanel";
import {
  decideGrant,
  getHealth,
  getLlmMetrics,
  getQualityDashboard,
  getSettings,
  getSystemStatus,
  listGrants,
  listTasks,
  revokeGrant,
  patchTask,
  listAgentProfiles,
  listHarness,
  resetAgentProfile,
  saveAgentProfile,
  setAgentEnabled,
  setVoice as apiSetVoice,
  type AgentProfilesView,
  type HarnessAdapter,
  type Health,
  type LlmMetrics,
  type OwnerGrant,
  type QualityDashboard,
  type SystemStatus,
  type VoiceSettings,
} from "../api";
import type { AgentProfile, Task } from "../types";
// T684 (уточнение): выбор нейроголоса в диагностике — тот же список и та же
// синхронизация (localStorage + voice.neural на сервере), что у селектора
// озвучки чата задачи.
import { NEURAL_VOICES, VOICE_STORAGE_KEY, VOICE_ID_BROWSER, DEFAULT_VOICE } from "./TaskResultSpeech";

type LoopStatus = {
  ok?: boolean;
  at?: string;
  age_s?: number;
  error?: string;
};

function fmtSec(v?: number | null): string {
  if (v == null) return "—";
  if (v < 60) return `${Math.round(v)} c`;
  if (v < 3600) return `${Math.round(v / 60)} мин`;
  return `${(v / 3600).toFixed(1)} ч`;
}

function fmtRate(v?: number | null): string {
  return v == null ? "нет данных" : `${(v * 100).toFixed(1)} %`;
}

export default function DiagnosticsPanel({ onClose, onOpenTask, onOpenGoals }: {
  onClose: () => void;
  onOpenTask?: (id: string) => void;
  /** T3490: открыть раздел «Цели» (панель целей из диагностики убрана). */
  onOpenGoals?: () => void;
}) {
  const [health, setHealth] = useState<Health | null>(null);
  const [metrics, setMetrics] = useState<LlmMetrics | null>(null);
  const [system, setSystem] = useState<SystemStatus | null>(null);
  const [error, setError] = useState("");
  // Agent Profiles (Фаза 7, T384): роли исполнителей с caps/предпочтениями
  const [profiles, setProfiles] = useState<AgentProfilesView | null>(null);
  const [harness, setHarness] = useState<HarnessAdapter[]>([]);
  // Голосовые уведомления о ручных действиях (T415): голос, темп, вкл/выкл
  const [voice, setVoiceCfg] = useState<VoiceSettings | null>(null);
  // T684 (уточнение): выбранный нейроголос (тот же, что в озвучке чата)
  const [neuralVoice, setNeuralVoice] = useState<string>(DEFAULT_VOICE);
  const [voiceMsg, setVoiceMsg] = useState<string | null>(null);
  const [editProf, setEditProf] = useState<{ name: string; profile: AgentProfile } | null>(null);
  const [profMsg, setProfMsg] = useState<string | null>(null);
  // Дашборд качества (T427/P4-17) и застрявшие задачи (T427/P1-8)
  const [quality, setQuality] = useState<QualityDashboard | null>(null);
  const [stuck, setStuck] = useState<Task[]>([]);
  // Гранты владельца (assistant-007, T742): заявки на destructive/публикации
  const [grants, setGrants] = useState<OwnerGrant[]>([]);
  const [grantsMsg, setGrantsMsg] = useState<string | null>(null);
  const [stuckMsg, setStuckMsg] = useState<string | null>(null);

  useEffect(() => {
    let closed = false;
    const load = async () => {
      try {
        const [h, m, s, pr, hr, st, qd, tasks, gr] = await Promise.all([
          getHealth(), getLlmMetrics(), getSystemStatus(),
          listAgentProfiles(), listHarness(), getSettings().catch(() => null),
          getQualityDashboard().catch(() => null),
          listTasks().catch(() => [] as Task[]),
          listGrants().catch(() => ({ grants: [] as OwnerGrant[] })),
        ]);
        if (closed) return;
        setHealth(h);
        setMetrics(m);
        setSystem(s);
        setProfiles(pr);
        setHarness(hr.adapters ?? []);
        setQuality(qd);
        setGrants((gr?.grants ?? []).slice(-20).reverse());
        // Застрявшие (T427/P1-8): бэкофф/охлаждение после неудач агентов —
        // их можно переназначить другому runner-у одной кнопкой
        const now = Date.now();
        setStuck(tasks.filter((t) => {
          if (t.status === "done" || t.status === "archived" || t.status === "dropped") return false;
          const fails = t.agent_fail_at ? Object.keys(t.agent_fail_at).length : 0;
          if (t.next_claim_after) {
            const at = Date.parse(t.next_claim_after);
            if (!Number.isNaN(at) && now - at > 60_000) return true;
          }
          return fails > 0;
        }).slice(0, 8));
        if (st?.voice) setVoiceCfg(st.voice);
        setError("");
      } catch (e) {
        if (!closed) setError(e instanceof Error ? e.message : String(e));
      }
    };
    load();
    const iv = setInterval(load, 10000);
    return () => {
      closed = true;
      clearInterval(iv);
    };
  }, []);

  // T684 (уточнение): нейроголос диагностики = выбор озвучки чата:
  // localStorage приоритетнее (как в TaskResultSpeech), иначе — серверное voice.neural.
  useEffect(() => {
    let next = DEFAULT_VOICE;
    try {
      const saved = window.localStorage.getItem(VOICE_STORAGE_KEY);
      if (saved && NEURAL_VOICES.some((o) => o.id === saved)) next = saved;
      else if (voice?.neural && NEURAL_VOICES.some((o) => o.id === voice.neural)) next = voice.neural;
    } catch {
      if (voice?.neural && NEURAL_VOICES.some((o) => o.id === voice.neural)) next = voice.neural;
    }
    setNeuralVoice(next);
  }, [voice?.neural]);

  // T684 (уточнение владельца): список «голос say» — абсолютно тот же, что у
  // «нейроголос»; при озвучке bridge резолвит имя в установленный русский
  // системный голос. Сохранённое имя вне списка (напр. Milena) показываем
  // отдельной опцией, чтобы селект не врал о текущем выборе.
  const sayOptions = voice?.name && !NEURAL_VOICES.some((o) => o.id === voice.name)
    ? [...NEURAL_VOICES, { id: voice.name, label: voice.name }]
    : NEURAL_VOICES;

  const loops = (health?.loops ?? {}) as Record<string, LoopStatus>;

  // Голосовые уведомления (T415): сохранение поля голоса/темпа/вкл-выкл
  const saveVoice = async (patch: { enabled?: boolean; name?: string; rate?: number }) => {
    setVoiceMsg(null);
    try {
      const s = await apiSetVoice(patch);
      setVoiceCfg(s.voice ?? null);
      setVoiceMsg("✓ сохранено");
    } catch (e) {
      setVoiceMsg("✖ " + String((e as Error)?.message || e));
    }
  };

  // Вкл/выкл агента (T365): выключенный не берёт новые задачи; после клика
  // перечитываем статус, чтобы кнопка отразила новое состояние
  const toggleAgent = async (agent: string, enabled: boolean) => {
    try {
      await setAgentEnabled(agent, enabled);
      setSystem(await getSystemStatus());
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const saveProfile = async () => {
    if (!editProf) return;
    setProfMsg(null);
    try {
      await saveAgentProfile(editProf.name, editProf.profile);
      setProfiles(await listAgentProfiles());
      setProfMsg("✓ Профиль «" + editProf.name + "» сохранён");
    } catch (e) {
      setProfMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  // Переназначить runner застрявшей задачи (T427/P1-8): PATCH runner
  const reassign = async (id: string, runner: string) => {
    setStuckMsg(null);
    try {
      await patchTask(id, { runner: runner || null });
      setStuck(await listTasks().then((all) => all.filter((t) => {
        if (t.status === "done" || t.status === "archived" || t.status === "dropped") return false;
        return (t.agent_fail_at ? Object.keys(t.agent_fail_at).length : 0) > 0 || Boolean(t.next_claim_after);
      }).slice(0, 8)));
      setStuckMsg("✓ " + id + " → runner: " + (runner || "any"));
    } catch (e) {
      setStuckMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  const resetProfile = async (name: string) => {
    setProfMsg(null);
    try {
      await resetAgentProfile(name);
      setProfiles(await listAgentProfiles());
      setProfMsg("✓ Профиль «" + name + "» возвращён к дефолту");
    } catch (e) {
      setProfMsg("✖ " + String((e as Error)?.message || e).slice(0, 200));
    }
  };

  return (
    <Page
      icon="🩺"
      title="Диагностика"
      subtitle="Состояние очереди, оркестратора, фоновых циклов и моделей"
      onClose={onClose}
    >
      <div className="p-4 space-y-4">
        <TaskOpenPerformance onOpenTask={onOpenTask} />
        <ReqMetricsPanel />
        {error && (
          <div className="rounded-lg border border-rose-400/30 bg-rose-500/15 p-3 text-sm text-rose-200">
            {error}
          </div>
        )}
          <section className="grid grid-cols-2 md:grid-cols-4 gap-2">
            {[
              ["Открыто", health?.open_tasks],
              ["В работе", health?.in_progress],
              ["Runner", health?.running],
              ["Агент", health?.agent_alive ? "жив" : "нет"],
            ].map(([label, value]) => (
              <div key={String(label)} className="rounded-xl border border-edge bg-panel-2/50 p-3">
                <div className="text-xs text-muted">{label}</div>
                <div className="text-lg font-semibold">{String(value ?? "—")}</div>
              </div>
            ))}
          </section>

          <section className="grid grid-cols-2 md:grid-cols-4 gap-2">
            {[
              ["Старейшая открытая", health?.queue_metrics?.oldest_open
                ? `${fmtSec(health.queue_metrics.oldest_open.age_s)} · ${health.queue_metrics.oldest_open.id}`
                : "—"],
              ["Старейшая в работе", health?.queue_metrics?.oldest_in_progress
                ? `${fmtSec(health.queue_metrics.oldest_in_progress.age_s)} · ${health.queue_metrics.oldest_in_progress.id}`
                : "—"],
              ["Среднее до claim", fmtSec(health?.queue_metrics?.avg_claim_latency_s)],
              ["Последний итог", health?.queue_metrics?.last_terminal
                ? `${health.queue_metrics.last_terminal.status} · ${health.queue_metrics.last_terminal.id}`
                : "—"],
            ].map(([label, value]) => (
              <div key={label} className="rounded-xl border border-edge bg-panel-2/50 p-3 min-w-0">
                <div className="text-xs text-muted">{label}</div>
                <div className="text-sm font-medium truncate" title={value}>{value}</div>
              </div>
            ))}
          </section>

          {health?.code?.restart_needed && (
            <div className="rounded-lg border border-amber-400/40 bg-amber-500/15 p-3 text-sm text-amber-200" data-testid="diag-restart-needed">
              ⚠ Правки кода не в рантайме: свежий файл <code>{health.code.newest_file}</code>
              {" "}изменён позже старта процесса. Нужен рестарт: <code>! bash scripts/fix-net.sh</code>
            </div>
          )}

          {health?.llm_readiness && (
            <section className="rounded-xl border border-edge bg-panel-2/30 p-3" aria-label="Готовность моделей">
              <h3 className="text-sm font-semibold mb-2">Готовность моделей</h3>
              <div className="space-y-3">
                {(["exec", "adviser"] as const).map((role) => {
                  const readiness = health.llm_readiness![role];
                  const label = readiness.state === "READY" ? "Работает"
                    : readiness.state === "DEGRADED" ? "Работа не подтверждена полностью"
                    : "Недоступен";
                  return (
                    <div key={role} className="text-sm">
                      <div className="font-medium">
                        {role === "exec" ? "Исполнитель подзадач" : "Советник"}: {label}
                      </div>
                      <p className="text-xs text-muted mt-1 break-words">{readiness.reason}</p>
                    </div>
                  );
                })}
              </div>
              <p className="text-xs text-muted mt-3">Обычные задачи выполняют агенты очереди. Модели настраиваются в «Подключениях».</p>
            </section>
          )}

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-quality">
            <h3 className="text-sm font-semibold mb-2">Качество очереди ({quality?.window_days ?? 14} дней)</h3>
            {!quality ? (
              <div className="text-sm text-muted">Нет данных.</div>
            ) : (
              <>
                <div className="grid grid-cols-2 md:grid-cols-4 gap-2">
                  {[
                    ["Завершено", quality.done],
                    ["Возвраты после завершения", fmtRate(quality.reopen_rate)
                      + (quality.reopen_denominator == null ? "" : ` (${quality.reopened_tasks ?? 0}/${quality.reopen_denominator} задач)`)],
                    ["С первого раза", fmtRate(quality.first_try_rate)
                      + (quality.first_try_measured == null ? "" : ` (${quality.first_try_done ?? 0}/${quality.first_try_measured})`)],
                    ["Среднее известных попыток", quality.avg_attempts == null ? "нет данных"
                      : String(quality.avg_attempts) + (quality.attempts_measured == null ? "" : ` (${quality.attempts_measured} задач)`)],
                    ["Заблокировано сейчас", quality.blocked + " (" + (quality.blocked_share * 100).toFixed(1) + " %)"],
                    ["Медиана решения", fmtSec(quality.median_solve_s)],
                    ["Доработки по проверкам", fmtRate(quality.false_completion_rate)
                      + (quality.checked_done ? ` (${quality.false_completed ?? 0}/${quality.checked_done})` : "")],
                    ["Покрытие проверками", fmtRate(quality.check_coverage)
                      + (quality.checked_done == null ? "" : ` (${quality.checked_done}/${quality.done})`)],
                  ].map(([label, value]) => (
                    <div key={String(label)} className="rounded-lg bg-surface/70 border border-edge p-2">
                      <div className="text-[0.75rem] text-muted">{label}</div>
                      <div className="text-sm font-medium">{String(value)}</div>
                    </div>
                  ))}
                </div>
                {quality.trend.length > 0 && (
                  <div className="mt-2 flex items-end gap-1 h-12">
                    {quality.trend.slice(-14).map((d) => {
                      const max = Math.max(...quality.trend.map((x) => x.done), 1);
                      return (
                        <div key={d.day} title={`${d.day} МСК: завершено ${d.done}`}
                          className="flex-1 rounded-t bg-accent/70 min-w-[6px]"
                          style={{ height: `${Math.max(8, (d.done / max) * 100)}%` }} />
                      );
                    })}
                  </div>
                )}
                <div className="mt-1 text-[0.75rem] text-muted">
                  Возвратов: {quality.reopened} · замерено решений: {quality.solved_measured}
                  {quality.first_try_unknown != null && ` · первый запуск неизвестен: ${quality.first_try_unknown} завершений`}
                  {quality.attempts_unknown != null && ` · попытки для среднего не измерены: ${quality.attempts_unknown}`}
                  {quality.done_time_estimated != null && ` · дата завершения оценена: ${quality.done_time_estimated}`}
                </div>
                <p className="mt-1 text-[0.75rem] text-muted">
                  Завершение и возврат учитываются по истории статусов; дни графика по МСК.
                  Наличие отчёта и ожидание ревью не считаются проверкой. Возврат с новым объёмом не доказывает ошибку.
                </p>
                {quality.data_quality && (
                  <p className="mt-1 text-[0.75rem] text-muted">
                    В истории всей очереди: без переходов {quality.data_quality.history_missing_tasks};
                    возможно усечена {quality.data_quality.history_capped_tasks};
                    повреждена {quality.data_quality.history_invalid_tasks}.
                  </p>
                )}
              </>
            )}
          </section>

          {/* Подозрения на зависание (T623): lease-аномалии + backoff */}
          {(health?.stuck_tasks?.total ?? 0) > 0 && (
            <section className="rounded-xl border border-bad/40 bg-bad/5 p-3" data-testid="diag-hanging">
              <h3 className="text-sm font-semibold mb-2 text-bad">
                ⏸ Подозрения на зависание — {health?.stuck_tasks?.total}
              </h3>
              <div className="space-y-1 text-xs">
                {[
                  { key: "expired_lease", label: "в работе, аренда истекла" },
                  { key: "no_lease", label: "в работе, аренды нет" },
                  { key: "backoff", label: "в backoff/ожидании (attempts ≥ 3)" },
                ].map(({ key, label }) => {
                  const ids =
                    key === "expired_lease" ? health?.stuck_tasks?.expired_lease ?? []
                    : key === "no_lease" ? health?.stuck_tasks?.no_lease ?? []
                    : health?.stuck_tasks?.backoff ?? [];
                  if (!ids.length) return null;
                  return (
                    <div key={key}>
                      <div className="font-medium text-text/90">
                        {label}: <span className="font-semibold">{ids.length}</span>
                      </div>
                      <div className="flex flex-wrap gap-1 pt-0.5">
                        {ids.map((tid) => (
                          <button
                            key={tid}
                            onClick={() => onOpenTask?.(tid)}
                            title={tid + " · открыть задачу"}
                            className="rounded-md border border-edge bg-surface/70 px-1.5 py-0.5 font-mono text-[0.75rem] hover:border-accent-2/40"
                          >
                            {tid}
                          </button>
                        ))}
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}

          {stuck.length > 0 && (
            <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-stuck">
              <h3 className="text-sm font-semibold mb-2">Застрявшие задачи (бэкофф/охлаждение)</h3>
              <div className="space-y-1.5">
                {stuck.map((t) => (
                  <div key={t.id} className="rounded-lg bg-surface/70 border border-edge p-2 text-sm">
                    <div className="flex items-center justify-between gap-2">
                      <span className="min-w-0 truncate font-mono text-xs">
                        {t.id} · {(t.text || "").slice(0, 60)}
                      </span>
                      <span className="flex items-center gap-1 text-xs">
                        {(t.runner ? [t.runner, "any", "claude", "codex", "opencode", "gpt-oss"] : ["any", "claude", "codex", "opencode", "gpt-oss"])
                          .filter((v, i, a) => a.indexOf(v) === i)
                          .map((r) => (
                            <button key={r}
                              onClick={() => reassign(t.id, r)}
                              title={"переназначить runner: " + (r || "any")}
                              className={"px-1.5 py-0.5 rounded-md border text-[0.75rem] " +
                                ((t.runner || "any") === r ? "border-accent bg-accent/15" : "border-edge text-muted hover:text-text")}>
                              {r || "any"}
                            </button>
                          ))}
                      </span>
                    </div>
                  </div>
                ))}
                {stuckMsg && <div className="text-[0.75rem] text-muted">{stuckMsg}</div>}
              </div>
            </section>
          )}

          {/* Гранты владельца (assistant-007, T742): заявки агентов на
              destructive/публикации — решение владельца одной кнопкой */}
          {grants.length > 0 && (
            <section className="rounded-xl border border-edge bg-panel-2/30 p-3" data-testid="diag-grants">
              <h3 className="text-sm font-semibold mb-2">
                Разрешения (гранты) — {grants.filter((g) => g.status === "requested").length} ожидают решения
              </h3>
              <p className="text-xs text-muted mb-2">
                Агент не может одобрить сам себя: destructive-инструменты и внешние
                публикации MCP требуют вашего разрешения. Для публикации видны
                получатель и текст; согласие на одну публикацию не распространяется
                на другие. Отзыв блокирует ещё не выполненные действия.
              </p>
              <div className="space-y-1.5">
                {grants.map((g) => (
                  <div key={g.id} className="rounded-lg bg-surface/70 border border-edge p-2 text-sm" data-status={g.status}>
                    <div className="flex items-center justify-between gap-2">
                      <span className="min-w-0 truncate text-xs font-medium">
                        {g.op === "mcp_publish" ? "Публикация" : "Destructive"} · {g.server}:{g.tool}
                        {g.target ? " → " + g.target : ""}
                      </span>
                      <span className={"rounded-md px-1.5 py-0.5 text-[0.75rem] border " +
                        (g.status === "requested" ? "border-warn bg-warn/10 text-warn"
                          : g.status === "granted" ? "border-ok bg-ok/10 text-ok"
                          : "border-edge text-muted")}>
                        {g.status}
                      </span>
                    </div>
                    {g.text && (
                      <div className="mt-1 whitespace-pre-wrap rounded bg-surface/60 p-1.5 text-[0.75rem] text-text/80">
                        {(g.text || "").slice(0, 300)}
                      </div>
                    )}
                    <div className="mt-1 flex items-center gap-2 text-[0.75rem] text-muted">
                      <span className="font-mono">{g.task_id || "—"} · {g.agent || "—"}</span>
                      {g.status === "requested" && (
                        <span className="ml-auto flex gap-1">
                          <button
                            onClick={async () => {
                              try { await decideGrant(g.id, "grant"); setGrantsMsg(null); }
                              catch (e) { setGrantsMsg(e instanceof Error ? e.message : String(e)); }
                            }}
                            className="rounded-md border border-ok px-1.5 py-0.5 hover:bg-ok/10"
                            title="Разрешить это действие">
                            Одобрить
                          </button>
                          <button
                            onClick={async () => {
                              try { await decideGrant(g.id, "deny"); setGrantsMsg(null); }
                              catch (e) { setGrantsMsg(e instanceof Error ? e.message : String(e)); }
                            }}
                            className="rounded-md border border-edge px-1.5 py-0.5 hover:text-bad"
                            title="Отклонить заявку">
                            Отклонить
                          </button>
                        </span>
                      )}
                      {g.status === "granted" && (
                        <button
                          onClick={async () => {
                            try { await revokeGrant(g.id); setGrantsMsg(null); }
                            catch (e) { setGrantsMsg(e instanceof Error ? e.message : String(e)); }
                          }}
                          className="ml-auto rounded-md border border-bad/60 px-1.5 py-0.5 text-bad hover:bg-bad/10"
                          title="Отозвать: невыполненные действия будут заблокированы">
                          Отозвать
                        </button>
                      )}
                    </div>
                  </div>
                ))}
                {grantsMsg && <div className="text-[0.75rem] text-bad">{grantsMsg}</div>}
              </div>
            </section>
          )}

          {/* Автопилот целей (T3490): панель переехала в раздел «Цели» */}
          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-1">Цели</h3>
            <p className="text-xs text-muted mb-2">
              Автопилот целей вынесен в отдельный раздел: карточки с
              прогрессом, типизированные формы создания и редактирования.
            </p>
            <button
              className="text-xs px-2 py-1 rounded-lg border border-accent text-accent hover:bg-accent/10"
              onClick={onOpenGoals}
            >
              Открыть «Цели» →
            </button>
          </section>

          {/* Предпросмотр последствий (фича 21/30, T1499): планы изменений
              агентов — approve/apply владельцем */}
          <ActionPlansPanel />

          {/* Фабрика тестов (фича 28/30, T1518): планы тестов по диффу,
              прогоны, приёмка владельцем */}
          <TestFactoryPanel />

          {/* Воспроизводитель ошибок (фича 27/30, T1517): кейсы багов,
              воспроизведение в worktree, верификация исправлений */}
          <BugReproPanel />

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Голосовые уведомления</h3>
            <p className="text-xs text-muted mb-2">
              Когда задача требует ручного действия (approval-этап workflow, предел
              доработок, агент вернул задачу как заблокированную) — голосом:
              «Требуется ручное действие по задаче Т номер». Голос — тот же
              нейроголос edge-tts, что и при чтении чата (выбирается здесь или
              в селекторе озвучки задачи — выбор синхронизирован); недоступен —
              системный голос macOS (say).
            </p>
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <label className="flex items-center gap-1.5 cursor-pointer select-none">
                <input
                  type="checkbox"
                  data-testid="diag-voice-enabled"
                  checked={voice?.enabled ?? true}
                  onChange={(e) => saveVoice({ enabled: e.target.checked })}
                />
                <span>включены</span>
              </label>
              <label className="flex items-center gap-1.5">
                <span className="text-xs text-muted">нейроголос</span>
                <select
                  data-testid="diag-voice-neural"
                  className="w-44 rounded-md border border-edge bg-panel px-2 py-1 text-sm"
                  value={neuralVoice}
                  title="Нейроголос уведомлений (edge-tts) — тот же селектор, что в озвучке чата задачи; выбор синхронизирован"
                  onChange={(e) => {
                    const next = e.target.value;
                    setNeuralVoice(next);
                    // Как в чате (T677): серверу шлём только нейроголос, браузерный — локально.
                    if (next !== VOICE_ID_BROWSER) {
                      void apiSetVoice({ neural: next })
                        .then((sv) => setVoiceCfg(sv.voice ?? null))
                        .catch(() => {});
                    }
                    try {
                      window.localStorage.setItem(VOICE_STORAGE_KEY, next);
                    } catch { /* без localStorage — выбор живёт до перезагрузки */ }
                  }}
                >
                  {NEURAL_VOICES.map((o) => (
                    <option key={o.id} value={o.id}>{o.label}</option>
                  ))}
                </select>
              </label>
              <label className="flex items-center gap-1.5">
                <span className="text-xs text-muted">голос say</span>
                <select
                  data-testid="diag-voice-name"
                  className="w-40 rounded-md border border-edge bg-panel px-2 py-1 text-sm"
                  value={voice?.name ?? ""}
                  title="Тот же список, что у нейроголоса; запасной канал say при озвучке использует ближайший установленный русский системный голос"
                  onChange={(e) => {
                    const v = e.target.value || "Milena";
                    if (v !== voice?.name) saveVoice({ name: v });
                  }}
                >
                  {sayOptions.map((o) => (
                    <option key={o.id} value={o.id}>{o.label}</option>
                  ))}
                </select>
              </label>
              <label className="flex items-center gap-1.5">
                <span className="text-xs text-muted">темп</span>
                <input
                  type="number" min={80} max={400}
                  className="w-20 rounded-md border border-edge bg-panel px-2 py-1 text-sm"
                  defaultValue={voice?.rate ?? 200}
                  key={"voice-rate-" + String(voice?.rate ?? "")}
                  onBlur={(e) => {
                    const v = Number(e.target.value) || 200;
                    if (v !== voice?.rate) saveVoice({ rate: v });
                  }}
                />
              </label>
              {voiceMsg && <span className="text-xs text-emerald-400">{voiceMsg}</span>}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Оркестратор</h3>
            <div className="grid grid-cols-2 md:grid-cols-4 gap-2 mb-2">
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[0.75rem] text-muted">режим</div>
                <div>{system?.orchestrator.enabled ? "динамический" : "статический"}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[0.75rem] text-muted">автоскейл</div>
                <div>{system?.orchestrator.autoscale ? "включён" : "выключен"}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[0.75rem] text-muted">кэш</div>
                <div>{system?.cache.entries ?? 0}</div>
              </div>
              <div className="rounded-lg bg-surface/70 border border-edge p-2">
                <div className="text-[0.75rem] text-muted">ML событий</div>
                <div>{system?.learning.events ?? 0}</div>
              </div>
            </div>
            <div className="space-y-2">
              {Object.entries(system?.orchestrator.agents ?? {}).map(([agent, info]) => (
                <div key={agent} className={`rounded-lg bg-surface/70 border border-edge p-2 ${info.enabled === false ? "opacity-70" : ""}`}>
                  <div className="flex items-center justify-between text-sm">
                    <span className="font-mono">{agent}</span>
                    <span className="flex items-center gap-2">
                      <span className="text-muted">активно {info.active} / слотов {info.alive_slots.length}/{info.desired_slots.length}</span>
                      <button
                        onClick={() => toggleAgent(agent, info.enabled === false)}
                        title={info.enabled !== false ? "выключить: агент не будет брать новые задачи" : "включить агента"}
                        className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs hover:bg-panel-2/80"
                      >
                        {info.enabled !== false ? "⏸ выкл" : "▶ вкл"}
                      </button>
                    </span>
                  </div>
                  {info.enabled === false && (
                    <div className="mt-1 text-[0.75rem] text-amber-300/90">выключен — новые задачи не берёт (текущая дорешается)</div>
                  )}
                  <div className="mt-1 h-1.5 rounded-full bg-panel overflow-hidden">
                    <div className="h-full bg-accent" style={{ width: `${Math.min(100, info.load * 100)}%` }} />
                  </div>
                  <div className="mt-1 text-[0.75rem] text-muted">{info.caps.join(", ")}</div>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Фоновые циклы</h3>
            <div className="space-y-2 text-sm">
              {Object.entries(loops).length === 0 && (
                <div className="text-muted">Циклы ещё не отчитывались.</div>
              )}
              {Object.entries(loops).map(([name, loop]) => (
                <div key={name} className="flex items-center justify-between gap-3 rounded-lg bg-surface/70 border border-edge p-2">
                  <div className="font-mono text-xs">{name}</div>
                  <div className={loop.ok ? "text-emerald-300" : "text-rose-300"}>
                    {loop.ok ? "ok" : "ошибка"} · {fmtSec(loop.age_s)}
                  </div>
                </div>
              ))}
              {Object.values(loops).some((l) => l.error) && (
                <pre className="mt-2 text-[0.75rem] whitespace-pre-wrap text-rose-200/90 bg-rose-500/10 p-2 rounded-lg">
                  {Object.values(loops).map((l) => l.error).filter(Boolean).join("\n")}
                </pre>
              )}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">LLM</h3>
            <div className="text-xs text-muted mb-2">
              circuit breaker: открыт {Object.values(metrics?.circuit_breakers ?? {}).filter((b) => b.open).length}
            </div>
            <div className="space-y-2">
              {Object.entries(metrics?.by_provider ?? {}).length === 0 && (
                <div className="text-sm text-muted">Вызовов ещё не было.</div>
              )}
              {Object.entries(metrics?.by_provider ?? {}).map(([provider, stat]) => (
                <div key={provider} className="flex items-center justify-between text-sm rounded-lg bg-surface/70 border border-edge p-2">
                  <span className="font-mono text-xs">{provider}</span>
                  <span className="text-muted tabular-nums">
                    ok {stat.ok} · fail {stat.fail} · {stat.avg_ms} ms
                  </span>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Роли исполнителей (Agent Profiles)</h3>
            <div className="text-xs text-muted mb-2">
              Профиль — роль, а не физический агент: caps отсекают несовместимых,
              preferred_agents дают бонус при ранжировании очереди.
            </div>
            <div className="space-y-1.5">
              {Object.entries(profiles?.profiles ?? {}).map(([name, prof]) => (
                <div key={name} className="rounded-lg bg-surface/70 border border-edge p-2">
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <span className="min-w-0 truncate">
                      <span className="font-mono text-xs">{name}</span>
                      {prof.title ? <span className="text-muted"> · {prof.title}</span> : null}
                    </span>
                    <button
                      onClick={() => { setEditProf({ name, profile: { ...prof } }); setProfMsg(null); }}
                      className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs hover:bg-panel-2/80"
                      title="Редактировать профиль"
                    >
                      ✎ править
                    </button>
                  </div>
                  <div className="mt-1 text-[0.75rem] text-muted">
                    caps: {(prof.caps ?? []).join(", ") || "—"} · предпочитаемые: {(prof.preferred_agents ?? []).join(", ") || "—"}
                  </div>
                </div>
              ))}
              {editProf && (
                <div className="rounded-lg bg-panel-2 border border-accent/40 p-3 space-y-2">
                  <div className="text-sm font-medium">{editProf.name}</div>
                  {(["caps", "preferred_agents"] as const).map((field) => (
                    <div key={field}>
                      <div className="text-[0.75rem] text-muted mb-1">
                        {field === "caps" ? "Возможности (caps)" : "Предпочтительные исполнители"}
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {(field === "caps"
                          ? (profiles?.known_caps ?? [])
                          : (profiles?.adapters ?? [])
                        ).map((opt) => {
                          const arr: string[] = (editProf.profile[field] as string[]) ?? [];
                          const on = arr.includes(opt);
                          return (
                            <button
                              key={opt}
                              onClick={() =>
                                setEditProf({
                                  ...editProf,
                                  profile: {
                                    ...editProf.profile,
                                    [field]: on
                                      ? arr.filter((x) => x !== opt)
                                      : [...arr, opt],
                                  },
                                })
                              }
                              className={"px-2 py-0.5 rounded-md border text-xs " +
                                (on ? "border-accent bg-accent/15 text-text" : "border-edge text-muted hover:text-text")}
                            >
                              {opt}
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                  <label className="block">
                    <span className="text-[0.75rem] text-muted">Подсказки исполнителю (prompt_hints)</span>
                    <textarea
                      rows={3}
                      value={editProf.profile.prompt_hints ?? ""}
                      onChange={(e) =>
                        setEditProf({
                          ...editProf,
                          profile: { ...editProf.profile, prompt_hints: e.target.value },
                        })
                      }
                      className="mt-1 w-full rounded-md border border-edge bg-surface px-2 py-1 text-text"
                    />
                  </label>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={saveProfile}
                      className="px-2.5 py-1 rounded-md bg-accent text-white text-xs font-medium hover:bg-accent-2"
                    >
                      Сохранить
                    </button>
                    <button
                      onClick={() => resetProfile(editProf.name)}
                      className="px-2.5 py-1 rounded-md border border-edge text-muted text-xs hover:text-text"
                      title="Удалить оверрайд: профиль вернётся к встроенному дефолту"
                    >
                      ↩ к дефолту
                    </button>
                    <button
                      onClick={() => setEditProf(null)}
                      className="px-2.5 py-1 rounded-md border border-edge text-muted text-xs hover:text-text"
                    >
                      отмена
                    </button>
                    {profMsg && <span className="text-[0.75rem] text-muted">{profMsg}</span>}
                  </div>
                </div>
              )}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Harness: адаптеры-исполнители</h3>
            <div className="space-y-1.5">
              {harness.map((a) => (
                <div key={String(a.name)} className="flex items-center justify-between gap-2 rounded-lg bg-surface/70 border border-edge p-2">
                  <span className="font-mono text-xs">{String(a.name)}</span>
                  <span className="text-[0.75rem] text-muted">
                    {Object.entries(a.supports ?? {})
                      .filter(([, v]) => v)
                      .map(([k]) => k)
                      .join(", ") || "—"}
                  </span>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-xl border border-edge bg-panel-2/30 p-3">
            <h3 className="text-sm font-semibold mb-2">Индекс поиска</h3>
            <div className="text-sm text-muted">
              {health?.search_index?.error
                ? `Ошибка: ${health.search_index.error}`
                : `${health?.search_index?.tasks ?? 0} задач в SQLite/WAL-индексе`}
            </div>
          </section>
      </div>
    </Page>
  );
}
