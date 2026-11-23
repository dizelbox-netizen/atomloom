import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeAll } from "vitest";
import WorkflowEditor, { graphIssues, layout } from "./WorkflowEditor";
import type { WorkflowDef } from "../types";

vi.mock("../api", () => ({
  bridgeLlm: vi.fn(),
}));

// React Flow требует браузерных API, которых нет в jsdom (канвас и замеры).
beforeAll(() => {
  class ResizeObserverStub {
    cb: ResizeObserverCallback | null = null;
    constructor(cb: ResizeObserverCallback | null) {
      this.cb = cb;
    }
    // React Flow ждёт замера узла (data-id) — сообщаем сразу, иначе рёбра
    // в jsdom не рендерятся (нет handleBounds)
    observe(el: Element) {
      const cb = this.cb;
      const entry = {
        target: el,
        contentRect: { width: 900, height: 600, top: 0, left: 0 },
      } as unknown as ResizeObserverEntry;
      queueMicrotask(() => cb!([entry], this as unknown as ResizeObserver));
    }
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal("ResizeObserver", ResizeObserverStub);
  class DOMMatrixReadOnlyStub {
    m22 = 1;
  }
  vi.stubGlobal("DOMMatrixReadOnly", DOMMatrixReadOnlyStub);
  // RF измеряет узлы через offsetWidth/offsetHeight — в jsdom они 0 и рёбра
  // не получают handleBounds; подставляем фиктивные размеры карточки узла
  Object.defineProperty(HTMLElement.prototype, "offsetWidth", {
    configurable: true,
    get: () => 220,
  });
  Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
    configurable: true,
    get: () => 72,
  });
});

// §24 (T384): визуальный редактор workflow — узлы, зависимости, ошибки графа.
// T415 (уточнение 5): канвас на React Flow, связи с портов, условия на рёбрах.

const wf = (nodes: unknown[]): WorkflowDef => ({ nodes }) as WorkflowDef;

const sample: WorkflowDef = {
  nodes: [
    { name: "анализ", text: "собрать требования" },
    { name: "реализация", deps: ["анализ"], profile: "developer" },
    {
      name: "проверка",
      type: "gate",
      script: "check.sh",
      deps: ["реализация"],
      max_retries: 2,
    },
  ],
};

describe("graphIssues", () => {
  it("пустой граф — ошибок нет", () => {
    expect(graphIssues(sample).size).toBe(0);
  });

  it("неизвестная зависимость и дубликат имени", () => {
    const bad = wf([
      { name: "a", deps: ["нет"] },
      { name: "a" },
    ]);
    const issues = graphIssues(bad);
    expect(issues.get("a")?.join(" ")).toContain("неизвестная зависимость");
    expect(issues.get("a")?.join(" ")).toContain("дубликат имени");
  });

  it("tool/gate без скрипта", () => {
    const issues = graphIssues(wf([{ name: "a", type: "gate" }]));
    expect(issues.get("a")?.join(" ")).toContain("требует script");
  });

  it("цикл зависимостей", () => {
    const issues = graphIssues(
      wf([
        { name: "a", deps: ["b"] },
        { name: "b", deps: ["a"] },
      ]),
    );
    expect(issues.get("a")?.join(" ")).toContain("цикл");
    expect(issues.get("b")?.join(" ")).toContain("цикл");
  });

  it("rework: неизвестная цель / самовозврат / без rework_if", () => {
    const issues1 = graphIssues(wf([
      { name: "разработка" },
      { name: "тесты", deps: ["разработка"], rework: ["нет"] },
    ]));
    expect(Array.from(issues1.get("тесты") || []).join(" ")).toContain("нет этапа");
    const issues2 = graphIssues(wf([
      { name: "тесты", rework: ["тесты"] },
    ]));
    expect(Array.from(issues2.get("тесты") || []).join(" ")).toContain("сам в себя");
    const issues3 = graphIssues(wf([
      { name: "разработка" },
      { name: "тесты", deps: ["разработка"], rework: ["разработка"] },
    ]));
    expect(Array.from(issues3.get("тесты") || []).join(" ")).toContain("rework_if");
  });

  it("rework: корректный возврат — проблем нет (T415 уточнение 20:12)", () => {
    const ok = graphIssues(wf([
      { name: "разработка", max_rework: 3 },
      {
        name: "тесты",
        deps: ["разработка"],
        rework: ["разработка"],
        rework_if: { op: "result_contains", value: "УПАЛО" },
      },
    ]));
    expect(ok.size).toBe(0);
  });

  it("ромбовидный DAG (общая зависимость) — не цикл (фикс T415)", () => {
    // b зависит от a; c зависит и от a, и от b — классический ромб:
    // повторный заход DFS в "a" по другому пути не должен считаться циклом.
    const issues = graphIssues(
      wf([
        { name: "a" },
        { name: "b", deps: ["a"] },
        { name: "c", deps: ["a", "b"] },
        { name: "d", deps: ["c"] },
      ]),
    );
    expect(issues.size).toBe(0);
  });
});

