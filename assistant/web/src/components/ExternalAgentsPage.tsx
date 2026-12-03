/** Внешние AI-команды (промпт 25/30, T1522): реестр внешних агентных
 *  служб и делегирование задач. Локальный MVP с mock-провайдером —
 *  без сети, флаг по умолчанию выключен (честный disabled-статус).
 *  Данные, передаваемые агенту, видны в карточке делегирования;
 *  команды из результата не исполняются. */
import { useCallback, useEffect, useState } from "react";
import {
  createDelegation,
  createExternalAgent,
  delegationAction,
  Delegation,
  getDelegations,
  getExternalAgents,
  patchExternalAgent,
  RemoteAgent,
} from "../api";
import { fmtMskShort } from "../utils";

const DELEGATION_LABEL: Record<Delegation["status"], string> = {
  pending: "Ожидает",
  running: "Исполняется",
  completed: "Завершено",
  failed: "Отклонено",
  blocked: "Недоступно",
  cancelled: "Отменено",
};

const DELEGATION_CLASS: Record<Delegation["status"], string> = {
  pending: "text-amber-500",
  running: "text-link",
  completed: "text-emerald-500",
  failed: "text-red-500",
  blocked: "text-muted",
  cancelled: "text-muted",
};

const CLASS_LABEL: Record<string, string> = {
  public: "публичный",
  internal: "внутренний",
  corporate: "корпоративный",
};

type Filter = "all" | "active" | "pending" | "completed" | "failed" | "blocked" | "cancelled";

