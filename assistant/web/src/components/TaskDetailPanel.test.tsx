import { render, screen, act, fireEvent, within } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import TaskDetailPanel from "./TaskDetailPanel";
import PhotoLightbox from "./Lightbox";
import { clarifyKey } from "./ClarifyCard";
import type { Task } from "../types";
import { resetTasksEventsForTests } from "../tasksEvents";

// Регрессия уточнения владельца 30.10 (T331): промежуточные шаги/мысли агента
// видны в «Чате исполнения» только на время решения. После публикации
// готового ответа сервер архивирует лог и шлёт WS-событие agent:steps-clear —
// открытая панель обязана очистить блок шагов (уточнения и заметки остаются).

vi.mock("../api", () => ({
  listSpeechVoices: vi.fn().mockResolvedValue({ local: ["piper-dmitri", "piper-irina"] }),
  getTaskRouting: vi.fn().mockRejectedValue(new Error("нет записи маршрутизации для задачи")),
  tasksWebSocketUrl: () => "ws://localhost/ws/tasks",
  listResearchRuns: vi.fn().mockResolvedValue({ runs: [] }),
  getResearchRun: vi.fn().mockResolvedValue(null),
  continueResearchRun: vi.fn(),
  stopResearchRun: vi.fn(),
  createResearchRun: vi.fn(),
  getTask: vi.fn(),
  getTaskNotes: vi.fn(),
  getHealth: vi.fn().mockResolvedValue({ adviser_ready: false }),
  getTaskLog: vi.fn().mockResolvedValue({ id: "t1", log: "" }),
  inboxUrl: vi.fn((a: string) => `/api/inbox/${a}`),
  patchTask: vi.fn(),
  runTask: vi.fn(),
  sendTaskFeedback: vi.fn(),
  stopTask: vi.fn(),
  togglePlan: vi.fn(),
  uploadFiles: vi.fn(),
  // StagesPanel (Фаза 7): панель всегда запрашивает граф этапов и качество
  listStages: vi.fn().mockResolvedValue({ task_id: "t1", stages: [] }),
  getQuality: vi.fn().mockResolvedValue({ task_id: "t1", checks: [], rework_count: 0, max_rework: 3, all_passed: false, blocking: [] }),
  decideStage: vi.fn(),
  setQualityResult: vi.fn(),
  addNote: vi.fn(),
  createTask: vi.fn(),
  editNote: vi.fn(),
  confirmBeta: vi.fn(),
  setPlan: vi.fn(),
  // T740: блок стоимости в шапке панели
  getTaskCost: vi.fn().mockResolvedValue({ ok: false }),
  // T1494/T1495: карта доказательств и «Не подтверждено» — в этих тестах пусто
  getTaskClaims: vi.fn().mockResolvedValue({
    task_id: 't1', claims: [], summary: { total: 0, supported: 0,
      unverified: 0, contradicted: 0, stale: 0, gaps: [] },
  }),
  getTaskUncertainties: vi.fn().mockResolvedValue({
    task_id: 't1', items: [], summary: { total: 0, unresolved: 0,
      resolved: 0, by_type: {}, by_impact: {}, blocking: [],
      allow_auto: true, policy_action: 'disclose' },
  }),
  detectUncertainties: vi.fn(),
  resolveUncertainty: vi.fn(),
  // T1519: живая карта проектов — в этих тестах пусто
  graphNeighbors: vi.fn().mockResolvedValue({ center: null, nodes: [], edges: [] }),
  graphImpact: vi.fn().mockResolvedValue({ center: null, nodes: [], edges: [], total_weight: 0 }),
  // T1503: совет экспертов — в этих тестах прогона нет (панель молчит)
  getCouncil: vi.fn().mockResolvedValue(null),
  // Реестр результата (assistant-012): панель запрашивает контракт и артефакты
  // для завершённых задач; в этих тестах — пусто
  getTaskResult: vi.fn().mockResolvedValue(null),
  getTaskArtifacts: vi.fn().mockResolvedValue({ artifacts: [] }),
  artifactUrl: vi.fn((taskId: string, artifactId: string) =>
    `/api/tasks/${taskId}/artifacts/${artifactId}?raw=1`),
}));

import { addNote, createTask, editNote, getTask, getTaskArtifacts, getTaskCost, getTaskLog, getTaskNotes, getTaskResult, listStages, runTask } from "../api";

const mk = (extra = {}): Task =>
  ({ id: "2026-10-30-T1", status: "in_progress", created: "2026-10-30T09:00:00",
     updated: "2026-10-30T09:00:00", kind: "normal",
     text: "задача про шаги", tags: [], notes: [], attachments: [],
     children: [], ...extra } as Task);

// Панель создаёт WebSocket сама — подменяем на фейк, который собирает
// инстансы и позволяет слать события через onmessage.
class FakeWS {
  static instances: FakeWS[] = [];
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor() { FakeWS.instances.push(this); }
  close() {}
}

const msg = (e: unknown) =>
  ({ data: JSON.stringify(e) } as MessageEvent);

// T442: шаги агента льются в чат через rAF-буфер (один ререндер на кадр).
// В тестах после отправки agent:step ждём кадр, чтобы шаг попал в рендер.
const flushSteps = async () => {
  await act(async () => {
    await new Promise((r) => window.requestAnimationFrame(() => r(null)));
  });
};

afterEach(() => {
  // общий менеджер /ws/tasks: сбрасываем singleton между тестами
  resetTasksEventsForTests();
  vi.unstubAllGlobals();
});

beforeEach(() => {
  // jsdom не реализует scrollIntoView — панель скроллит блок лога вниз
  Element.prototype.scrollIntoView = vi.fn();
  FakeWS.instances = [];
  vi.stubGlobal("WebSocket", FakeWS as unknown as typeof WebSocket);
  vi.mocked(getTask).mockResolvedValue(mk());
  vi.mocked(getTaskLog).mockResolvedValue({ id: "t1", log: "" });
  vi.mocked(getTaskArtifacts).mockReset().mockResolvedValue({ artifacts: [] });
  vi.mocked(getTaskResult).mockReset().mockResolvedValue(null);
});

