import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Background,
  BackgroundVariant,
  BaseEdge,
  Controls,
  EdgeLabelRenderer,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Connection,
  type Edge,
  type EdgeProps,
  type Node,
  type NodeChange,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { bridgeLlm } from "../api";
import type {
  WorkflowDef,
  WorkflowNode,
  WorkflowQualitySpec,
  WorkflowRunIf,
} from "../types";

// Визуальный редактор workflow (\u00a724, T384). Переработан по уточнению
// владельца 04.11 («по типу n8n», best practices) на React Flow 12 —
// industry standard для node-based редакторов, на его форке построен n8n:
// канвас с панорамой и зумом, перетаскивание узлов, соединение этапов
// перетаскиванием от порта к порту, удаление связи крестиком на ребре,
// подписи условий run_if прямо на стрелках, мини-карта. Контракты тестов
// (data-testid wfe-*) и экспорты graphIssues / layout сохранены.

const NODE_TYPES = ["agent", "tool", "gate", "approval"] as const;

const TYPE_LABEL: Record<string, string> = {
  agent: "агент",
  tool: "инструмент (tool)",
  gate: "проверка (gate)",
  approval: "согласование",
};

const TYPE_ICON: Record<string, string> = {
  agent: "\u{1F916}",
  tool: "\u2699",
  gate: "\u{1F6E1}",
  approval: "\u{1F464}",
};

// Цвет полосы типа узла (Tailwind-классы текущей темы).
const TYPE_BAR: Record<string, string> = {
  agent: "bg-accent",
  tool: "bg-sky-400",
  gate: "bg-amber-400",
  approval: "bg-violet-400",
};

// Цвет рамки узла в цвет типа (уточнение владельца 22:05: раскраска видна
// сразу, а не только по тонкой полосе слева).
const TYPE_BORDER: Record<string, string> = {
  agent: "border-accent/50",
  tool: "border-sky-400/50",
  gate: "border-amber-400/50",
  approval: "border-violet-400/50",
};

// Цвет узла на мини-карте (hex: Tailwind-классы туда не передашь).
const TYPE_MINIMAP: Record<string, string> = {
  agent: "#38bdf8",
  tool: "#818cf8",
  gate: "#fbbf24",
  approval: "#c084fc",
};

// Внутренние id терминальных псевдо-узлов (T415, уточнение 21:18): «Старт»
// и «Финиш» показывают вход и выход процесса. Это НЕ этапы — в JSON не
// попадают, не редактируются; Старт соединяется с этапами без deps, Финиш —
// с этапами без исходящих переходов.
const SE_START = "__start__";
const SE_FINISH = "__finish__";
const isSeType = (t: string): boolean => t === SE_START || t === SE_FINISH;

// Роль исполнителя (Agent Profiles, Фаза 4) — варианты для select.
const PROFILES = [
  "analyst",
  "architect",
  "developer",
  "reviewer",
  "tester",
  "security_reviewer",
  "incident_analyst",
  "knowledge_curator",
];

// «Кто может взять» (T487): исполнители очереди для select в панели
// свойств agent-этапа. Пусто/any — любой подходящий агент (обычный
// роутинг по caps/needs); конкретное имя — этап возьмёт только он
// (пишется в runner задачи-этапа, очередь учитывает через leases).
const RUNNERS = ["claude", "codex", "opencode"] as const;

const RUNNER_LABEL: Record<string, string> = {
  claude: "claude",
  codex: "codex",
  opencode: "opencode",
  any: "любой агент",
};

// Русские подписи ролей (в JSON сохраняется английский id профиля).
const PROFILE_LABEL: Record<string, string> = {
  analyst: "аналитик",
  architect: "архитектор",
  developer: "разработчик",
  reviewer: "ревьюер",
  tester: "тестировщик",
  security_reviewer: "аудит безопасности",
  incident_analyst: "аналитик инцидентов",
  knowledge_curator: "куратор знаний",
};

// Русские подписи условий run_if (в JSON — английский op).
const RUN_IF_LABEL: Record<string, string> = {
  succeeded: "этап завершился успешно",
  failed: "этап завершился ошибкой",
  result_contains: "результат содержит текст",
};

const RUN_IF_OPS = ["succeeded", "failed", "result_contains"];

// Виды переходов (T415, уточнение 21:46): вид выбирается селектом прямо в
// ряду таблицы переходов, бейдж показывает, какое поле JSON стоит за связью
// — схема прозрачна, «дубли» (обычный + при провале в один этап) объяснимы.
type OutKind = "dep" | "dep-failed" | "runif" | "rework";

const KIND_OPTIONS: { value: OutKind; label: string }[] = [
  { value: "dep", label: "после завершения" },
  { value: "dep-failed", label: "при провале" },
  { value: "runif", label: "по условию результата" },
  { value: "rework", label: "возврат на доработку" },
];

// Поле JSON, которое создаёт связь данного вида.
const KIND_BADGE: Record<OutKind, string> = {
  dep: "deps",
  "dep-failed": "deps@failed",
  runif: "run_if",
  rework: "rework",
};

// Подпись условия на ребре графа.
function runIfLabel(ri: WorkflowRunIf | undefined): string | undefined {
  if (!ri) return undefined;
  const op = RUN_IF_LABEL[ri.op] || ri.op;
  return "если: " + op + (ri.value ? " «" + ri.value + "»" : "");
}

// Базовый шаблон графа (T415, уточнение владельца): минимальный осмысленный
// процесс — план, одобрение, выполнение, автопроверка, финальное согласование.
// Вменяемые дефолты нового этапа (T487, уточнение владельца): таймаут —
// движковый дефолт скриптов, повторы — как в базовом шаблоне и подсказке
// LLM-генератору, доработки — один возврат на исправление (лимит движка 3 —
// слишком щедро для дорогих agent-этапов).
const NODE_DEFAULTS = { timeout_s: 300, max_retries: 2, max_rework: 1 };

const BASE_TEMPLATE: WorkflowNode[] = [
  {
    name: "план",
    type: "agent",
    profile: "architect",
    text: "Проанализируй запрос и составь план работ: шаги, критерии готовности, риски",
  },
  {
    name: "согласовать-план",
    type: "approval",
    deps: ["план"],
    text: "Проверь план и одобри или верни на доработку с комментарием",
  },
  {
    name: "выполнение",
    type: "agent",
    deps: ["согласовать-план"],
    text: "Выполни утверждённый план по шагам",
  },
  {
    name: "проверка",
    type: "gate",
    script: "check.sh",
    deps: ["выполнение"],
    max_retries: 2,
  },
  {
    name: "согласовать-результат",
    type: "approval",
    deps: ["проверка"],
    text: "Проверь итоговый результат и одобри завершение",
  },
];

// Системный промпт ИИ-помощника конструктора (T415): модель возвращает
// только JSON-граф; валидация сервером всё равно финальная. Уточнение
// владельца 04.11 — «пустые описания заданий, пустые скрипты»: промпт
// требует ЗАПОЛНЕННЫЕ text/profile/script; клиент дочищивает пропуски.
const AI_SYSTEM = `Ты — помощник в конструкторе workflow личного ассистента задач.
Пользователь описывает процесс своими словами. Верни ТОЛЬКО JSON-объект вида
{"nodes": [ ... ]} без пояснений и без markdown-ограждений. Каждый узел ОБЯЗАН
иметь заполненные поля — пустых значений не оставляй:
{"name": "<короткое имя этапа по-русски>", "type": "agent|tool|gate|approval",
"text": "<полная инструкция этапа, 1-3 предложения, по-русски: что именно сделать>",
"deps": ["<имена предыдущих этапов>"]}.
Дальше — строго по типу узла:
- type=agent  => ОБЯЗАТЕЛЬНО "profile" (architect|developer|reviewer|tester|analyst|security_reviewer|incident_analyst|knowledge_curator) — роль исполнителя.
- type=tool или type=gate => ОБЯЗАТЕЛЬНО "script" (имя .sh-файла в scripts/ скила, например check.sh) и "timeout_s" (целое, сек).
- type=approval => только text (что владелец должен проверить).
Необязательные поля: "max_retries" (целое, для tool/gate), "max_rework" (целое, для возвратов на доработку),
"run_if": {"stage": "<имя этапа>", "op": "failed|succeeded|result_contains", "value": "<подстрока>"},
"quality": [{"type": "human", "title": "<название проверки>"}].
Правила: имена узлов уникальны и по-русски; deps ссылаются только на существующие имена;
deps-циклы запрещены; возврат на доработку задавай на проверяющем узле полями
"rework": ["<имя возвращаемого этапа>"] и "rework_if": {"op": "failed|succeeded|result_contains", "value": "<подстрока>"} (например, "тесты" при УПАЛО возвращают "разработку");
script задавай только для детерминированных действий без рассуждения (API-вызовы, сборка, тесты);
если процесс требует решения человека — добавь этап type=approval.`;

// Дочистка черновика ИИ-помощи: у agent-узлов без роли ставим профиль по
// умолчанию, у tool/gate без скрипта — check.sh, у всех без text — понятная
// инструкция (владелец всё равно правит вручную, но пустых полей быть не
// должно — уточнение 04.11).
function normalizeAiNodes(nodes: WorkflowNode[]): WorkflowNode[] {
  return nodes.map((n) => {
    const out = { ...n };
    if (!String(out.text || "").trim())
      out.text =
        "Опишите инструкцию этапа: что именно нужно сделать (панель свойств справа)";
    if (out.type === "agent" && !String(out.profile || "").trim())
      out.profile = "developer";
    if ((out.type === "tool" || out.type === "gate") &&
        !String(out.script || "").trim())
      out.script = "check.sh";
    if ((out.type === "tool" || out.type === "gate") && !out.timeout_s)
      out.timeout_s = 300;
    return out;
  });
}

const NODE_W = 208;
const NODE_H = 64;
const GAP = 52;

/** Базовое имя deps-ссылки: «этап@failed» -> «этап» (T415). */
export const depBase = (d: string): string => String(d || "").split("@")[0];

/** Клиентская проверка графа: имя узла -> список проблем. Мгновенно,
 *  без похода на сервер; серверная валидация всё равно финальная. */