describe("layout", () => {
  it("слои по зависимостям — главная цепочка сверху-вниз (22:05)", () => {
    const pos = layout(sample);
    const a = pos.get("анализ")!;
    const b = pos.get("реализация")!;
    const c = pos.get("проверка")!;
    expect(b.y).toBeGreaterThan(a.y);
    expect(c.y).toBeGreaterThan(b.y);
  });

  it("условная ветка (run_if) уходит в колонку правее главной линии (T415, 22:05)", () => {
    // тесты → доработка (условная) и тесты → ревью: доработка не должна
    // вставать в колонку главной цепочки, ревью — остаётся в ней
    const g = wf([
      { name: "тесты" },
      {
        name: "доработка",
        deps: ["тесты"],
        run_if: { stage: "тесты", op: "failed" },
      },
      { name: "ревью", deps: ["тесты", "доработка"] },
    ]);
    const pos = layout(g);
    const t = pos.get("тесты")!;
    const rw = pos.get("доработка")!;
    const rv = pos.get("ревью")!;
    expect(rw.y).toBeGreaterThan(t.y); // ветка ниже источника (глубже слой)
    expect(rw.x).toBeGreaterThan(t.x); // и в колонке правее главной линии
    expect(rv.x).toBe(t.x); // главная цепочка — одна колонка
  });

  it("длинная цепочка продолжается змейкой в следующей колонке — квадрат, а не линия (22:05)", () => {
    const names = ["ш1", "ш2", "ш3", "ш4", "ш5", "ш6", "ш7", "ш8", "ш9", "ш10"];
    const g = wf(
      names.map((nm, i) => ({
        name: nm,
        deps: i > 0 ? [names[i - 1]] : [],
      })),
    );
    const pos = layout(g);
    const p1 = pos.get("ш1")!;
    const p5 = pos.get("ш5")!;
    // 5-й шаг — в новой колонке: правее, но снова с верха (высота ограничена)
    expect(p5.x).toBeGreaterThan(p1.x);
    expect(p5.y).toBeLessThanOrEqual(p1.y + 1);
    // вся раскладка не вытягивается в линию: ширина сопоставима с высотой
    const xs = names.map((nm) => pos.get(nm)!.x);
    const ys = names.map((nm) => pos.get(nm)!.y);
    const w = Math.max(...xs) - Math.min(...xs) + 208;
    const h = Math.max(...ys) - Math.min(...ys) + 64;
    expect(h / w).toBeGreaterThan(0.5); // не «линия» (раньше было ~0.2)
  });

  it("рамка узла в цвет типа — раскраска видна сразу (22:05)", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    const agent = screen.getByTestId("wfe-node-анализ");
    const gate = screen.getByTestId("wfe-node-проверка");
    expect(agent.className).toContain("border-accent/50");
    expect(gate.className).toContain("border-amber-400/50");
  });

  it("Старт над графом, Финиш под ним — вертикальный поток (22:05)", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    // позицию ставит React Flow на обёртке узла, не на карточке
    const at = (el: HTMLElement): { x: number; y: number } => {
      const wrap = el.closest(".react-flow__node") as HTMLElement | null;
      const m = /translate\(([-\d.]+)px,\s*([-\d.]+)px\)/.exec(
        wrap?.style.transform ?? "",
      );
      return { x: Number(m?.[1] ?? 0), y: Number(m?.[2] ?? 0) };
    };
    const a = at(screen.getByTestId("wfe-node-анализ"));
    const c = at(screen.getByTestId("wfe-node-проверка"));
    expect(at(screen.getByTestId("wfe-se-start")).y).toBeLessThan(a.y); // Старт выше 1-го этапа
    expect(at(screen.getByTestId("wfe-se-finish")).y).toBeGreaterThan(c.y); // Финиш ниже последнего
  });

  it("ветка deps@failed — ниже источника и в колонке правее (21:57, 22:05)", () => {
    const g = wf([
      { name: "разработка" },
      { name: "решение", deps: ["разработка@failed"] },
    ]);
    const pos = layout(g);
    expect(pos.get("решение")!.y).toBeGreaterThan(pos.get("разработка")!.y);
    expect(pos.get("решение")!.x).toBeGreaterThan(pos.get("разработка")!.x);
  });
});