describe("Сохранённые результаты и файлы", () => {
  it("можно открыть и закрыть дополнительные действия, не запуская задачу", async () => {
    const task = mk({ status: "open" });
    vi.mocked(getTask).mockResolvedValue(task);
    render(<TaskDetailPanel taskId={task.id} tasks={[task]} onSelect={vi.fn()} onClose={vi.fn()} />);
    const toggle = await screen.findByRole("button", { name: "Дополнительные действия с задачей" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "Отменить задачу" })).toBeInTheDocument();
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(runTask).not.toHaveBeenCalled();
  });

  it("показывает артефакты во вкладке Файлы без контракта, включая активную задачу", async () => {
    vi.mocked(getTaskArtifacts).mockResolvedValue({ artifacts: [
      { id: "a-1", name: "Отчёт.md", version: 2 },
      { id: "a-2", name: "Таблица.csv", version: 1 },
    ] });
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    await screen.findByRole("tab", { name: "Файлы" });
    fireEvent.click(screen.getByRole("tab", { name: "Файлы" }));
    expect(await screen.findByRole("link", { name: /Отчёт.md/ })).toHaveAttribute("href", "/api/tasks/2026-10-30-T1/artifacts/a-1?raw=1");
    expect(screen.getByRole("link", { name: /Таблица.csv/ })).toBeInTheDocument();
    expect(screen.getByText("версия 2")).toBeInTheDocument();
  });

  it("фото-вложение — миниатюра с кликом в лайтбокс, файл — текстовая ссылка (T1246)", async () => {
    const t = mk({ attachments: ["foto.png", "данные.csv"] });
    vi.mocked(getTask).mockResolvedValue(t);
    // лайтбокс монтируется в App — в тесте рядом с панелью
    render(
      <>
        <TaskDetailPanel taskId="2026-10-30-T1" tasks={[t]} onSelect={() => {}} onClose={() => {}} />
        <PhotoLightbox />
      </>,
    );
    await screen.findByRole("tab", { name: "Файлы" });
    fireEvent.click(screen.getByRole("tab", { name: "Файлы" }));
    const img = await screen.findByRole("img", { name: "foto.png" });
    expect(img).toHaveAttribute("src", "/api/inbox/foto.png");
    expect(img).toHaveAttribute("loading", "lazy");
    fireEvent.click(img);
    // лайтбокс открывает фото в полном размере
    expect(await screen.findByAltText("просмотр")).toHaveAttribute("src", "/api/inbox/foto.png");
    // файл без расширения картинки остаётся текстовой ссылкой
    expect(screen.getByRole("link", { name: /данные.csv/ })).toHaveAttribute("href", "/api/inbox/данные.csv");
  });

  it("ошибка загрузки видна, повтор возвращает список файлов", async () => {
    vi.mocked(getTaskArtifacts).mockRejectedValueOnce(new Error("503"))
      .mockResolvedValue({ artifacts: [{ id: "a-1", name: "Вернувшийся отчёт" }] });
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    await screen.findByRole("tab", { name: "Файлы" });
    fireEvent.click(screen.getByRole("tab", { name: "Файлы" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Не удалось загрузить артефакты.");
    fireEvent.click(screen.getByRole("button", { name: "Повторить" }));
    expect(await screen.findByRole("link", { name: /Вернувшийся отчёт/ })).toBeInTheDocument();
  });

  it("новый артефакт появляется по событию своей задачи", async () => {
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    await screen.findByRole("tab", { name: "Файлы" });
    fireEvent.click(screen.getByRole("tab", { name: "Файлы" }));
    vi.mocked(getTaskArtifacts).mockResolvedValue({ artifacts: [{ id: "a-1", name: "Новый файл" }] });
    act(() => FakeWS.instances[0].onmessage?.(msg({ type: "artifact:created", task_id: "2026-10-30-T1" })));
    expect(await screen.findByRole("link", { name: /Новый файл/ })).toBeInTheDocument();
  });

  it("полный summary контракта доступен, даже если release-выжимка пуста", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done" }));
    vi.mocked(getTaskResult).mockResolvedValue({ task_id: "2026-10-30-T1", result: { summary: "Полный сохранённый ответ" } });
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    fireEvent.click(await screen.findByRole("tab", { name: "Результат" }));
    expect(await screen.findByText("Полный сохранённый ответ")).toBeInTheDocument();
  });
});

describe("Открытие карточки", () => {
  it("показывает название из списка, пока сервер загружает содержимое", async () => {
    const brief = mk({ title: "Название из списка" });
    let finish!: (t: Task) => void;
    vi.mocked(getTask).mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    const renderComposer = vi.fn((status: Task["status"]) => <span>{status}</span>);
    render(<TaskDetailPanel taskId={brief.id} tasks={[brief]} onSelect={() => {}} onClose={() => {}}
      renderComposer={renderComposer} />);
    expect(screen.getByRole("heading", { name: brief.title })).toBeInTheDocument();
    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.queryByRole("tablist")).toBeNull();
    expect(renderComposer).toHaveBeenLastCalledWith("in_progress");
    await act(async () => finish(mk({ title: "Актуальное название", status: "done" })));
    expect(renderComposer).toHaveBeenLastCalledWith("done");
    expect(screen.getByRole("heading", { name: "Актуальное название" })).toBeInTheDocument();
    expect(screen.getByRole("tablist")).toBeInTheDocument();
  });

  it("после сбоя показывает ошибку и позволяет сразу повторить загрузку", async () => {
    vi.mocked(getTask).mockRejectedValueOnce(new Error("503"));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[]} onSelect={() => {}} onClose={() => {}} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Не удалось загрузить задачу.");
    fireEvent.click(screen.getByRole("button", { name: "Повторить загрузку" }));
    expect(await screen.findByRole("heading", { name: /задача про шаги/i })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("404 не показывает данные списка и не запускает автоматический повтор", async () => {
    vi.useFakeTimers();
    try {
      vi.mocked(getTask).mockClear().mockRejectedValueOnce(Object.assign(new Error(), { status: 404 }));
      render(<TaskDetailPanel taskId={mk().id} tasks={[mk({title:"Устаревшее название"})]} onSelect={() => {}} onClose={() => {}} />);
      await act(async () => { await vi.advanceTimersByTimeAsync(11000); });
      expect(screen.getByRole("alert")).toHaveTextContent("Задача не найдена");
      expect(screen.queryByText("Устаревшее название")).toBeNull();
      expect(getTask).toHaveBeenCalledTimes(1);
    } finally { vi.useRealTimers(); }
  });

  it("прерывает зависший запрос карточки и показывает кнопку повтора", async () => {
    vi.useFakeTimers();
    try {
      vi.mocked(getTask).mockImplementationOnce((_id, options) => new Promise((_resolve, reject) => {
        options?.signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")));
      }));
      const brief = mk({status:"blocked", result:"Lease истекал 5 раз"});
      render(<TaskDetailPanel taskId={brief.id} tasks={[brief]} onSelect={() => {}} onClose={() => {}} />);
      await act(async () => { await vi.advanceTimersByTimeAsync(1500); });
      expect(screen.getByText(/Исполнитель несколько раз не подтвердил/)).toBeVisible();
      await act(async () => { await vi.advanceTimersByTimeAsync(6500); });
      expect(screen.getByRole("alert")).toHaveTextContent("Сервер не ответил");
      expect(screen.getByRole("button", { name: "Повторить загрузку" })).toBeInTheDocument();
      await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
      expect(screen.queryByRole("alert")).toBeNull();
      expect(screen.getByRole("tablist")).toBeVisible();
    } finally {
      vi.useRealTimers();
    }
  });

  it("ответ по предыдущей задаче не перезаписывает текущую карточку", async () => {
    let finishFirst!: (task: Task) => void;
    let firstSignal: AbortSignal | undefined;
    vi.mocked(getTask).mockImplementationOnce((_id, options) => {
      firstSignal = options?.signal;
      return new Promise((resolve) => { finishFirst = resolve; });
    }).mockResolvedValueOnce(mk({ id: "T2", text: "Вторая карточка" }));
    const props = { tasks: [], onSelect: () => {}, onClose: () => {} };
    const { rerender } = render(<TaskDetailPanel taskId="2026-10-30-T1" {...props} />);
    rerender(<TaskDetailPanel taskId="T2" {...props} />);
    expect(await screen.findByRole("heading", { name: "Вторая карточка" })).toBeInTheDocument();
    expect(firstSignal?.aborted).toBe(true);
    await act(async () => finishFirst(mk({ text: "Первая карточка" })));
    expect(screen.queryByRole("heading", { name: "Первая карточка" })).toBeNull();
    expect(screen.getByRole("heading", { name: "Вторая карточка" })).toBeInTheDocument();
  });
});

describe("TaskDetailPanel — очистка чата исполнения после готового ответа (T331)", () => {
  it("живой шаг агента виден во время решения и исчезает по agent:steps-clear", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    // панель загрузила задачу
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();

    const ws = FakeWS.instances[0];
    // агент пишет промежуточную мысль — она видна
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 промежуточная мысль" })));
    await flushSteps();
    // T4041: сырые строки в чат не льются — панель активности показывает
    // текущий шаг свёрнутой строкой (без эмодзи-префикса)
    expect(screen.getByTestId("agent-activity")).toBeInTheDocument();
    expect(screen.getByText("промежуточная мысль")).toBeInTheDocument();

    // задача завершена: сервер архивировал лог и прислал очистку
    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "2026-10-30-T1" })));
    await flushSteps();
    expect(screen.queryByText("промежуточная мысль")).not.toBeInTheDocument();
    expect(screen.getByText(/Ждём первый шаг агента/)).toBeInTheDocument();
  });

  it("чужая задача: agent:steps-clear другой задачи не трогает текущие шаги", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "🔧 bash: ls" })));
    await flushSteps();
    // T423/T4041: текущий шаг панели — свёрнутая строка «инструмент · суть»
    expect(screen.getByText("bash · ls")).toBeInTheDocument();
    // кубик инструментального шага присутствует в стене
    expect(document.querySelector(".aa-cube--tool")).not.toBeNull();

    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "другая-задача" })));
    await flushSteps();
    expect(screen.getByText("bash · ls")).toBeInTheDocument();
  });
});

// Регрессия T664: в решённой (done/dropped) задаче чат показывает только
// переписку. Остаточные записи живого лога (отчёт о потреблении «Окно
// прогона…», служебные строки после release) в чате не отображаются;
// у blocked задачи лог остаётся — владельцу нужен контекст (T331).
describe("TaskDetailPanel — решённая задача без шагов лога (T664)", () => {
  const residualLog = [
    "Окно прогона (claude): 10.11 20:37:59 → 20:43:25",
    "| claude | AgentLLM-big | 124 | 10.9M | 52k | 0 |",
  ].join("\n");

  it("у done-задачи строки живого лога в чате не показываются", async () => {
    vi.mocked(getTaskLog).mockResolvedValue({ id: "t1", log: residualLog });
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "done", result: "готово",
      notes: ["2026-10-30T09:05:00: итоговый отчёт агента"],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    // A1 (T967, Фаза A): завершённая задача открывается на вкладке «Результат»
    expect(await screen.findByText("готово")).toBeInTheDocument();
    // переписка с итоговой заметкой — на вкладке «Диалог»
    await act(async () => screen.getByRole("tab", { name: "Диалог" }).click());
    expect(await screen.findByText(/итоговый отчёт агента/)).toBeInTheDocument();
    expect(screen.queryByText(/Окно прогона/)).not.toBeInTheDocument();
    expect(screen.queryByText(/AgentLLM-big/)).not.toBeInTheDocument();
  });

  it("у blocked-задачи панель активности показывает последний шаг (контекст)", async () => {
    vi.mocked(getTaskLog).mockResolvedValue({ id: "t1", log: "🔧 Bash: ls" });
    vi.mocked(getTask).mockResolvedValue(mk({ status: "blocked" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText("Bash · ls")).toBeInTheDocument();
  });
});

// T4041: сырые строки лога в чате не показываются — панель активности
// считает по буферу счётчики и показывает текущий шаг; детали свёрнуты.
describe("TaskDetailPanel — лог в панели активности (T4041)", () => {
  it("исторический лог: панель показывает счётчик шагов и последний шаг, в чате строк нет", async () => {
    const lines = Array.from({ length: 15 }, (_, i) => `шаг ${i}`).join("\n");
    vi.mocked(getTaskLog).mockResolvedValue({ id: "t1", log: lines });
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    const widget = await screen.findByTestId("agent-activity");
    expect(widget).toHaveTextContent("шагов 15");
    expect(widget).toHaveTextContent("шаг 14");
    // стена кубиков: по кубику на шаг
    expect(widget.querySelectorAll(".aa-cube").length).toBe(15);
    // строки лога в чате нет: детали панели свёрнуты по умолчанию
    expect(screen.queryByText("шаг 4")).not.toBeInTheDocument();
  });

  it("живой стрим: буфер хранит хвост, панель показывает последний шаг, детали раскрываются", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    for (let i = 0; i < 15; i++) {
      act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: `живой шаг ${i}` })));
    }
    await flushSteps();
    const widget = screen.getByTestId("agent-activity");
    expect(widget).toHaveTextContent("живой шаг 14");
    // стена кубиков растёт вместе с буфером; на живом прогоне стена «дышит»
    expect(widget.querySelectorAll(".aa-cube").length).toBe(15);
    expect(widget.querySelector(".aa-cubes--live")).not.toBeNull();
    // темп работы: гистограмма из 24 столбиков (живой прогон с метками времени)
    expect(widget.querySelectorAll(".aa-pace-bar").length).toBe(24);
    // детали свёрнуты: сырых строк в чате нет
    expect(screen.queryByText("живой шаг 4")).not.toBeInTheDocument();
    // раскрытие — последние 12 шагов буфера
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.getByText("живой шаг 3")).toBeInTheDocument();
    expect(screen.queryByText("живой шаг 2")).not.toBeInTheDocument();
  });
});