export default function ExternalAgentsPage({ onClose }: { onClose: () => void }) {
  const [agents, setAgents] = useState<RemoteAgent[] | null>(null);
  const [items, setItems] = useState<Delegation[] | null>(null);
  const [status, setStatus] = useState<{ enabled: boolean; agents: number; delegations: number; active_delegations: number; executable_providers: string[] } | null>(null);
  const [filter, setFilter] = useState<Filter>("all");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [showDelegationForm, setShowDelegationForm] = useState(false);
  const [showAgentForm, setShowAgentForm] = useState(false);

  const [dAgent, setDAgent] = useState("");
  const [dObjective, setDObjective] = useState("");
  const [dRef, setDRef] = useState("");
  const [dClass, setDClass] = useState("public");
  const [dIdem, setDIdem] = useState("");
  const [dTaskRef, setDTaskRef] = useState("");
  const [dScenario, setDScenario] = useState("ok");

  const [aName, setAName] = useState("");
  const [aProvider, setAProvider] = useState<"mock" | "http">("mock");
  const [aEndpoint, setAEndpoint] = useState("");
  const [aCaps, setACaps] = useState("");
  const [aScopes, setAScopes] = useState("research");
  const [aClasses, setAClasses] = useState<string[]>(["public"]);

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      // при выключенном флаге /api/delegations отвечает 404 — не ошибка,
      // а честный disabled-статус (список делегаций просто пуст)
      const a = await getExternalAgents();
      setAgents(a.items);
      setStatus(a.status);
      if (a.status.enabled) {
        const d = await getDelegations(filter);
        setItems(d.items);
      } else {
        setItems([]);
      }
    } catch (e) {
      setError("Не удалось загрузить внешних исполнителей: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, [filter]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const doAgent = async (a: RemoteAgent, fields: Record<string, unknown>, ok: string) => {
    setBusy(a.agent_id);
    setError("");
    setNotice("");
    try {
      await patchExternalAgent(a.agent_id, fields);
      setNotice(ok);
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const doDelegation = async (d: Delegation, action: "cancel" | "execute", ok: string) => {
    setBusy(d.delegation_id + action);
    setError("");
    setNotice("");
    try {
      const r = await delegationAction(d.delegation_id, action, {});
      setNotice(ok + " (статус: " + DELEGATION_LABEL[r.delegation.status] + ")");
      await reload();
    } catch (e) {
      setError("Действие не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const submitDelegation = async () => {
    setBusy("delegation-form");
    setError("");
    setNotice("");
    try {
      const r = await createDelegation({
        agent_id: dAgent,
        objective: dObjective,
        context_refs: dRef.trim() ? [{ ref: dRef.trim(), classification: dClass }] : [],
        idempotency_key: dIdem.trim() || undefined,
        task_ref: dTaskRef.trim() || undefined,
        mock_scenario: dScenario,
      });
      setNotice(r.repeated
        ? "Такая делегация уже существует — повтор не создаёт дубль"
        : "Делегация создана (pending)");
      setShowDelegationForm(false);
      setDObjective("");
      setDRef("");
      setDIdem("");
      await reload();
    } catch (e) {
      setError("Создание не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const submitAgent = async () => {
    setBusy("agent-form");
    setError("");
    setNotice("");
    try {
      await createExternalAgent({
        name: aName,
        provider: aProvider,
        endpoint: aEndpoint,
        capabilities: aCaps.split(",").map((s) => s.trim()).filter(Boolean),
        allowed_scopes: aScopes.split(",").map((s) => s.trim()).filter(Boolean),
        trust_policy: { data_classification: aClasses },
      });
      setNotice("Агент зарегистрирован — нужен ваш апрув перед делегированием");
      setShowAgentForm(false);
      setAName("");
      setAEndpoint("");
      setACaps("");
      await reload();
    } catch (e) {
      setError("Регистрация не удалась: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setBusy("");
    }
  };

  const approvedAgents = (agents ?? []).filter((a) => a.approved && a.enabled);

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Внешние исполнители</h2>
          <p className="text-xs text-muted">
            Делегирование задач доверенным внешним агентным службам. MVP:
            mock-провайдер, реальных запросов наружу нет.
            {status && ` Агентов: ${status.agents}, делегаций: ${status.delegations} (активных: ${status.active_delegations}).`}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">Обновить</button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {loading && <p className="text-muted" role="status">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="alert">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs" role="status">{notice}</p>}

        {status && !status.enabled && (
          <p className="mt-2 rounded-lg border border-amber-500/50 bg-panel-2 p-3 text-xs" role="note">
            Фича выключена: флаг EXTERNAL_AGENTS_ENABLED не включён. Создание
            делегаций и исполнение недоступны; включение — решение владельца
            (в MVP реальные внешние вызовы не выполняются ни при каком флаге).
          </p>
        )}

        <section aria-label="Реестр агентов" className="mt-3">
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">Реестр агентов</h3>
            <button onClick={() => setShowAgentForm((v) => !v)} className="rounded-lg border border-edge px-2.5 py-1 text-xs hover:bg-panel-2">
              {showAgentForm ? "Скрыть форму" : "Зарегистрировать агента"}
            </button>
          </div>
          {showAgentForm && (
            <div className="mt-2 space-y-2 rounded-xl border border-edge bg-panel p-3 text-xs">
              <div className="flex flex-wrap gap-2">
                <input value={aName} onChange={(e) => setAName(e.target.value)} placeholder="Название службы"
                  className="min-w-48 flex-1 rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                <select value={aProvider} onChange={(e) => setAProvider(e.target.value as "mock" | "http")}
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
                  <option value="mock">mock (без сети)</option>
                  <option value="http">http (исполнение заблокировано в MVP)</option>
                </select>
              </div>
              <input value={aEndpoint} onChange={(e) => setAEndpoint(e.target.value)} placeholder="endpoint (схема://...) — в MVP не используется сетью"
                className="w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              <input value={aCaps} onChange={(e) => setACaps(e.target.value)} placeholder="Возможности через запятую: research, summary"
                className="w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              <input value={aScopes} onChange={(e) => setAScopes(e.target.value)} placeholder="Области через запятую"
                className="w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              <div className="flex flex-wrap items-center gap-3">
                <span className="text-muted">Допустимые классификации данных:</span>
                {["public", "internal", "corporate"].map((c) => (
                  <label key={c} className="flex items-center gap-1">
                    <input type="checkbox" checked={aClasses.includes(c)}
                      onChange={(e) => setAClasses((prev) => e.target.checked ? [...prev, c] : prev.filter((x) => x !== c))} />
                    {CLASS_LABEL[c]}
                  </label>
                ))}
              </div>
              <button disabled={busy === "agent-form" || !aName.trim() || !aEndpoint.trim()}
                onClick={() => void submitAgent()}
                className="rounded-lg border border-accent bg-accent/90 px-3 py-1.5 text-white hover:bg-accent disabled:opacity-50">
                Зарегистрировать
              </button>
            </div>
          )}
          {!loading && agents && agents.length === 0 && (
            <p className="mt-2 text-xs text-muted">Пусто — внешних агентов ещё нет.</p>
          )}
          <ul className="mt-2 space-y-2">
            {(agents ?? []).map((a) => (
              <li key={a.agent_id} className="rounded-xl border border-edge bg-panel p-3 text-xs">
                <div className="flex flex-wrap items-baseline gap-2">
                  <span className="font-medium">{a.name}</span>
                  <span className="text-muted">({a.provider})</span>
                  <span className={a.approved ? "font-semibold text-emerald-500" : "font-semibold text-amber-500"}>
                    {a.approved ? "одобрен" : "ждёт апрува"}
                  </span>
                  {!a.enabled && <span className="font-semibold text-red-500">выключен</span>}
                </div>
                <p className="mt-1 text-muted">
                  Возможности: {a.capabilities.join(", ") || "—"} · Области: {a.allowed_scopes.join(", ") || "—"} ·
                  {" "}Данные: {a.trust_policy?.data_classification?.map((c) => CLASS_LABEL[c] ?? c).join(", ") || "—"}
                </p>
                <div className="mt-1.5 flex flex-wrap gap-2">
                  {!a.approved ? (
                    <button disabled={busy === a.agent_id} onClick={() => void doAgent(a, { approved: true }, "Агент одобрен")}
                      className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">Одобрить</button>
                  ) : (
                    <button disabled={busy === a.agent_id} onClick={() => void doAgent(a, { approved: false }, "Апрув отозван")}
                      className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">Отозвать апрув</button>
                  )}
                  <button disabled={busy === a.agent_id} onClick={() => void doAgent(a, { enabled: !a.enabled }, a.enabled ? "Агент выключен" : "Агент включён")}
                    className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2 disabled:opacity-50">
                    {a.enabled ? "Выключить" : "Включить"}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </section>

        <section aria-label="Делегации" className="mt-5">
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">Делегации</h3>
            <button disabled={approvedAgents.length === 0} onClick={() => setShowDelegationForm((v) => !v)}
              className="rounded-lg border border-edge px-2.5 py-1 text-xs hover:bg-panel-2 disabled:opacity-50">
              {showDelegationForm ? "Скрыть форму" : "Делегировать задачу"}
            </button>
          </div>
          {approvedAgents.length === 0 && (
            <p className="mt-1 text-xs text-muted">Нет одобренных агентов — сначала зарегистрируйте и одобрите агента.</p>
          )}
          {showDelegationForm && (
            <div className="mt-2 space-y-2 rounded-xl border border-edge bg-panel p-3 text-xs">
              <select value={dAgent} onChange={(e) => setDAgent(e.target.value)} className="w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
                <option value="">— агент —</option>
                {approvedAgents.map((a) => (
                  <option key={a.agent_id} value={a.agent_id}>{a.name}</option>
                ))}
              </select>
              <textarea value={dObjective} onChange={(e) => setDObjective(e.target.value)} rows={2}
                placeholder="Цель делегирования (что передаём внешней службе)"
                className="w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              <div className="flex flex-wrap gap-2">
                <input value={dRef} onChange={(e) => setDRef(e.target.value)} placeholder="Ссылка контекста: task:<id>, doc:<имя>"
                  className="min-w-48 flex-1 rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                <select value={dClass} onChange={(e) => setDClass(e.target.value)} className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
                  <option value="public">публичный</option>
                  <option value="internal">внутренний</option>
                  <option value="corporate">корпоративный</option>
                </select>
              </div>
              <div className="flex flex-wrap gap-2">
                <input value={dIdem} onChange={(e) => setDIdem(e.target.value)} placeholder="Ключ идемпотентности (необязательно)"
                  className="min-w-48 flex-1 rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                <input value={dTaskRef} onChange={(e) => setDTaskRef(e.target.value)} placeholder="Связанная задача (необязательно)"
                  className="min-w-48 flex-1 rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
                <select value={dScenario} onChange={(e) => setDScenario(e.target.value)} className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" aria-label="Сценарий mock-провайдера">
                  <option value="ok">mock: успех</option>
                  <option value="invalid_result">mock: невалидный результат</option>
                  <option value="network_lost">mock: потеря связи</option>
                  <option value="escalation">mock: попытка расширить права</option>
                </select>
              </div>
              <button disabled={busy === "delegation-form" || !dAgent || !dObjective.trim() || !dRef.trim()}
                onClick={() => void submitDelegation()}
                className="rounded-lg border border-accent bg-accent/90 px-3 py-1.5 text-white hover:bg-accent disabled:opacity-50">
                Создать делегацию
              </button>
            </div>
          )}
          <div className="mt-2 flex items-center gap-2 text-xs">
            <select aria-label="Показать" value={filter} onChange={(e) => setFilter(e.target.value as Filter)}
              className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5">
              <option value="all">Все</option>
              <option value="active">Активные</option>
              <option value="pending">Ожидают</option>
              <option value="completed">Завершённые</option>
              <option value="failed">Отклонённые</option>
              <option value="blocked">Недоступные</option>
              <option value="cancelled">Отменённые</option>
            </select>
          </div>
          {!loading && items && items.length === 0 && (
            <p className="mt-2 text-xs text-muted">Пусто — делегаций с этим фильтром нет.</p>
          )}
          <ul className="mt-2 space-y-2">
            {(items ?? []).map((d) => (
              <li key={d.delegation_id} className="rounded-xl border border-edge bg-panel p-3 text-xs">
                <div className="flex flex-wrap items-baseline gap-2">
                  <span className={`font-semibold ${DELEGATION_CLASS[d.status]}`}>{DELEGATION_LABEL[d.status]}</span>
                  <span className="font-medium">{d.objective}</span>
                  <span className="ml-auto text-muted">{fmtMskShort(d.created)}</span>
                </div>
                <p className="mt-1 text-muted">
                  Агент: {d.agent_id} · trace: {d.trace_id}
                  {d.task_ref ? ` · задача: ${d.task_ref}` : ""}
                  {d.mock_scenario && d.mock_scenario !== "ok" ? ` · mock-сценарий: ${d.mock_scenario}` : ""}
                </p>
                {d.context_refs.length > 0 && (
                  <p className="mt-1 text-muted">
                    Передано: {d.context_refs.map((r) => `${r.ref} (${CLASS_LABEL[r.classification] ?? r.classification})`).join(", ")}
                  </p>
                )}
                {d.error && <p className="mt-1 text-red-500">{d.error}</p>}
                {d.result && !d.result.rejected && d.status === "completed" && (
                  <details className="mt-1.5 rounded-lg border border-edge bg-panel-2 p-2">
                    <summary className="cursor-pointer font-medium">Результат ({d.result.artifacts?.length ?? 0} артеф.)</summary>
                    <p className="mt-1">{d.result.summary}</p>
                    <ul className="mt-1 list-disc pl-4">
                      {(d.result.artifacts ?? []).map((art) => (
                        <li key={art.name}>{art.name} ({art.kind})</li>
                      ))}
                    </ul>
                    <p className="mt-1 text-muted">
                      Провайдер: {d.result.provider_identity?.provider ?? "—"} · контракт v{d.result.provider_identity?.contract_version ?? "—"}
                      {d.result.suggested_actions && d.result.suggested_actions.length > 0
                        ? ` · предложено действий: ${d.result.suggested_actions.length} (не исполняются автоматически)`
                        : ""}
                    </p>
                  </details>
                )}
                {d.result?.rejected && (
                  <details className="mt-1.5 rounded-lg border border-red-500/50 bg-panel-2 p-2">
                    <summary className="cursor-pointer font-medium text-red-500">Результат отклонён валидацией схемы</summary>
                    <ul className="mt-1 list-disc pl-4">
                      {(d.result.errors ?? []).map((er, i) => (
                        <li key={i}>{er}</li>
                      ))}
                    </ul>
                  </details>
                )}
                <details className="mt-1 text-xs text-muted">
                  <summary>История ({d.history.length})</summary>
                  <ul className="mt-1 space-y-0.5">
                    {d.history.slice().reverse().map((h, i) => (
                      <li key={h.at + h.action + i}>
                        {fmtMskShort(h.at)} — {h.action}
                        {h.escalation_ignored ? ` (проигнорированы поля: ${(h.escalation_ignored as string[]).join(", ")})` : ""}
                        {h.note ? `: ${h.note}` : ""}
                      </li>
                    ))}
                  </ul>
                </details>
                {(d.status === "pending" || d.status === "blocked") && (
                  <div className="mt-1.5 flex flex-wrap gap-2">
                    {d.status === "pending" && (
                      <button disabled={busy === d.delegation_id + "execute"} onClick={() => void doDelegation(d, "execute", "Исполнение завершено")}
                        className="rounded-lg border border-edge px-2.5 py-1 hover:bg-panel-2 disabled:opacity-50">Исполнить (mock)</button>
                    )}
                    <button disabled={busy === d.delegation_id + "cancel"} onClick={() => void doDelegation(d, "cancel", "Делегация отменена")}
                      className="rounded-lg border border-edge px-2.5 py-1 text-muted hover:bg-panel-2 disabled:opacity-50">Отменить</button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </section>
      </div>
    </div>
  );
}