export function graphIssues(wf: WorkflowDef): Map<string, string[]> {
  const issues = new Map<string, string[]>();
  const add = (name: string, msg: string) => {
    const arr = issues.get(name) || [];
    arr.push(msg);
    issues.set(name, arr);
  };
  const nodes = wf.nodes || [];
  const names = nodes.map((n) => String(n.name || ""));
  nodes.forEach((n) => {
    if (!String(n.name || "").trim()) add(n.name, "пустое имя");
    (n.deps || []).forEach((d) => {
      const base = depBase(d);
      if (base === n.name) add(n.name, "зависимость от себя");
      else if (!names.includes(base))
        add(n.name, "неизвестная зависимость: " + d);
      else if (d.includes("@") && !/@(done|failed|skipped)$/.test(d))
        add(n.name, "deps-суффикс не из done|failed|skipped: " + d);
    });
    if ((n.type === "tool" || n.type === "gate") &&
        !String(n.script || "").trim()) {
      add(n.name, "тип " + n.type + " требует script");
    }
    if (n.run_if) {
      if (!RUN_IF_OPS.includes(n.run_if.op))
        add(n.name, "run_if.op: " + n.run_if.op);
      if (n.run_if.stage && !names.includes(n.run_if.stage))
        add(n.name, "run_if.stage: " + n.run_if.stage);
    }
    if (n.rework) {
      if (!Array.isArray(n.rework)) add(n.name, "rework — список имён");
      else {
        n.rework.forEach((r) => {
          if (r === n.name) add(n.name, "rework: возврат сам в себя");
          else if (!names.includes(r)) add(n.name, "rework: нет этапа " + r);
        });
        if (n.rework.length && !n.rework_if)
          add(n.name, "rework требует rework_if");
      }
    }
    if (n.rework_if && !RUN_IF_OPS.includes(n.rework_if.op))
      add(n.name, "rework_if.op: " + n.rework_if.op);
  });
  names.forEach((nm, i) => {
    if (nm && names.indexOf(nm) !== i) add(nm, "дубликат имени");
  });
  // циклы: DFS по deps от каждого узла. Стек пути (не «посещённые»):
  // повторный заход в узел вне текущего пути — это ромб DAG'а, а не цикл.
  const byName = new Map(nodes.map((n) => [String(n.name || ""), n]));
  const onCycle = (name: string, path: Set<string>): boolean => {
    if (path.has(name)) return true;
    const n = byName.get(name);
    if (!n) return false;
    path.add(name);
    const cyc = (n.deps || []).some((d) => onCycle(depBase(d), path));
    path.delete(name);
    return cyc;
  };
  nodes.forEach((n) => {
    if (onCycle(String(n.name || ""), new Set()))
      add(String(n.name || ""), "цикл в зависимостях");
  });
  return issues;
}

/** Слоёная раскладка DAG: x = слой зависимостей, y — порядок в слою
 *  (barycenter: узлы в слою сортируются по среднему положению своих
 *  зависимостей, чтобы рёбра меньше пересекались). */
export function layout(wf: WorkflowDef): Map<string, { x: number; y: number }> {
  const nodes = wf.nodes || [];
  const byName = new Map(nodes.map((n) => [String(n.name || ""), n]));
  const depth = new Map<string, number>();
  const calc = (name: string, seen: Set<string>): number => {
    if (depth.has(name)) return depth.get(name) as number;
    const n = byName.get(name);
    if (!n || seen.has(name)) return 0;
    seen.add(name);
    const deps = (n.deps || []).map(depBase).filter((d) => byName.has(d));
    const d = deps.length
      ? 1 + Math.max(...deps.map((dp) => calc(dp, seen)))
      : 0;
    depth.set(name, Math.max(depth.get(name) ?? 0, d));
    return d;
  };
  nodes.forEach((n) => calc(String(n.name || ""), new Set()));
  const maxDepth = Math.max(0, ...[...depth.values()]);
  const cols: WorkflowNode[][] = Array.from({ length: maxDepth + 1 }, () => []);
  nodes.forEach((n) => cols[depth.get(String(n.name || "")) ?? 0].push(n));
  // barycenter: 2 прохода упорядочивания по среднему ряду зависимостей
  const rows = new Map<string, number>();
  const reindex = () =>
    cols.forEach((col) =>
      col.forEach((n, ri) => rows.set(String(n.name || ""), ri)),
    );
  reindex();
  for (let pass = 0; pass < 2; pass += 1) {
    cols.forEach((col, ci) => {
      const avgRow = (n: WorkflowNode): number => {
        const deps = (n.deps || []).map(depBase).filter(
          (d) => byName.has(d) && depth.get(d) === ci - 1,
        );
        return deps.length
          ? deps.reduce((s, d) => s + (rows.get(d) ?? 0), 0) / deps.length
          : (rows.get(String(n.name || "")) ?? 0);
      };
      cols[ci] = [...col].sort((a, b) => avgRow(a) - avgRow(b));
    });
    reindex();
  }
  // Квадратная раскладка (уточнение владельца 22:05: «квадрат, а не линия»):
  // главная цепочка идёт вертикально сверху-вниз (y = слой зависимостей);
  // когда слоёв много, цепочка продолжается «змейкой» в следующей колонке
  // (число строк в колонке подобрано так, чтобы ширина ≈ высоте). Условные
  // ветки (узлы с run_if или запускаемые только при провале deps@failed:
  // доработки, обход ошибок) отклоняются в колонки правее своей группы.
  const ROW_GAP = 96; // шаг слоя зависимостей по вертикали
  const LANE_GAP = 64; // шаг колонок по горизонтали
  // ветка = условный запуск (run_if) либо провальные deps без обычных
  // (смешанный узел с обычным dep остаётся на главной линии)
  const isBranch = (n: WorkflowNode) =>
    !!n.run_if ||
    ((n.deps || []).some((d) => d.endsWith("@failed")) &&
      !(n.deps || []).some((d) => !d.endsWith("@failed")));
  // сколько горизонтальных дорожек занимает каждый слой (главная + ветки)
  const layerLanes = cols.map((col) => {
    const plain = col.filter((n) => !isBranch(n)).length;
    return Math.max(1, plain) + (col.length - plain);
  });
  const avgLanes =
    layerLanes.reduce((sm, l) => sm + l, 0) / Math.max(1, layerLanes.length);
  // строк в колонке: из условия «высота ≈ ширина»
  // R^2 ~= слои * (шагX/шагY) * среднее_дорожек
  const rowsPerCol = Math.max(
    3,
    Math.round(
      Math.sqrt(
        (maxDepth + 1) *
          ((NODE_W + LANE_GAP) / (NODE_H + ROW_GAP)) *
          Math.max(1, avgLanes),
      ),
    ),
  );
  const pos = new Map<string, { x: number; y: number }>();
  let groupX = 0;
  for (let g0 = 0; g0 < cols.length; g0 += rowsPerCol) {
    const groupCols = cols.slice(g0, g0 + rowsPerCol);
    const groupLanes = Math.max(
      ...groupCols.map((_, i) => layerLanes[g0 + i] || 1),
    );
    groupCols.forEach((col, gi) => {
      const place = (n: WorkflowNode, ri: number) =>
        pos.set(String(n.name || ""), {
          x: groupX + ri * (NODE_W + LANE_GAP),
          y: gi * (NODE_H + ROW_GAP),
        });
      const plain = col.filter((n) => !isBranch(n));
      const branch = col.filter(isBranch);
      plain.forEach((n, ri) => place(n, ri));
      // условные узлы — не в колонке главной линии (правее), чтобы не мешать
      branch.forEach((n, k) => place(n, Math.max(1, plain.length) + k));
    });
    groupX += groupLanes * (NODE_W + LANE_GAP);
  }
  return pos;
}

// ===== React Flow: узел и ребро =====

type WfNodeData = {
  name: string;
  type: string;
  profile?: string;
  runner?: string;
  script?: string;
  needs?: string[];
  timeout_s?: number;
  max_retries?: number;
  max_rework?: number;
  qualityCount: number;
  bad: boolean;
  selected: boolean;
  onSelect: (name: string) => void;
};
type WfFlowNode = Node<WfNodeData, "wf">;

type WfEdgeData = {
  label?: string;
  conditional: boolean;
  /** Ребро возврата на доработку (rework): пунктир, удаление чистит rework. */
  rework?: boolean;
  /** Ребро deps@failed (запуск при провале источника): красный пунктир. */
  failed?: boolean;
  /** Доля кривой (0..1 от источника), где рисуется подпись: рёбра одного
   *  узла раскладываются вдоль своих кривых и не накладываются (T415 21:06). */
  labelT?: number;
  /** Ребро входа/выхода процесса (Старт/Финиш): без крестика удаления. */
  se?: boolean;
  source: string;
  target: string;
  onRemove: (source: string, target: string) => void;
};

const REWORK_IF_LABEL: Record<string, string> = {
  succeeded: "успех",
  failed: "ошибка",
  result_contains: "результат содержит",
};
/** Подпись обратного ребра возврата на доработку. */
const reworkIfLabel = (rif?: { op?: string; value?: string }): string =>
  rif
    ? "\u21a9 " + (REWORK_IF_LABEL[rif.op || ""] || rif.op || "") +
      (rif.value ? " \u00ab" + rif.value + "\u00bb" : "")
    : "\u21a9 возврат на доработку";
type WfFlowEdge = Edge<WfEdgeData, "wf">;

/** Карточка узла на канвасе: цветная полоса типа, иконка, имя, роль,
 *  бейджи лимитов; порты входа (слева) и выхода (справа) для соединений. */