describe("TaskDetailPanel — пачка WS-шагов рендерится одним кадром (T442)", () => {
  it("несколько agent:step залпом: панель активности видит все, дубли отброшены", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    // пачка: три разных шага + повтор последнего (дедуп) — синхронно, без рендера
    act(() => {
      ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 шаг 1" }));
      ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 шаг 2" }));
      ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 шаг 3" }));
      ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 шаг 3" }));
    });
    await flushSteps();
    // T4041: шаги видны в деталях панели активности
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.getByText("💭 шаг 1")).toBeInTheDocument();
    expect(screen.getByText("💭 шаг 2")).toBeInTheDocument();
    // шаг 3 встречается один раз — дубль отброшен буфером
    expect(screen.getAllByText("💭 шаг 3")).toHaveLength(1);
    // кубики мысли — по одному на шаг, дубль в стену не попал
    const wall = screen.getByTestId("agent-activity");
    expect(wall.querySelectorAll(".aa-cube--thought").length).toBe(3);
  });
});
describe("TaskDetailPanel — липкая автопрокрутка живого стрима (T354)", () => {
  // jsdom не считает геометрию: подменяем её вручную (высота 1000, окно 200).
  // scrollTop управляется моком — присвоение НЕ рассылает scroll-событие,
  // поэтому позиция читателя фиксируется только явным dispatchEvent("scroll"),
  // как и в браузере: onScroll слушает действия читателя, а не рост контента.
  const mockGeometry = () => {
    const el = document.querySelector("aside .overflow-auto") as HTMLElement;
    expect(el).toBeTruthy();
    let top = 0;
    const setScrollTop = vi.fn((v: number) => { top = v; });
    Object.defineProperty(el, "scrollTop", { get: () => top, set: setScrollTop });
    Object.defineProperty(el, "scrollHeight", { get: () => 1000 });
    Object.defineProperty(el, "clientHeight", { get: () => 200 });
    return { el, setScrollTop, setTop: (v: number) => { top = v; } };
  };

  it("панель только открыли — первый живой шаг подтягивает к стриму (уточнение 08:56)", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    // читатель ещё не прокручивал: панель открыта сверху, но стрим следует
    const { setScrollTop } = mockGeometry();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 первый шаг" })));
    await flushSteps();
    expect(screen.getByText("первый шаг")).toBeInTheDocument();
    expect(setScrollTop).toHaveBeenCalledWith(1000);
  });

  it("читатель отмотал вверх — позицию не дёргаем; вернулся к низу — снова следует", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const { el, setScrollTop, setTop } = mockGeometry();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 шаг у низа" })));
    await flushSteps();
    expect(setScrollTop).toHaveBeenCalledWith(1000);

    // читатель отмотал вверх перечитывать (дистанция до низа 800px > 80)
    setScrollTop.mockClear();
    setTop(0);
    act(() => el.dispatchEvent(new Event("scroll")));
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 мысль при чтении сверху" })));
    await flushSteps();
    expect(screen.getByText("мысль при чтении сверху")).toBeInTheDocument();
    expect(setScrollTop).not.toHaveBeenCalled();

    // вернулся к низу (дистанция 50px < 80) — прилипание восстанавливается,
    // в т.ч. на высоком шаге: дистанция меряется ДО его рендера (бага T354)
    setTop(950);
    act(() => el.dispatchEvent(new Event("scroll")));
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 снова у низа" })));
    await flushSteps();
    expect(setScrollTop).toHaveBeenCalledWith(1000);
  });

  it("статическое содержимое (итог/заметки/история) прокрутку не трогает", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const { el, setScrollTop } = mockGeometry();
    const ws = FakeWS.instances[0];
    // обновление задачи с историческим логом (строки без времени) — не
    // скроллит; автопрыжка T630 нет, т.к. результата у задачи нет
    act(() => ws.onmessage?.(msg({
      type: "task:updated",
      task: mk({ status: "done", log: "историческая строка лога" }),
    })));
    expect(setScrollTop).not.toHaveBeenCalled();
    // живых шагов не было — контейнер на месте, событие прокрутки молчит
    expect(el).toBeTruthy();
  });
});



// Флоу workflow на дочерней задаче (T413): этапы-подзадачи живут у родителя,
// поэтому на дочерней панель запрашивает граф родительского процесса
// (listStages(parent)); блок-цепочка из шапки убран по уточнению владельца.
describe("TaskDetailPanel — флоу workflow на дочерней (T413)", () => {
  const parent = mk({ id: "P1", text: "родительская задача", children: ["S1", "S2"] });
  const s1 = mk({ id: "S1", text: "этап один", parent: "P1" });
  const s2 = mk({ id: "S2", text: "этап два", parent: "P1" });

  it("на дочерней задаче флоу запрашивается у родителя, её узел выделен", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "P1",
      stages: [{ id: "S1", name: "аудит", status: "in_progress", deps: [], ready: true }],
    });
    vi.mocked(getTask).mockResolvedValue(s1);
    const { container } = render(
      <TaskDetailPanel taskId="S1" tasks={[parent, s1, s2]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/этап один/i)).toBeInTheDocument();
    // A1 (T967, Фаза A): флоу этапов переехал на вкладку «Этапы»
    await act(async () => screen.getByRole("tab", { name: "Этапы" }).click());
    expect(await screen.findByText(/Этапы workflow/)).toBeInTheDocument();
    // граф этапов загружен по id родителя, а не самой дочерней
    expect(vi.mocked(listStages)).toHaveBeenCalledWith("P1");
    // и панель флоу реально отрисована (заголовок со счётчиком)
    // T413: узел открытой задачи выделен цветом — акцентная рамка 2px
    const rects = Array.from(container.querySelectorAll("rect"));
    expect(
      rects.some((r) => r.getAttribute("stroke-width") === "2"
        && (r.getAttribute("class") || "").includes("text-accent")),
    ).toBe(true);
  });

  it("на родительской задаче флоу по её id, без выделения узлов", async () => {
    vi.mocked(listStages).mockResolvedValue({
      task_id: "P1",
      stages: [
        { id: "S1", name: "аудит", status: "in_progress", deps: [], ready: true },
        { id: "S2", name: "сборка", status: "open", deps: ["аудит"], ready: false },
      ],
    });
    vi.mocked(getTask).mockResolvedValue(parent);
    const { container } = render(
      <TaskDetailPanel taskId="P1" tasks={[parent, s1, s2]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/родительская задача/i)).toBeInTheDocument();
    // A1 (T967, Фаза A): флоу этапов переехал на вкладку «Этапы»
    await act(async () => screen.getByRole("tab", { name: "Этапы" }).click());
    expect(vi.mocked(listStages)).toHaveBeenCalledWith("P1");
    // id родителя не совпадает ни с одним этапом — выделенных узлов нет
    const rects = Array.from(container.querySelectorAll("rect"));
    expect(
      rects.some((r) => r.getAttribute("stroke-width") === "2"
        && (r.getAttribute("class") || "").includes("text-accent")),
    ).toBe(false);
  });
});

describe("TaskDetailPanel — чип вызова инструмента (T423)", () => {
  const toolArgs = Object.fromEntries([
    ["command", "rmdir state/runtime/service.lock"],
    ["description", "Освободить service.lock"],
  ]);
  const toolLine = "🔧 Bash: " + JSON.stringify(toolArgs);

  it("JSON-аргументы показываются сутью: команда + description-подсказка", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: toolLine })));
    await flushSteps();
    // T4041: чип инструмента — в деталях панели активности
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.getByText("Bash")).toBeInTheDocument();
    expect(screen.getByText("rmdir state/runtime/service.lock")).toBeInTheDocument();
    // description — подсказкой, сырого JSON в строке нет
    expect(screen.getByText(/— Освободить service.lock/)).toBeInTheDocument();
    expect(screen.queryByText(/"command"/)).not.toBeInTheDocument();
  });

  it("клик по чипу раскрывает полный вызов, повторный — сворачивает", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: toolLine })));
    await flushSteps();
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.queryByText(/"description"/)).not.toBeInTheDocument();
    const chip = screen.getByText("Bash").closest("span") as HTMLElement;
    act(() => chip.click());
    expect(screen.getByText(/"description": "Освободить service.lock"/)).toBeInTheDocument();
    act(() => chip.click());
    expect(screen.queryByText(/"description": "Освободить service.lock"/)).not.toBeInTheDocument();
  });

  it("усечённый JSON: показывается команда без шелухи «" + '"' + "command" + '": "', async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    const truncated = "🔧 Bash: " + String.fromCharCode(123) + '"command": "curl -s http://127.0.0.1:8700/api/health …';
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: truncated })));
    await flushSteps();
    // T4041: чип инструмента — в деталях панели активности
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.getByText("Bash")).toBeInTheDocument();
    expect(screen.getAllByText(/curl -s http:\/\/127\.0\.0\.1:8700/).length).toBeGreaterThan(0);
    // шелуха ключа в чипе не показывается (уточнение владельца 04.11)
    expect(screen.queryByText(/"command"/)).not.toBeInTheDocument();
  });

  it("полный сырой JSON (старый формат стрима): только значение command, без имени ключа", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    const raw = "🔧 Bash: " + String.fromCharCode(123) + '"command": "pwd; ls -d state/runtime", "description": "Проверить лок"}';
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: raw })));
    await flushSteps();
    // T4041: чип инструмента — в деталях панели активности
    fireEvent.click(screen.getByRole("button", { name: /последние шаги/ }));
    expect(screen.getByText("Bash")).toBeInTheDocument();
    expect(screen.getByText("pwd; ls -d state/runtime")).toBeInTheDocument();
    expect(screen.queryByText(/"command"/)).not.toBeInTheDocument();
  });
});