describe("WorkflowEditor", () => {
  it("рисует узлы и открывает панель свойств по клику", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    expect(screen.getByTestId("wfe-node-анализ")).toBeTruthy();
    fireEvent.pointerDown(screen.getByTestId("wfe-node-проверка"));
    const props = screen.getByTestId("wfe-props");
    expect(props.textContent).toContain("Свойства этапа");
  });

  it("кнопка «Закрыть» прячет панель свойств, узел остаётся (уточнение 20:52)", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    expect(screen.getByTestId("wfe-props")).toBeTruthy();
    fireEvent.click(screen.getByTestId("wfe-props-close"));
    expect(screen.queryByTestId("wfe-props")).toBeNull();
    // закрытие панели — не правка графа
    expect(onChange).not.toHaveBeenCalled();
    // узел на месте, панель можно открыть снова
    expect(screen.getByTestId("wfe-node-анализ")).toBeTruthy();
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    expect(screen.getByTestId("wfe-props")).toBeTruthy();
  });

  it("кнопка «＋ этап» добавляет узел через onChange", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.click(screen.getByText("＋ этап"));
    expect(onChange).toHaveBeenCalledTimes(1);
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes).toHaveLength(4);
    expect(next.nodes[3].name).toBe("этап-4");
  });

  it("крестик на связи убирает зависимость", async () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    // рёбра появляются после измерения узлов (ResizeObserver → микротаска)
    await waitFor(() =>
      expect(
        screen.getByTestId("wfe-edge-del-анализ-реализация"),
      ).toBeTruthy(),
    );
    fireEvent.click(screen.getByTestId("wfe-edge-del-анализ-реализация"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].deps).toEqual([]);
  });

  it("переименование этапа переписывает run_if.stage (фикс T415)", () => {
    const wfWithRi = wf([
      { name: "тесты", text: "гонять тесты" },
      {
        name: "доработка",
        deps: ["тесты"],
        run_if: { stage: "тесты", op: "result_contains", value: "УПАЛО" },
      },
    ]);
    const onChange = vi.fn();
    const { rerender } = render(
      <WorkflowEditor wf={wfWithRi} onChange={onChange} />,
    );
    fireEvent.pointerDown(screen.getByTestId("wfe-node-тесты"));
    fireEvent.change(screen.getByDisplayValue("тесты"), {
      target: { value: "автотесты" },
    });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[0].name).toBe("автотесты");
    expect(next.nodes[1].run_if?.stage).toBe("автотесты");
    expect(next.nodes[1].deps).toContain("автотесты");
    expect(graphIssues(next).size).toBe(0);
    rerender(<WorkflowEditor wf={next} onChange={onChange} />);
    // после переименования предупреждений о проблемных узлах нет
    expect(screen.queryByTestId("wfe-issues-toggle")).toBeNull();
  });

  it("счётчик проблем раскрывается в список с причинами", () => {
    const bad = wf([
      { name: "a" },
      { name: "b", deps: ["нет"] },
    ]);
    render(<WorkflowEditor wf={bad} onChange={vi.fn()} />);
    fireEvent.click(screen.getByTestId("wfe-issues-toggle"));
    const list = screen.getByTestId("wfe-issues-list");
    expect(list.textContent).toContain("неизвестная зависимость");
    fireEvent.click(screen.getByTestId("wfe-issue-row-b"));
    expect(screen.getByTestId("wfe-props").textContent).toContain("b");
  });

  it("подсвечивает проблемный узел и показывает причины", () => {
    const bad = wf([
      { name: "a" },
      { name: "b", deps: ["нет"] },
    ]);
    render(<WorkflowEditor wf={bad} onChange={vi.fn()} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-b"));
    expect(screen.getByTestId("wfe-node-issues").textContent).toContain(
      "неизвестная зависимость",
    );
  });

  it("добавление проверки качества", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-проверка"));
    fireEvent.click(screen.getByTestId("wfe-quality-add"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[2].quality).toHaveLength(1);
    expect(next.nodes[2].quality![0].type).toBe("human");
  });

  it("«Кто может взять» пишет runner в agent-узел (T487)", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    const sel = screen.getByTestId("wfe-runner") as HTMLSelectElement;
    expect(sel.value).toBe("any");
    fireEvent.change(sel, { target: { value: "claude" } });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[0].runner).toBe("claude");
  });

  it("возврат к «любой подходящий агент» снимает runner вовсе (T487)", () => {
    const onChange = vi.fn();
    const withRunner: WorkflowDef = {
      nodes: [{ name: "анализ", text: "x", runner: "claude" }],
    } as WorkflowDef;
    render(<WorkflowEditor wf={withRunner} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    const sel = screen.getByTestId("wfe-runner") as HTMLSelectElement;
    expect(sel.value).toBe("claude");
    fireEvent.change(sel, { target: { value: "any" } });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[0].runner).toBeUndefined();
  });

  it("новый этап создаётся с вменяемыми дефолтами (T487)", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.click(screen.getByTestId("wfe-add-node"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    const added = next.nodes[next.nodes.length - 1];
    expect(added.timeout_s).toBe(300);
    expect(added.max_retries).toBe(2);
    expect(added.max_rework).toBe(1);
  });

  it("блок «Выполнение»: короткие подписи и подсказки-дефолты (T487)", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    // подписи без переноса: «Повторы»/«Доработки» вместо «(retry)»/«(rework)»
    expect(screen.getByTitle("Повторы (retry): число перезапусков при падении этапа")).toBeTruthy();
    expect(screen.getByTitle("Доработки (rework): лимит возвратов этапа на исправление")).toBeTruthy();
    // плейсхолдеры показывают дефолт, который получит новый этап
    expect(screen.getByPlaceholderText("300")).toBeTruthy();
    expect(screen.getByPlaceholderText("2")).toBeTruthy();
    expect(screen.getByPlaceholderText("1")).toBeTruthy();
  });

  it("у не-agent этапов поля «Кто может взять» нет (T487)", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-проверка"));
    expect(screen.queryByTestId("wfe-runner")).toBeNull();
  });

  it("базовый шаблон заменяет граф пятью этапами", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={wf([])} onChange={onChange} />);
    fireEvent.click(screen.getByText("🧩 Базовый шаблон"));
    expect(onChange).toHaveBeenCalledTimes(1);
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes.map((n) => n.name)).toEqual([
      "план",
      "согласовать-план",
      "выполнение",
      "проверка",
      "согласовать-результат",
    ]);
  });

  it("ИИ-помощь строит граф из ответа модели", async () => {
    const { bridgeLlm } = await import("../api");
    // OB = открывающая скобка+кавычка, собранная конкатенацией
    const OB = String.fromCharCode(123) + String.fromCharCode(34);
    (bridgeLlm as ReturnType<typeof vi.fn>).mockResolvedValue({
      text: OB + 'nodes":[' + OB + 'name":"анализ","type":"agent","text":"разобраться"},' +
        OB + 'name":"итог","type":"approval","deps":["анализ"]}]}',
    });
    const onChange = vi.fn();
    render(<WorkflowEditor wf={wf([])} onChange={onChange} />);
    fireEvent.click(screen.getByTestId("wfe-ai-toggle"));
    fireEvent.change(screen.getByPlaceholderText(/проанализировать задачу/i), {
      target: { value: "разобраться и согласовать" },
    });
    fireEvent.click(screen.getByTestId("wfe-ai-generate"));
    await waitFor(() => expect(onChange).toHaveBeenCalledTimes(1));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes).toHaveLength(2);
    expect(screen.getByTestId("wfe-ai-panel").textContent).toContain("Готово");
  });

  it("исходящий rework-переход добавляется через «＋ переход» (T415 21:32)", () => {
    const rw = wf([
      { name: "разработка", text: "пишу код", max_rework: 3 },
      { name: "тесты", text: "гоняю тесты", deps: ["разработка"] },
    ]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={rw} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-тесты"));
    fireEvent.click(screen.getByTestId("wfe-out-add"));
    fireEvent.change(screen.getByTestId("wfe-out-add-to"), {
      target: { value: "разработка" },
    });
    fireEvent.change(screen.getByTestId("wfe-out-add-kind"), {
      target: { value: "rework" },
    });
    fireEvent.click(screen.getByTestId("wfe-out-add-commit"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].rework).toContain("разработка");
    expect(next.nodes[1].rework_if?.op).toBe("result_contains");
  });

  it("исходящий run_if-переход ставит условие цели, ✕ снимает его", () => {
    const g = wf([{ name: "a" }, { name: "b" }]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={g} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-a"));
    fireEvent.click(screen.getByTestId("wfe-out-add"));
    fireEvent.change(screen.getByTestId("wfe-out-add-to"), {
      target: { value: "b" },
    });
    fireEvent.change(screen.getByTestId("wfe-out-add-kind"), {
      target: { value: "runif" },
    });
    fireEvent.change(screen.getByTestId("wfe-out-add-value"), {
      target: { value: "ПРОШЛО" },
    });
    fireEvent.click(screen.getByTestId("wfe-out-add-commit"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].run_if).toEqual({
      stage: "a",
      op: "result_contains",
      value: "ПРОШЛО",
    });
  });

  it("исходящий переход: ✕ убирает dep у цели", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    fireEvent.click(screen.getByTestId("wfe-out-del-0"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].deps).toEqual([]);
  });

  it("переход редактируется в ряду: смена цели dep (21:46)", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    fireEvent.change(screen.getByTestId("wfe-out-to-0"), {
      target: { value: "проверка" },
    });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    // dep переехал со старой цели на новую, связь не потеряна
    expect(next.nodes[1].deps).toEqual([]);
    expect(next.nodes[2].deps).toContain("анализ");
  });

  it("переход редактируется в ряду: dep → по условию (run_if), 21:46", () => {
    const g = wf([{ name: "a", text: "шаг а" }, { name: "b", deps: ["a"] }]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={g} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-a"));
    fireEvent.change(screen.getByTestId("wfe-out-kind-0"), {
      target: { value: "runif" },
    });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    // dep снят, вместо него на цели появилось условие run_if
    expect(next.nodes[1].deps).toEqual([]);
    expect(next.nodes[1].run_if?.stage).toBe("a");
    expect(next.nodes[1].run_if?.op).toBe("result_contains");
  });

  it("переход редактируется в ряду: run_if → обычный dep (21:46)", () => {
    const g = wf([
      { name: "a", text: "шаг а" },
      { name: "b", run_if: { stage: "a", op: "failed" } },
    ]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={g} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-a"));
    fireEvent.change(screen.getByTestId("wfe-out-kind-0"), {
      target: { value: "dep" },
    });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    // условие снято, вместо него обычный dep
    expect(next.nodes[1].run_if).toBeUndefined();
    expect(next.nodes[1].deps).toEqual(["a"]);
  });

  it("переход редактируется в ряду: dep → при провале (deps@failed, 21:46)", () => {
    const g = wf([{ name: "a", text: "шаг а" }, { name: "b", deps: ["a"] }]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={g} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-a"));
    fireEvent.change(screen.getByTestId("wfe-out-kind-0"), {
      target: { value: "dep-failed" },
    });
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].deps).toEqual(["a@failed"]);
  });

  it("rework-ребро: обратное пунктирное ребро, крестик чистит rework", async () => {
    const rw = wf([
      { name: "разработка", max_rework: 3 },
      {
        name: "тесты",
        deps: ["разработка"],
        rework: ["разработка"],
        rework_if: { op: "result_contains", value: "УПАЛО" },
      },
    ]);
    const onChange = vi.fn();
    render(<WorkflowEditor wf={rw} onChange={onChange} />);
    await waitFor(() =>
      expect(
        screen.getByTestId("wfe-edge-del-тесты-разработка"),
      ).toBeTruthy(),
    );
    fireEvent.click(screen.getByTestId("wfe-edge-del-тесты-разработка"));
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes[1].rework || []).toEqual([]);
  });

  it("ребро deps@failed: подпись «при провале» (21:57)", async () => {
    const g = wf([{ name: "a" }, { name: "решение", deps: ["a@failed"] }]);
    render(<WorkflowEditor wf={g} onChange={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByTestId("wfe-edge-del-a-решение")).toBeTruthy(),
    );
    expect(screen.getByText("при провале")).toBeTruthy();
  });

  it("панель: секция «Куда идём дальше» — переходы с целью, видом и бейджем (21:46)", () => {
    const g = wf([
      { name: "jit-в-работу", type: "tool", script: "jit.sh" },
      { name: "на-develop", deps: ["jit-в-работу"] },
      {
        name: "решение",
        type: "approval",
        deps: ["jit-в-работу@failed"],
      },
    ]);
    render(<WorkflowEditor wf={g} onChange={vi.fn()} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-jit-в-работу"));
    const outgo = screen.getByTestId("wfe-outgo");
    // две строки; цель и вид редактируются селектами прямо в ряду
    expect(
      (screen.getByTestId("wfe-out-to-0") as HTMLSelectElement).value,
    ).toBe("на-develop");
    expect(
      (screen.getByTestId("wfe-out-kind-0") as HTMLSelectElement).value,
    ).toBe("dep");
    expect(
      (screen.getByTestId("wfe-out-to-1") as HTMLSelectElement).value,
    ).toBe("решение");
    expect(
      (screen.getByTestId("wfe-out-kind-1") as HTMLSelectElement).value,
    ).toBe("dep-failed");
    // бейдж механизма: видно, какое поле JSON стоит за связью
    expect(outgo.textContent).toContain("deps");
    expect(outgo.textContent).toContain("deps@failed");
    // ↗ открывает целевой этап
    fireEvent.click(screen.getByTestId("wfe-out-open-1"));
    expect(screen.getByTestId("wfe-props").textContent).toContain("решение");
    // у финального этапа переходов нет
    fireEvent.pointerDown(screen.getByTestId("wfe-node-решение"));
    expect(screen.getByTestId("wfe-outgo").textContent).toContain(
      "переходов нет",
    );
  });

  it("панель: rework-возврат виден в «Куда идём дальше» с условием", () => {
    const g = wf([
      { name: "разработка", max_rework: 3 },
      {
        name: "тесты",
        deps: ["разработка"],
        rework: ["разработка"],
        rework_if: { op: "result_contains", value: "УПАЛО" },
      },
    ]);
    render(<WorkflowEditor wf={g} onChange={vi.fn()} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-тесты"));
    const outgo = screen.getByTestId("wfe-outgo");
    expect(
      (screen.getByTestId("wfe-out-to-0") as HTMLSelectElement).value,
    ).toBe("разработка");
    expect(
      (screen.getByTestId("wfe-out-kind-0") as HTMLSelectElement).value,
    ).toBe("rework");
    // условие доработки правится в ряду
    expect(
      (screen.getByTestId("wfe-out-rw-value-0") as HTMLInputElement).value,
    ).toBe("УПАЛО");
    expect(outgo.textContent).toContain("возврат на доработку");
  });

  it("подписи рёбер одного источника не накладываются (разнос по кривой, 21:06)", async () => {
    const g = wf([
      { name: "a" },
      { name: "b", deps: ["a"] },
      { name: "c", deps: ["a"] },
    ]);
    const { container } = render(
      <WorkflowEditor wf={g} onChange={vi.fn()} />,
    );
    await waitFor(() =>
      expect(
        screen.getByTestId("wfe-edge-del-a-b"),
      ).toBeTruthy(),
    );
    expect(screen.getByTestId("wfe-edge-del-a-c")).toBeTruthy();
    // подпись/крестик каждого ребра спозиционированы своим translate:
    // у двух рёбер из одного источника позиции разные
    const pos = (tid: string) => {
      const btn = screen.getByTestId(tid);
      return (btn.parentElement as HTMLElement).style.transform;
    };
    const pb = pos("wfe-edge-del-a-b");
    const pc = pos("wfe-edge-del-a-c");
    expect(pb).toBeTruthy();
    expect(pb).not.toBe(pc);
  });

  it("Старт/Финиш: вход и выход процесса на графе (уточнение 21:18)", () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    expect(screen.getByTestId("wfe-se-start")).toBeTruthy();
    expect(screen.getByTestId("wfe-se-finish")).toBeTruthy();
    expect(screen.getByTestId("wfe-se-start").textContent).toContain("Старт");
    expect(screen.getByTestId("wfe-se-finish").textContent).toContain("Финиш");
    // клик по пилюле не открывает панель свойств (это не этап)
    fireEvent.pointerDown(screen.getByTestId("wfe-se-start"));
    expect(screen.queryByTestId("wfe-props")).toBeNull();
    fireEvent.pointerDown(screen.getByTestId("wfe-se-finish"));
    expect(screen.queryByTestId("wfe-props")).toBeNull();
  });

  it("Старт соединён со входами, Финиш — с выходами процесса (21:18)", async () => {
    render(<WorkflowEditor wf={sample} onChange={vi.fn()} />);
    // «анализ» без deps — вход; «проверка» без переходов — выход
    await waitFor(() =>
      expect(screen.getByTestId("wfe-edge-se-__start__-анализ")).toBeTruthy(),
    );
    expect(screen.getByTestId("wfe-edge-se-проверка-__finish__")).toBeTruthy();
    // у рёбер входа/выхода нет крестика удаления
    expect(screen.queryByTestId("wfe-edge-del-__start__-анализ")).toBeNull();
  });

  it("этап с исходящей условной веткой — не выход (21:18)", async () => {
    const g = wf([
      { name: "a" },
      { name: "b", deps: ["a"] },
      { name: "c", deps: ["a"], run_if: { stage: "a", op: "failed" } },
    ]);
    render(<WorkflowEditor wf={g} onChange={vi.fn()} />);
    // a имеет исходящую ветку через run_if узла c — ребра a→Финиш нет
    await waitFor(() =>
      expect(screen.getByTestId("wfe-edge-se-__start__-a")).toBeTruthy(),
    );
    expect(screen.queryByTestId("wfe-edge-se-a-__finish__")).toBeNull();
  });

  it("пустой граф — Старта и Финиша нет", () => {
    render(<WorkflowEditor wf={wf([])} onChange={vi.fn()} />);
    expect(screen.queryByTestId("wfe-se-start")).toBeNull();
    expect(screen.queryByTestId("wfe-se-finish")).toBeNull();
  });

  it("удаление узла убирает его из чужих deps", () => {
    const onChange = vi.fn();
    render(<WorkflowEditor wf={sample} onChange={onChange} />);
    fireEvent.pointerDown(screen.getByTestId("wfe-node-анализ"));
    fireEvent.click(screen.getByText("✖ удалить"));
    expect(onChange).toHaveBeenCalledTimes(1);
    const next = onChange.mock.calls[0][0] as WorkflowDef;
    expect(next.nodes.map((n) => n.name)).toEqual(["реализация", "проверка"]);
    expect(next.nodes[0].deps).toEqual([]);
    expect(next.nodes[1].deps).toEqual(["реализация"]);
  });
});