function WfNodeCard({ data }: NodeProps<WfFlowNode>) {
  const d = data;
  // Пилюли «Старт»/«Финиш» (уточнение 21:18): не этапы — панель свойств не
  // открывается; единственный порт (Старт — только выход, Финиш — только
  // вход), чтобы связи на графе читались как направление процесса.
  if (isSeType(d.type)) {
    const start = d.type === SE_START;
    return (
      <div
        data-testid={"wfe-se-" + (start ? "start" : "finish")}
        onPointerDown={(e) => e.stopPropagation()}
        className={
          "flex w-44 items-center justify-center gap-1.5 rounded-full border px-3 py-1.5 shadow-sm " +
          (start
            ? "border-emerald-400/60 bg-emerald-400/10 text-emerald-300"
            : "border-sky-400/60 bg-sky-400/10 text-sky-300")
        }
      >
        {start ? (
          <Handle
            type="source"
            position={Position.Bottom}
            id="out"
            className="!h-2.5 !w-2.5 !border-2 !bg-panel-2"
          />
        ) : (
          <Handle
            type="target"
            position={Position.Top}
            id="in"
            className="!h-2.5 !w-2.5 !border-2 !bg-panel-2"
          />
        )}
        <span className="text-xs leading-none">{start ? "\u25B6" : "\u23F9"}</span>
        <span className="text-xs font-semibold">{start ? "Старт" : "Финиш"}</span>
        <span className="text-[0.6875rem] text-muted leading-none">
          {start ? "вход процесса" : "завершение"}
        </span>
      </div>
    );
  }
  const bar = TYPE_BAR[d.type] || TYPE_BAR.agent;
  const border = TYPE_BORDER[d.type] || TYPE_BORDER.agent;
  const icon = TYPE_ICON[d.type] || "\u{1F916}";
  const badges: string[] = [];
  if (d.script) badges.push("\u2699 " + d.script);
  if (d.timeout_s) badges.push("\u23F1 " + d.timeout_s + "\u0441");
  if (d.max_retries) badges.push("\u21BB " + d.max_retries);
  if (d.max_rework) badges.push("\u27F3 " + d.max_rework);
  if (d.qualityCount) badges.push("\u2714 " + d.qualityCount);
  if (d.needs?.length) badges.push("\u2693 " + d.needs.join(","));
  if (d.runner && d.runner !== "any")
    badges.push("\u{1F464} " + (RUNNER_LABEL[d.runner] || d.runner));
  return (
    <div
      data-testid={"wfe-node-" + d.name}
      onPointerDown={(e) => {
        e.stopPropagation();
        d.onSelect(d.name);
      }}
      className={
        "relative w-52 rounded-xl border bg-panel-2 px-3 py-2 shadow-sm transition-shadow " +
        "hover:shadow-md cursor-grab active:cursor-grabbing " +
        (d.bad
          ? "border-bad ring-1 ring-bad/60"
          : d.selected
            ? "border-accent ring-2 ring-accent/60"
            : border)
      }
    >
      <Handle
        type="target"
        position={Position.Top}
        id="in"
        className="!h-2.5 !w-2.5 !border-2 !bg-panel-2"
      />
      <Handle
        type="source"
        position={Position.Bottom}
        id="out"
        className="!h-2.5 !w-2.5 !border-2 !bg-panel-2"
      />
      <div className={"absolute left-0 top-0 bottom-0 w-1.5 rounded-l-xl " + bar +
        (d.bad ? " !bg-bad" : "")} />
      <div className="flex items-center gap-1.5 pl-2">
        <span className="text-sm leading-none">{icon}</span>
        <span className="text-xs font-semibold truncate">
          {d.name.length > 19 ? d.name.slice(0, 18) + "\u2026" : d.name}
        </span>
        {d.bad && <span className="text-bad text-xs ml-auto">{"\u26A0"}</span>}
      </div>
      <div className="pl-2 text-[0.6875rem] text-muted truncate">
        {(TYPE_LABEL[d.type] || "агент") + (d.profile ? " \u00b7 " + d.profile : "")}
      </div>
      {badges.length > 0 && (
        <div className="pl-2 pt-0.5 text-[9px] text-muted truncate">
          {badges.join(" \u00b7 ")}
        </div>
      )}
    </div>
  );
}

const nodeTypes = { wf: WfNodeCard };

/** Контрольные точки кубической безье — та же геометрия, что у getBezierPath
 *  (кривизна 0.25), но возвращаем и точку на кривой в доле t от источника:
 *  подпись ребра ставится НЕ в середине кривой (там подписи рёбер одного узла
 *  накладывались — T415 21:06), а разносятся по t вдоль своих кривых. */
function bezierGeom(
  sourceX: number,
  sourceY: number,
  sourcePosition: Position,
  targetX: number,
  targetY: number,
  targetPosition: Position,
  t: number,
): { path: string; x: number; y: number } {
  const ctrl = (
    pos: Position,
    x1: number,
    y1: number,
    x2: number,
    y2: number,
  ): [number, number] => {
    if (pos === Position.Left) return [x1 - Math.abs(x2 - x1) * 0.25, y1];
    if (pos === Position.Right) return [x1 + Math.abs(x2 - x1) * 0.25, y1];
    if (pos === Position.Top) return [x1, y1 - Math.abs(y2 - y1) * 0.25];
    return [x1, y1 + Math.abs(y2 - y1) * 0.25];
  };
  const [c1x, c1y] = ctrl(sourcePosition, sourceX, sourceY, targetX, targetY);
  const [c2x, c2y] = ctrl(targetPosition, targetX, targetY, sourceX, sourceY);
  const path =
    "M " + sourceX + "," + sourceY +
    " C " + c1x + "," + c1y + " " + c2x + "," + c2y +
    " " + targetX + "," + targetY;
  const u = 1 - t;
  const b0 = u * u * u, b1 = 3 * u * u * t, b2 = 3 * u * t * t, b3 = t * t * t;
  return {
    path,
    x: b0 * sourceX + b1 * c1x + b2 * c2x + b3 * targetX,
    y: b0 * sourceY + b1 * c1y + b2 * c2y + b3 * targetY,
  };
}

/** Ребро графа: плавная кривая, подпись условия run_if и крестик удаления
 *  связи (по уточнению владельца 04.11 — связи управляются прямо на канвасе).
 *  Подпись — на доле labelT вдоль кривой от источника (T415 21:06). */
function WfEdgeView({
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  markerEnd,
  data,
}: EdgeProps<WfFlowEdge>) {
  const { path, x: labelX, y: labelY } = bezierGeom(
    sourceX,
    sourceY,
    sourcePosition,
    targetX,
    targetY,
    targetPosition,
    Math.min(0.75, Math.max(0.22, data?.labelT ?? 0.4)),
  );
  const d = data;
  return (
    <>
      <BaseEdge
        path={path}
        markerEnd={markerEnd}
        style={
          d?.se
            ? { strokeDasharray: "2 4", strokeWidth: 1.5, stroke: "#64748b" }
            : d?.rework
              ? { strokeDasharray: "3 4", strokeWidth: 2, stroke: "#f59e0b" }
              : d?.failed
                ? { strokeDasharray: "7 5", strokeWidth: 2, stroke: "#ef4444" }
                : d?.conditional
                  ? { strokeDasharray: "7 5", strokeWidth: 2 }
                  : { strokeWidth: 2 }
        }
      />
      <EdgeLabelRenderer>
        <div
          data-testid={d?.se ? "wfe-edge-se-" + d.source + "-" + d.target : undefined}
          className="nodrag nopan pointer-events-auto absolute flex items-center gap-1"
          style={{
            transform: "translate(-50%, -50%) translate(" + labelX + "px," + labelY + "px)",
          }}
        >
          {d?.label && !d?.se && (
            <span
              className={
                "max-w-44 truncate rounded-full border bg-panel-2/90 px-2 py-0.5 text-[9px] " +
                (d.failed
                  ? "border-red-400/50 text-red-300"
                  : "border-amber-400/50 text-amber-300")
              }
            >
              {d.label}
            </span>
          )}
          {!d?.se && (
            <button
              data-testid={"wfe-edge-del-" + d?.source + "-" + d?.target}
              onClick={(e) => {
                e.stopPropagation();
                if (d) d.onRemove(d.source, d.target);
              }}
              className="rounded-full border border-edge bg-panel-2/90 px-1 text-[9px] leading-4 text-muted hover:text-bad hover:border-bad/60 transition-colors"
              title="Удалить связь"
            >
              {"\u00d7"}
            </button>
          )}
        </div>
      </EdgeLabelRenderer>
    </>
  );
}

const edgeTypes = { wf: WfEdgeView };

// ===== Канвас =====

/** Канвас DAG на React Flow: панорама перетаскиванием фона, зум колесом,
 *  узлы перетаскиваются, связи создаются перетаскиванием от правого порта
 *  узла-источника к левому порту узла-приёмника, удаляются крестиком на
 *  связи. Мини-карта и кнопки зума — встроенные (Controls/MiniMap). */