describe("TaskDetailPanel — оптимистичное уточнение (T442, третий раунд)", () => {
  it("task:note-optimistic показывает текст сразу с пометкой «отправляется…»", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "поправь ещё шапку" },
      }));
    });
    expect(screen.getByText(/поправь ещё шапку/)).toBeInTheDocument();
    expect(screen.getByText(/отправляется/)).toBeInTheDocument();
  });

  it("task:note-optimistic-failed убирает неотправленное уточнение из чата", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "не пройдёт" },
      }));
    });
    expect(screen.getByText(/не пройдёт/)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic-failed", {
        detail: { id: "2026-10-30-T1", text: "не пройдёт" },
      }));
    });
    expect(screen.queryByText(/не пройдёт/)).not.toBeInTheDocument();
  });

  it("подтверждение сервером (карточка с этим текстом в notes) снимает пометку «отправляется…»", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "сервер подтвердил меня" },
      }));
    });
    expect(screen.getByText(/отправляется/)).toBeInTheDocument();
    // сервер прислал свежую карточку: уточнение уже в notes
    act(() => {
      FakeWS.instances[0].onmessage?.(msg({
        type: "task:status", task_id: "2026-10-30-T1",
        task: mk({ updated: "2026-10-30T09:01:00",
                   notes: ["2026-10-30T09:01:00: сервер подтвердил меня"] }),
      }));
    });
    expect(screen.getByText(/сервер подтвердил меня/)).toBeInTheDocument();
    expect(screen.queryByText(/отправляется/)).not.toBeInTheDocument();
  });
});

describe("TaskDetailPanel — оптимистичное уточнение (T442, третий раунд)", () => {
  it("task:note-optimistic показывает текст сразу с пометкой «отправляется…»", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "поправь ещё шапку" },
      }));
    });
    expect(screen.getByText(/поправь ещё шапку/)).toBeInTheDocument();
    expect(screen.getByText(/отправляется/)).toBeInTheDocument();
  });

  it("task:note-optimistic-failed убирает неотправленное уточнение из чата", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "не пройдёт" },
      }));
    });
    expect(screen.getByText(/не пройдёт/)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic-failed", {
        detail: { id: "2026-10-30-T1", text: "не пройдёт" },
      }));
    });
    expect(screen.queryByText(/не пройдёт/)).not.toBeInTheDocument();
  });

  it("подтверждение сервером (карточка с этим текстом в notes) снимает пометку «отправляется…»", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "сервер подтвердил меня" },
      }));
    });
    expect(screen.getByText(/отправляется/)).toBeInTheDocument();
    // сервер прислал свежую карточку: уточнение уже в notes
    act(() => {
      FakeWS.instances[0].onmessage?.(msg({
        type: "task:status", task_id: "2026-10-30-T1",
        task: mk({ updated: "2026-10-30T09:01:00",
                   notes: ["2026-10-30T09:01:00: сервер подтвердил меня"] }),
      }));
    });
    expect(screen.getByText(/сервер подтвердил меня/)).toBeInTheDocument();
    expect(screen.queryByText(/отправляется/)).not.toBeInTheDocument();
  });
});

// T630: быстрая навигация к результату в длинных чатах — автопрыжок к итогу
// при открытии решённой задачи (done/blocked с результатом), плавающие
// кнопки «⬇ К ответу» (итог вне экрана) и «↑ В начало» (отмотали вниз).
describe("TaskDetailPanel — переход к результату (T630)", () => {
  const mockGeometry = () => {
    const el = document.querySelector("aside .overflow-auto") as HTMLElement;
    expect(el).toBeTruthy();
    let top = 0;
    const setScrollTop = vi.fn((v: number) => { top = v; });
    Object.defineProperty(el, "scrollTop", { get: () => top, set: setScrollTop });
    Object.defineProperty(el, "scrollHeight", { get: () => 2000 });
    Object.defineProperty(el, "clientHeight", { get: () => 200 });
    return { el, setScrollTop, setTop: (v: number) => { top = v; } };
  };

  it("у решённой задачи с результатом видна кнопка «⬇ К ответу»", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог работы" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    // в jsdom-геометрии итог всегда «вне экрана» — кнопка видна
    expect(await screen.findByText("⬇ К ответу")).toBeInTheDocument();
  });

  it("клик «⬇ К ответу» скроллит контейнер к блоку итога", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог работы" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    const jumpToResult = await screen.findByRole("button", { name: "⬇ К ответу" });
    const { setScrollTop, setTop } = mockGeometry();
    setTop(500);
    act(() => jumpToResult.click());
    // jsdom-геометрия нулевая: top = 0 - 0 + 500 - 8
    expect(setScrollTop).toHaveBeenCalledWith(492);
  });

  it("автопрыжок: завершение открытой задачи прокручивает панель к итогу", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    const { setScrollTop, setTop } = mockGeometry();
    setTop(300);
    act(() => ws.onmessage?.(msg({
      type: "task:status", task_id: "2026-10-30-T1",
      task: mk({ status: "done", result: "итог работы", updated: "2026-10-30T09:05:00" }),
    })));
    expect(setScrollTop).toHaveBeenCalledWith(292);
  });

  it("у решающейся задачи кнопок перехода нет — работает стрим-скролл", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    expect(screen.queryByText("⬇ К ответу")).not.toBeInTheDocument();
    expect(screen.queryByText("↑ В начало")).not.toBeInTheDocument();
  });

  it("«↑ В начало» появляется после прокрутки вниз и возвращает наверх", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const { el, setScrollTop, setTop } = mockGeometry();
    setTop(700);
    act(() => el.dispatchEvent(new Event("scroll")));
    expect(await screen.findByText("↑ В начало")).toBeInTheDocument();
    act(() => screen.getByText("↑ В начало").click());
    expect(setScrollTop).toHaveBeenCalledWith(0);
  });

  // 2026-11-18-T1163: «⬇ Вниз» — быстрый переход к последним сообщениям
  // очень длинного чата (парная к «↑ В начало» кнопка).
  it("«⬇ Вниз» появляется, когда до низа чата больше 400px, и скроллит к последним сообщениям", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const { el, setScrollTop, setTop } = mockGeometry();
    setTop(700);
    act(() => el.dispatchEvent(new Event("scroll")));
    expect(await screen.findByText("⬇ Вниз")).toBeInTheDocument();
    act(() => screen.getByText("⬇ Вниз").click());
    // клик = прокрутка в самый низ контейнера
    expect(setScrollTop).toHaveBeenCalledWith(2000);
  });

  it("«⬇ Вниз» скрыта у низа чата и не показывается без прокрутки", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const { el, setTop } = mockGeometry();
    // jsdom-геометрия без мока нулевая — кнопки не показываются вовсе
    expect(screen.queryByText("⬇ Вниз")).not.toBeInTheDocument();
    setTop(1700); // scrollHeight 2000 - 200 - 1700 = 100 < 400 — у низа
    act(() => el.dispatchEvent(new Event("scroll")));
    // «↑ В начало» при этом видна (1700 > 600), «⬇ Вниз» — нет
    expect(screen.getByText("↑ В начало")).toBeInTheDocument();
    expect(screen.queryByText("⬇ Вниз")).not.toBeInTheDocument();
  });

  // Уточнение владельца 09.11: финальный отчёт прилетает заметкой ПОСЛЕ
  // agent:done — чат дорастает и сдвигает итог вниз. Панель обязана
  // докручиваться к нему, пока контент устаканивается.
  it("докрутка: отчёт-заметка после завершения снова ведёт панель к итогу", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    const { setScrollTop, setTop } = mockGeometry();
    setTop(300);
    act(() => ws.onmessage?.(msg({
      type: "task:status", task_id: "2026-10-30-T1",
      task: mk({ status: "done", result: "итог работы", updated: "2026-10-30T09:05:00" }),
    })));
    expect(setScrollTop).toHaveBeenCalledWith(292);
    const afterDone = setScrollTop.mock.calls.length;
    // отчёт-заметка догоняет (task:updated с заметкой) — новый прыжок к итогу
    act(() => ws.onmessage?.(msg({
      type: "task:updated",
      task: { ...mk({ status: "done", result: "итог работы", updated: "2026-10-30T09:05:05" }),
        notes: ["2026-10-30T09:05:04: полный отчёт агента"] },
    })));
    const afterNote = setScrollTop.mock.calls.length;
    expect(afterNote).toBeGreaterThan(afterDone);
  });

  it("ручной скролл читателя в окне докрутки прекращает автопрыжки", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    const { el, setScrollTop, setTop } = mockGeometry();
    setTop(300);
    act(() => ws.onmessage?.(msg({
      type: "task:status", task_id: "2026-10-30-T1",
      task: mk({ status: "done", result: "итог работы", updated: "2026-10-30T09:05:00" }),
    })));
    expect(setScrollTop.mock.calls.length).toBeGreaterThan(0);
    const afterDone = setScrollTop.mock.calls.length;
    // читатель сам крутит колесо — дальше панель его не дёргает
    act(() => el.dispatchEvent(new Event("wheel")));
    act(() => ws.onmessage?.(msg({
      type: "task:updated",
      task: { ...mk({ status: "done", result: "итог работы", updated: "2026-10-30T09:05:05" }),
        notes: ["2026-10-30T09:05:04: полный отчёт агента"] },
    })));
    const afterNote = setScrollTop.mock.calls.length;
    expect(afterNote).toBe(afterDone);
  });
});


describe("TaskDetailPanel — серверная подгрузка старых сообщений чата (T657)", () => {
  beforeEach(() => {
    vi.mocked(getTaskNotes).mockReset();
  });

  it("показывает N последних сообщений и добирает старые по кнопке", async () => {
    // сервер: всего 6 заметок, панель запросила окно последних 2
    vi.mocked(getTask).mockResolvedValue(mk({
      notes: ["2026-11-10T10:04:00: пятое сообщение", "2026-11-10T10:05:00: шестое сообщение"],
      notes_offset: 4,
      notes_total: 6,
    }));
    vi.mocked(getTaskNotes).mockResolvedValue({
      ok: true, task_id: "2026-10-30-T1",
      notes: ["2026-11-10T10:02:00: третье сообщение", "2026-11-10T10:03:00: четвёртое сообщение"],
      offset: 2, total: 6, has_more: true,
    });
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    // окно: последние два сообщения видны, кнопка обещает предыдущие
    expect(await screen.findByText(/шестое сообщение/)).toBeInTheDocument();
    expect(screen.queryByText(/третье сообщение/)).not.toBeInTheDocument();
    const btn = screen.getByRole("button", { name: /Загрузить предыдущие 4 из 4 старых сообщений/ });
    await act(async () => { btn.click(); });
    // чанк подклеен сверху: старые видны, кнопка пересчитана (осталось 2)
    expect(await screen.findByText(/третье сообщение/)).toBeInTheDocument();
    expect(screen.getByText(/четвёртое сообщение/)).toBeInTheDocument();
    expect(screen.getByText(/шестое сообщение/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Загрузить предыдущие 2 из 2 старых сообщений/ })).toBeInTheDocument();
    expect(getTaskNotes).toHaveBeenCalledWith("2026-10-30-T1", 4, 40);
  });

  it("без notes_offset кнопки подгрузки нет (маленький чат)", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      notes: ["2026-11-10T10:00:00: единственное сообщение"],
      notes_offset: 0,
      notes_total: 1,
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/единственное сообщение/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Загрузить предыдущие/ })).not.toBeInTheDocument();
  });
});


