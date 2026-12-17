import { SectionHeader } from "./ui/Page";
/** «Чему я научился» (промпт 04/30, T1513): подтверждение правил,
 *  извлечённых из исправлений владельца. Карточка предложения «до/после/
 *  где применять», правка текста и scope перед утверждением, история
 *  использования и кнопка «Это правило тут неуместно» (отключение).
 *  Отключённое/отклонённое правило в новые применения не попадает. */
import { useCallback, useEffect, useState } from "react";
import {
  disableLearningRule,
  enableLearningRule, savePreference, removePreference,
  approveLearningRule,
  getLearningProposals,
  getLearningRuleUsage,
  getLearningRules,
  rejectLearningRule,
  type LearningExample,
  type LearningRule,
  type LearningStats,
  type LearningUsageEntry,
} from "../api";
import { fmtMskShort } from "../utils";

type Proposal = { rule: LearningRule; example: LearningExample };
type EditDraft = { text: string; tags: string };
type UsageInfo = { usage: LearningUsageEntry[]; total: number };

const STATUS_BADGE: Record<LearningRule["status"], string> = {
  proposed: "предложено",
  approved: "действует",
  rejected: "отклонено",
  disabled: "отключено",
};

function errMsg(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function scopeText(rule: LearningRule): string {
  const tags = (rule.scope.tags || []).join(", ");
  const base = tags ? tags : "все задачи";
  return rule.scope.project ? base + " · проект " + rule.scope.project : base;
}

function metaText(rule: LearningRule): string {
  const who = rule.approved_by ? " · подтвердил: " + rule.approved_by : "";
  return "Примеров: " + rule.examples.length + " · версия " + rule.version + who;
}

/** Карточка одного правила: пример-первоисточник + текст + scope. */
function RuleCard({ rule, example }: { rule: LearningRule; example?: LearningExample }) {
  const scope = scopeText(rule);
  const meta = metaText(rule);
  const hasBeforeAfter = Boolean(example && (example.original_ref || example.edited_ref));
  const source = example && !hasBeforeAfter ? "Источник — уточнение в задаче " + example.task_id : "";
  return (
    <article>
      <div className="flex items-baseline justify-between gap-2">
        <h4 className="text-sm font-semibold">{rule.text}</h4>
        <span className="shrink-0 text-xs text-muted">{STATUS_BADGE[rule.status]}</span>
      </div>
      {hasBeforeAfter && example && (
        <div className="mt-2 grid gap-1 text-xs">
          <p className="text-muted">Было: <span className="text-text">{example.original_ref}</span></p>
          <p className="text-muted">Стало: <span className="text-text">{example.edited_ref}</span></p>
        </div>
      )}
      {source && <p className="mt-2 text-xs text-muted">{source}</p>}
      <p className="mt-2 text-xs text-muted">Где применять: {scope}</p>
      <p className="mt-1 text-xs text-muted">{meta}</p>
    </article>
  );
}

function parseTags(s: string): string[] {
  return s.split(",").map((t) => t.trim()).filter(Boolean);
}

export default function LearningWindow({ onClose }: { onClose: () => void }) {
  const [preference, setPreference] = useState("");
  const [tags, setTags] = useState("");
  const [proposals, setProposals] = useState<Proposal[]>([]);
  const [rules, setRules] = useState<LearningRule[]>([]);
  const [stats, setStats] = useState<LearningStats | null>(null);
  const [enabled, setEnabled] = useState(true);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  // правка перед утверждением: rule_id -> черновик текста и тегов
  const [editing, setEditing] = useState<Record<string, EditDraft>>({});
  const [usage, setUsage] = useState<Record<string, UsageInfo>>({});
  const [usageOpen, setUsageOpen] = useState("");

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [p, r] = await Promise.all([getLearningProposals(), getLearningRules()]);
      setProposals(p.proposals);
      setEnabled(p.enabled);
      setRules(r.rules);
      setStats(r.stats);
    } catch (e) {
      setError("Не удалось загрузить правила: " + errMsg(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const run = async (label: string, fn: () => Promise<unknown>) => {
    setNotice("");
    setError("");
    try {
      await fn();
      setNotice(label);
      await reload();
    } catch (e) {
      setError("Не удалось: " + errMsg(e));
    }
  };

  const editOf = (rule: LearningRule): EditDraft =>
    editing[rule.rule_id] ?? { text: rule.text, tags: (rule.scope.tags || []).join(", ") };

  const setDraft = (id: string, prev: EditDraft, text: string | null, tags: string | null) =>
    setEditing((m) => ({ ...m, [id]: { text: text ?? prev.text, tags: tags ?? prev.tags } }));

  const toggleUsage = async (id: string) => {
    if (usageOpen === id) {
      setUsageOpen("");
      return;
    }
    setUsageOpen(id);
    if (!usage[id]) {
      try {
        const u = await getLearningRuleUsage(id);
        setUsage((prev) => ({ ...prev, [id]: { usage: u.usage, total: u.total } }));
      } catch {
        setUsage((prev) => ({ ...prev, [id]: { usage: [], total: 0 } }));
      }
    }
  };

  const active = rules.filter((r) => r.status === "approved");
  const decided = rules.filter((r) => r.status === "rejected" || r.status === "disabled");
  const statsLine = stats
    ? "Примеров: " + stats.examples + ", правил: " + stats.rules +
      (stats.by_status.approved ? ", действует: " + stats.by_status.approved : "")
    : "";

  return (
    <div className="section-view" data-section="learning">
      <SectionHeader id="learning" onClose={onClose} subtitle={<>Правила из ваших исправлений действуют только после подтверждения. {statsLine}</>}>
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
      </SectionHeader>
      <div className="section-feed">
        {loading && <p role="status" className="text-muted">Загрузка…</p>}
        {error && <p role="alert" className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{notice}</p>}
        {!enabled && (
          <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">
            Обучение отключено. Ассистент пока не предлагает и не применяет правила.
          </p>
        )}

        {enabled && <form className="mb-5 space-y-2 rounded-xl border border-edge bg-panel p-4 text-sm" onSubmit={e => {
          e.preventDefault();
          void run("Предпочтение сохранено", async () => {
            await savePreference(preference, parseTags(tags)); setPreference(""); setTags("");
          });
        }}>
          <h3 className="font-semibold">Мои предпочтения</h3>
          <input className="w-full rounded-lg border border-edge bg-panel-2 p-2" value={preference} onChange={e => setPreference(e.target.value)}
            aria-label="Предпочтение" maxLength={1000} placeholder="Например, начинай ответ в треде с причины и ссылки на источник" />
          <div className="flex flex-wrap gap-2"><input className="min-w-0 grow rounded-lg border border-edge bg-panel-2 p-2" value={tags}
            aria-label="Теги предпочтения" placeholder="Теги через запятую. Без тегов — для всех задач" onChange={e => setTags(e.target.value)} />
            <button className="rounded-lg bg-accent px-4 py-2 text-white" disabled={!preference.trim() || loading}>Запомнить</button></div>
          <p className="text-xs text-muted">Правило получат исполнители подходящих задач. Не указывайте пароли и личные данные.</p>
          <details className="text-xs"><summary>Удалить сохранённое правило</summary>
            {rules.map(r => <div className="my-2 flex justify-between gap-2" key={r.rule_id}><span>{r.text}</span>
              <button type="button" className="text-bad" onClick={() => {
                if (confirm("Удалить правило «" + r.text + "»?")) void run("Правило удалено", () => removePreference(r.rule_id));
              }}>Удалить</button></div>)}
          </details>
        </form>}
        <section aria-label="Предложения правил">
          <h3 className="text-xs font-semibold text-muted">Ждут вашего решения</h3>
          {!loading && proposals.length === 0 && (
            <p className="mt-1 text-xs text-muted">
              Пока предложений нет: они появляются, когда вы исправляете ответ ассистента
              или пишете уточнение с предпочтением («для этой команды отвечай кратко»).
            </p>
          )}
          <div className="mt-2 space-y-3">
            {proposals.map((pr) => {
              const ed = editOf(pr.rule);
              return (
                <div key={pr.rule.rule_id} className="rounded-xl border border-edge bg-panel p-4">
                  <RuleCard rule={pr.rule} example={pr.example} />
                  <div className="mt-3 grid gap-2 text-xs md:grid-cols-2">
                    <label className="flex flex-col gap-1">
                      Текст правила (можно поправить)
                      <input value={ed.text}
                        onChange={(e) => setDraft(pr.rule.rule_id, ed, e.target.value, null)}
                        className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                    </label>
                    <label className="flex flex-col gap-1">
                      Область (теги через запятую; пусто — все задачи)
                      <input value={ed.tags} placeholder="напр. oms-team"
                        onChange={(e) => setDraft(pr.rule.rule_id, ed, null, e.target.value)}
                        className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                    </label>
                  </div>
                  <div className="mt-3 flex flex-wrap items-center gap-2">
                    <button
                      onClick={() => void run("Правило принято — действует", () =>
                        approveLearningRule(pr.rule.rule_id, {
                          text: ed.text,
                          scope: { tags: parseTags(ed.tags) },
                        }))}
                      className="rounded-lg border border-accent bg-accent/90 px-3 py-1.5 text-xs font-medium text-white hover:bg-accent">
                      Принять
                    </button>
                    <button
                      onClick={() => void run("Предложение отклонено — ассистент больше не будет его предлагать", () =>
                        rejectLearningRule(pr.rule.rule_id))}
                      className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
                      Отклонить
                    </button>
                    <button
                      onClick={() => void run("Пример сохранён, правило не создаётся — на этом ассистент не учится", () =>
                        rejectLearningRule(pr.rule.rule_id))}
                      className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
                      Не учиться на этом
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>

        <section aria-label="Действующие правила" className="mt-5">
          <h3 className="text-xs font-semibold text-muted">Действуют</h3>
          {active.length === 0 ? (
            <p className="mt-1 text-xs text-muted">Подтверждённых правил пока нет.</p>
          ) : (
            <div className="mt-2 space-y-3">
              {active.map((r) => (
                <ActiveRule key={r.rule_id} r={r}
                  usageOpen={usageOpen === r.rule_id} info={usage[r.rule_id]}
                  onUsage={() => void toggleUsage(r.rule_id)}
                  onDisable={() => void run("Правило отключено — применяться больше не будет", () =>
                    disableLearningRule(r.rule_id))} />
              ))}
            </div>
          )}
        </section>

        {decided.length > 0 && (
          <section aria-label="Отключённые и отклонённые" className="mt-5">
            <h3 className="text-xs font-semibold text-muted">Отключённые и отклонённые</h3>
            <div className="mt-2 space-y-2">
              {decided.map((r) => (
                <DecidedRule key={r.rule_id} r={r}
                  onEnable={() => void run("Правило снова действует", () => enableLearningRule(r.rule_id))} />
              ))}
            </div>
          </section>
        )}
      </div>
    </div>
  );
}

/** История применений правила (раскрывается кнопкой «История использования»). */
function UsageList({ info }: { info?: UsageInfo }) {
  const total = info ? info.total : 0;
  const entries = info ? info.usage : [];
  if (total === 0) {
    return <p className="mt-2 rounded-lg bg-panel-2 p-2 text-xs text-muted">Ещё не применялось.</p>;
  }
  return (
    <div className="mt-2 rounded-lg bg-panel-2 p-2 text-xs">
      <ul className="list-disc space-y-0.5">
        {entries.map((u, i) => (
          <li key={i}>
            {fmtMskShort(u.applied_at)} · задача <span className="font-mono">{u.task_id}</span> · {u.reason}
          </li>
        ))}
      </ul>
      {total > entries.length && <p className="mt-1 text-muted">…и ещё {total - entries.length}</p>}
    </div>
  );
}

/** Действующее правило: история применений + кнопка «Это правило тут неуместно». */
function ActiveRule({ r, onUsage, onDisable, usageOpen, info }: {
  r: LearningRule;
  onUsage: () => void;
  onDisable: () => void;
  usageOpen: boolean;
  info?: UsageInfo;
}) {
  return (
    <div className="rounded-xl border border-edge bg-panel p-4">
      <RuleCard rule={r} />
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <button onClick={onUsage} aria-expanded={usageOpen}
          className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
          {usageOpen ? "Скрыть историю" : "История использования"}
        </button>
        <button onClick={onDisable}
          className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
          Это правило тут неуместно
        </button>
      </div>
      {usageOpen && <UsageList info={info} />}
    </div>
  );
}

/** Отклонённое/отключённое правило: решение сохранено, отключённое можно вернуть. */
function DecidedRule({ r, onEnable }: { r: LearningRule; onEnable: () => void }) {
  return (
    <div className="flex items-center justify-between gap-2 rounded-xl border border-edge bg-panel px-4 py-3">
      <div className="min-w-0">
        <p className="truncate text-sm">{r.text}</p>
        <p className="text-xs text-muted">{STATUS_BADGE[r.status]}</p>
      </div>
      {r.status === "disabled" && (
        <button onClick={onEnable}
          className="shrink-0 rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
          Включить
        </button>
      )}
    </div>
  );
}