function FlowCanvas({
  rfNodes,
  rfEdges,
  onConnect,
  onNodesMove,
  onEdgeRemove,
}: {
  rfNodes: WfFlowNode[];
  rfEdges: WfFlowEdge[];
  onConnect: (c: Connection) => void;
  onNodesMove: (changes: NodeChange<WfFlowNode>[]) => void;
  onEdgeRemove: (source: string, target: string) => void;
}) {
  return (
    <div
      className="relative min-h-[300px] flex-1 rounded-xl border border-edge bg-surface overflow-hidden"
      data-testid="wfe-canvas"
    >
      <ReactFlow
        nodes={rfNodes}
        edges={rfEdges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodesChange={onNodesMove}
        onConnect={onConnect}
        colorMode="dark"
        fitView
        fitViewOptions={{ padding: 0.15, maxZoom: 1 }}
        minZoom={0.15}
        maxZoom={1.6}
        deleteKeyCode={null}
        proOptions={{ hideAttribution: true }}
        className="bg-surface"
      >
        <Background variant={BackgroundVariant.Dots} gap={22} size={1.4} />
        <Controls showInteractive={false} position="bottom-right" />
        <MiniMap
          pannable
          zoomable
          position="top-right"
          nodeColor={(n) => TYPE_MINIMAP[(n as WfFlowNode).data?.type] || "#64748b"}
          nodeStrokeWidth={2}
          maskColor="rgba(2, 6, 23, 0.55)"
          className="!rounded-lg !border !border-edge"
        />
      </ReactFlow>
      {rfNodes.length === 0 && (
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
          <div className="text-2xl mb-2">{"\u{1F578}"}</div>
          <div className="text-sm text-text font-medium">Граф пуст</div>
          <div className="text-xs text-muted mt-1">
            Добавьте первый этап кнопкой «+ этап» или опишите процесс в «ИИ-помощь»
          </div>
        </div>
      )}
    </div>
  );
}

function byName(nodes: WorkflowNode[], name: string): WorkflowNode {
  return nodes.find((n) => String(n.name || "") === name) || { name: "" };
}

const input =
  "w-full rounded-lg border border-edge bg-panel px-2.5 py-1.5 text-xs text-text outline-none transition-colors focus:border-accent";

function Field({
  label,
  labelClass,
  hint,
  children,
}: {
  label: string;
  /** Доп. класс подписи (напр. whitespace-nowrap в узких сетках, T487). */
  labelClass?: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <label className="block space-y-1">
      <span
        className={"text-[0.75rem] font-medium text-muted " + (labelClass || "")}
        title={label}
      >
        {label}
      </span>
      {children}
      {hint && <span className="block text-[0.6875rem] text-muted/80">{hint}</span>}
    </label>
  );
}

/** Визуальный редактор workflow скила (\u00a724, T384; React Flow 12, T415).
 *  Источник правды — объект wf у родителя; каждое изменение уходит наверх
 *  через onChange (родитель синхронизирует JSON-текст и кнопку «Сохранить»). */
function WorkflowEditorInner({
  wf,
  onChange,
  initialSel,
}: {
  wf: WorkflowDef;
  onChange: (wf: WorkflowDef) => void;
  /** Deep-link (?node=<имя>): узел, выбранный сразу при открытии (T415). */
  initialSel?: string | null;
}) {
  const nodes = wf.nodes || [];
  const rf = useReactFlow();
  const [sel, setSel] = useState<string | null>(initialSel ?? null);
  // Ручные позиции узлов (после перетаскивания); без них — слоёная раскладка.
  const [positions, setPositions] = useState<Map<string, { x: number; y: number }>>(
    new Map(),
  );
  const [issuesOpen, setIssuesOpen] = useState(false);
  // Deep-link (T415): ?ai=1 — панель ИИ-помощи открыта сразу (для доки)
  const [aiOpen, setAiOpen] = useState(
    () => new URLSearchParams(window.location.search).get("ai") === "1",
  );
  const [aiText, setAiText] = useState("");
  const [aiBusy, setAiBusy] = useState(false);
  const [aiMsg, setAiMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const issues = useMemo(() => graphIssues(wf), [wf]);
  const auto = useMemo(
    () => layout(nodes.length ? { nodes } : { nodes: [] }),
    [nodes],
  );
  const selected = nodes.find((n) => String(n.name || "") === sel) || null;

  // Автоподгонка масштаба (уточнение 04.11): после ленивой загрузки workflow,
  // «Базового шаблона» или генерации ИИ число узлов меняется при пустых
  // ручных позициях — вписываем граф в канвас, иначе он остаётся в зуме 1:1
  // и уезжает за край.
  const prevCount = useRef(-1);
  useEffect(() => {
    if (!nodes.length || nodes.length === prevCount.current) return;
    prevCount.current = nodes.length;
    if (positions.size) return;
    const t = window.setTimeout(
      () => rf.fitView({ padding: 0.12, maxZoom: 1, duration: 250 }),
      80,
    );
    return () => window.clearTimeout(t);
  }, [nodes.length, positions, rf]);

  const patch = (name: string, p: Partial<WorkflowNode>) => {
    onChange({
      ...wf,
      nodes: nodes.map((n) => (String(n.name) === name ? { ...n, ...p } : n)),
    });
  };

  // Перетащенная позиция узла остаётся за ним (React Flow position changes).
  const onNodesMove = useCallback(
    (changes: NodeChange<WfFlowNode>[]) => {
      const moves: { id: string; position: { x: number; y: number } }[] = [];
      changes.forEach((ch) => {
        if (ch.type === "position" && ch.position)
          moves.push({ id: ch.id, position: ch.position });
      });
      if (!moves.length) return;
      setPositions((prev) => {
        const next = new Map(prev);
        moves.forEach((ch) => next.set(ch.id, ch.position));
        return next;
      });
    },
    [],
  );

  // Связь «из порта в порт»: добавить dep узлу-приёмнику (n8n-style).
  const onConnect = useCallback(
    (c: Connection) => {
      const src = c.source;
      const tgt = c.target;
      if (!src || !tgt || src === tgt) return;
      // Старт/Финиш — псевдо-узлы входа/выхода: связями графа не становятся
      if (isSeType(src) || isSeType(tgt)) return;
      onChange({
        ...wf,
        nodes: nodes.map((n) => {
          const nm = String(n.name);
          if (nm !== tgt) return n;
          const deps = n.deps || [];
          if (deps.some((d) => depBase(d) === src)) return n;
          return { ...n, deps: [...deps, src] };
        }),
      });
    },
    [onChange, nodes, wf],
  );

  // Удалить возврат на доработку: убрать цель из rework проверяющего узла.
  const onReworkRemove = useCallback(
    (source: string, target: string) => {
      onChange({
        ...wf,
        nodes: nodes.map((n) =>
          String(n.name) === source
            ? {
                ...n,
                rework: (n.rework || []).filter((r) => r !== target),
              }
            : n,
        ),
      });
    },
    [onChange, nodes, wf],
  );

  // Удалить связь: убрать dep у узла-приёмника (крестик на ребре).
  const onEdgeRemove = useCallback(
    (source: string, target: string) => {
      onChange({
        ...wf,
        nodes: nodes.map((n) =>
          String(n.name) === target
            ? { ...n, deps: (n.deps || []).filter((d) => depBase(d) !== source) }
            : n,
        ),
      });
    },
    [onChange, nodes, wf],
  );

  // Вход и выход процесса (T415, уточнение 21:18): вход — этапы без
  // зависимостей, выход — этапы без исходящих переходов (никто от них не
  // зависит и нет условных веток по ним; rework-возврат назад выходом не
  // считается — после предела доработок флоу идёт дальше по deps).
  const { entryNames, terminalNames, sePos } = useMemo(() => {
    const nameList = nodes.map((n) => String(n.name || "")).filter(Boolean);
    const nameSet = new Set(nameList);
    const entryNames = nodes
      .filter((n) => !(n.deps || []).map(depBase).some((d) => nameSet.has(d)))
      .map((n) => String(n.name || ""));
    const downstream = new Set<string>();
    nodes.forEach((n) => {
      (n.deps || []).forEach((d) => downstream.add(depBase(d)));
      if (n.run_if?.stage) downstream.add(String(n.run_if.stage));
    });
    const terminalNames = nodes
      .filter((n) => nameSet.has(String(n.name || "")) && !downstream.has(String(n.name || "")))
      .map((n) => String(n.name || ""));
    const posOf = (nm: string) =>
      positions.get(nm) || auto.get(nm) || { x: 0, y: 0 };
    const avgY = (arr: string[]) =>
      arr.length
        ? arr.reduce((sm, nm) => sm + posOf(nm).y, 0) / arr.length
        : 0;
    const avgX = (arr: string[]) =>
      arr.length
        ? arr.reduce((sm, nm) => sm + posOf(nm).x, 0) / arr.length
        : 0;
    let minY = 0;
    let maxY = 0;
    nameList.forEach((nm) => {
      const pt = posOf(nm);
      minY = Math.min(minY, pt.y);
      maxY = Math.max(maxY, pt.y);
    });
    // квадратная раскладка (22:05): Старт — над графом, Финиш — под ним
    const sePos: Record<string, { x: number; y: number }> = nameList.length
      ? {
          [SE_START]: { x: avgX(entryNames) + 16, y: minY - NODE_H - GAP },
          [SE_FINISH]: { x: avgX(terminalNames) + 16, y: maxY + NODE_H + GAP },
        }
      : {};
    return { entryNames, terminalNames, sePos };
  }, [nodes, positions, auto]);

  const rfNodes = useMemo<WfFlowNode[]>(
    () =>
      nodes.map((n) => {
        const nm = String(n.name || "");
        const needs = Array.isArray(n.needs) ? (n.needs as string[]) : undefined;
        return {
          id: nm,
          type: "wf" as const,
          position: positions.get(nm) || auto.get(nm) || { x: 0, y: 0 },
          data: {
            name: nm,
            type: String(n.type || "agent"),
            profile: n.profile,
            runner: n.runner,
            script: n.script,
            needs,
            timeout_s: n.timeout_s,
            max_retries: n.max_retries,
            max_rework: n.max_rework,
            qualityCount: n.quality?.length || 0,
            bad: issues.has(nm),
            selected: sel === nm,
            onSelect: setSel,
          },
        };
      }),
    [nodes, positions, auto, issues, sel],
  );
  // Пилюли «Старт»/«Финиш» — только у непустого графа; клик по ним ничего
  // не выбирает (onSelect — no-op), позиция запоминается при перетаскивании.
  const seNodes = useMemo<WfFlowNode[]>(
    () =>
      nodes.length
        ? ([
            {
              id: SE_START,
              type: "wf" as const,
              position: positions.get(SE_START) || sePos[SE_START],
              data: {
                name: "Старт",
                type: SE_START,
                qualityCount: 0,
                bad: false,
                selected: false,
                onSelect: () => {},
              },
            },
            {
              id: SE_FINISH,
              type: "wf" as const,
              position: positions.get(SE_FINISH) || sePos[SE_FINISH],
              data: {
                name: "Финиш",
                type: SE_FINISH,
                qualityCount: 0,
                bad: false,
                selected: false,
                onSelect: () => {},
              },
            },
          ] as WfFlowNode[])
        : [],
    [nodes.length, positions, sePos],
  );
  const allRfNodes = useMemo(() => [...rfNodes, ...seNodes], [rfNodes, seNodes]);

  const rfEdges = useMemo<WfFlowEdge[]>(() => {
    const out: WfFlowEdge[] = [];
    nodes.forEach((n) => {
      const nm = String(n.name || "");
      const cond = n.run_if && n.run_if.stage
        ? String(byName(nodes, n.run_if.stage).name)
        : "";
      (n.deps || []).forEach((d) => {
        const db = depBase(d);
        if (!byName(nodes, db).name) return; // битую ссылку ребром не рисуем
        out.push({
          id: d + "->" + nm,
          source: db,
          target: nm,
          sourceHandle: "out",
          targetHandle: "in",
          type: "wf" as const,
          data: {
            label: cond === db
              ? runIfLabel(n.run_if)
              : d.endsWith("@failed")
                ? "при провале"
                : undefined,
            conditional: cond === db,
            failed: d.endsWith("@failed"),
            source: db,
            target: nm,
            onRemove: onEdgeRemove,
          },
        });
      });
      // возвраты на доработку (rework): обратные пунктирные рёбра
      (Array.isArray(n.rework) ? n.rework : []).forEach((r) => {
        if (!byName(nodes, String(r)).name) return; // битую цель не рисуем
        const tgt = String(r);
        out.push({
          id: "rw:" + nm + "->" + tgt,
          source: nm,
          target: tgt,
          sourceHandle: "out",
          targetHandle: "in",
          type: "wf" as const,
          data: {
            // у согласования «успех» — это нажатие «Решено» владельцем
            // (разбор верификатора T415): подпись не должна путать
            label: n.type === "approval"
              ? "↩ после «Решено»"
              : reworkIfLabel(n.rework_if),
            conditional: true,
            rework: true,
            source: nm,
            target: tgt,
            onRemove: onReworkRemove,
          },
        });
      });
    });
    // Рёбра входа/выхода процесса (T415, уточнение 21:18): Старт → этапы
    // без deps; этапы без исходящих переходов → Финиш. Без крестика удаления
    // (data.se) — связь входа/выхода нельзя «удалить», она вычисляется.
    entryNames.forEach((nm) => {
      out.push({
        id: "se:" + SE_START + "->" + nm,
        source: SE_START,
        target: nm,
        sourceHandle: "out",
        targetHandle: "in",
        type: "wf" as const,
        data: {
          conditional: false,
          se: true,
          source: SE_START,
          target: nm,
          onRemove: () => {},
        },
      });
    });
    terminalNames.forEach((nm) => {
      out.push({
        id: "se:" + nm + "->" + SE_FINISH,
        source: nm,
        target: SE_FINISH,
        sourceHandle: "out",
        targetHandle: "in",
        type: "wf" as const,
        data: {
          conditional: false,
          se: true,
          source: nm,
          target: SE_FINISH,
          onRemove: () => {},
        },
      });
    });
    // Подписи/крестики рёбер одного источника раскладываем вдоль их кривых
    // (t = 0.3 + 0.22*k), чтобы не накладывались в узком зазоре колонок
    // (уточнение 21:06: «два комментария перехода на одной точке»).
    const perSource = new Map<string, number>();
    out.forEach((e) => {
      const ed = e.data;
      if (!ed) return;
      const k = perSource.get(ed.source) ?? 0;
      ed.labelT = 0.3 + 0.22 * k;
      perSource.set(ed.source, k + 1);
    });
    return out;
  }, [nodes, entryNames, terminalNames, onEdgeRemove, onReworkRemove]);

  // Вставить базовый шаблон графа (с подтверждением, если граф уже не пуст).
  const applyTemplate = () => {
    if (
      nodes.length &&
      !window.confirm("Заменить текущий граф базовым шаблоном (5 этапов)?")
    )
      return;
    onChange({ ...wf, nodes: JSON.parse(JSON.stringify(BASE_TEMPLATE)) });
    setPositions(new Map());
    setSel(null);
  };

  // ИИ-помощь: черновик графа по текстовому описанию процесса.
  const generateWithAi = async () => {
    const brief = aiText.trim();
    if (!brief || aiBusy) return;
    setAiBusy(true);
    setAiMsg(null);
    try {
      const res = await bridgeLlm({
        system: AI_SYSTEM,
        messages: [{ role: "user", content: brief }],
      });
      const raw = String(res.text || "");
      const start = raw.indexOf("{");
      const end = raw.lastIndexOf("}");
      if (start < 0 || end <= start) throw new Error("модель не вернула JSON");
      const parsed = JSON.parse(raw.slice(start, end + 1)) as {
        nodes?: WorkflowNode[];
      };
      const gen = normalizeAiNodes(
        (parsed.nodes || []).filter((n) => String(n.name || "").trim()),
      );
      if (!gen.length) throw new Error("в ответе модели нет узлов");
      onChange({ ...wf, nodes: gen });
      setPositions(new Map());
      setSel(null);
      setAiMsg({
        ok: true,
        text:
          "Готово: построен черновик из " +
          gen.length +
          " этапов — проверьте узлы (сервер валидирует при сохранении).",
      });
    } catch (e) {
      setAiMsg({
        ok: false,
        text:
          "Не получилось: " +
          (e instanceof Error ? e.message : String(e)) +
          ". Проверьте LLM-провайдера на странице «Подключения».",
      });
    } finally {
      setAiBusy(false);
    }
  };

  const addNode = () => {
    let i = nodes.length + 1;
    while (nodes.some((n) => String(n.name) === "этап-" + i)) i += 1;
    const name = "этап-" + i;
    // новый узел ставим ниже всего графа, чтобы был виден сразу
    const maxX = Math.max(0, ...[...auto.values()].map((p) => p.x));
    const maxY = Math.max(0, ...[...auto.values()].map((p) => p.y));
    setPositions((m) =>
      new Map(m).set(name, { x: maxX, y: maxY + NODE_H + GAP }),
    );
    onChange({ ...wf, nodes: [...nodes, { name, ...NODE_DEFAULTS }] });
    setSel(name);
  };

  const removeNode = (name: string) => {
    onChange({
      ...wf,
      nodes: nodes
        .filter((n) => String(n.name) !== name)
        .map((n) => ({
          ...n,
          deps: (n.deps || []).filter((d) => depBase(d) !== name),
          rework: (n.rework || []).filter((r) => r !== name),
          // переименование/удаление этапа не должно оставлять битых условий
          run_if: n.run_if?.stage === name ? undefined : n.run_if,
        })),
    });
    setPositions((m) => {
      const next = new Map(m);
      next.delete(name);
      return next;
    });
    if (sel === name) setSel(null);
  };

  const renameNode = (oldName: string, next: string) => {
    const name = next.trim();
    if (!name || name === oldName) return;
    if (nodes.some((n) => String(n.name) === name)) return; // имя занято
    onChange({
      ...wf,
      nodes: nodes.map((n) => ({
        ...n,
        name: String(n.name) === oldName ? name : String(n.name),
        deps: (n.deps || []).map((d) =>
          depBase(d) === oldName ? name + d.slice(oldName.length) : d,
        ),
        // фикс T415 (уточнение 5): переименование переписывает и run_if.stage,
        // иначе условные этапы становятся «проблемными»
        run_if:
          n.run_if?.stage === oldName
            ? { ...n.run_if, stage: name }
            : n.run_if,
        // и цели возврата на доработку (rework, T415 уточнение 20:12)
        rework: (n.rework || []).map((r) => (r === oldName ? name : r)),
      })),
    });
    // позиция узла тоже переезжает на новое имя
    setPositions((m) => {
      if (!m.has(oldName)) return m;
      const next2 = new Map(m);
      next2.set(name, m.get(oldName) as { x: number; y: number });
      next2.delete(oldName);
      return next2;
    });
    if (sel === oldName) setSel(name);
  };

  // «Вписать»: зум, при котором граф целиком виден (React Flow fitView).
  const fitView = useCallback(() => {
    rf.fitView({ padding: 0.15, duration: 300 });
  }, [rf]);

  // «Авто-раскладка»: сбросить ручные позиции, вернуть слоёную раскладку.
  const autoLayout = () => {
    setPositions(new Map());
    window.setTimeout(() => rf.fitView({ padding: 0.15, duration: 300 }), 60);
  };

  const num = (v: string): number | undefined => {
    const t = v.trim();
    if (!t) return undefined;
    const n = Number(t);
    return Number.isFinite(n) ? n : undefined;
  };

  const issueList = selected ? issues.get(String(selected.name)) : undefined;

  // ===== Переходы (T415, уточнение 21:32): единая модель =====
  // Прежняя панель разрывала одно правило перехода на три секции (deps у
  // цели, run_if у цели, rework у проверяющего) плюс read-only список —
  // полной картины не было, один переход настраивался в разных местах.
  // Теперь переход = ряд в таблице источника («Переходы из этапа»);
  // каждый ряд однозначно соответствует линии на графе. Таблица цели
  // («Переходы в этап») удалена как дубль (уточнение 21:57): каждый
  // переход правится один раз — в панели этапа-источника.

  // Добавить/обновить dep-переход from→to (обычный или @failed).
  const setDepEdge = useCallback(
    (from: string, to: string, failed: boolean) => {
      onChange({
        ...wf,
        nodes: nodes.map((n) =>
          String(n.name) === to
            ? {
                ...n,
                deps: [
                  ...(n.deps || []).filter((d) => depBase(d) !== from),
                  from + (failed ? "@failed" : ""),
                ],
              }
            : n,
        ),
      });
    },
    [onChange, nodes, wf],
  );

  /** Исходящие переходы выбранного этапа: deps у нижележащих узлов
   *  (обычный и @failed), run_if целей по этому этапу, rework-возвраты. */
  const outgo = useMemo(() => {
    if (!selected) return [];
    const nm = String(selected.name || "");
    const rows: {
      to: string;
      kind: OutKind;
      when: string;
      runif?: WorkflowRunIf;
    }[] = [];
    nodes.forEach((n) => {
      const tn = String(n.name || "");
      if (!tn || tn === nm) return;
      (n.deps || []).forEach((d) => {
        if (depBase(d) !== nm) return;
        rows.push({
          to: tn,
          kind: d.endsWith("@failed") ? "dep-failed" : "dep",
          when: d.endsWith("@failed")
            ? "если этот этап завершился ошибкой"
            : "после завершения этого этапа",
        });
      });
      if (n.run_if && String(n.run_if.stage || "") === nm) {
        rows.push({
          to: tn,
          kind: "runif",
          when: runIfLabel(n.run_if) || "по условию",
          runif: n.run_if,
        });
      }
    });
    const rIf = selected.rework_if;
    (selected.rework || []).forEach((r) => {
      rows.push({
        to: String(r),
        kind: "rework",
        when: selected.type === "approval"
          ? "после «✓ Решено» владельца — вернуть на доработку"
          : rIf
            ? "при " + (REWORK_IF_LABEL[rIf.op || ""] || rIf.op || "") +
              (rIf.value ? " «" + rIf.value + "»" : "") +
              " — вернуть на доработку"
            : "вернуть на доработку",
      });
    });
    return rows;
  }, [nodes, selected]);

  const [outAddOpen, setOutAddOpen] = useState(false);
  const [outAdd, setOutAdd] = useState<{
    to: string;
    kind: OutKind;
    op: WorkflowRunIf["op"];
    value: string;
  }>({ to: "", kind: "dep", op: "result_contains", value: "" });
  useEffect(() => {
    setOutAddOpen(false);
  }, [sel]);

  const others = nodes.filter(
    (n) =>
      String(n.name || "").trim() &&
      String(n.name) !== String(selected?.name || ""),
  );

  const clsOut = input + " flex-1";
  const outCondKind = outAdd.kind === "runif" || outAdd.kind === "rework";
  const outRc = outAdd.op === "result_contains";

  const commitOutAdd = () => {
    if (!selected) return;
    const nm = String(selected.name || "");
    const to = outAdd.to;
    if (!to) return;
    const cond = {
      op: outAdd.op,
      ...(outAdd.op === "result_contains"
        ? { value: outAdd.value.trim() || undefined }
        : {}),
    } as WorkflowRunIf;
    if (outAdd.kind === "runif") {
      patch(to, { run_if: { ...cond, stage: nm } });
    } else if (outAdd.kind === "rework") {
      patch(nm, {
        rework: [...(selected.rework || []).filter((r) => r !== to), to],
        rework_if: (selected.rework_if || cond) as WorkflowRunIf,
      });
    } else {
      setDepEdge(nm, to, outAdd.kind === "dep-failed");
    }
    setOutAddOpen(false);
    setOutAdd({ to: "", kind: "dep", op: "result_contains", value: "" });
  };

  // ===== Редактирование перехода в ряду (T415, уточнение 21:46) =====
  // Переход не только добавляется, но и правится целиком в ряду: целевой
  // этап, вид (механизм) и условие. Каждая правка — одна атомарная правка
  // графа: старый механизм снимается и новый ставится одним проходом по
  // узлам, чтобы последовательные patch не затирали друг друга.

  type OutRow = {
    to: string;
    kind: OutKind;
    when: string;
    runif?: WorkflowRunIf;
  };

  // Перенести dep-переход на новую цель (вид @failed сохраняется).
  const moveDepTarget = (
    from: string,
    oldTo: string,
    newTo: string,
    failed: boolean,
  ) => {
    if (oldTo === newTo) {
      setDepEdge(from, newTo, failed);
      return;
    }
    onChange({
      ...wf,
      nodes: nodes.map((n) => {
        const tn = String(n.name);
        if (tn === oldTo)
          return {
            ...n,
            deps: (n.deps || []).filter((d) => depBase(d) !== from),
          };
        if (tn === newTo)
          return {
            ...n,
            deps: [
              ...(n.deps || []).filter((d) => depBase(d) !== from),
              from + (failed ? "@failed" : ""),
            ],
          };
        return n;
      }),
    });
  };

  // Сменить целевой этап исходящего перехода прямо в ряду.
  const changeOutTarget = (row: OutRow, newTo: string) => {
    if (!selected || !newTo || newTo === row.to) return;
    const nm = String(selected.name || "");
    if (row.kind === "rework") {
      patch(nm, {
        rework: (selected.rework || []).map((r) =>
          r === row.to ? newTo : r,
        ),
      });
      return;
    }
    if (row.kind === "runif") {
      // условие переезжает целиком: у старой цели снимается, новой ставится
      onChange({
        ...wf,
        nodes: nodes.map((n) => {
          const tn = String(n.name);
          if (tn === row.to && n.run_if && String(n.run_if.stage || "") === nm)
            return { ...n, run_if: undefined };
          if (tn === newTo)
            return {
              ...n,
              run_if: {
                ...(row.runif || { op: "result_contains" }),
                stage: nm,
              } as WorkflowRunIf,
            };
          return n;
        }),
      });
      return;
    }
    moveDepTarget(nm, row.to, newTo, row.kind === "dep-failed");
  };

  // Сменить вид (механизм) исходящего перехода прямо в ряду.
  const changeOutKind = (row: OutRow, newKind: OutKind) => {
    if (!selected || newKind === row.kind) return;
    const nm = String(selected.name || "");
    const to = row.to;
    const cond = (row.runif ||
      (selected.rework_if as WorkflowRunIf | undefined) || {
        op: "result_contains",
      }) as WorkflowRunIf;
    onChange({
      ...wf,
      nodes: nodes.map((n) => {
        const tn = String(n.name);
        let out = n;
        if (row.kind === "rework" && tn === nm)
          out = {
            ...out,
            rework: (out.rework || []).filter((r) => r !== to),
          };
        if (
          row.kind === "runif" &&
          tn === to &&
          out.run_if &&
          String(out.run_if.stage || "") === nm
        )
          out = { ...out, run_if: undefined };
        if ((row.kind === "dep" || row.kind === "dep-failed") && tn === to)
          out = {
            ...out,
            deps: (out.deps || []).filter((d) => depBase(d) !== nm),
          };
        if ((newKind === "dep" || newKind === "dep-failed") && tn === to)
          out = {
            ...out,
            deps: [
              ...(out.deps || []).filter((d) => depBase(d) !== nm),
              nm + (newKind === "dep-failed" ? "@failed" : ""),
            ],
          };
        if (newKind === "runif" && tn === to)
          out = {
            ...out,
            run_if: { ...cond, stage: nm } as WorkflowRunIf,
          };
        if (newKind === "rework" && tn === nm)
          out = {
            ...out,
            rework: [...(out.rework || []).filter((r) => r !== to), to],
            rework_if: (out.rework_if || {
              op: "result_contains",
            }) as WorkflowRunIf,
          };
        return out;
      }),
    });
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="workflow-editor">
      {/* тулбар */}
      <div className="flex shrink-0 items-center gap-2 flex-wrap">
        <button
          onClick={addNode}
          data-testid="wfe-add-node"
          className="px-3 py-1 rounded-lg bg-accent text-white text-xs font-medium hover:bg-accent-2 transition-colors shadow-sm"
          title="Создать этап (узел графа)"
        >
          ＋ этап
        </button>
        <button
          onClick={applyTemplate}
          className="px-3 py-1 rounded-lg border border-edge bg-surface text-xs text-text hover:border-accent-2/50 transition-colors"
          title="Вставить базовый шаблон: план → согласование → выполнение → автопроверка → согласование"
        >
          🧩 Базовый шаблон
        </button>
        <button
          onClick={() => setAiOpen((v) => !v)}
          className="px-3 py-1 rounded-lg border border-accent/50 text-accent-2 text-xs hover:bg-accent/10 transition-colors"
          title="Опишите процесс своими словами — ИИ построит черновик графа"
          data-testid="wfe-ai-toggle"
        >
          🤖 ИИ-помощь
        </button>
        <button
          onClick={autoLayout}
          className="px-3 py-1 rounded-lg border border-edge bg-surface text-xs text-text hover:border-accent-2/50 transition-colors"
          title="Расставить этапы автоматически (слои по зависимостям, минимум пересечений)"
        >
          🗺 авто-раскладка
        </button>
        {issues.size > 0 && (
          <button
            onClick={() => setIssuesOpen((v) => !v)}
            data-testid="wfe-issues-toggle"
            className={
              "px-2 py-1 rounded-lg border text-[0.75rem] transition-colors " +
              (issuesOpen
                ? "border-warn bg-warn/10 text-warn"
                : "border-warn/50 text-warn hover:bg-warn/10")
            }
            title="Показать список проблем графа"
          >
            ⚠ проблемных узлов: {issues.size}
          </button>
        )}
      </div>

      {/* список проблем графа: клик по строке выбирает узел */}
      {issuesOpen && issues.size > 0 && (
        <div
          className="shrink-0 rounded-xl border border-warn/50 bg-warn/5 p-3 space-y-1.5 text-xs"
          data-testid="wfe-issues-list"
        >
          <div className="text-[0.6875rem] font-semibold uppercase tracking-wider text-warn">
            Проблемы графа
          </div>
          {[...issues.entries()].map(([nm, msgs]) => (
            <button
              key={nm}
              data-testid={"wfe-issue-row-" + nm}
              onClick={() => {
                setSel(nm);
                setIssuesOpen(false);
              }}
              className="block w-full text-left rounded-lg px-2 py-1 hover:bg-warn/10 transition-colors"
            >
              <span className="font-semibold">{nm || "(без имени)"}</span>
              <span className="text-muted"> — {msgs.join("; ")}</span>
            </button>
          ))}
        </div>
      )}

      {aiOpen && (
        <div
          className="shrink-0 rounded-xl border border-accent/40 bg-panel-2 p-3 space-y-2"
          data-testid="wfe-ai-panel"
        >
          <div className="text-xs font-medium text-text">
            🤖 ИИ-помощь: черновик графа по описанию
          </div>
          <textarea
            rows={3}
            className={input + " resize-y"}
            placeholder="Например: проанализировать задачу, составить план разработки, после моего одобрения написать код, прогнать тесты; если тесты упали — доработать; в конце — моё согласие на коммит"
            value={aiText}
            onChange={(e) => setAiText(e.target.value)}
          />
          <div className="flex items-center gap-2 flex-wrap">
            <button
              onClick={generateWithAi}
              disabled={aiBusy || !aiText.trim()}
              className="px-3 py-1 rounded-lg bg-accent text-white text-xs font-medium hover:bg-accent-2 transition-colors disabled:opacity-50"
              data-testid="wfe-ai-generate"
            >
              {aiBusy ? "Генерирую…" : "Сгенерировать граф"}
            </button>
            <span className="text-[0.6875rem] text-muted">
              Сгенерированный граф заменит текущий — поля можно поправить вручную
              перед сохранением.
            </span>
          </div>
          {aiMsg && (
            <div
              className={
                "text-[0.75rem] " + (aiMsg.ok ? "text-emerald-400" : "text-rose-400")
              }
            >
              {aiMsg.text}
            </div>
          )}
        </div>
      )}

      <div className="flex flex-1 gap-3 items-stretch flex-col lg:flex-row min-h-0">
        {/* канвас */}
        <div className="flex min-h-0 min-w-0 flex-1 w-full flex-col">
          <FlowCanvas
            rfNodes={allRfNodes}
            rfEdges={rfEdges}
            onConnect={onConnect}
            onNodesMove={onNodesMove}
            onEdgeRemove={onEdgeRemove}
          />
          {/* легенда типов */}
          <div className="mt-2 flex shrink-0 items-center gap-3 flex-wrap text-[0.75rem] text-muted">
            <span className="flex items-center gap-1">
              <span className={"h-2 w-2 rounded-full " + TYPE_BAR.agent} /> агент
            </span>
            <span className="flex items-center gap-1">
              <span className={"h-2 w-2 rounded-full " + TYPE_BAR.tool} /> инструмент (tool)
            </span>
            <span className="flex items-center gap-1">
              <span className={"h-2 w-2 rounded-full " + TYPE_BAR.gate} /> проверка (gate)
            </span>
            <span className="flex items-center gap-1">
              <span className={"h-2 w-2 rounded-full " + TYPE_BAR.approval} /> согласование
            </span>
            <span className="flex items-center gap-1">
              <span className="text-emerald-400">▶ Старт</span> ·
              <span className="text-sky-400">⏹ Финиш</span> — вход и выход
              процесса (не этапы)
            </span>
            <span>
              связи: сплошная — после завершения · красный пунктир — при
              провале · янтарный пунктир — по условию (run_if) · ↩ —
              доработка
            </span>
            <span className="ml-auto">
              тяните от правого порта к левому · ✕ на связи — убрать ·
              правила переходов — в панели свойств этапа-источника
            </span>
          </div>
        </div>

        {/* панель свойств */}
        {selected && (
          <div
            className="w-full lg:w-[22rem] shrink-0 rounded-xl border border-edge bg-panel-2 p-3.5 space-y-4 text-xs max-h-[45vh] lg:max-h-none overflow-auto"
            data-testid="wfe-props"
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span
                    className={
                      "h-2.5 w-2.5 rounded-full shrink-0 " +
                      (TYPE_BAR[selected.type || "agent"] || TYPE_BAR.agent)
                    }
                  />
                  <span className="font-semibold text-sm truncate">
                    {String(selected.name || "")}
                  </span>
                </div>
                <div className="text-[0.75rem] text-muted mt-0.5">
                  {TYPE_LABEL[selected.type || "agent"] || "агент"} · Свойства этапа
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <button
                  onClick={() => setSel(null)}
                  className="shrink-0 px-2 py-1 rounded-lg border border-edge text-muted hover:text-text hover:bg-surface transition-colors"
                  title="Закрыть панель свойств (этап останется на месте)"
                  data-testid="wfe-props-close"
                >
                  Закрыть
                </button>
                <button
                  onClick={() => removeNode(String(selected.name))}
                  className="shrink-0 px-2 py-1 rounded-lg border border-rose-500/40 text-bad hover:bg-rose-500/10 transition-colors"
                  title="Удалить этап (зависимости на него тоже уберутся)"
                >
                  ✖ удалить
                </button>
              </div>
            </div>

            <div className="space-y-1.5" data-testid="wfe-outgo">
              <div className="text-[0.6875rem] font-semibold uppercase tracking-wider text-muted/80">
                Переходы из этапа (куда идём дальше)
              </div>
              {outgo.length === 0 ? (
                <div className="text-muted">
                  — переходов нет: флоу после этого этапа завершается
                </div>
              ) : (
                <div className="space-y-1">
                  {outgo.map((o, oi) => {
                    const rowCls =
                      "rounded-lg border px-2 py-1.5 space-y-1.5 " +
                      (o.kind === "rework"
                        ? "border-amber-400/40"
                        : o.kind === "dep"
                          ? "border-edge"
                          : "border-amber-400/30");
                    const runif = o.runif;
                    const selfNm = String(selected.name);
                    return (
                      <div
                        key={oi}
                        className={rowCls}
                        data-testid={`wfe-out-row-${oi}`}
                      >
                        <div className="flex items-center gap-1.5">
                          <span className="shrink-0 text-muted">
                            {o.kind === "rework" ? "↩" : "→"}
                          </span>
                          <select
                            data-testid={`wfe-out-to-${oi}`}
                            className={input + " min-w-0 flex-1"}
                            value={o.to}
                            onChange={(e) => changeOutTarget(o, e.target.value)}
                            title="Куда идём дальше — цель можно поменять прямо здесь"
                          >
                            {others.map((n) => (
                              <option
                                key={String(n.name)}
                                value={String(n.name)}
                              >
                                {String(n.name)}
                              </option>
                            ))}
                          </select>
                          <span
                            className="shrink-0 rounded border border-edge bg-surface px-1 py-px font-mono text-[9px] text-muted"
                            title="Поле JSON, которое стоит за этим переходом"
                          >
                            {KIND_BADGE[o.kind]}
                          </span>
                          <button
                            data-testid={`wfe-out-open-${oi}`}
                            onClick={() => setSel(o.to)}
                            className="shrink-0 rounded px-1 text-[0.6875rem] text-muted transition-colors hover:text-accent-2"
                            title="Открыть целевой этап"
                          >
                            ↗
                          </button>
                          <button
                            data-testid={`wfe-out-del-${oi}`}
                            onClick={(e) => {
                              e.stopPropagation();
                              if (o.kind === "rework")
                                onReworkRemove(String(selected.name), o.to);
                              else if (o.kind === "runif")
                                patch(o.to, { run_if: undefined });
                              else onEdgeRemove(String(selected.name), o.to);
                            }}
                            className="shrink-0 rounded-full border border-edge px-1 text-[9px] leading-4 text-muted transition-colors hover:border-bad/60 hover:text-bad"
                            title="Удалить переход"
                          >
                            ✕
                          </button>
                        </div>
                        <select
                          data-testid={`wfe-out-kind-${oi}`}
                          className={input}
                          value={o.kind}
                          onChange={(e) =>
                            changeOutKind(o, e.target.value as OutKind)
                          }
                          title="Вид перехода: какой механизм создаёт эту связь"
                        >
                          {KIND_OPTIONS.map((k) => (
                            <option key={k.value} value={k.value}>
                              {k.label}
                            </option>
                          ))}
                        </select>
                        {o.kind === "runif" && runif && (
                          <div className="flex items-center gap-1">
                            <select
                              data-testid={`wfe-out-cond-op-${oi}`}
                              className={input + " flex-1"}
                              value={runif.op}
                              onChange={(e) =>
                                patch(o.to, {
                                  run_if: {
                                    ...runif,
                                    op: e.target.value as WorkflowRunIf["op"],
                                  } as WorkflowRunIf,
                                })
                              }
                            >
                              {RUN_IF_OPS.map((op) => (
                                <option key={op} value={op}>
                                  {RUN_IF_LABEL[op] || op}
                                </option>
                              ))}
                            </select>
                            {runif.op === "result_contains" && (
                              <input
                                data-testid={`wfe-out-cond-value-${oi}`}
                                className={input + " flex-1"}
                                placeholder="подстрока результата"
                                value={runif.value || ""}
                                onChange={(e) =>
                                  patch(o.to, {
                                    run_if: {
                                      ...runif,
                                      value: e.target.value,
                                    } as WorkflowRunIf,
                                  })
                                }
                              />
                            )}
                          </div>
                        )}
                        {o.kind === "rework" && (
                          <div className="flex items-center gap-1">
                            <select
                              data-testid={`wfe-out-rw-op-${oi}`}
                              className={input + " flex-1"}
                              value={
                                selected.rework_if?.op || "result_contains"
                              }
                              onChange={(e) =>
                                patch(selfNm, {
                                  rework_if: {
                                    ...(selected.rework_if || {
                                      op: "result_contains",
                                    }),
                                    op: e.target.value as WorkflowRunIf["op"],
                                  } as WorkflowRunIf,
                                })
                              }
                            >
                              {RUN_IF_OPS.map((op) => (
                                <option key={op} value={op}>
                                  {RUN_IF_LABEL[op] || op}
                                </option>
                              ))}
                            </select>
                            {(selected.rework_if?.op || "result_contains") ===
                              "result_contains" && (
                              <input
                                data-testid={`wfe-out-rw-value-${oi}`}
                                className={input + " flex-1"}
                                placeholder="подстрока результата"
                                value={selected.rework_if?.value || ""}
                                onChange={(e) =>
                                  patch(selfNm, {
                                    rework_if: {
                                      ...(selected.rework_if || {
                                        op: "result_contains",
                                      }),
                                      value: e.target.value,
                                    } as WorkflowRunIf,
                                  })
                                }
                              />
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
              {outAddOpen ? (
                <div
                  className="space-y-1.5 rounded-lg border border-accent/40 bg-surface p-2"
                  data-testid="wfe-out-add-form"
                >
                  <select
                    className={input}
                    data-testid="wfe-out-add-to"
                    value={outAdd.to}
                    onChange={(e) =>
                      setOutAdd({ ...outAdd, to: e.target.value })
                    }
                  >
                    <option value="">этап-приёмник…</option>
                    {others.map((n) => (
                      <option key={String(n.name)} value={String(n.name)}>
                        {String(n.name)}
                      </option>
                    ))}
                  </select>
                  <select
                    className={input}
                    data-testid="wfe-out-add-kind"
                    value={outAdd.kind}
                    onChange={(e) =>
                      setOutAdd({
                        ...outAdd,
                        kind: e.target.value as OutKind,
                      })
                    }
                  >
                    <option value="dep">после завершения этого этапа</option>
                    <option value="dep-failed">если этот этап завершился ошибкой</option>
                    <option value="runif">по условию результата этого этапа</option>
                    <option value="rework">вернуть этот этап на доработку</option>
                  </select>
                  {outCondKind && (
                    <div className="flex items-center gap-1">
                      <select
                        className={clsOut}
                        value={outAdd.op}
                        onChange={(e) =>
                          setOutAdd({
                            ...outAdd,
                            op: e.target.value as WorkflowRunIf["op"],
                          })
                        }
                      >
                        {RUN_IF_OPS.map((op) => (
                          <option key={op} value={op}>
                            {RUN_IF_LABEL[op] || op}
                          </option>
                        ))}
                      </select>
                      {outRc && (
                        <input
                          className={clsOut}
                          data-testid="wfe-out-add-value"
                          placeholder="подстрока результата"
                          value={outAdd.value}
                          onChange={(e) =>
                            setOutAdd({ ...outAdd, value: e.target.value })
                          }
                        />
                      )}
                    </div>
                  )}
                  <div className="flex items-center gap-2">
                    <button
                      onClick={commitOutAdd}
                      disabled={!outAdd.to}
                      data-testid="wfe-out-add-commit"
                      className="px-2 py-1 rounded-lg bg-accent text-white text-[0.75rem] font-medium hover:bg-accent-2 transition-colors disabled:opacity-50"
                    >
                      Добавить переход
                    </button>
                    <button
                      onClick={() => setOutAddOpen(false)}
                      className="text-[0.6875rem] text-muted hover:text-text transition-colors"
                    >
                      отмена
                    </button>
                  </div>
                </div>
              ) : (
                others.length > 0 && (
                  <button
                    onClick={() => setOutAddOpen(true)}
                    data-testid="wfe-out-add"
                    className="px-2 py-1 rounded-lg border border-edge text-[0.6875rem] text-muted hover:text-text hover:border-accent-2/40 transition-colors"
                    title="Добавить переход из этого этапа"
                  >
                    ＋ переход
                  </button>
                )
              )}
              <div className="text-[0.6875rem] text-muted/80 leading-snug">
                Ряд = линия на графе. Всё правится прямо в ряду: цель,
                вид перехода, условие. Бейдж показывает поле JSON, которое
                стоит за связью: «после завершения» → deps, «при провале» →
                deps@failed, «по условию» → run_if, «доработка» → rework.
                Условие запуска самого этапа (run_if) — это переход «по
                условию» в таблице этапа-источника.
              </div>
            </div>

            <div className="space-y-3">
              <Field label="Имя этапа">
                <input
                  className={input}
                  value={String(selected.name || "")}
                  onChange={(e) => renameNode(String(selected.name), e.target.value)}
                />
              </Field>
              <div className="grid grid-cols-2 gap-2">
                <Field label="Тип">
                  <select
                    className={input}
                    value={selected.type || "agent"}
                    onChange={(e) =>
                      patch(String(selected.name), { type: e.target.value as WorkflowNode["type"] })
                    }
                  >
                    {NODE_TYPES.map((t) => (
                      <option key={t} value={t}>
                        {TYPE_ICON[t] + " " + TYPE_LABEL[t]}
                      </option>
                    ))}
                  </select>
                </Field>
                <Field
                  label="Роль исполнителя (profile)"
                  hint="Задаёт специализацию агента-подзадачи: архитектор, разработчик, тестировщик…"
                >
                  <select
                    className={input}
                    value={selected.profile || ""}
                    onChange={(e) =>
                      patch(String(selected.name), { profile: e.target.value || undefined })
                    }
                  >
                    <option value="">— не задана</option>
                    {PROFILES.map((pr) => (
                      <option key={pr} value={pr}>
                        {(PROFILE_LABEL[pr] || pr) + " (" + pr + ")"}
                      </option>
                    ))}
                  </select>
                </Field>
              </div>
              {(selected.type || "agent") === "agent" && (
                <Field
                  label="Кто может взять"
                  hint="Назначенный исполнитель этапа: конкретный агент очереди или любой подходящий (обычный роутинг по caps/needs)"
                >
                  <select
                    className={input}
                    data-testid="wfe-runner"
                    value={selected.runner || "any"}
                    onChange={(e) =>
                      patch(String(selected.name), {
                        runner:
                          e.target.value === "any"
                            ? undefined
                            : e.target.value,
                      })
                    }
                  >
                    <option value="any">любой подходящий агент</option>
                    {RUNNERS.map((r) => (
                      <option key={r} value={r}>
                        {RUNNER_LABEL[r] || r}
                      </option>
                    ))}
                  </select>
                </Field>
              )}
              {(selected.type === "tool" || selected.type === "gate") && (
                <Field
                  label="Скрипт (файл в scripts/ скила)"
                  hint="Команда оболочки без LLM: код выхода 0 = успех, вывод (stdout) — результат этапа. Создаётся в state/skills/<скил>/scripts/"
                >
                  <input
                    className={input}
                    value={selected.script || ""}
                    placeholder="check.sh"
                    onChange={(e) => patch(String(selected.name), { script: e.target.value })}
                  />
                </Field>
              )}
              <Field label="Инструкции этапа (текст задачи)">
                <textarea
                  rows={3}
                  className={input + " resize-y"}
                  value={selected.text || ""}
                  onChange={(e) => patch(String(selected.name), { text: e.target.value })}
                />
              </Field>
            </div>

            <div className="space-y-1.5">
              <div className="text-[0.6875rem] font-semibold uppercase tracking-wider text-muted/80">
                Выполнение
              </div>
              {/* T487 (уточнение владельца): панель узкая, длинные подписи
                  («Повторы (retry)», «Доработки (rework)») переносились и
                  сдвигали инпуты. Короткие подписи без переноса + items-end
                  держат три поля на одной линии; полный смысл — в подсказке. */}
              <div className="grid grid-cols-3 gap-1.5 items-end">
                <Field label="Таймаут, с" labelClass="whitespace-nowrap">
                  <input
                    className={input}
                    value={selected.timeout_s ?? ""}
                    placeholder="300"
                    title="Таймаут этапа, секунды (для скриптовых этапов; движковый дефолт 300)"
                    onChange={(e) =>
                      patch(String(selected.name), { timeout_s: num(e.target.value) })
                    }
                  />
                </Field>
                <Field label="Повторы" labelClass="whitespace-nowrap">
                  <input
                    className={input}
                    value={selected.max_retries ?? ""}
                    placeholder="2"
                    title="Повторы (retry): число перезапусков при падении этапа"
                    onChange={(e) =>
                      patch(String(selected.name), { max_retries: num(e.target.value) })
                    }
                  />
                </Field>
                <Field label="Доработки" labelClass="whitespace-nowrap">
                  <input
                    className={input}
                    value={selected.max_rework ?? ""}
                    placeholder="1"
                    title="Доработки (rework): лимит возвратов этапа на исправление"
                    onChange={(e) =>
                      patch(String(selected.name), { max_rework: num(e.target.value) })
                    }
                  />
                </Field>
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-[0.6875rem] font-semibold uppercase tracking-wider text-muted/80">
                  Проверки качества
                </span>
                <button
                  onClick={() =>
                    patch(String(selected.name), {
                      quality: [
                        ...((selected.quality || []) as WorkflowQualitySpec[]),
                        { type: "human", title: "новая проверка" },
                      ],
                    })
                  }
                  data-testid="wfe-quality-add"
                  className="px-2 py-0.5 rounded-lg border border-edge hover:text-text hover:border-accent-2/40 transition-colors"
                  title="Добавить проверку качества этапа"
                >
                  ＋ добавить
                </button>
              </div>
              {(selected.quality || []).map((qc, qi) => (
                <div key={qi} className="rounded-lg border border-edge bg-surface p-2 space-y-1.5">
                  <div className="flex items-center gap-1">
                    <select
                      className={input + " flex-1"}
                      value={qc.type}
                      onChange={(e) => {
                        const q = [...(selected.quality || [])] as WorkflowQualitySpec[];
                        q[qi] = {
                          ...qc,
                          type: e.target.value as WorkflowQualitySpec["type"],
                        };
                        patch(String(selected.name), { quality: q });
                      }}
                    >
                      <option value="script">скрипт (script)</option>
                      <option value="human">человек (human)</option>
                      <option value="agent">агент (agent)</option>
                    </select>
                    <button
                      onClick={() =>
                        patch(String(selected.name), {
                          quality: (selected.quality || []).filter(
                            (_, j) => j !== qi,
                          ),
                        })
                      }
                      className="px-1.5 py-0.5 rounded-lg border border-edge text-muted hover:text-text transition-colors"
                      title="Убрать проверку"
                    >
                      ✖
                    </button>
                  </div>
                  <input
                    className={input}
                    value={qc.title || ""}
                    placeholder="название"
                    onChange={(e) => {
                      const q = [...(selected.quality || [])] as WorkflowQualitySpec[];
                      q[qi] = { ...qc, title: e.target.value };
                      patch(String(selected.name), { quality: q });
                    }}
                  />
                  {qc.type === "script" && (
                    <input
                      className={input}
                      value={qc.script || ""}
                      placeholder="check.sh"
                      onChange={(e) => {
                        const q = [...(selected.quality || [])] as WorkflowQualitySpec[];
                        q[qi] = { ...qc, script: e.target.value };
                        patch(String(selected.name), { quality: q });
                      }}
                    />
                  )}
                </div>
              ))}
            </div>

            {issueList && issueList.length > 0 && (
              <div
                className="rounded-lg bg-rose-500/10 border border-rose-500/40 p-2 text-rose-200"
                data-testid="wfe-node-issues"
              >
                <div className="text-[0.6875rem] font-semibold uppercase tracking-wider mb-1">
                  Проблемы этапа
                </div>
                {issueList.map((m, i) => (
                  <div key={i}>• {m}</div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

/** Визуальный редактор workflow: React Flow требует провайдера вьюпорта. */
export default function WorkflowEditor(props: {
  wf: WorkflowDef;
  onChange: (wf: WorkflowDef) => void;
  initialSel?: string | null;
}) {
  return (
    <ReactFlowProvider>
      <WorkflowEditorInner {...props} />
    </ReactFlowProvider>
  );
}