describe("TaskDetailPanel — цель и рамка из intent (assistant-012)", () => {
  it("показывает цель, требования и ограничения intent-карточки", async () => {
    // панель читает карточку через getTask, а не проп tasks
    vi.mocked(getTask).mockResolvedValue(mk({
      intent: { mode: "execute", goal: "починить отчёт",
        requirements: ["вывод проверяем по ссылке"], constraints: ["не коммитить"] },
    }) as Task);
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText("🎯 Цель и рамка")).toBeInTheDocument();
    expect(screen.getByText("починить отчёт")).toBeInTheDocument();
    expect(screen.getByText(/вывод проверяем по ссылке/)).toBeInTheDocument();
    expect(screen.getByText(/не коммитить/)).toBeInTheDocument();
  });

  it("без intent блока нет", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    expect(screen.queryByText("🎯 Цель и рамка")).not.toBeInTheDocument();
  });
});

describe("TaskDetailPanel — реестр и сохранение позиции чтения", () => {
  // Уточнение владельца 14.11 17:54: вкладка «Реестр» — только у задач со
  // скилом Дежурство (конфигурация доп. вкладок — ui/extraTabs.ts).
  const open = async (extra = {}) => {
    vi.mocked(getTask).mockResolvedValue(mk({ skill: "дежурство-oms-duty", ...extra }));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
      onSelect={() => {}} onClose={() => {}} />);
    // задача загрузилась: панель задачи отрисована (таббар появляется только
    // после загрузки task; текст задачи может быть кастомным — не по нему)
    await screen.findByRole("tablist");
  };
  const update = (extra: Partial<Task>) => {
    act(() => FakeWS.instances[0].onmessage?.(msg({
      type: "task:updated", task: mk({ skill: "дежурство-oms-duty", updated: "2026-11-13T10:00:00", ...extra }),
    })));
  };

  it("вкладка «Реестр» доступна, даже когда реестр за пределами окна чата из 120 событий", async () => {
    await open({ notes: ["Реестр дежурства\n[registry:duty]",
      ...Array.from({ length: 130 }, (_, i) => `Сообщение ${i}`)] });
    // уточнение 14.11 17:23: реестр не рендерится в чате — только вкладкой
    expect(screen.queryByText(/Реестр дежурства/)).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "🧵 Реестр" })).toBeInTheDocument();
    await act(async () => screen.getByRole("tab", { name: "🧵 Реестр" }).click());
    // вкладка полноразмерная: виджет реестра отрисован целиком
    expect(await screen.findByText(/🔴 Активные/)).toBeInTheDocument();
  });

  it("threads-блок без registry_tag открывает вкладку «Реестр»; без реестра вкладки нет", async () => {
    await open();
    expect(screen.queryByRole("tab", { name: "🧵 Реестр" })).not.toBeInTheDocument();
    update({ notes: ["```threads\n{\"threads\":[]}\n```"] });
    expect(screen.getByRole("tab", { name: "🧵 Реестр" })).toBeInTheDocument();
  });

  it("WS заменяет реестр, сохраняя DOM соседнего сообщения", async () => {
    await open({ notes: ["Старый реестр\n[registry:duty]", "Читаемое сообщение"] });
    const reading = screen.getByText(/Читаемое сообщение/);
    update({ brief: true, notes_count: 2,
      notes_tail: ["Новый реестр\n[registry:duty]"], notes: [] });
    // в чате — компактный переход на вкладку, а не текст заметки-реестра
    expect(screen.queryByText(/Старый реестр/)).not.toBeInTheDocument();
    expect(
      screen.getAllByTitle("Открыть реестр тредов на вкладке «Реестр»").length,
    ).toBeGreaterThan(0);
    expect(screen.getByText(/Читаемое сообщение/)).toBe(reading);
  });

  // Уточнение владельца 14.11 17:54: у задачи без скила Дежурство вкладки
  // «Реестр» нет, а блок реестра остаётся в чате обычной заметкой (без stub).
  it("без скила Дежурство вкладки «Реестр» нет, threads-блок виден в чате", async () => {
    await open({ skill: undefined, notes: ["Реестр не дежурства\n[registry:other]"] });
    expect(screen.queryByRole("tab", { name: "🧵 Реестр" })).not.toBeInTheDocument();
    expect(screen.getByText(/Реестр не дежурства/)).toBeInTheDocument();
    expect(screen.queryByTitle("Открыть реестр тредов на вкладке «Реестр»")).not.toBeInTheDocument();
  });

  it("у задачи с чужим скилом вкладки «Реестр» тоже нет", async () => {
    await open({ skill: "chatzone", notes: ["Реестр чатзона\n[registry:personal]"] });
    expect(screen.queryByRole("tab", { name: "🧵 Реестр" })).not.toBeInTheDocument();
    expect(screen.getByText(/Реестр чатзона/)).toBeInTheDocument();
  });

  it("полная карточка с тем же notes_offset обновляет заметки", async () => {
    await open({ notes_offset: 4, notes: ["Старое сообщение"] });
    update({ notes_offset: 4, notes: ["Свежее сообщение"] });
    expect(screen.queryByText(/Старое сообщение/)).not.toBeInTheDocument();
    expect(screen.getByText(/Свежее сообщение/)).toBeInTheDocument();
  });

  it("новое сообщение не вытесняет начало уже открытого окна чата", async () => {
    const notes = Array.from({ length: 130 }, (_, i) => `Сообщение ${i}`);
    await open({ notes });
    const reading = screen.getByText("💬 Сообщение 10");
    update({ notes: [...notes, "Новое сообщение"] });
    expect(screen.getByText("💬 Сообщение 10")).toBe(reading);
    expect(screen.getByText("💬 Новое сообщение")).toBeInTheDocument();
  });

  it("описание задачи — отдельной вкладкой вместо кнопки (уточнение 14.11 17:25)", async () => {
    await open({ text: "задача про шаги\n\n- пункт описания один\n- пункт описания два" });
    // кнопки «Описание» в строке действий больше нет
    expect(screen.queryByRole("button", { name: "📄 Описание" })).not.toBeInTheDocument();
    // вкладка есть и показывает полное описание с рендером Markdown
    await act(async () => screen.getByRole("tab", { name: "📄 Описание" }).click());
    expect(screen.getByText("пункт описания один")).toBeInTheDocument();
    expect(screen.getByText("пункт описания два")).toBeInTheDocument();
  });

  it("во вкладке «Описание» — только описание, без секции Уточнений (уточнение 14.11 17:55)", async () => {
    await open({
      text: "описание задачи T967\n\n## Уточнения\n- 17:55: Во вкладке Описание - должно быть только описание задачи.",
    });
    await act(async () => screen.getByRole("tab", { name: "📄 Описание" }).click());
    // только описание (capFirst поднимает первую букву); текст есть и в шапке,
    // поэтому getAllByText, а секции «## Уточнения» на вкладке нет
    expect(screen.getAllByText(/описание задачи T967/i).length).toBeGreaterThan(0);
    expect(screen.queryByText(/17:55: Во вкладке Описание/)).not.toBeInTheDocument();
  });

  it("первый живой шаг не уводит от начала длинной задачи", async () => {
    const height = vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(2000);
    const viewport = vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(200);
    try {
      await open();
      const el = document.querySelector("aside div.overflow-auto.p-4") as HTMLElement;
      const setTop = vi.spyOn(el, "scrollTop", "set");
      act(() => FakeWS.instances[0].onmessage?.(msg({
        type: "agent:step", task_id: "2026-10-30-T1", line: "Первый живой шаг",
      })));
      await flushSteps();
      expect(screen.getByText("Первый живой шаг")).toBeInTheDocument();
      expect(setTop).not.toHaveBeenCalled();
    } finally {
      height.mockRestore(); viewport.mockRestore();
    }
  });

  it("завершение задачи не прерывает чтение середины", async () => {
    await open();
    const el = document.querySelector("aside div.overflow-auto.p-4") as HTMLElement;
    Object.defineProperty(el, "scrollHeight", { get: () => 2000 });
    Object.defineProperty(el, "clientHeight", { get: () => 200 });
    el.scrollTop = 400;
    act(() => {
      el.dispatchEvent(new Event("scroll"));
      el.dispatchEvent(new Event("wheel"));
    });
    const setTop = vi.spyOn(el, "scrollTop", "set");
    update({ status: "done", result: "Готовый результат" });
    expect(screen.getByText("Готовый результат")).toBeInTheDocument();
    expect(setTop).not.toHaveBeenCalled();
  });

  it("чтение в 60 пикселях от низа не включает автопрокрутку", async () => {
    await open();
    const el = document.querySelector("aside div.overflow-auto.p-4") as HTMLElement;
    Object.defineProperty(el, "scrollHeight", { get: () => 1000 });
    Object.defineProperty(el, "clientHeight", { get: () => 200 });
    el.scrollTop = 740;
    act(() => el.dispatchEvent(new Event("scroll")));
    const setTop = vi.spyOn(el, "scrollTop", "set");
    act(() => FakeWS.instances[0].onmessage?.(msg({
      type: "agent:step", task_id: "2026-10-30-T1", line: "Шаг при чтении выше низа",
    })));
    await flushSteps();
    expect(setTop).not.toHaveBeenCalled();
  });

  it("кнопка В начало отключает следование до прихода scroll-события", async () => {
    await open();
    const el = document.querySelector("aside div.overflow-auto.p-4") as HTMLElement;
    Object.defineProperty(el, "scrollHeight", { get: () => 2000 });
    Object.defineProperty(el, "clientHeight", { get: () => 200 });
    el.scrollTop = 1800;
    act(() => el.dispatchEvent(new Event("scroll")));
    act(() => screen.getByRole("button", { name: "↑ В начало" }).click());
    const setTop = vi.spyOn(el, "scrollTop", "set");
    act(() => FakeWS.instances[0].onmessage?.(msg({
      type: "agent:step", task_id: "2026-10-30-T1", line: "Шаг после навигации",
    })));
    await flushSteps();
    expect(setTop).not.toHaveBeenCalled();
    expect(el.scrollTop).toBe(0);
  });
});

