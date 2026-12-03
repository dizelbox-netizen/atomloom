import { useEffect, useState } from "react";
import Page from "./ui/Page";
import {
  createSkill,
  getHealth,
  getSkill,
  getSkillWorkflow,
  listSkills,
  saveSkillWorkflow,
  patchSkill,
  previewSkill,
  renameSkill,
  runSkill,
  stopTask,
  publishSkill,
  cloneSkill,
  exportSkill,
  importSkill,
  aiDraftSkill,
  listSkillOpportunities,
  createSkillOpportunityDraft,
  dismissSkillOpportunity,
  listSkillVersions,
  getSkillMetrics,
  listSkillImprovements,
  analyzeSkillImprovements,
  decideSkillImprovement,
} from "../api";
import type { SkillMetrics, SkillImprovement, SkillOpportunity } from "../api";
import type { SkillDoc } from "../api";
import WorkflowEditor from "./WorkflowEditor";
import SkillServiceTabs from "./SkillServiceTabs";
import type { WorkflowDef } from "../types";
import type { Task } from "../types";

type RunMode = "manual" | "schedule";
type Misfire = "skip" | "queue";

/** Окно «Скилы» (редизайн 03.11 по уточнению владельца: «современный вид»).
 *  Слева — поиск и карточки скилов (+ архив), справа — табы
 *  Обзор / Настройки / Workflow / Опыт / Запуски. Вся логика API
 *  (шаблон T030, версии Ф1, workflow Ф3/Ф7, архив T355/T048) сохранена. */

type SkillForm = {
  name: string;
  text: string;
  enabled: boolean;
  run_mode: RunMode;
  schedule_text: string;
  duration_min: string;
  until: string;
  update_interval_min: string;
  email_result: boolean;
  runner: string;
  inputs_json: string;
  success_criteria_text: string;
  max_concurrent: string;
  misfire_policy: Misfire;
  // настройки скила (T438): «Автоматически отправлять первый ответ»
  auto_send_first: boolean;
  // «Автоматически вести диалог»: ответ и на новые сообщения в тредах
  auto_dialog: boolean;
};

// Настройки автоответа (T438) имеют смысл только у скила дежурства:
// их потребитель (вотч duty-watch.sh / duty.mjs) живёт в
// state/skills/дежурство-oms-duty/. У остальных скилов галочки скрыты
// (бага T1176: показывались и сохранялись всем скилам).
const DUTY_SKILL = "дежурство-oms-duty";

const inputCls =
  "w-full rounded-lg border border-edge bg-panel px-2.5 py-1.5 text-xs text-text outline-none transition-colors focus:border-accent";
const lbl = "text-[0.75rem] font-medium text-muted";
const cardCls = "rounded-xl border border-edge bg-panel-2 p-3.5 space-y-3";
const chipCls =
  "rounded-md border border-edge px-1.5 py-0.5 text-[0.6875rem] text-muted";
const btnGhost =
  "px-2.5 py-1 rounded-lg border border-edge text-xs font-medium hover:border-accent-2/40 hover:text-text disabled:opacity-40 transition-colors";
const btnPrimary =
  "px-2.5 py-1 rounded-lg bg-accent text-white text-xs font-medium hover:bg-accent-2 disabled:opacity-40 transition-colors shadow-sm";
const btnDanger =
  "px-2.5 py-1 rounded-lg border border-rose-500/40 text-bad hover:bg-rose-500/10 text-xs font-medium disabled:opacity-40 transition-colors";

// сообщения UI и строковые литералы — константами верхнего уровня,
// чтобы многострочные скобочные блоки оставались без кавычек
const MSG_SAVED = "✓ Сохранено";
const MSG_SAVED_RENAMED = "✓ Сохранено (скил переименован)";
const MSG_SAVE_ERR = "✖ Не удалось сохранить: ";
const MSG_LAUNCHED = "✓ Экземпляр задачи создан";
const MSG_ERR = "✖ ";
const MSG_RESTORED = "✓ Восстановлен из архива: ";
const MSG_CLONED = "✓ Клон создан: ";
const MSG_WF_SAVED = "✓ Workflow сохранён";
const MSG_IMPORTED = "✓ Импортирован: ";
const MSG_AI_DRAFT = "✨ AI-черновик готов — проверьте и сохраните (это подтвердит создание)";
const MSG_STOPPED = "✓ Остановлена: ";
const MSG_STOPPED_ALL = "✓ Остановлено: ";
const MSG_EMPTY_FORM = "{}";
const MODE_SCHEDULE = "schedule";
const POLICY_QUEUE = "queue";
const RUNNERS = ["claude", "codex", "opencode"];
// §23.5: черновики редактора скила автосохраняются в localStorage по имени
// скила; при повторном открытии восстанавливаются, при сохранении — стираются
const draftKey = (name: string) => "assistant.skill-draft:" + name;
// §7: подписи статусов жизненного цикла скила
const LIFECYCLE_LABEL: Record<string, string> = {
  draft: "черновик",
  published: "опубликован",
  deprecated: "устарел",
  archived: "архив",
};
const LIFECYCLE_STYLE: Record<string, string> = {
  draft: "text-muted border-edge",
  published: "text-emerald-400 border-emerald-500/40",
  deprecated: "text-amber-400 border-amber-500/40",
  archived: "text-rose-400 border-rose-500/40",
};

const TABS: [string, string][] = [["обзор", "📄 Обзор"], ["настройки", "⚙ Настройки"], ["workflow", "🕸 Workflow"], ["опыт", "📚 Опыт"], ["запуски", "▶ Запуски"], ["agents", "👥 Агенты"], ["tools", "🔧 Инструменты"], ["knowledge", "🧠 Знания"], ["quality", "🧪 Качество"], ["permissions", "🔑 Права"], ["versions", "🧾 Версии"], ["metrics", "📈 Метрики"], ["improve", "🔮 Улучшения"]];


const lblTitle = "text-xs font-semibold text-text";
const lblDesc = "text-[0.75rem] text-muted mt-0.5";

function Section(p: {
  title: string;
  desc?: string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={cardCls + (p.className ? " " + p.className : "")}>
      <div>
        <div className={lblTitle}>{p.title}</div>
        {p.desc && <div className={lblDesc}>{p.desc}</div>}
      </div>
      {p.children}
    </div>
  );
}

