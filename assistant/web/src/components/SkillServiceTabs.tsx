import { useEffect, useState } from "react";
import {
  getOrchestratorAgents,
  listBridgeTools,
  listKnowledgeEntries,
  getQuality,
} from "../api";
import type { SkillDoc, KnowledgeEntry } from "../api";
import type { QualityOverview, Task } from "../types";

/** Вкладки карточки скила (§23.2): Агенты / Инструменты / Знания /
 *  Качество / Права. Раньше этот функционал был разбросан по
 *  Diagnostics/KnowledgeWindow — теперь сведён в карточку скила.
 *  Компонент монтируется только при активной вкладке, данные грузит лениво. */

const chipCls =
  "rounded-md border border-edge px-1.5 py-0.5 text-[0.6875rem] text-muted";
const lblDesc = "text-[0.75rem] text-muted mt-0.5";
const cardCls = "rounded-xl border border-edge bg-panel-2 p-3.5 space-y-3";

type OrchAgents = {
  agents: Record<
    string,
    { enabled?: boolean; caps?: string[]; active?: number; load?: number }
  >;
};

function Title({ t, d }: { t: string; d?: string }) {
  return (
    <div>
      <div className="text-xs font-semibold text-text">{t}</div>
      {d && <div className={lblDesc}>{d}</div>}
    </div>
  );
}

function Empty({ text }: { text: string }) {
  return <div className={lblDesc}>{text}</div>;
}

/** Агенты: кто настроен, что умеет, кому разрешён скил. */
function AgentsTab({ skill }: { skill: SkillDoc }) {
  const [ag, setAg] = useState<OrchAgents | null>(null);
  useEffect(() => {
    getOrchestratorAgents()
      .then(setAg)
      .catch(() => setAg(null));
  }, []);
  const names = Object.keys(ag?.agents || {}).sort();
  return (
    <div className={cardCls} data-testid="skill-tab-agents">
      <Title
        t="Исполнители"
        d={
          skill.runner
            ? "Скил назначен агенту: " + skill.runner
            : "Скил без ограничения runner — брать может любой агент"
        }
      />
      {names.length === 0 && <Empty text="Нет данных о агентах." />}
      {names.map((n) => {
        const a = ag!.agents[n];
        const allowed = !skill.runner || skill.runner === n;
        return (
          <div
            key={n}
            className="flex items-center gap-2 flex-wrap rounded-lg border border-edge bg-surface px-2.5 py-1.5"
          >
            <span
              className={
                "shrink-0 " + (a?.enabled ? "text-emerald-500" : "text-rose-500")
              }
              title={a?.enabled ? "агент включён" : "агент выключен владельцем"}
            >
              ●
            </span>
            <span className="text-sm font-medium">{n}</span>
            {skill.runner === n && (
              <span className={chipCls + " text-accent-2 border-accent-2/40"}>
                назначен скилу
              </span>
            )}
            {!allowed && skill.runner && (
              <span className={chipCls}>скилу недоступен (runner)</span>
            )}
            <span className="flex items-center gap-1 flex-wrap">
              {(a?.caps || []).map((c) => (
                <span key={c} className={chipCls}>
                  {c}
                </span>
              ))}
            </span>
            <span className={lblDesc + " ml-auto shrink-0"}>
              нагрузка: {Math.round((a?.load || 0) * 100)}%
            </span>
          </div>
        );
      })}
      <div className={lblDesc}>
        Смена исполнителя — вкладка «⚙ Настройки» → «Кто может выполнять».
      </div>
    </div>
  );
}

/** Инструменты: реестр инструментов автономного движка. */
function ToolsTab() {
  const [tools, setTools] = useState<
    { name: string; description?: string; required?: string[] }[] | null
  >(null);
  useEffect(() => {
    listBridgeTools()
      .then((r) => setTools(r.tools || []))
      .catch(() => setTools([]));
  }, []);
  return (
    <div className={cardCls} data-testid="skill-tab-tools">
      <Title
        t="Инструменты движка"
        d="Реестр инструментов автономного исполнения (/api/bridge/tools); доступность конкретного инструмента определяется caps агента"
      />
      {(tools || []).map((t) => (
        <div
          key={t.name}
          className="rounded-lg border border-edge bg-surface px-2.5 py-1.5"
        >
          <span className="text-sm font-mono font-medium">{t.name}</span>
          {t.required && t.required.length > 0 && (
            <span className={chipCls + " ml-2"}>
              обязательные: {t.required.join(", ")}
            </span>
          )}
          <div className={lblDesc}>{t.description || "—"}</div>
        </div>
      ))}
      {tools && tools.length === 0 && <Empty text="Реестр пуст." />}
    </div>
  );
}

