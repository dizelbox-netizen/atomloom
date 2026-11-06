import { render, screen, act } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import TaskDetailPanel from "./TaskDetailPanel";
import type { Task } from "../types";

// Регрессия уточнения владельца 30.10 (T331): промежуточные шаги/мысли агента
// видны в «Чате исполнения» только на время решения. После публикации
// готового ответа сервер архивирует лог и шлёт WS-событие agent:steps-clear —
// открытая панель обязана очистить блок шагов (уточнения и заметки остаются).

vi.mock("../api", () => ({
  getTask: vi.fn(),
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
}));

import { getTask, listStages } from "../api";

const mk = (extra = {}): Task =>
  ({ id: "2026-10-30-T1", status: "in_progress", created: "2026-10-30T09:00:00",
     updated: "2026-10-30T09:00:00", kind: "normal", priority: 0.5,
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

beforeEach(() => {
  // jsdom не реализует scrollIntoView — панель скроллит блок лога вниз
  Element.prototype.scrollIntoView = vi.fn();
  FakeWS.instances = [];
  vi.stubGlobal("WebSocket", FakeWS as unknown as typeof WebSocket);
  vi.mocked(getTask).mockResolvedValue(mk());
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
    expect(screen.getByText("💭 промежуточная мысль")).toBeInTheDocument();

    // задача завершена: сервер архивировал лог и прислал очистку
    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "2026-10-30-T1" })));
    await flushSteps();
    expect(screen.queryByText("💭 промежуточная мысль")).not.toBeInTheDocument();
    expect(screen.getByText(/Задача создана — ход решения появится здесь/)).toBeInTheDocument();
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
    // T423: 🔧-шаг рендерится чипом «имя инструмента · суть», а не сырым текстом
    expect(screen.getByText("bash")).toBeInTheDocument();
    expect(screen.getByText("ls")).toBeInTheDocument();

    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "другая-задача" })));
    await flushSteps();
    expect(screen.getByText("bash")).toBeInTheDocument();
    expect(screen.getByText("ls")).toBeInTheDocument();
  });
});

describe("TaskDetailPanel — пачка WS-шагов рендерится одним кадром (T442)", () => {
  it("несколько agent:step залпом: все видны после одного rAF-флаша, дубли отброшены", async () => {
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
    expect(screen.getByText("💭 шаг 1")).toBeInTheDocument();
    expect(screen.getByText("💭 шаг 2")).toBeInTheDocument();
    // шаг 3 встречается один раз — дубль отброшен буфером
    expect(screen.getAllByText("💭 шаг 3")).toHaveLength(1);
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
    expect(screen.getByText("💭 первый шаг")).toBeInTheDocument();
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
    expect(screen.getByText("💭 мысль при чтении сверху")).toBeInTheDocument();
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
    // обновление задачи с историческим логом (строки без времени) — не скроллит
    act(() => ws.onmessage?.(msg({
      type: "task:updated",
      task: mk({ status: "done", result: "готово", log: "историческая строка лога" }),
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
    // граф этапов загружен по id родителя, а не самой дочерней
    expect(vi.mocked(listStages)).toHaveBeenCalledWith("P1");
    // и панель флоу реально отрисована (заголовок со счётчиком)
    expect(await screen.findByText(/Этапы workflow/)).toBeInTheDocument();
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
    expect(screen.getByText("Bash")).toBeInTheDocument();
    expect(screen.getByText(/curl -s http:\/\/127\.0\.0\.1:8700/)).toBeInTheDocument();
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