export default function SkillsPanel({
  onClose,
  tasks,
}: {
  onClose: () => void;
  tasks: Task[];
}) {
  const [skills, setSkills] = useState<SkillDoc[]>([]);
  const [sel, setSel] = useState<SkillDoc | null>(null);
  const [search, setSearch] = useState("");
  // Избранные скилы (T967, фаза F, п.13.1): звёздочка в каталоге,
  // фильтр «Избранные»; хранятся в localStorage.
  const [favs, setFavs] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem("assistant.skillFavs") || "[]");
    } catch {
      return [];
    }
  });
  const [favOnly, setFavOnly] = useState(false);
  const toggleFav = (name: string) =>
    setFavs((f) => {
      const next = f.includes(name) ? f.filter((x) => x !== name) : [...f, name];
      try {
        localStorage.setItem("assistant.skillFavs", JSON.stringify(next));
      } catch {
        /* не запомнится, не мешаем */
      }
      return next;
    });
  const [tab, setTab] = useState("обзор");
  const [skillForm, setSkillForm] = useState<SkillForm | null>(null);
  const [savingSkill, setSavingSkill] = useState(false);
  const [skillMsg, setSkillMsg] = useState<string | null>(null);
  const [runInputs, setRunInputs] = useState(MSG_EMPTY_FORM);
  const [launchValues, setLaunchValues] = useState<Record<string, string | number | boolean>>({});
  const [previewText, setPreviewText] = useState("");
  // архив выключенных скилов: из активного списка скрыт (T048), но виден
  // отдельной свёрнутой секцией — иначе скил с enabled=false «пропадал»
  // и его нельзя было найти и вернуть (вопрос владельца 01.11, T355)
  const [showArchive, setShowArchive] = useState(false);
  // Редактор workflow.json (Фаза 7, T384): лениво грузится по вкладке.
  const [wfLoaded, setWfLoaded] = useState<string | null>(null);
  const [wfJson, setWfJson] = useState("");
  const [wfErrors, setWfErrors] = useState<string[] | null>(null);
  const [wfSaving, setWfSaving] = useState(false);
  const [wfMsg, setWfMsg] = useState<string | null>(null);
  // §24 (T384): визуальный редактор — объект правды; JSON-режим для
  // продвинутых правок (произвольные поля workflow.json)
  const [wfObj, setWfObj] = useState<WorkflowDef | null>(null);
  // Deep-link (T415): ?mode=json — сразу режим JSON на вкладке workflow
  const [wfMode, setWfMode] = useState<"visual" | "json">(
    () => (new URLSearchParams(window.location.search).get("mode") === "json" ? "json" : "visual"),
  );
  // Клонирование скила (§23.1): кнопка раскрывает поле имени копии
  const [cloneOpen, setCloneOpen] = useState(false);
  const [cloneName, setCloneName] = useState("");
  // Вкладки Версии/Метрики (§23.2): грузятся лениво, при смене скила — заново
  const [versions, setVersions] = useState<
    { v: number; ts?: string; comment?: string }[] | null
  >(null);
  const [versionsLoaded, setVersionsLoaded] = useState<string | null>(null);
  const [metrics, setMetrics] = useState<SkillMetrics | null>(null);
  const [metricsLoaded, setMetricsLoaded] = useState<string | null>(null);
  // Self-Improvement (§36): предложения улучшений, лениво по вкладке
  const [improvements, setImprovements] = useState<SkillImprovement[] | null>(null);
  const [improveLoaded, setImproveLoaded] = useState<string | null>(null);
  const [improveBusy, setImproveBusy] = useState(false);
  const [improveMsg, setImproveMsg] = useState<string | null>(null);
  const [rejectId, setRejectId] = useState<string | null>(null);
  const [rejectComment, setRejectComment] = useState("");
  // §23.5: признак восстановленного/автосохранённого черновика (для плашки)
  const [draftInfo, setDraftInfo] = useState<string | null>(null);
  // §8.2: busy AI-черновика
  const [aiBusy, setAiBusy] = useState(false);
  // §8.2: в редакторе черновик от советника — «Сохранить» создаёт скил
  const [aiDraftOpen, setAiDraftOpen] = useState(false);
  // Фабрика навыков (P1-06, T1514): предложения из повторяемых done-задач
  const [opps, setOpps] = useState<SkillOpportunity[] | null>(null);
  const [oppsOpen, setOppsOpen] = useState(false);
  const [oppsBusy, setOppsBusy] = useState(false);
  const [oppsErr, setOppsErr] = useState<string | null>(null);
  // Советник настроен? — нет моделей: кнопку AI-черновика не показываем
  // (раньше она падала 502 «нет доступных LLM ... None»)
  const [adviserReady, setAdviserReady] = useState(false);
  useEffect(() => {
    getHealth().then((h) => setAdviserReady(!!h.adviser_ready))
      .catch(() => setAdviserReady(false));
  }, []);

  useEffect(() => {
    let closed = false;
    // Deep-link (T415, уточнение 04.11): ?skill=<имя>&tab=workflow открывает
    // конкретный скил сразу — из документации можно ссылаться на граф.
    const sp = new URLSearchParams(window.location.search);
    const wantSkill = sp.get("skill");
    const wantTab = sp.get("tab");
    if (wantTab) setTab(wantTab);
    listSkills()
      .then((s) => {
        if (closed) return;
        setSkills(s);
        const target = wantSkill && s.find((x) => x.name === wantSkill);
        if (target) {
          openSkillDoc(target.name);
          return;
        }
        // по умолчанию открываем первый АКТИВНЫЙ скил (архив скрыт, T048) —
        // иначе при старте показывался archived-скил (баг владельца 25.10)
        const act = s.filter((x) => x.enabled !== false);
        if (act[0]) openSkillDoc(act[0].name);
      })
      .catch(() => {});
    return () => {
      closed = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // §23.5: автосохранение черновика при каждой правке формы (дебаунс 800 мс).
  // Сохраняем в localStorage по имени скила; при сохранении в шаблон — стираем.
  useEffect(() => {
    if (!skillForm || !sel) return;
    const t = setTimeout(() => {
      try {
        localStorage.setItem(draftKey(sel.name), JSON.stringify(skillForm));
        setDraftInfo((prev) =>
          prev === "черновик восстановлен" ? prev : "черновик автосохранён",
        );
      } catch {
        /* приватный режим — просто без автосохранения */
      }
    }, 800);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [skillForm, sel?.name]);


  // форма из документа скила (единая для открытия и после сохранения)
  function mkForm(s: SkillDoc): SkillForm {
    return {
      name: s.name,
      text: s.text || "",
      enabled: s.enabled !== false,
      run_mode: s.run_mode === MODE_SCHEDULE ? MODE_SCHEDULE : "manual",
      schedule_text: s.schedule_text || "",
      duration_min: s.duration_min ? String(s.duration_min) : "",
      until: (s.until || "").slice(0, 16),
      update_interval_min: s.update_interval_min
        ? String(s.update_interval_min)
        : "",
      email_result: s.email_result === true,
      runner: RUNNERS.includes(s.runner || "") ? (s.runner as string) : "any",
      inputs_json: JSON.stringify(s.inputs || [], null, 2),
      success_criteria_text: (s.success_criteria || []).join("\n"),
      max_concurrent: String(s.max_concurrent || 1),
      misfire_policy: s.misfire_policy === POLICY_QUEUE ? POLICY_QUEUE : "skip",
      auto_send_first: s.settings?.auto_send_first === true,
      auto_dialog: s.settings?.auto_dialog === true,
    };
  }

  const openSkillDoc = (name: string) => {
    // промис возвращается: вызывающие могут дождаться открытия (клонирование)
    setSkillMsg(null);
    return getSkill(name)
      .then((s) => {
        setSel(s);
        // параметры шаблона (T030) — из skill.md, а не из задачи
        const form = mkForm(s);
        // §23.5: автосохранение черновиков — если был несохранённый черновик
        // этого скила, восстанавливаем его вместо чистого шаблона
        let draft: SkillForm | null = null;
        try {
          const raw = localStorage.getItem(draftKey(s.name));
          if (raw) draft = JSON.parse(raw) as SkillForm;
        } catch {
          draft = null;
        }
        setSkillForm(draft ?? form);
        setAiDraftOpen(false);
        setDraftInfo(draft ? "черновик восстановлен" : null);
        setRunInputs(MSG_EMPTY_FORM);
        setLaunchValues({});
        setPreviewText("");
        setVersions(null);
        setVersionsLoaded(null);
        setMetrics(null);
        setMetricsLoaded(null);
        setImprovements(null);
        setImproveLoaded(null);
        setImproveMsg(null);
        setRejectId(null);
        setCloneOpen(false);
      })
      .catch(() => {
        setSel(null);
        setSkillForm(null);
      });
  };

  const saveSkill = async (name: string) => {
    const f = skillForm;
    if (!f) return;
    setSavingSkill(true);
    setSkillMsg(null);
    try {
      // §8.2: черновик от AI-советника — сохранение создаёт скил
      // (подтверждение владельцем), а не патчит несуществующий каталог
      if (aiDraftOpen) {
        const created = await createSkill({
          name: (f.name || "").trim() || name,
          text: f.text,
          enabled: f.enabled,
          run_mode: f.run_mode,
          schedule_text: f.run_mode === MODE_SCHEDULE ? f.schedule_text.trim() : "",
          runner: f.runner === "any" ? "" : f.runner,
          inputs: JSON.parse(f.inputs_json || "[]"),
          success_criteria: f.success_criteria_text
            .split("\n")
            .map((line) => line.trim())
            .filter(Boolean),
          max_concurrent: Number(f.max_concurrent || 1),
          misfire_policy: f.misfire_policy,
        });
        if (f.email_result) {
          await patchSkill(created.name, { email_result: true });
        }
        const flags = { auto_send_first: f.auto_send_first, auto_dialog: f.auto_dialog };
        if (flags.auto_send_first || flags.auto_dialog) {
          await patchSkill(created.name, { settings: flags });
        }
        setAiDraftOpen(false);
        listSkills().then(setSkills).catch(() => {});
        setSel(created);
        setSkillForm(mkForm(created));
        try {
          localStorage.removeItem(draftKey(created.name));
        } catch {
          /* ignore */
        }
        setDraftInfo(null);
        setSkillMsg(MSG_SAVED);
        setSkillForm(null);
        setTab("обзор");
        return;
      }
      // переименование (T043): изменено имя — сначала переносим скил целиком
      let cur = sel;
      const newName = (f.name || "").trim();
      const renamed = Boolean(newName && newName !== name && cur);
      if (renamed) cur = await renameSkill(cur!.name, newName);
      // правка шаблона — уже по актуальному имени
      const sk = await patchSkill((cur ?? sel)!.name, {
        text: f.text,
        enabled: f.enabled,
        run_mode: f.run_mode,
        schedule_text: f.run_mode === MODE_SCHEDULE ? f.schedule_text.trim() : "",
        duration_min: f.duration_min ? Number(f.duration_min) : 0,
        until: f.until || "",
        update_interval_min:
          f.run_mode === MODE_SCHEDULE && f.update_interval_min
            ? Number(f.update_interval_min)
            : 0,
        email_result: f.email_result,
        // кто может выполнять скил (T352): любой | claude | codex | opencode;
        // наследуется каждым экземпляром задачи при запуске
        runner: f.runner === "any" ? "" : f.runner,
        inputs: JSON.parse(f.inputs_json || "[]"),
        success_criteria: f.success_criteria_text
          .split("\n")
          .map((line) => line.trim())
          .filter(Boolean),
        max_concurrent: Number(f.max_concurrent || 1),
        misfire_policy: f.misfire_policy,
        // настройки скила (T438): сервер мержит словарь во frontmatter;
        // шлём только для скила дежурства (T1176) — остальным не пишем
        ...(sel?.name === DUTY_SKILL
          ? {
              settings: {
                auto_send_first: f.auto_send_first,
                auto_dialog: f.auto_dialog,
              },
            }
          : {}),
      });
      setSel(sk);
      setSkillForm(mkForm(sk));
      // §23.5: правки ушли в шаблон — автосохраненную копию стираем
      try {
        localStorage.removeItem(draftKey(sk.name));
      } catch {
        /* ignore */
      }
      setDraftInfo(null);
      setSkillMsg(renamed ? MSG_SAVED_RENAMED : MSG_SAVED);
      // обновляем список слева (имя/архив могли измениться)
      listSkills().then(setSkills).catch(() => {});
      // по уточнению владельца (T050): сохранение закрывает редактирование
      setSkillForm(null);
      setTab("обзор");
    } catch (e) {
      setSkillMsg(MSG_SAVE_ERR + String((e as Error)?.message || e));
    } finally {
      setSavingSkill(false);
    }
  };

  const launchFields = sel?.inputs ?? [];
  const showLaunchFields = launchFields.length > 0 && launchFields.every((field) => field.label);
  const currentLaunchInputs = (): Record<string, unknown> => {
    if (!showLaunchFields) return JSON.parse(runInputs || MSG_EMPTY_FORM);
    return Object.fromEntries(
      launchFields
        .filter((field) => Object.hasOwn(launchValues, field.name))
        .map((field) => [field.name, launchValues[field.name]]),
    );
  };

  const changeLaunchField = (name: string, value: string | number | boolean | undefined) => {
    setLaunchValues((previous) => {
      const next = { ...previous };
      if (value === undefined) delete next[name];
      else next[name] = value;
      return next;
    });
    setPreviewText("");
  };

  const launchSkill = async (name: string) => {
    setSkillMsg(null);
    try {
      await runSkill(name, currentLaunchInputs());
      setSkillMsg(MSG_LAUNCHED);
    } catch (e) {
      setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
    }
  };

  const previewLaunch = async (name: string) => {
    setSkillMsg(null);
    try {
      const result = await previewSkill(name, currentLaunchInputs());
      setPreviewText(result.text);
    } catch (e) {
      setPreviewText("");
      setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
    }
  };

  // Активные скилы показываем, архивный список скрыт по просьбе владельца (T048).
  // Выключенные (enabled=false) скилы НЕ удаляются: каталог
  // state/skills/<имя>/ остаётся на месте, скил просто уходит в архив.
  const activeSkills = skills.filter((s) => s.enabled !== false);
  const archivedSkills = skills.filter((s) => s.enabled === false);

  // вернуть скил из архива (enabled=true) прямо из списка, без карточки
  const restoreSkill = async (name: string) => {
    setSavingSkill(true);
    setSkillMsg(null);
    try {
      await patchSkill(name, { enabled: true });
      const ls = await listSkills();
      setSkills(ls);
      setSkillMsg(MSG_RESTORED + name);
    } catch (e) {
      setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
    } finally {
      setSavingSkill(false);
    }
  };

  const WF_TEMPLATE = JSON.stringify(
    {
      nodes: [
        { name: "анализ", text: "Собрать факты и критерии готовности" },
        { name: "реализация", deps: ["анализ"] },
        {
          name: "проверка",
          type: "gate",
          script: "check.sh",
          deps: ["реализация"],
          quality: [{ type: "human", title: "одобрение владельца" }],
          max_rework: 2,
        },
      ],
    },
    null,
    2,
  );

  const openWorkflow = async (name: string) => {
    setWfMsg(null);
    setWfErrors(null);
    let text = WF_TEMPLATE;
    try {
      const r = await getSkillWorkflow(name);
      text = JSON.stringify(r?.workflow ?? JSON.parse(WF_TEMPLATE), null, 2);
      setWfErrors(r?.errors?.length ? r.errors : null);
    } catch {
      setWfJson(WF_TEMPLATE);
    }
    setWfJson(text);
    try {
      setWfObj(JSON.parse(text) as WorkflowDef);
      // не затираем выбранный режим (кнопка или deep-link ?mode=json)
      setWfMode((m) => (m === "json" ? "json" : "visual"));
    } catch {
      setWfObj(null);
      setWfMode("json");
    }
    setWfLoaded(name);
  };

  const saveWorkflow = async (name: string) => {
    setWfMsg(null);
    setWfSaving(true);
    try {
      const wf = JSON.parse(wfJson);
      // T419: пустой граф = навык без многоэтапного процесса; сервер
      // удаляет workflow.json — навык снова запускается одиночной задачей.
      if (!wf || !Array.isArray(wf.nodes) || wf.nodes.length === 0) {
        const r = await saveSkillWorkflow(
          name, typeof wf === "object" && wf ? wf : {});
        setWfErrors(null);
        setWfMsg(r?.removed === false
          ? "✓ Граф пуст: workflow.json не задан — навык запускается одиночной задачей"
          : "✓ Пустой граф сохранён: workflow удалён — навык запускается одиночной задачей");
        return;
      }
      await saveSkillWorkflow(name, wf);
      const r = await getSkillWorkflow(name);
      setWfErrors(r?.errors?.length ? r.errors : null);
      setWfMsg(MSG_WF_SAVED);
    } catch (e) {
      const m = String((e as Error)?.message || e);
      setWfMsg(MSG_ERR + m.slice(0, 300));
    } finally {
      setWfSaving(false);
    }
  };

  // вкладка Workflow грузит workflow.json лениво, при смене скила — заново
  useEffect(() => {
    if (tab === "workflow" && sel && wfLoaded !== sel.name) {
      openWorkflow(sel.name);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, sel, wfLoaded]);

  // вкладки Версии/Метрики грузятся лениво (§23.2), при смене скила — заново
  useEffect(() => {
    if (!sel) return;
    if (tab === "versions" && versionsLoaded !== sel.name) {
      setVersionsLoaded(sel.name);
      listSkillVersions(sel.name)
        .then((r) => setVersions(r.versions || []))
        .catch(() => setVersions([]));
    }
    if (tab === "metrics" && metricsLoaded !== sel.name) {
      setMetricsLoaded(sel.name);
      getSkillMetrics(sel.name)
        .then(setMetrics)
        .catch(() => setMetrics(null));
    }
    if (tab === "improve" && improveLoaded !== sel.name) {
      setImproveLoaded(sel.name);
      listSkillImprovements(sel.name)
        .then((r) => setImprovements(r.proposals || []))
        .catch(() => setImprovements([]));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, sel, versionsLoaded, metricsLoaded, improveLoaded]);

  // Self-Improvement (§36): анализ и решения по предложениям
  const doAnalyzeImprovements = async () => {
    if (!sel || improveBusy) return;
    setImproveBusy(true);
    setImproveMsg(null);
    try {
      const r = await analyzeSkillImprovements(sel.name);
      setImprovements(r.proposals || []);
      setImproveMsg(r.new > 0 ? "Новых предложений: " + r.new : "Новых предложений нет — сигналы без изменений");
    } catch {
      setImproveMsg("Не удалось проанализировать");
    } finally {
      setImproveBusy(false);
    }
  };
  const doDecideImprovement = async (
    id: string,
    decision: "accept" | "reject",
    comment = "",
  ) => {
    if (!sel || improveBusy) return;
    setImproveBusy(true);
    setImproveMsg(null);
    try {
      const r = await decideSkillImprovement(sel.name, id, decision, comment);
      setImprovements((prev) =>
        (prev || []).map((x) =>
          x.id === id
            ? { ...x, status: r.status as SkillImprovement["status"], comment, applied: r.applied }
            : x,
        ),
      );
      setImproveMsg(
        r.status === "accepted"
          ? "Принято: черновое изменение применено (публикация версии — вручную)"
          : "Отклонено",
      );
      setRejectId(null);
      setRejectComment("");
    } catch {
      setImproveMsg("Не удалось применить решение");
    } finally {
      setImproveBusy(false);
    }
  };

  // клонирование (§23.1): копия скила с новым именем, источник не тронут
  const doClone = async () => {
    if (!sel) return;
    setSavingSkill(true);
    setSkillMsg(null);
    try {
      const sk = await cloneSkill(sel.name, cloneName.trim());
      setCloneOpen(false);
      const ls = await listSkills();
      setSkills(ls);
      // сообщение после открытия карточки: openSkillDoc сбрасывает skillMsg
      await openSkillDoc(sk.name);
      setSkillMsg(MSG_CLONED + sk.name);
    } catch (e) {
      setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
    } finally {
      setSavingSkill(false);
    }
  };

  // видимость архивной секции в списке слева
  const listSkillsAll = (() => {
    let list = search.trim()
      ? [...activeSkills, ...archivedSkills].filter((s) =>
          [s.name, s.title].some((label) => label?.toLowerCase().includes(search.trim().toLowerCase())),
        )
      : activeSkills;
    if (favOnly) list = list.filter((s) => favs.includes(s.name));
    // избранные — сверху каталога
    return [...list].sort(
      (a, b) => Number(favs.includes(b.name)) - Number(favs.includes(a.name)),
    );
  })();
  const listArchived = search.trim()
    ? []
    : archivedSkills;

  // экземпляры скила (T043): запущенные сверху, свежие раньше
  const inst = sel
    ? tasks
        .filter((t) => t.skill === sel.name)
        .sort(
          (a, b) =>
            (b.status === "in_progress" ? 1 : 0) -
              (a.status === "in_progress" ? 1 : 0) ||
            (b.created || "").localeCompare(a.created || ""),
        )
    : [];
  const running = inst.filter((t) => t.status === "in_progress");

  return (
    <Page
      icon="🧩"
      title="Скилы — типизированные задачи"
      subtitle="Шаблон задачи + настройки запуска + накопленный опыт"
      onClose={onClose}
      headerExtra={<span className={chipCls}>{activeSkills.length} активн. · {archivedSkills.length} в архиве</span>}
      bodyClass="flex min-h-0 flex-1 flex-col overflow-hidden"
    >
      <div className={"grid min-h-0 flex-1 " + (tab === "workflow" ? "grid-cols-1" : "grid-cols-[280px_1fr]")}>
          {/* левая колонка: поиск + список скилов + архив (на вкладке
              workflow скрывается — канвас занимает всё поле, T415) */}
          <div className={"flex flex-col min-h-0 " + (tab === "workflow" ? "hidden" : "border-r border-edge")}>
            <div className="p-2.5 shrink-0 flex items-center gap-1.5">
              {/* §8.2: AI-черновик — только когда советник реально настроен */}
              {adviserReady && (
              <button
                className={btnGhost + " shrink-0"}
                disabled={aiBusy}
                title="S8.2: опишите скил — модель-советник подготовит черновик; он откроется в редакторе, сохранение = подтверждение"
                onClick={async () => {
                  const prompt = window.prompt(
                    "Опишите скил: что, когда и с какими параметрами нужно повторять?",
                  );
                  if (!prompt || !prompt.trim()) return;
                  setAiBusy(true);
                  setSkillMsg(null);
                  try {
                    const d = await aiDraftSkill(prompt.trim());
                    const sk = await getSkill(d.name).catch(() => null);
                    if (sk) {
                      // скил с таким именем уже есть — открываем его
                      await openSkillDoc(d.name);
                      setSkillMsg("Скил «" + d.name + "» уже существует — открыл его");
                    } else {
                      // черновик в редактор: владелец правит и сохраняет
                      setSkillForm({
                        name: d.name,
                        text: d.text || "",
                        enabled: true,
                        run_mode: "manual",
                        schedule_text: "",
                        duration_min: "",
                        until: "",
                        update_interval_min: "",
                        email_result: false,
                        auto_send_first: false,
                        auto_dialog: false,
                        runner: d.runner && RUNNERS.includes(d.runner) ? d.runner : "any",
                        inputs_json: JSON.stringify(d.inputs || [], null, 2),
                        success_criteria_text: (d.success_criteria || []).join("\n"),
                        max_concurrent: "1",
                        misfire_policy: "skip",
                      });
                      setSel({
                        name: d.name,
                        skill: d.text || "",
                        experience: "",
                        runs: 0,
                        last: "",
                      } as SkillDoc);
                      setTab("настройки");
                      setAiDraftOpen(true);
                      setSkillMsg(MSG_AI_DRAFT);
                    }
                  } catch (e) {
                    setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
                  } finally {
                    setAiBusy(false);
                  }
                }}
              >
                {aiBusy ? "…" : "✨ AI-черновик"}
              </button>
              )}
              {/* Фабрика навыков (P1-06, T1514): предложения из истории */}
              <button
                className={btnGhost + " shrink-0"}
                title="Предложения новых скилов из повторяемых выполненных задач"
                onClick={async () => {
                  setOppsOpen(true);
                  setOppsErr(null);
                  setOppsBusy(true);
                  try {
                    const r = await listSkillOpportunities();
                    setOpps(r.opportunities);
                  } catch (e) {
                    setOppsErr(String((e as Error)?.message || e));
                  } finally {
                    setOppsBusy(false);
                  }
                }}
              >
                💡 Предложения
              </button>
              {/* §7: импорт пакета скила из файла */}
              <label className={btnGhost + " cursor-pointer shrink-0"} title="Импортировать скил из .skill-pack.json (sha256 проверяется сервером)">
                ⬆ Импорт
                <input
                  type="file"
                  accept=".json,application/json"
                  className="hidden"
                  onChange={async (e) => {
                    const file = e.target.files?.[0];
                    e.target.value = "";
                    if (!file) return;
                    setSavingSkill(true);
                    setSkillMsg(null);
                    try {
                      const pack = JSON.parse(await file.text());
                      const sk = await importSkill(pack);
                      const ls = await listSkills();
                      setSkills(ls);
                      await openSkillDoc(sk.name);
                      setSkillMsg(MSG_IMPORTED + sk.name);
                    } catch (err) {
                      setSkillMsg(MSG_ERR + String((err as Error)?.message || err));
                    } finally {
                      setSavingSkill(false);
                    }
                  }}
                />
              </label>
              <input
                type="search"
                spellCheck={false}
                style={{ caretColor: "var(--color-text)" }}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="🔍 поиск скила…"
                className={inputCls}
              />
            </div>
            <div className="flex items-center gap-1.5 px-2.5 pb-1.5 text-xs">
              <button
                onClick={() => setFavOnly(false)}
                aria-pressed={!favOnly}
                className={
                  "rounded-lg border px-2 py-1 transition-colors " +
                  (!favOnly
                    ? "border-accent bg-accent/15 text-accent-2"
                    : "border-edge bg-panel text-muted hover:text-text")
                }
              >
                Все
              </button>
              <button
                onClick={() => setFavOnly(true)}
                aria-pressed={favOnly}
                className={
                  "rounded-lg border px-2 py-1 transition-colors " +
                  (favOnly
                    ? "border-accent bg-accent/15 text-accent-2"
                    : "border-edge bg-panel text-muted hover:text-text")
                }
                title="Только избранные скилы"
              >
                ⭐ Избранные{favs.length ? ` · ${favs.length}` : ""}
              </button>
            </div>
            <div className="overflow-auto min-h-0 flex-1 px-2.5 pb-2.5 space-y-1.5">
              {listSkillsAll.map((s) => {
                const active = sel?.name === s.name;
                return (
                  <button
                    key={s.name}
                    onClick={() => openSkillDoc(s.name)}
                    className={
                      "w-full text-left px-3 py-2.5 rounded-lg border transition-colors " +
                      (active
                        ? "border-accent bg-panel-2 shadow-sm"
                        : "border-edge bg-surface/40 hover:border-accent-2/40 hover:bg-surface/70")
                    }
                  >
                    <span className="flex items-center gap-1.5 min-w-0">
                      <span className="truncate text-sm font-medium text-text">
                        {favs.includes(s.name) ? "★ " : ""}{s.title || s.name}
                      </span>
                      <span
                        role="button"
                        tabIndex={0}
                        aria-label={favs.includes(s.name) ? "Убрать из избранных" : "В избранное"}
                        title={favs.includes(s.name) ? "Убрать из избранных" : "В избранное"}
                        onClick={(e) => {
                          e.stopPropagation();
                          toggleFav(s.name);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            e.stopPropagation();
                            toggleFav(s.name);
                          }
                        }}
                        className={
                          "ml-auto shrink-0 rounded px-1 text-sm " +
                          (favs.includes(s.name)
                            ? "text-amber-300"
                            : "text-muted/50 hover:text-amber-300")
                        }
                      >
                        {favs.includes(s.name) ? "★" : "☆"}
                      </span>
                    </span>
                    <span className="mt-1 flex items-center gap-1.5 flex-wrap">
                      <span className={chipCls}>
                        {s.runs} прогон{s.runs === 1 ? "" : "ов"}
                      </span>
                      <span className={chipCls}>
                        {s.run_mode === MODE_SCHEDULE ? "⏰ расписание" : "▶ вручную"}
                      </span>
                      {s.runner && s.runner !== "any" && (
                        <span className={chipCls + " text-accent-2 border-accent-2/40"}>
                          {s.runner}
                        </span>
                      )}
                    </span>
                    {s.last && (
                      <span className={lblDesc + " line-clamp-1 block"}>
                        последний: {s.last}
                      </span>
                    )}
                  </button>
                );
              })}
              {listSkillsAll.length === 0 && (
                <div className={lblDesc + " px-1 py-2"}>
                  {favOnly
                    ? "В избранном пока пусто — добавьте скил звёздочкой ☆"
                    : "Нет типизированных задач — создайте через «🧩 Скил»"}
                </div>
              )}

              {/* Архив (T355): выключенные скилы не удаляются — видны здесь */}
              {archivedSkills.length > 0 && !search.trim() && (
                <div className="pt-2">
                  <button
                    onClick={() => setShowArchive((v) => !v)}
                    className="w-full text-left px-3 py-1.5 rounded-lg border border-edge text-xs text-muted hover:text-text hover:border-accent-2/40"
                    title="Выключенные скилы (enabled=false): не удалены, просто скрыты из активного списка"
                  >
                    {showArchive ? "▾" : "▸"} 🗄 Архив · {archivedSkills.length}
                  </button>
                  {showArchive &&
                    listArchived.map((s) => (
                      <div
                        key={s.name}
                        className="mt-1 flex items-center gap-1 px-3 py-1.5 rounded-lg border border-edge bg-surface/30"
                      >
                        <button
                          onClick={() => openSkillDoc(s.name)}
                          className="flex-1 min-w-0 text-left text-xs text-muted hover:text-text truncate"
                          title="Открыть карточку архивного скила"
                        >
                          🗄 {s.title || s.name}
                        </button>
                        <button
                          onClick={() => restoreSkill(s.name)}
                          disabled={savingSkill}
                          className="shrink-0 px-1.5 py-0.5 rounded-md border border-edge text-xs text-muted hover:border-accent-2/40 hover:text-text disabled:opacity-40"
                          title="Вернуть скил в активные (enabled=true)"
                        >
                          ↩
                        </button>
                      </div>
                    ))}
                </div>
              )}
            </div>
          </div>

          {/* правая колонка: выбранная карточка скила */}
          <div className="flex flex-col min-h-0 overflow-hidden">
            {sel ? (
              <>
                {/* шапка карточки: имя, версия, публикация */}
                <div className="flex items-start justify-between gap-3 px-4 py-3 border-b border-edge shrink-0">
                  <div className="min-w-0">
                    <h4 className="text-sm font-semibold truncate">
                      🧩 {sel.title || sel.name}
                      <span className={chipCls + " ml-2"}>
                        {sel.runs} прогон{sel.runs === 1 ? "" : "ов"}
                      </span>
                    </h4>
                    <div className="mt-1 flex items-center gap-2 text-xs text-muted flex-wrap">
                      <span
                        className={chipCls}
                        title="Опубликованная версия шаблона (неизменяемая); экземпляры задач фиксируют её при запуске"
                      >
                        {sel.published_version ? "v" + sel.published_version : "без версии"}
                      </span>
                      <span
                        className={
                          chipCls + " " + (LIFECYCLE_STYLE[sel.lifecycle || "draft"] || "")
                        }
                        title="Статус жизненного цикла (§7): черновик → опубликован → устарел/архив"
                      >
                        {LIFECYCLE_LABEL[sel.lifecycle || "draft"] || sel.lifecycle}
                      </span>
                      <span className={chipCls} title="Всего снапшотов шаблона (versions/)">
                        {sel.version_count || 0} верс.
                      </span>
                      <button
                        className={btnGhost}
                        disabled={savingSkill}
                        title="Опубликовать текущий черновик как новую неизменяемую версию"
                        onClick={async () => {
                          setSavingSkill(true);
                          setSkillMsg(null);
                          try {
                            const upd = await publishSkill(sel.name);
                            const ls = await listSkills();
                            setSkills(ls);
                            setSel(upd);
                            setSkillMsg("✓ Опубликована версия v" + (upd.published_version ?? ""));
                          } catch (e) {
                            setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
                          } finally {
                            setSavingSkill(false);
                          }
                        }}
                      >
                        📌 Опубликовать
                      </button>
                    </div>
                  </div>
                </div>

                {/* табы (T407v4): вертикальная навигация — 13 разделов скила
                    больше не переносятся в многострочные элементы, каждому —
                    своя строка с обрезкой (whitespace-nowrap + truncate) */}
                <div className="grid min-h-0 flex-1 grid-cols-[176px_1fr] max-md:grid-cols-[120px_1fr]">
                  <nav
                    className="min-h-0 shrink-0 overflow-y-auto border-r border-edge px-1.5 py-2"
                    aria-label="Разделы скила"
                  >
                    {TABS.map(([id, label]) => (
                      <button
                        key={id}
                        onClick={() => {
                      setTab(id);
                      // T450: после сохранения форма настроек закрыта (T050),
                      // но вкладка Настройки при skillForm=null показывала
                      // только Шаблон не загружен — при повторном открытии
                      // вкладки загружаем шаблон скила заново
                      if (id === "настройки" && !skillForm && sel) openSkillDoc(sel.name);
                    }}
                        aria-current={tab === id ? "page" : undefined}
                        title={label}
                        className={
                          "block w-full truncate whitespace-nowrap rounded-lg px-2.5 py-1.5 text-left text-xs font-medium transition-colors " +
                          (tab === id
                            ? "bg-panel-2 text-accent-2"
                            : "text-muted hover:bg-panel-2/60 hover:text-text")
                        }
                      >
                        {label}
                      </button>
                    ))}
                  </nav>

                  {/* содержимое вкладки; workflow — без скролла: канвас
                      занимает всё место (уточнение владельца 04.11) */}
                  <div className={"min-h-0 flex-1 " + (tab === "workflow" ? "flex flex-col overflow-hidden p-3" : "overflow-auto space-y-3 p-4")}>
                  {tab === "обзор" && (
                    <>
                      <Section
                        title="Шаблон задачи"
                        desc="Каждый запуск создаёт новую задачу-экземпляр из этого текста"
                      >
                        <div className="rounded-lg border border-edge bg-surface p-2.5 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
                          {sel.text || ""}
                        </div>
                      </Section>
                      <Section title="Контекст «как и что работать»">
                        <div className="rounded-lg border border-edge bg-surface p-2.5 text-xs whitespace-pre-wrap max-h-56 overflow-auto">
                          {sel.skill || ""}
                        </div>
                      </Section>
                      <Section title="Параметры запуска">
                        <div className="flex items-center gap-1.5 flex-wrap">
                          <span className={chipCls}>
                            {sel.run_mode === MODE_SCHEDULE ? "⏰ по расписанию" : "▶ вручную"}
                          </span>
                          {sel.schedule_text && (
                            <span className={chipCls}>{sel.schedule_text}</span>
                          )}
                          <span className={chipCls}>
                            исполнитель: {sel.runner || "любой"}
                          </span>
                          <span className={chipCls}>
                            параллельно: {sel.max_concurrent || 1}
                          </span>
                          <span className={chipCls}>
                            пропуск: {sel.misfire_policy || "skip"}
                          </span>
                          {sel.duration_min ? (
                            <span className={chipCls}>длительность: {sel.duration_min} мин</span>
                          ) : null}
                          {sel.until ? (
                            <span className={chipCls}>до: {sel.until}</span>
                          ) : null}
                          <span className={chipCls}>
                            {sel.enabled === false ? "🗄 в архиве" : "✓ включён"}
                          </span>
                        </div>
                      </Section>
                    </>
                  )}

                  {tab === "настройки" && (skillForm ? (
                    <>
                      <Section
                        title="Основное"
                        desc="Название и текст шаблона; смена имени перенесёт каталог и перепривяжет задачи"
                      >
                        <label className="block">
                          <span className={lbl}>Название скила</span>
                          <input
                            type="text"
                            spellCheck={false}
                            style={{ caretColor: "var(--color-text)" }}
                            value={skillForm.name}
                            onChange={(e) =>
                              setSkillForm({ ...skillForm, name: e.target.value })
                            }
                            placeholder="например «контроль очереди» — пробелы станут дефисами"
                            className={inputCls + " mt-1"}
                          />
                        </label>
                        <label className="block">
                          <span className={lbl}>Что нужно сделать</span>
                          <textarea
                            rows={8}
                            spellCheck={false}
                            style={{ caretColor: "var(--color-text)" }}
                            value={skillForm.text}
                            onChange={(e) =>
                              setSkillForm({ ...skillForm, text: e.target.value })
                            }
                            className={inputCls + " mt-1"}
                          />
                        </label>
                        <div className="flex items-center gap-4 flex-wrap">
                          <label className="flex items-center gap-2 text-xs">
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
                          <label className="flex items-center gap-2 text-xs">
                            <input
                              type="checkbox"
                              checked={skillForm.email_result}
                              onChange={(e) =>
                                setSkillForm({
                                  ...skillForm,
                                  email_result: e.target.checked,
                                })
                              }
                            />
                            Результат на e-mail
                          </label>
                          {sel?.name === DUTY_SKILL && (
                          <>
                          <label className="flex items-center gap-2 text-xs">
                            <input
                              type="checkbox"
                              checked={skillForm.auto_send_first}
                              onChange={(e) =>
                                setSkillForm({
                                  ...skillForm,
                                  auto_send_first: e.target.checked,
                                })
                              }
                              title="Настройка скила (T438): если включена, на каждое новое упоминание (тред, созданный строго после запуска скила) подготовленный ответ отправляется в тред автоматически — без согласования владельцем"
                            />
                            Автоматически отправлять первый ответ
                          </label>
                          <label className="flex items-center gap-2 text-xs">
                            <input
                              type="checkbox"
                              checked={skillForm.auto_dialog}
                              onChange={(e) =>
                                setSkillForm({
                                  ...skillForm,
                                  auto_dialog: e.target.checked,
                                })
                              }
                              title="Настройка скила (T438): если включена, дежурный ИИ отвечает и на новые сообщения в уже идущих тредах — черновик обновляется по контексту разговора и сразу публикуется, без согласования владельцем"
                            />
                            Автоматически вести диалог
                          </label>
                          </>
                          )}
                        </div>
                      </Section>

                      <Section
                        title="Входные параметры и критерии"
                        desc="Схема inputs подставляется при запуске; критерии — по одному на строку"
                      >
                        <label className="block">
                          <span className={lbl}>Схема входных параметров (JSON)</span>
                          <textarea
                            rows={5}
                            spellCheck={false}
                            value={skillForm.inputs_json}
                            onChange={(e) =>
                              setSkillForm({ ...skillForm, inputs_json: e.target.value })
                            }
                            placeholder="JSON-схема: список полей с name/type/required"
                            className={inputCls + " mt-1 font-mono"}
                          />
                          <span className={lblDesc}>Типы: string, number, integer, boolean.</span>
                        </label>
                        <label className="block">
                          <span className={lbl}>Критерии готовности (по одному на строку)</span>
                          <textarea
                            rows={3}
                            value={skillForm.success_criteria_text}
                            onChange={(e) =>
                              setSkillForm({ ...skillForm, success_criteria_text: e.target.value })
                            }
                            className={inputCls + " mt-1"}
                          />
                        </label>
                      </Section>

                      <Section title="Расписание и лимиты">
                        <div className="grid grid-cols-2 gap-2.5">
                          <label className="block">
                            <span className={lbl}>Режим запуска</span>
                            <select
                              value={skillForm.run_mode}
                              onChange={(e) =>
                                setSkillForm({
                                  ...skillForm,
                                  run_mode: e.target.value as RunMode,
                                })
                              }
                              className={inputCls + " mt-1"}
                            >
                              <option value="manual">Вручную</option>
                              <option value={MODE_SCHEDULE}>По расписанию</option>
                            </select>
                          </label>
                          <label className="block">
                            <span className={lbl}>Кто может выполнять</span>
                            <select
                              value={skillForm.runner}
                              onChange={(e) =>
                                setSkillForm({ ...skillForm, runner: e.target.value })
                              }
                              className={inputCls + " mt-1"}
                              title="Исполнитель, который может брать экземпляры скила из очереди; наследуется каждым запуском"
                            >
                              <option value="any">Любой агент</option>
                              <option value="claude">Claude</option>
                              <option value="codex">Codex</option>
                              <option value="opencode">OpenCode</option>
                            </select>
                          </label>
                          {skillForm.run_mode === MODE_SCHEDULE && (
                            <label className="block col-span-2">
                              <span className={lbl}>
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
                                className={inputCls + " mt-1"}
                              />
                            </label>
                          )}
                          <label className="block">
                            <span className={lbl}>Максимум параллельных запусков</span>
                            <input
                              type="number"
                              min={1}
                              max={20}
                              value={skillForm.max_concurrent}
                              onChange={(e) =>
                                setSkillForm({ ...skillForm, max_concurrent: e.target.value })
                              }
                              className={inputCls + " mt-1"}
                            />
                          </label>
                          <label className="block">
                            <span className={lbl}>Пропущенный запуск</span>
                            <select
                              value={skillForm.misfire_policy}
                              onChange={(e) =>
                                setSkillForm({ ...skillForm, misfire_policy: e.target.value as Misfire })
                              }
                              className={inputCls + " mt-1"}
                            >
                              <option value="skip">Пропустить при занятом слоте</option>
                              <option value={POLICY_QUEUE}>Добавить в очередь</option>
                            </select>
                          </label>
                          {skillForm.run_mode === MODE_SCHEDULE && (
                            <label className="block">
                              <span className={lbl}>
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
                                className={inputCls + " mt-1"}
                              />
                            </label>
                          )}
                          <label className="block">
                            <span className={lbl}>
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
                              className={inputCls + " mt-1"}
                            />
                          </label>
                          <label className="block">
                            <span className={lbl}>
                              Работать до (ГГГГ-ММ-ДД ЧЧ:ММ, пусто — бессрочно)
                            </span>
                            <input
                              type="text"
                              value={skillForm.until}
                              onChange={(e) =>
                                setSkillForm({ ...skillForm, until: e.target.value })
                              }
                              placeholder="2026-10-25 12:00"
                              className={inputCls + " mt-1"}
                            />
                          </label>
                        </div>
                      </Section>
                    </>
                  ) : (
                    <div className={lblDesc}>Шаблон не загружен.</div>
                  ))}

                  {tab === "workflow" && (
                    /* Без карточки Section (уточнение владельца 04.11): канвас
                       должен занимать всё место вкладки, как в n8n — только
                       компактный тулбар, граф и строка сохранения. */
                    <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden">
                      <div className="flex shrink-0 flex-wrap items-center gap-2 text-xs">
                        <span className="font-semibold text-text">
                          🕸 Workflow — многоагентный процесс
                        </span>
                        <span className="hidden text-[0.75rem] text-muted xl:inline">
                          этапы: агент · инструмент · проверка · согласование
                        </span>
                        <span className="ml-auto flex items-center gap-2 text-xs">
                          <button
                            onClick={() => saveWorkflow(sel.name)}
                            disabled={wfSaving}
                            className={btnPrimary}
                          >
                            {wfSaving ? "…" : "Сохранить"}
                          </button>
                          <button
                            onClick={() => setWfMode("visual")}
                            className={
                              "px-2 py-0.5 rounded-md border " +
                              (wfMode === "visual"
                                ? "border-accent/50 text-accent-2"
                                : "border-edge text-muted hover:text-text")
                            }
                          >
                            🗺 Граф
                          </button>
                          <button
                            onClick={() => setWfMode("json")}
                            className={
                              "px-2 py-0.5 rounded-md border " +
                              (wfMode === "json"
                                ? "border-accent/50 text-accent-2"
                                : "border-edge text-muted hover:text-text")
                            }
                          >
                            ⌨ JSON
                          </button>
                        </span>
                      </div>
                      {wfMode === "visual" && wfObj ? (
                        <WorkflowEditor
                          wf={wfObj}
                          initialSel={
                            new URLSearchParams(window.location.search).get("node")
                          }
                          onChange={(next) => {
                            setWfObj(next);
                            setWfJson(JSON.stringify(next, null, 2));
                          }}
                        />
                      ) : (
                        <textarea
                          rows={28}
                          spellCheck={false}
                          value={wfJson}
                          onChange={(e) => {
                            setWfJson(e.target.value);
                            try {
                              // JSON-режим остаётся активным, пока пользователь
                              // сам не переключится: каждый валидный символ
                              // больше не выбрасывает в граф (T415)
                              setWfObj(JSON.parse(e.target.value) as WorkflowDef);
                            } catch {
                              setWfObj(null);
                            }
                          }}
                          className={inputCls + " font-mono min-h-0 flex-1 resize-none"}
                        />
                      )}
                      {wfErrors && wfErrors.length > 0 && (
                        <div className="shrink-0 rounded-md bg-rose-500/10 border border-rose-500/40 p-2 text-rose-200">
                          {wfErrors.map((er, i) => (
                            <div key={i}>• {er}</div>
                          ))}
                        </div>
                      )}
                      {wfMsg && <div className="shrink-0">{wfMsg}</div>}
                    </div>
                  )}

                  {tab === "versions" && (
                    <Section
                      title="Версии шаблона"
                      desc="Неизменяемые снапшоты skill.md; «📌 Опубликовать» фиксирует текущий черновик"
                    >
                      {(versions || []).length === 0 ? (
                        <div className={lblDesc}>
                          Версий пока нет — каждая правка шаблона создаёт снапшот автоматически.
                        </div>
                      ) : (
                        <div className="space-y-1.5">
                          {versions!.slice().reverse().map((it) => (
                            <div
                              key={it.v}
                              className="flex items-center gap-2 rounded-lg border border-edge bg-surface px-2.5 py-1.5 text-xs"
                            >
                              <span className="font-mono font-semibold shrink-0">
                                v{it.v}
                              </span>
                              <span
                                className="flex-1 truncate text-muted"
                                title={it.comment || ""}
                              >
                                {it.comment || "—"}
                              </span>
                              <span className="text-muted shrink-0 tabular-nums">
                                {(it.ts || "").replace("T", " ").slice(0, 16)}
                              </span>
                            </div>
                          ))}
                        </div>
                      )}
                    </Section>
                  )}

                  {tab === "metrics" && (
                    <>
                      <Section
                        title="Метрики скила"
                        desc="Факты запусков по версиям шаблона (Фаза 9): done_rate, средняя длительность, оценка"
                      >
                        <div className="grid grid-cols-3 gap-2.5">
                          <div className={cardCls}>
                            <div className={lbl}>Запусков</div>
                            <div className="text-lg font-semibold">{metrics?.runs ?? 0}</div>
                          </div>
                          <div className={cardCls}>
                            <div className={lbl}>Успешных</div>
                            <div className="text-lg font-semibold">
                              {Math.round((metrics?.done_rate ?? 0) * 100)}%
                            </div>
                          </div>
                          <div className={cardCls}>
                            <div className={lbl}>Версий</div>
                            <div className="text-lg font-semibold">
                              {metrics?.versions.length ?? 0}
                            </div>
                          </div>
                        </div>
                        {(metrics?.versions || []).length > 0 && (
                          <table className="w-full text-xs mt-1">
                            <thead>
                              <tr className="text-muted text-left border-b border-edge">
                                <th className="py-1 pr-2 font-medium">Версия</th>
                                <th className="py-1 pr-2 font-medium">Запусков</th>
                                <th className="py-1 pr-2 font-medium">done</th>
                                <th className="py-1 pr-2 font-medium">blocked</th>
                                <th className="py-1 pr-2 font-medium">Средняя длит.</th>
                                <th className="py-1 font-medium">Оценка</th>
                              </tr>
                            </thead>
                            <tbody>
                              {metrics!.versions.map((v) => (
                                <tr key={v.version} className="border-b border-edge/50">
                                  <td className="py-1 pr-2 font-mono">{v.version}</td>
                                  <td className="py-1 pr-2 tabular-nums">{v.runs}</td>
                                  <td className="py-1 pr-2 tabular-nums">{v.done}</td>
                                  <td className="py-1 pr-2 tabular-nums">{v.blocked}</td>
                                  <td className="py-1 pr-2 tabular-nums">
                                    {v.avg_duration_s != null
                                      ? Math.round(v.avg_duration_s / 60) + " мин"
                                      : "—"}
                                  </td>
                                  <td className="py-1 tabular-nums">
                                    {v.avg_feedback != null ? v.avg_feedback : "—"}
                                  </td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        )}
                      </Section>
                      {(metrics?.recent || []).length > 0 && (
                        <Section title="Последние запуски">
                          <div className="space-y-1">
                            {metrics!.recent.slice().reverse().slice(0, 10).map((r) => (
                              <div
                                key={r.task_id + (r.at || "")}
                                className="flex items-center gap-2 text-xs"
                              >
                                <span
                                  className={
                                    "shrink-0 " +
                                    (r.status === "done"
                                      ? "text-emerald-500"
                                      : r.status === "blocked"
                                        ? "text-rose-500"
                                        : "text-amber-500")
                                  }
                                >
                                  ●
                                </span>
                                <span className="font-mono shrink-0">{r.task_id}</span>
                                <span className="flex-1 truncate text-muted">
                                  v{r.version}
                                  {r.duration_s != null
                                    ? " · " + Math.round(r.duration_s / 60) + " мин"
                                    : ""}
                                </span>
                                <span className="text-muted shrink-0">{r.status}</span>
                              </div>
                            ))}
                          </div>
                        </Section>
                      )}
                    </>
                  )}

                  {tab === "improve" && (
                    <>
                      <Section
                        title="Улучшения скила"
                        desc="Self-Improvement (§36): анализ фактов запусков — предложения. Применение только по вашему решению; публикация версии остаётся ручной."
                      >
                        <div className="flex items-center gap-2">
                          <button
                            className={btnGhost}
                            disabled={improveBusy}
                            onClick={doAnalyzeImprovements}
                            data-testid="improve-analyze"
                          >
                            🔍 Проанализировать
                          </button>
                          {improveMsg && (
                            <span className="text-xs text-muted">{improveMsg}</span>
                          )}
                        </div>
                      </Section>
                      {(improvements || []).length === 0 ? (
                        <Section title="Предложения">
                          <div className="text-xs text-muted">
                            Предложений пока нет — запустите анализ после нескольких прогонов скила.
                          </div>
                        </Section>
                      ) : (
                        (improvements || []).map((imp) => (
                          <Section key={imp.id} title={imp.kind}>
                            <div className="flex items-start gap-2">
                              <span
                                className={
                                  "shrink-0 px-1.5 py-0.5 rounded text-[0.6875rem] font-medium " +
                                  (imp.severity === "high"
                                    ? "bg-rose-500/15 text-rose-500"
                                    : imp.severity === "medium"
                                      ? "bg-amber-500/15 text-amber-500"
                                      : "bg-sky-500/15 text-sky-500")
                                }
                              >
                                {imp.severity}
                              </span>
                              <div className="flex-1 min-w-0">
                                <div className="text-xs font-medium break-words">{imp.title}</div>
                                <div className="text-[0.75rem] text-muted mt-0.5">
                                  {imp.at}
                                  {imp.occurrences && imp.occurrences > 1
                                    ? " · повторов: " + imp.occurrences
                                    : ""}
                                  {imp.task_id ? " · " + imp.task_id : ""}
                                </div>
                                {(imp.facts || []).length > 0 && (
                                  <details className="mt-1">
                                    <summary className="text-[0.75rem] text-muted cursor-pointer">
                                      Факты ({imp.facts.length})
                                    </summary>
                                    <ul className="text-[0.75rem] text-muted list-disc list-inside mt-0.5">
                                      {imp.facts.map((f, i) => (
                                        <li key={i} className="break-words">{f}</li>
                                      ))}
                                    </ul>
                                  </details>
                                )}
                                {imp.status === "proposed" ? (
                                  rejectId === imp.id ? (
                                    <div className="mt-2 flex items-center gap-1.5">
                                      <input
                                        className={inputCls + " flex-1 text-xs"}
                                        placeholder="причина отклонения"
                                        value={rejectComment}
                                        onChange={(e) => setRejectComment(e.target.value)}
                                        autoFocus
                                        data-testid="improve-reject-comment"
                                      />
                                      <button
                                        className={btnGhost}
                                        disabled={improveBusy}
                                        onClick={() => doDecideImprovement(imp.id, "reject", rejectComment)}
                                      >
                                        ✖
                                      </button>
                                      <button className={btnGhost} onClick={() => setRejectId(null)}>
                                        ↩
                                      </button>
                                    </div>
                                  ) : (
                                    <div className="mt-2 flex items-center gap-1.5">
                                      <button
                                        className={btnGhost}
                                        disabled={improveBusy}
                                        onClick={() => doDecideImprovement(imp.id, "accept")}
                                        data-testid="improve-accept"
                                      >
                                        ✓ Принять
                                      </button>
                                      <button
                                        className={btnGhost}
                                        disabled={improveBusy}
                                        onClick={() => setRejectId(imp.id)}
                                        data-testid="improve-reject"
                                      >
                                        ✖ Отклонить
                                      </button>
                                    </div>
                                  )
                                ) : (
                                  <div className="mt-1.5 text-[0.75rem] text-muted">
                                    {imp.status === "accepted" ? "✔ принято" : "✖ отклонено"}
                                    {imp.decided_by ? " — " + imp.decided_by : ""}
                                    {imp.comment ? ":" + imp.comment : ""}
                                  </div>
                                )}
                              </div>
                            </div>
                          </Section>
                        ))
                      )}
                    </>
                  )}
                  {/* §23.2: Агенты/Инструменты/Знания/Качество/Права — сведены
                      в карточку скила (раньше: Diagnostics/KnowledgeWindow) */}
                  {(tab === "agents" || tab === "tools" || tab === "knowledge" ||
                    tab === "quality" || tab === "permissions") && (
                    <SkillServiceTabs skill={sel} tab={tab} instances={inst} />
                  )}

                  {tab === "опыт" && (
                    <>
                      <Section
                        title="Накопленный опыт"
                        desc="Дополняется автоматически после каждого успешного запуска"
                      >
                        <div className="rounded-lg border border-edge bg-surface p-2.5 text-xs whitespace-pre-wrap max-h-72 overflow-auto">
                          {sel.experience || "пока нет записей"}
                        </div>
                      </Section>
                      <Section title="Критерии готовности">
                        {(sel.success_criteria || []).length ? (
                          <ul className="space-y-1 list-disc list-inside text-xs text-muted">
                            {sel.success_criteria!.map((c, i) => (
                              <li key={i}>{c}</li>
                            ))}
                          </ul>
                        ) : (
                          <div className={lblDesc}>Пока не заданы — укажите во вкладке «Настройки».</div>
                        )}
                      </Section>
                    </>
                  )}

                  {tab === "запуски" && (
                    <>
                      <Section
                        title="Параметры текущего запуска"
                        desc="Кнопки «Предпросмотр» и «Запустить» внизу панели"
                      >
                        {showLaunchFields ? launchFields.map((field) => {
                          const value = launchValues[field.name] ?? field.default;
                          const numeric = field.type === "integer" || field.type === "number";
                          return (
                            <label key={field.name} className="block">
                              <span className="flex items-center gap-2 text-xs">
                                {field.type === "boolean" && (
                                  <input
                                    type="checkbox"
                                    checked={value === true}
                                    onChange={(e) => changeLaunchField(field.name, e.target.checked)}
                                  />
                                )}
                                {field.label}
                              </span>
                              {field.description && <span className={lblDesc}>{field.description}</span>}
                              {numeric && (
                                <input
                                  type="number"
                                  step={field.type === "integer" ? 1 : "any"}
                                  value={typeof value === "number" ? value : ""}
                                  onChange={(e) => changeLaunchField(
                                    field.name, e.target.value ? e.target.valueAsNumber : undefined,
                                  )}
                                  className={inputCls + " mt-1"}
                                />
                              )}
                              {!numeric && field.type !== "boolean" && (
                                <textarea
                                  rows={3}
                                  maxLength={4000}
                                  value={typeof value === "string" ? value : ""}
                                  onChange={(e) => changeLaunchField(field.name, e.target.value)}
                                  className={inputCls + " mt-1"}
                                />
                              )}
                            </label>
                          );
                        }) : (
                          <textarea
                            rows={4}
                            spellCheck={false}
                            value={runInputs}
                            onChange={(e) => setRunInputs(e.target.value)}
                            className={inputCls + " font-mono min-h-0 flex-1 resize-none"}
                          />
                        )}
                        {previewText && (
                          <pre className="max-h-56 overflow-auto whitespace-pre-wrap rounded-md border border-edge bg-surface p-2.5 text-xs">
                            {previewText}
                          </pre>
                        )}
                      </Section>
                      {inst.length > 0 && (
                        <Section title={"Задачи по скилу: " + inst.length}>
                          <div className="flex items-center justify-between gap-2">
                            <span className={lblDesc}>
                              запущенных: {running.length}
                            </span>
                            <button
                              onClick={async () => {
                                setSkillMsg(null);
                                try {
                                  await Promise.all(
                                    running.map((t) => stopTask(t.id)),
                                  );
                                  setSkillMsg(MSG_STOPPED_ALL + running.map((t) => t.id).join(", "));
                                } catch (e) {
                                  setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
                                }
                              }}
                              disabled={!running.length}
                              className="text-accent hover:underline disabled:opacity-40 text-xs"
                              title="Остановить все запущенные экземпляры скила"
                            >
                              {running.length
                                ? "⏹ остановить все (" + running.length + ")"
                                : "запущенных нет"}
                            </button>
                          </div>
                          {inst.slice(0, 8).map((t) => (
                            <div
                              key={t.id}
                              className="flex items-center gap-2 min-w-0"
                            >
                              <span
                                className="flex-1 truncate text-xs"
                                title={t.id + "\n" + (t.text || "")}
                              >
                                {t.text?.split("\n")[0] || t.id}
                              </span>
                              <span className="text-muted shrink-0 text-xs">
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
                                      setSkillMsg(MSG_STOPPED + t.id);
                                    } catch (e) {
                                      setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
                                    }
                                  }}
                                  className="shrink-0 px-2 py-0.5 rounded border border-edge text-muted hover:text-text hover:border-bad/50 text-xs"
                                  title="Остановить задачу"
                                >
                                  ⏹
                                </button>
                              )}
                            </div>
                          ))}
                          {inst.length > 8 && (
                            <div className={lblDesc}>
                              … и ещё {inst.length - 8} экземпляр(ов)
                            </div>
                          )}
                        </Section>
                      )}
                    </>
                  )}
                </div>
                </div>

                {/* панель действий: всегда под рукой (на workflow — скрыта,
                    там канвас на всю высоту, у графа своё сохранение) */}
                <div className={"flex items-center gap-2 px-4 py-2.5 shrink-0 flex-wrap " + (tab === "workflow" ? "hidden" : "border-t border-edge")}>
                  <button
                    onClick={() => saveSkill(sel.name)}
                    disabled={savingSkill || !skillForm}
                    className={btnPrimary}
                  >
                    {savingSkill ? "…" : "Сохранить"}
                  </button>
                  <button
                    onClick={() => previewLaunch(sel.name)}
                    disabled={savingSkill || sel.enabled === false}
                    className={btnGhost}
                  >
                    Предпросмотр
                  </button>
                  <button
                    onClick={() => launchSkill(sel.name)}
                    disabled={savingSkill || sel.enabled === false}
                    className={btnGhost}
                    title="Создать экземпляр задачи из шаблона и решать в текущих процессах"
                  >
                    ▶ Запустить
                  </button>
                  {skillMsg && <span className={lblDesc}>{skillMsg}</span>}
                  {draftInfo && (
                    <span
                      className="text-[0.75rem] text-amber-400"
                      title="§23.5: правки сохраняются в браузере и восстановятся при повторном открытии"
                    >
                      ⚿ {draftInfo}
                    </span>
                  )}
                  <button
                    onClick={() => {
                      setCloneName(sel.name + "-копия");
                      setCloneOpen(true);
                    }}
                    disabled={savingSkill}
                    className={btnGhost}
                    title="Создать копию скила: шаблон, опыт, скрипты и workflow; версии и история запусков у копии свои"
                  >
                    ⧉ Клонировать
                  </button>
                  {cloneOpen && (
                    <span className="flex items-center gap-1">
                      <input
                        value={cloneName}
                        onChange={(e) => setCloneName(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") doClone();
                        }}
                        placeholder="имя копии"
                        className={inputCls + " w-44"}
                        autoFocus
                      />
                      <button
                        onClick={doClone}
                        disabled={savingSkill || !cloneName.trim()}
                        className={btnPrimary}
                        title="Создать клон с этим именем"
                      >
                        ✓
                      </button>
                      <button
                        onClick={() => setCloneOpen(false)}
                        className={btnGhost}
                        title="Отменить клонирование"
                      >
                        ✖
                      </button>
                    </span>
                  )}
                  {/* §7: смена статуса жизненного цикла */}
                  <select
                    value={sel.lifecycle || "draft"}
                    disabled={savingSkill}
                    onChange={async (e) => {
                      const lc = e.target.value;
                      setSavingSkill(true);
                      setSkillMsg(null);
                      try {
                        const sk = await patchSkill(sel.name, { lifecycle: lc });
                        setSel(sk);
                        listSkills().then(setSkills).catch(() => {});
                        setSkillMsg("✓ Статус: " + (LIFECYCLE_LABEL[lc] || lc));
                      } catch (err) {
                        setSkillMsg(MSG_ERR + String((err as Error)?.message || err));
                      } finally {
                        setSavingSkill(false);
                      }
                    }}
                    className={inputCls + " w-auto py-1"}
                    title="Статус жизненного цикла скила (§7)"
                  >
                    {Object.entries(LIFECYCLE_LABEL).map(([v, label]) => (
                      <option key={v} value={v}>{label}</option>
                    ))}
                  </select>
                  {/* §7: экспорт пакета скила в файл */}
                  <button
                    onClick={async () => {
                      setSkillMsg(null);
                      try {
                        const pack = await exportSkill(sel.name);
                        const blob = new Blob([JSON.stringify(pack, null, 2)],
                          { type: "application/json" });
                        const url = URL.createObjectURL(blob);
                        const a = document.createElement("a");
                        a.href = url;
                        a.download = sel.name + ".skill-pack.json";
                        a.click();
                        URL.revokeObjectURL(url);
                        setSkillMsg("✓ Экспортирован: " + sel.name + ".skill-pack.json");
                      } catch (err) {
                        setSkillMsg(MSG_ERR + String((err as Error)?.message || err));
                      }
                    }}
                    className={btnGhost}
                    title="Скачать весь каталог скила одним файлом (skill.md, опыт, скрипты, версии) с sha256"
                  >
                    ⬇ Экспорт
                  </button>
                  <button
                    onClick={async () => {
                      setSavingSkill(true);
                      try {
                        const sk = await patchSkill(sel.name, {
                          enabled: sel.enabled === false,
                        });
                        setSel(sk);
                        setSkillForm((f) =>
                          f ? { ...f, enabled: sk.enabled !== false } : f,
                        );
                        setSkillMsg(
                          sk.enabled === false ? "✓ В архиве" : "✓ Активен",
                        );
                        // после архивации переключаемся на активный скил
                        listSkills()
                          .then((ls) => {
                            setSkills(ls);
                            if (sk.enabled === false) {
                              const act = ls.filter(
                                (x) => x.enabled !== false,
                              );
                              if (act[0]) openSkillDoc(act[0].name);
                            }
                          })
                          .catch(() => {});
                      } catch (e) {
                        setSkillMsg(MSG_ERR + String((e as Error)?.message || e));
                      } finally {
                        setSavingSkill(false);
                      }
                    }}
                    disabled={savingSkill}
                    className={btnGhost + " ml-auto"}
                    title={
                      sel.enabled === false
                        ? "Вернуть скил из архива"
                        : "Перенести скил в архив"
                    }
                  >
                    {sel.enabled === false ? "↩ Из архива" : "🗄 В архив"}
                  </button>
                </div>
              </>
            ) : (
              <div className={lblDesc + " p-4"}>
                Выберите скил слева — здесь появятся шаблон, настройки запуска,
                накопленный опыт и задачи по скилу.
              </div>
            )}
        </div>
      </div>
      {oppsOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => setOppsOpen(false)}>
          <div
            className="max-h-[85vh] w-full max-w-3xl overflow-auto rounded-xl border border-edge bg-panel p-4 space-y-3 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-text">
                💡 Предложения навыков
              </h3>
              <button className={btnGhost} onClick={() => setOppsOpen(false)} title="Закрыть">
                ✖
              </button>
            </div>
            <p className={lblDesc}>
              Повторяемые процессы из выполненных задач. Создание черновика не
              публикует навык — вы проверяете шаблон и параметры, сохранение в
              редакторе = подтверждение.
            </p>
            {oppsErr && <div className="text-xs text-red-500">✖ {oppsErr}</div>}
            {oppsBusy && <div className={lblDesc}>Загрузка…</div>}
            {!oppsBusy && !oppsErr && opps && opps.length === 0 && (
              <div className={lblDesc}>
                Пока нет повторяемых процессов: предложения появятся, когда
                похожие выполненные задачи наберутся минимум{" "}
                {3} раза.
              </div>
            )}
            {!oppsBusy && !oppsErr && opps && opps.map((o) => (
              <div key={o.cluster_id} className={cardCls}>
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-sm font-medium text-text">
                    {o.suggested_title || o.suggested_name}
                  </span>
                  {o.kind === "improvement" && (
                    <span className={chipCls} title="Похожий навык уже есть — предлагаем улучшение, а не дубль">
                      ↔ улучшение {o.similar_existing_skills[0]?.name ? "«" + o.similar_existing_skills[0].name + "»" : ""}
                    </span>
                  )}
                  {o.verified_quality
                    ? <span className={chipCls}>✓ качество подтверждено</span>
                    : <span className={chipCls} title="У части задач нет результата — предложение требует проверки">⚠ гипотеза</span>}
                  <span className={chipCls}>повтор: {o.size}</span>
                  <span className={chipCls}>схожесть: {Math.round(o.score * 100)}%</span>
                  <span className="ml-auto flex items-center gap-1.5">
                    <button
                      className={btnPrimary}
                      disabled={oppsBusy || o.status === "drafted"}
                      title={o.status === "drafted" ? "Черновик уже создан" : "Открыть черновик в редакторе навыка"}
                      onClick={async () => {
                        setOppsBusy(true);
                        setSkillMsg(null);
                        try {
                          const r = await createSkillOpportunityDraft(o.cluster_id);
                          const d = r.draft;
                          setOppsOpen(false);
                          setSkillForm({
                            name: d.name,
                            text: d.template || "",
                            enabled: true,
                            run_mode: "manual",
                            schedule_text: "",
                            duration_min: "",
                            until: "",
                            update_interval_min: "",
                            email_result: false,
                            auto_send_first: false,
                            auto_dialog: false,
                            runner: "any",
                            inputs_json: JSON.stringify(d.inputs || [], null, 2),
                            success_criteria_text: (d.success_criteria || []).join("\n"),
                            max_concurrent: "1",
                            misfire_policy: "skip",
                          });
                          setSel({
                            name: d.name,
                            skill: d.template || "",
                            experience: "",
                            runs: 0,
                            last: "",
                          } as SkillDoc);
                          setTab("настройки");
                          setSkillMsg(
                            r.duplicate
                              ? "Черновик уже был создан — открыл его"
                              : MSG_AI_DRAFT,
                          );
                        } catch (e) {
                          setOppsErr(String((e as Error)?.message || e));
                        } finally {
                          setOppsBusy(false);
                        }
                      }}
                    >
                      {o.status === "drafted" ? "Черновик готов" : "Создать черновик"}
                    </button>
                    <button
                      className={btnGhost}
                      disabled={oppsBusy}
                      title="Скрыть предложение"
                      onClick={async () => {
                        setOppsBusy(true);
                        try {
                          await dismissSkillOpportunity(o.cluster_id);
                          setOpps((prev) => (prev || []).filter((x) => x.cluster_id !== o.cluster_id));
                        } catch (e) {
                          setOppsErr(String((e as Error)?.message || e));
                        } finally {
                          setOppsBusy(false);
                        }
                      }}
                    >
                      Скрыть
                    </button>
                  </span>
                </div>
                <div className={lblDesc}>
                  <b>Почему предлагается:</b> {o.size} похожих выполненных задач
                  {o.common_tags.length ? " с общим тегом «" + o.common_tags.join(", ") + "»" : ""},
                  общие слова: {o.common_keywords.slice(0, 6).join(", ") || "—"}.
                </div>
                <div className={lblDesc}>
                  <b>Источники:</b>{" "}
                  {o.task_ids.map((tid) => (
                    <span key={tid} className="mr-1.5">{tid}</span>
                  ))}
                </div>
                {o.inputs.length > 0 && (
                  <div className={lblDesc}>
                    <b>Параметры:</b>{" "}
                    {o.inputs.map((i) => (
                      <span key={i.name} className="mr-1.5" title={i.description}>
                        <code>{i.name}</code>
                        {i.secret_filtered ? " (секрет скрыт)" : ""}
                      </span>
                    ))}
                  </div>
                )}
                <div className={lblDesc}>
                  <b>Риски:</b>{" "}
                  {o.kind === "improvement"
                    ? "похожий навык уже есть — проверить, не дубль ли"
                    : "новый навык"}
                  {o.needs_review
                    ? "; требует проверки шаблона и качества перед публикацией"
                    : ""}
                  .
                </div>
                <div className={lblDesc}>
                  <b>Тесты:</b>{" "}
                  {o.success_criteria.length
                    ? o.success_criteria.join("; ")
                    : "критерии готовности не извлечены — дополните в редакторе перед публикацией"}
                  .
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </Page>
  );
}