/** Знания: записи базы знаний, относящиеся к скилу. */
function KnowledgeTab({ skill }: { skill: SkillDoc }) {
  const [entries, setEntries] = useState<KnowledgeEntry[] | null>(null);
  useEffect(() => {
    listKnowledgeEntries()
      .then((r) => {
        const needle = skill.name.toLowerCase();
        setEntries(
          (r.entries || []).filter((e) =>
            [e.title, e.body, e.scope, e.service]
              .map((x) => String(x || "").toLowerCase())
              .some((x) => x.includes(needle)),
          ),
        );
      })
      .catch(() => setEntries([]));
  }, [skill.name]);
  return (
    <div className={cardCls} data-testid="skill-tab-knowledge">
      <Title
        t="Знания по скилу"
        d="Записи базы знаний, упоминающие имя скила; полный поиск — в окне «Знания»"
      />
      {(entries || []).map((e) => (
        <div
          key={e.id}
          className="rounded-lg border border-edge bg-surface px-2.5 py-1.5"
        >
          <div className="flex items-center gap-2 flex-wrap">
            <span className={chipCls}>{e.scope}</span>
            <span className={chipCls}>{e.status}</span>
            <span className="text-sm min-w-0 truncate">
              {e.title || e.id}
            </span>
          </div>
        </div>
      ))}
      {entries && entries.length === 0 && (
        <Empty
          text={
            "Записей с упоминанием «" + skill.name + "» в базе знаний нет."
          }
        />
      )}
    </div>
  );
}

/** Качество: критерии готовности шаблона + проверки последних запусков. */
function QualityTab({
  skill,
  instances,
}: {
  skill: SkillDoc;
  instances: Task[];
}) {
  const [q, setQ] = useState<Record<string, QualityOverview>>({});
  const key = instances.map((t) => t.id).join(",");
  useEffect(() => {
    // последние 5 экземпляров: тянем их quality-сводки
    instances.slice(0, 5).forEach((t) => {
      getQuality(t.id)
        .then((ov) =>
          setQ((prev) => (prev[t.id] ? prev : { ...prev, [t.id]: ov })),
        )
        .catch(() => {});
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return (
    <div className={cardCls} data-testid="skill-tab-quality">
      <Title
        t="Качество"
        d="Критерии готовности шаблона и результаты проверок quality-движка на экземплярах"
      />
      <div>
        <div className={lblDesc}>Критерии готовности (success_criteria):</div>
        {(skill.success_criteria || []).length ? (
          <ul className="text-xs list-disc list-inside mt-1">
            {skill.success_criteria!.map((c, i) => (
              <li key={i}>{c}</li>
            ))}
          </ul>
        ) : (
          <div className={lblDesc}>не заданы (вкладка «⚙ Настройки»)</div>
        )}
      </div>
      {Object.keys(q).length === 0 ? (
        <Empty
          text={
            instances.length
              ? "У последних запусков проверок качества нет."
              : "Экземпляров ещё не было."
          }
        />
      ) : (
        Object.entries(q).map(([tid, ov]) => (
          <div
            key={tid}
            className="flex items-center gap-2 rounded-lg border border-edge bg-surface px-2.5 py-1.5 text-xs"
          >
            <span className="font-mono shrink-0">{tid}</span>
            <span className="text-muted">
              проверок: {ov.checks.length}
            </span>
            <span
              className={
                ov.all_passed
                  ? "text-emerald-400"
                  : "text-amber-400"
              }
            >
              {ov.all_passed ? "все пройдены" : "есть непройденные"}
            </span>
            <span className="text-muted ml-auto">
              доработки: {ov.rework_count}/{ov.max_rework}
            </span>
          </div>
        ))
      )}
    </div>
  );
}

/** Права: сводные ограничения скила (кто/сколько/куда результат). */
function PermissionsTab({ skill }: { skill: SkillDoc }) {
  const rows: [string, string][] = [
    [
      "Исполнитель (runner)",
      skill.runner ? skill.runner : "любой агент",
    ],
    [
      "Требования к caps (needs)",
      Array.isArray(skill.needs)
        ? skill.needs.join(", ")
        : skill.needs || "нет",
    ],
    ["Параллельных запусков", String(skill.max_concurrent || 1)],
    ["Планирование/запуск", skill.enabled === false ? "выключен (архив)" : "разрешены"],
    [
      "Результат на e-mail",
      skill.email_result ? "да" : "нет",
    ],
    ["Пропущенный запуск", skill.misfire_policy || "skip"],
    [
      "Опубликованная версия",
      skill.published_version ? "v" + skill.published_version : "черновик",
    ],
  ];
  return (
    <div className={cardCls} data-testid="skill-tab-permissions">
      <Title
        t="Права и ограничения"
        d="Сводка прав шаблона; правки — вкладки «⚙ Настройки» и панель действий"
      />
      <table className="w-full text-xs">
        <tbody>
          {rows.map(([k, v]) => (
            <tr key={k} className="border-b border-edge/50">
              <td className="py-1.5 pr-2 text-muted">{k}</td>
              <td className="py-1.5 font-medium">{v}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function SkillServiceTabs({
  skill,
  tab,
  instances,
}: {
  skill: SkillDoc;
  tab: string;
  instances: Task[];
}) {
  if (tab === "agents") return <AgentsTab skill={skill} />;
  if (tab === "tools") return <ToolsTab />;
  if (tab === "knowledge") return <KnowledgeTab skill={skill} />;
  if (tab === "quality") return <QualityTab skill={skill} instances={instances} />;
  if (tab === "permissions") return <PermissionsTab skill={skill} />;
  return null;
}