describe("TaskDetailPanel — блок стоимости под текстом задачи (T842)", () => {
  const zeroTokens = { requests: 0, input: 0, output: 0, cache_read: 0, cache_write: 0,
    model_s: 0, errors: 0, retries: 0, tool_calls: 0, cache_absent: 0 };

  it("блок «Стоимость и скорость» убран из шапки и живёт на вкладке «Журнал» (Фаза A, T967)", async () => {
    vi.mocked(getTaskCost).mockClear();
    vi.mocked(getTask).mockResolvedValue(mk({ history: [{ at: "2026-10-30T09:00:00", to: "in_progress", reason: "claim" }] }));
    vi.mocked(getTaskCost).mockResolvedValueOnce({
      ok: true, task_id: "2026-10-30-T1",
      time: { queue_s: 60, work_s: 100, model_s: 5, tool_and_other_s: 95, owner_wait_s: 1 },
      attempts: [],
      tokens: { ...zeroTokens, requests: 10, tool_calls: 2 },
      unknown: zeroTokens,
    });
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    // технический блок больше не отодвигает итог и чат (мастер-промпт §11.3)
    expect(screen.queryByText(/Стоимость и скорость/)).not.toBeInTheDocument();
    expect(getTaskCost).not.toHaveBeenCalled();
    await act(async () => screen.getByRole("tab", { name: "Журнал" }).click());
    expect(await screen.findByText(/Стоимость и скорость/)).toBeInTheDocument();
    expect(getTaskCost).toHaveBeenCalledTimes(1);
  });
});

// F001 (ревью T929): артефакты реестра результатов — ссылки на raw-контент;
// F002: без среза slice(-6) — кликабельны все артефакты, даже больше шести.
describe("TaskDetailPanel — ссылки артефактов (F001/F002, ревью T929)", () => {
  it.each([
    ["completed_unverified", "Завершено без подтверждённой независимой проверки"],
    ["verification_pending", "Проверка результата не завершена"],
    ["verified", "Независимое ревью текущей версии завершено"],
  ])("показывает состояние проверки %s рядом с результатом", async (outcome, label) => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "готово" }));
    vi.mocked(getTaskResult).mockResolvedValue({
      task_id: "2026-10-30-T1", meta: { version: 2 }, result: { outcome },
      verification: { required: "L2", achieved: "L3", verified: true,
        independent_review: outcome === "verified" },
    });
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk({ status: "done" })]}
      onSelect={() => {}} onClose={() => {}} />);
    expect(await screen.findByTestId("result-verification-state")).toHaveTextContent(label);
    expect(screen.getByText(/Формальные гейты: требуется L2/)).toBeInTheDocument();
  });

  it("связывает проверки с их файлами и различает отсутствие и повреждение материала", async () => {
    const id = "2026-10-30-T1";
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "Ответ готов" }));
    vi.mocked(getTaskResult).mockResolvedValue({
      task_id: id, result: { checks: [
        { name: "Локальный прогон", status: "passed", evidence_refs: ["a-1"] },
        { name: "Доставка", status: "pending" },
        { name: "Снимок", status: "failed", evidence_refs: ["a-2", "a-3"] },
      ] }, evidence: { artifacts: { "a-1": "intact", "a-2": "invalid", "a-3": "missing" } },
    });
    vi.mocked(getTaskArtifacts).mockResolvedValue({ artifacts: [
      { id: "a-1", name: "Протокол" }, { id: "a-2", name: "Снимок экрана" },
    ] });
    render(<TaskDetailPanel taskId={id} tasks={[mk({ status: "done" })]}
      onSelect={() => {}} onClose={() => {}} />);
    const section = await screen.findByRole("region", { name: "Проверки результата" });
    const link = await within(section).findByRole("link", { name: "Протокол" });
    expect(link).toHaveAttribute("href", "/api/tasks/" + id + "/artifacts/a-1?raw=1");
    expect(within(section).getAllByRole("link")).toHaveLength(1);
    expect(section).toHaveTextContent("Контрольная сумма совпала");
    expect(section).toHaveTextContent("Доставка · Ожидает проверки");
    expect(section).toHaveTextContent("Материалы не приложены");
    expect(section).toHaveTextContent("Целостность файла не подтверждена");
    expect(section).toHaveTextContent("Файл не зарегистрирован");
  });

  it("все артефакты — ссылки ?raw=1 в новой вкладке, включая 7-й и далее", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог работы" }));
    vi.mocked(getTaskResult).mockResolvedValue({
      meta: { version: 1 }, result: {},
    } as never);
    const art = (id: string, name: string) =>
      ({ id, type: "log", name, size: 10, version: 1 });
    vi.mocked(getTaskArtifacts).mockResolvedValue({
      artifacts: [
        art("a-1", "runtime-лог попытки"),
        art("a-2", "отчёт попытки"),
        art("a-3", "log-3"),
        art("a-4", "log-4"),
        art("a-5", "log-5"),
        art("a-6", "log-6"),
        art("a-7", "log-7"),
      ],
    });
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk({ status: "done" })]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/Актуальный результат — реестр/);
    const artLinks = screen
      .getAllByRole("link")
      .filter((l) => l.getAttribute("href")?.includes("/artifacts/"));
    expect(artLinks).toHaveLength(7);
    expect(artLinks[0]).toHaveAttribute(
      "href", "/api/tasks/2026-10-30-T1/artifacts/a-1?raw=1");
    expect(artLinks[6]).toHaveAttribute(
      "href", "/api/tasks/2026-10-30-T1/artifacts/a-7?raw=1");
    for (const l of artLinks) expect(l).toHaveAttribute("target", "_blank");
  });
});

// T961 (14.11, уточнение владельца): отправленное уточнение можно
// отредактировать — кнопка «✎» у заметок владельца, правка уходит PATCH-ем
// (editNote); заметки агента и заметки-реестры не редактируются.
describe("TaskDetailPanel — редактирование уточнения владельца (T961)", () => {
  const open = async (notes: string[], extra = {}) => {
    vi.mocked(getTask).mockResolvedValue(mk({ notes, ...extra }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    if (notes.length)
      await screen.findByText(new RegExp(notes[notes.length - 1].replace(/^\S+:\s*/, "").replace(/^\[агент\]\s*/, "").replace(/[[\]]/g, "\\$&")));
  };

  it("у уточнения владельца есть кнопка «✎», правка сохраняется через editNote", async () => {
    await open(["2026-10-30T09:05:00: Сделай фон темнее"]);
    const btn = screen.getByTitle("Редактировать уточнение");
    await act(async () => { btn.click(); });
    const ta = await screen.findByRole("textbox");
    expect(ta).toHaveValue("Сделай фон темнее");
    vi.mocked(editNote).mockResolvedValue(mk({
      notes: ["2026-10-30T09:05:00: Сделай фон темнее и зелёное (изменено 2026-10-30T10:00:00)"],
    }));
    fireEvent.change(ta, { target: { value: "Сделай фон темнее и зелёное" } });
    const save = screen.getByRole("button", { name: "Сохранить" });
    await act(async () => { fireEvent.click(save); });
    expect(editNote).toHaveBeenCalledWith("2026-10-30-T1", 0, "Сделай фон темнее и зелёное");
    expect(await screen.findByText(/темнее и зелёное \(изменено/)).toBeInTheDocument();
  });

  it("у заметки агента и заметки-реестра кнопки «✎» нет", async () => {
    await open([
      "2026-10-30T09:06:00: реестр дежурства [registry:duty]",
      "2026-10-30T09:05:00: [агент] отчёт по задаче",
    ]);
    expect(screen.queryByTitle("Редактировать уточнение")).not.toBeInTheDocument();
  });

  it("правка не доступна у неотправленного (оптимистичного) уточнения", async () => {
    await open([]);
    await act(async () => {
      window.dispatchEvent(new CustomEvent("task:note-optimistic", {
        detail: { id: "2026-10-30-T1", text: "ещё не отправлено" },
      }));
    });
    expect(await screen.findByText(/ещё не отправлено/)).toBeInTheDocument();
    expect(screen.queryByTitle("Редактировать уточнение")).not.toBeInTheDocument();
  });
});

// Фаза A (T967, 14.11): панель задачи по вкладкам — состав зависит от
// задачи (пустые не показываются), завершённая открывается на «Результате»,
// активная — на «Диалоге»; фильтр чата и действия результата.
describe("TaskDetailPanel — вкладки панели (Фаза A, T967)", () => {
  it("завершённая задача открывается на «Результате», итог виден сразу", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог работы" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/итог работы/)).toBeInTheDocument();
    expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("Результат");
  });

  it("активная задача открывается на «Диалоге»; пустых вкладок нет", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("Диалог");
    // пустые вкладки не показываются (мастер-промпт §11.1)
    expect(screen.queryByRole("tab", { name: "Результат" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "План" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Этапы" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Журнал" })).not.toBeInTheDocument();
  });

  it("задача дорешалась при открытой панели — вкладка сама переключается на результат", async () => {
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    act(() => FakeWS.instances[0].onmessage?.(msg({
      type: "task:status", task_id: "2026-10-30-T1",
      task: mk({ status: "done", result: "появился итог", updated: "2026-10-30T09:05:00" }),
    })));
    expect(await screen.findByText(/появился итог/)).toBeInTheDocument();
    expect(screen.getByRole("tab", { selected: true })).toHaveTextContent("Результат");
  });

  it("у задачи с планом есть вкладка «План» с пунктами", async () => {
    vi.mocked(getTask).mockResolvedValue(
      mk({ plan: [{ text: "прочитать знания", done: false }] }) as Task);
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    await act(async () => screen.getByRole("tab", { name: "План" }).click());
    // план раскрыт всегда (уточнение владельца T967, 14.11 17:14): пункт
    // виден и в подсветке «текущий шаг», и в полном списке вкладки
    expect(screen.getAllByText(/прочитать знания/).length).toBeGreaterThan(0);
  });

  // Уточнение владельца (T967, 14.11 17:14): план — отдельная вкладка,
  // раскрывается всегда: все пункты видны сразу, кнопки сворачивания нет.
  it("вкладка «План» раскрыта всегда: все пункты видны, кнопки «Показать» нет", async () => {
    vi.mocked(getTask).mockResolvedValue(
      mk({ plan: [
        { text: "первый пункт", done: true },
        { text: "второй пункт", done: false },
        { text: "третий пункт", done: false },
      ] }) as Task);
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/задача про шаги/i);
    await act(async () => screen.getByRole("tab", { name: "План" }).click());
    // все пункты видны сразу, без кликов по кнопкам раскрытия
    expect(screen.getByText("второй пункт")).toBeInTheDocument();
    expect(screen.getByText("третий пункт")).toBeInTheDocument();
    expect(screen.queryByText("Показать ▼")).not.toBeInTheDocument();
    expect(screen.queryByText(/пунктов скрыто/)).not.toBeInTheDocument();
  });

  // Уточнение владельца (T967, 14.11 17:10): «результат — это ответ по
  // задаче с темой Резюме». На вкладке «Результат» показываем финальный
  // ответ из чата (registry:final-answer), служебная обвязка и черновики
  // не видны; краткая выжимка release — свернутым блоком.
  it("на вкладке «Результат» — финальный ответ из чата, выжимка release свернута", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "done",
      result: "краткая выжимка исполнителя",
      notes: [
        "2026-11-14T16:20:00: [агент] промежуточный черновик\n\n## Резюме\n- черновик не ответ",
        "2026-11-14T16:39:41: [агент] [review] ✅ **Итоговый ответ** — задача выполнена.\n\n---\n\n# T1 — тема ответа\n\n## Резюме\n- пункт финального ответа\n\n[registry:final-answer]",
      ],
    }) as Task);
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    // ждём заголовок блока итога на вкладке «Результат»: сам текст ответа
    // есть и в заметке чата (вкладка «Диалог»), и она размонтируется при
    // автопереключении вкладки — искать по нему раньше времени ненадёжно
    await screen.findByText(/📌 Ответ по задаче/);
    // содержимое финального ответа видно сразу
    expect(screen.getByText(/пункт финального ответа/)).toBeInTheDocument();
    // служебная обвязка реестра и промежуточный черновик не показываются
    expect(screen.queryByText(/Итоговый ответ/)).not.toBeInTheDocument();
    expect(screen.queryByText(/черновик не ответ/)).not.toBeInTheDocument();
    // краткая выжимка release — в свёрнутом блоке, раскрывается по клику
    screen.getByText(/Краткая выжимка исполнителя/).click();
    expect(screen.getByText(/краткая выжимка исполнителя/)).toBeInTheDocument();
  });

  it("нет финального ответа в чате — показывается выжимка release как раньше", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог без ответа в чате" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/итог без ответа в чате/)).toBeInTheDocument();
    expect(screen.queryByText(/Краткая выжимка исполнителя/)).not.toBeInTheDocument();
  });
});

describe("TaskDetailPanel — фильтр чата: сообщения vs ход работы (A5, T967)", () => {
  it("отделяет мои решения и уточнения от статуса, реестра и реплик агента", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({notes:[
      "Сохранить исходные файлы", "[решение] Вариант 2", "[объём] Только отчёт",
      "[агент] Проверяю", "[статус] Когда?", "[обсуждение] Обсудим",
      "Сводка [registry:test]", "[rework] Пересмотреть", "[отмена] Стоп"
    ]}));
    render(<TaskDetailPanel taskId={mk().id} tasks={[mk()]} onSelect={() => {}} onClose={() => {}}/>);
    const agent = await screen.findByText("Проверяю");
    expect(agent.closest(".speech-message")).toHaveTextContent("Ассистент");
    fireEvent.click(screen.getByRole("button", {name:"Мои уточнения"}));
    const chat = document.querySelector(".execution-chat")!;
    for (const text of ["Сохранить исходные", "Вариант 2", "Только отчёт"]) expect(chat).toHaveTextContent(text);
    for (const text of ["Проверяю","Когда?", "Обсудим", "Сводка", "Пересмотреть", "Стоп"]) expect(chat).not.toHaveTextContent(text);
    expect(chat.querySelectorAll(".speech-message")).toHaveLength(3);
    expect(screen.queryByTestId("agent-activity")).toBeNull();
  });

  it("«Сообщения» скрывают системные шаги, «Ход работы» показывает только их; шаги стрима в ленту не идут (T4041)", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      notes: ["2026-10-30T09:05:00: ✔ системный шаг из заметки"],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const ws = FakeWS.instances[0];
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 технический шаг" })));
    await flushSteps();
    // T4041: стрим-шаг в ленте чата не появляется — он в панели активности
    expect(screen.getByTestId("agent-activity")).toBeInTheDocument();
    expect(screen.getByText(/системный шаг из заметки/)).toBeInTheDocument();
    await act(async () => screen.getByRole("button", { name: "Сообщения" }).click());
    expect(screen.queryByText(/системный шаг из заметки/)).not.toBeInTheDocument();
    await act(async () => screen.getByRole("button", { name: "Ход работы" }).click());
    expect(screen.getByText(/системный шаг из заметки/)).toBeInTheDocument();
  });
});
describe("TaskDetailPanel — действия результата (A4, T967)", () => {
  it("«Копировать» кладёт результат в буфер обмена", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    vi.mocked(getTask).mockResolvedValue(mk({ status: "done", result: "итог для копирования" }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText(/итог для копирования/)).toBeInTheDocument();
    await act(async () => screen.getByTitle("Скопировать результат в буфер обмена").click());
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("итог для копирования"));
  });

  it("«Связанная задача» создаёт подзадачу с parent и открывает её", async () => {
    vi.spyOn(window, "prompt").mockReturnValue("продолжение работы");
    vi.mocked(createTask).mockResolvedValue(
      mk({ id: "2026-11-14-TNEW", text: "продолжение работы" }));
    vi.mocked(getTask).mockResolvedValue(
      mk({ status: "done", result: "итог работы" }));
    const onSelect = vi.fn();
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={onSelect} onClose={() => {}} />,
    );
    expect(await screen.findByText(/задача про шаги/i)).toBeInTheDocument();
    const related = await screen.findByRole("button", { name: "Связанная задача" });
    await act(async () => related.click());
    expect(createTask).toHaveBeenCalledWith(
      expect.objectContaining({ text: "продолжение работы", parent: "2026-10-30-T1" }));
    expect(onSelect).toHaveBeenCalledWith("2026-11-14-TNEW");
  });
});

describe("TaskDetailPanel — диалог «Требуется действие владельца» (R2, T1046)", () => {
  const clarify = JSON.stringify({
    title: "Нужны уточнения",
    questions: [
      {
        text: "Какой вариант?",
      },
    ],
  });
  const clarifyNote =
    "2026-11-16T15:00:00: [агент] Нужны уточнения\n\n```clarify\n" + clarify + "\n```";

  it("waits_owner с неотвеченной clarify открывает диалог с формой", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: [clarifyNote],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText("✋ Требуется действие владельца")).toBeInTheDocument();
    expect(screen.getAllByText(/Какой вариант\?/).length).toBeGreaterThan(0);
  });

  it("закрытие диалога крестом — форма останется доступной в чате", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: [clarifyNote],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText("✋ Требуется действие владельца");
    await act(async () => (await screen.findByTitle("Закрыть — форма останется доступной в чате")).click());
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
    expect(screen.getAllByText(/Какой вариант\?/).length).toBeGreaterThan(0);
    fireEvent.click(within(screen.getByRole("region", { name: "Причина остановки и следующий шаг" }))
      .getByRole("button", { name: "Ответить на вопросы" }));
    expect(await screen.findByText("✋ Требуется действие владельца")).toBeInTheDocument();
  });

  it("у waits_owner без неотвеченной формы диалога нет", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: ["2026-11-16T15:00:00: [агент] [review] Задача-ревью завершена блокировкой"],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/задача про шаги/i);
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });

  it("T1092: заметки агента поверх карточки («Итоговый ответ») форму не прячут", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: [
        clarifyNote,
        "2026-11-16T15:01:00: [агент] [review] Автоматическое ревью: создана задача R1",
        "2026-11-16T15:02:00: [агент] [review] ✅ **Итоговый ответ** — задача выполнена",
      ],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText("✋ Требуется действие владельца")).toBeInTheDocument();
    expect(screen.getAllByText(/Какой вариант\?/).length).toBeGreaterThan(0);
  });

  it("T1092: ответ владельца после карточки диалог не открывает", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: [clarifyNote, "2026-11-16T15:03:00: Ответы на уточнения: 1. Какой вариант? — А"],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/задача про шаги/i);
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });

  // done исключён (уточнение владельца 17.11, T788): у выполненной задачи
  // действий владельца нет — диалог формы не открывается ни при каком чате
  it.each(["blocked", "review"] as const)(
    "T1092: неотвеченная форма видна и в статусе %s", async (status) => {
      vi.mocked(getTask).mockResolvedValue(mk({
        status,
        notes: [
          clarifyNote,
          "2026-11-16T15:02:00: [агент] Статусное сообщение поверх карточки",
        ],
      }));
      render(
        <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
          onSelect={() => {}} onClose={() => {}} />,
      );
      expect(await screen.findByText("✋ Требуется действие владельца")).toBeInTheDocument();
    });

  it("T1092 (уточнение 17.11): inline-упоминание фенса в тексте «Итогового ответа» — не карточка, диалога нет", async () => {
    // реальный кейс T1092: заметка 10:11:30 содержит в разделе «Риски»
    // упоминание «цитатой ```clarify внутри другой агентской заметки» —
    // на done-задаче это открывало диалог «Требуется действие владельца»
    const finalNote = "2026-11-17T10:11:30: [агент] [review] ✅ **Итоговый ответ** — "
      + "задача выполнена\n\n### Риски и ограничения\n\n- Карточка, «перекрытая» "
      + "цитатой ```clarify внутри другой агентской заметки (не настоящая форма), "
      + "теоретически может дать ложный диалог";
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "done",
      notes: [finalNote],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/задача про шаги/i);
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });

  it("T1092: заметка, начинающаяся прямо с блока после маркера «[агент] », диалог открывает", async () => {
    const leadNote = "2026-11-17T10:11:30: [агент] ```clarify\n" + clarify + "\n```";
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "waits_owner",
      notes: [leadNote],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    expect(await screen.findByText("✋ Требуется действие владельца")).toBeInTheDocument();
  });

  it("T788 (уточнение владельца 17.11): на done-задаче диалог не открывается, даже если последняя агентская заметка содержит неотвеченную карточку", async () => {
    // «Итоговый ответ», в который из отчёта заехала карточка, больше не
    // открывает форму на выполненной задаче
    const finalWithCard = "2026-11-17T10:51:54: [агент] [review] ✅ **Итоговый ответ** — задача выполнена\n\n```clarify\n" + clarify + "\n```";
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "done",
      notes: [clarifyNote, finalWithCard],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findByText(/задача про шаги/i);
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });

  it("T788: исполненная карточка (ответ владельца уже в чате) внутри агентской заметки — диалога нет", async () => {
    // карточка апрува исполнена, но её фенс остался в тексте «Итогового
    // ответа»: сверка с ответом-заметкой (как в ClarifyCard, T961) снимает
    // признак «ждёт действия»
    const finalWithCard = "2026-11-17T10:51:54: [агент] [review] ✅ **Итоговый ответ**\n\n```clarify\n" + clarify + "\n```";
    vi.mocked(getTask).mockResolvedValue(mk({
      status: "blocked",
      notes: [
        clarifyNote,
        "2026-11-17T10:48:56: Нужны уточнения\n1. Какой вариант? — А",
        finalWithCard,
      ],
    }));
    render(
      <TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]}
        onSelect={() => {}} onClose={() => {}} />,
    );
    await screen.findAllByText(/задача про шаги/i);
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });
});

describe("T1128 — понятная причина остановки без формы", () => {
  it("технический blocked показывает причину без требования решения владельца", async () => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "blocked", notes: [], result: "Не удалось получить сводку продолжения." }));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    const notice = await screen.findByRole("region", { name: "Причина остановки и следующий шаг" });
    expect(within(notice).getByText("Не удалось получить сводку продолжения.")).toBeInTheDocument();
    expect(screen.getByText("Приостановлена")).toBeInTheDocument();
    expect(screen.queryByText(/Ожидает решения владельца/)).not.toBeInTheDocument();
    expect(within(notice).getByRole("button", { name: "Уточнить у исполнителя" })).toBeInTheDocument();
  });

  it("возврат blocked в очередь отправляет явное уточнение, не запускает модель напрямую", async () => {
    vi.mocked(addNote).mockClear();
    vi.mocked(runTask).mockClear();
    vi.mocked(addNote).mockResolvedValue(mk({ status: "open" }));
    vi.mocked(getTask).mockResolvedValue(mk({ status: "blocked", result: "Доступ восстановлен, можно продолжить." }));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    const notice = await screen.findByRole("region", { name: "Причина остановки и следующий шаг" });
    await act(async () => fireEvent.click(within(notice).getByRole("button", { name: "Вернуть в очередь" })));
    expect(addNote).toHaveBeenCalledWith("2026-10-30-T1", "Продолжить выполнение после устранения причины остановки.", true, [], "clarify");
    expect(runTask).not.toHaveBeenCalled();
  });

  it("waits_owner без вопроса показывает причину и позволяет запросить пояснение", async () => {
    vi.mocked(addNote).mockClear();
    vi.mocked(addNote).mockResolvedValue(mk({ status: "open" }));
    vi.mocked(getTask).mockResolvedValue(mk({ status: "waits_owner", result: "Нужен доступ к базе данных.", notes: [] }));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    const notice = await screen.findByRole("region", { name: "Причина остановки и следующий шаг" });
    expect(within(notice).getByText("Нужен доступ к базе данных.")).toBeInTheDocument();
    await act(async () => fireEvent.click(within(notice).getByRole("button", { name: "Уточнить у исполнителя" })));
    expect(addNote).toHaveBeenCalledWith("2026-10-30-T1", expect.stringContaining("какое конкретно действие требуется от меня"), true, [], "clarify");
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });

  it.each(["{broken", '{"questions":[null]}', '{"title":123,"questions":[{"text":"Вопрос?"}]}',
    '{"questions":[{"text":"Вопрос?","options":[{}]}]}'])("повреждённая форма %s не скрывает объяснение и не обрушает панель", async (raw) => {
    vi.mocked(getTask).mockResolvedValue(mk({ status: "blocked", result: "Нужна сверка исхода действия.",
      notes: ["2026-11-17T17:00:00: [агент] ```clarify\n" + raw + "\n```"] }));
    render(<TaskDetailPanel taskId="2026-10-30-T1" tasks={[mk()]} onSelect={() => {}} onClose={() => {}} />);
    const notice = await screen.findByRole("region", { name: "Причина остановки и следующий шаг" });
    expect(within(notice).getByText("Нужна сверка исхода действия.")).toBeInTheDocument();
    expect(screen.queryByText("✋ Требуется действие владельца")).not.toBeInTheDocument();
  });
});

describe("полная история вопросов при оконной карточке и WS", () => {
  const raw = JSON.stringify({ title: "Апрув раунда", questions: [
    { text: "Продолжить этим вариантом?", type: "single", options: ["Да", "Нет"] },
  ] });
  const question = (at: string) => `${at}: [агент] \`\`\`clarify\n${raw}\n\`\`\``;
  const answer = "2026-11-17T10:01:00: Апрув раунда\n1. Продолжить этим вариантом? — Нет";

  it("server null не открывает старый вопрос, если ответ остался вне окна", async () => {
    const task = mk({ status: "blocked", result: "Проверить итог", notes_offset: 40, notes_total: 41,
      notes: [question("2026-11-17T10:00:00")], pending_clarify: null });
    vi.mocked(getTask).mockResolvedValue(task);
    render(<TaskDetailPanel taskId={task.id} tasks={[task]} onSelect={() => {}} onClose={() => {}} />);
    await screen.findByRole("region", { name: "Причина остановки и следующий шаг" });
    expect(screen.queryByRole("dialog", { name: "Вопросы исполнителя" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ответить на вопросы" })).not.toBeInTheDocument();
  });

  it("новый раунд не наследует старый ответ или локальный кэш", async () => {
    localStorage.clear();
    localStorage.setItem("assistant-clarify-answers", JSON.stringify({ [clarifyKey(raw)]: answer }));
    const task = mk({ status: "blocked", rev: 1, notes: [question("2026-11-17T10:00:00"), answer,
      question("2026-11-17T11:00:00")],
      pending_clarify: { json: raw, key: "fresh-round", note_index: 2 } });
    vi.mocked(getTask).mockResolvedValue(task);
    render(<TaskDetailPanel taskId={task.id} tasks={[task]} onSelect={() => {}} onClose={() => {}} />);
    const dialog = await screen.findByRole("dialog", { name: "Вопросы исполнителя" });
    expect(within(dialog).queryByText("✓ Ответ отправлен")).not.toBeInTheDocument();
    expect(within(dialog).getAllByRole("radio")).toHaveLength(2);
    fireEvent.click(within(dialog).getByTitle("Закрыть — форма останется доступной в чате"));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    // Одинаковые тексты вопросов разных моментов не схлопываются в истории.
    expect(screen.getAllByText("❔ Апрув раунда")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Ответить", exact: true })).toBeInTheDocument();
  });

  it("новый WS-раунд с тем же JSON открывает ранее закрытый диалог", async () => {
    const task = mk({ status: "blocked", rev: 1, notes: [question("2026-11-17T10:00:00")],
      pending_clarify: { json: raw, key: "round-1", note_index: 0 } });
    vi.mocked(getTask).mockResolvedValue(task);
    render(<TaskDetailPanel taskId={task.id} tasks={[task]} onSelect={() => {}} onClose={() => {}} />);
    const dialog = await screen.findByRole("dialog", { name: "Вопросы исполнителя" });
    fireEvent.click(within(dialog).getByTitle("Закрыть — форма останется доступной в чате"));
    act(() => FakeWS.instances[0].onmessage?.(msg({ type: "task:updated", task: {
      ...task, brief: true, rev: 2, notes_tail: [answer, question("2026-11-17T11:00:00")], notes_count: 3,
      pending_clarify: { json: raw, key: "round-2", note_index: 2 },
    } })));
    expect(await screen.findByRole("dialog", { name: "Вопросы исполнителя" })).toBeInTheDocument();
  });

  it("WS null снимает ожидание, даже если старый фенс ещё есть в хвосте", async () => {
    const task = mk({ status: "blocked", rev: 1, notes: [question("2026-11-17T10:00:00")],
      pending_clarify: { json: raw, key: "round", note_index: 0 } });
    vi.mocked(getTask).mockResolvedValue(task);
    render(<TaskDetailPanel taskId={task.id} tasks={[task]} onSelect={() => {}} onClose={() => {}} />);
    await screen.findByRole("dialog", { name: "Вопросы исполнителя" });
    act(() => FakeWS.instances[0].onmessage?.(msg({ type: "task:updated", task: {
      ...task, brief: true, rev: 2, notes_tail: [question("2026-11-17T10:00:00")], pending_clarify: null,
    } })));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});
