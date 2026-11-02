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
  getTaskLog: vi.fn().mockResolvedValue({ id: "t1", log: "" }),
  inboxUrl: vi.fn((a: string) => `/api/inbox/${a}`),
  patchTask: vi.fn(),
  runTask: vi.fn(),
  sendTaskFeedback: vi.fn(),
  stopTask: vi.fn(),
  togglePlan: vi.fn(),
  uploadFiles: vi.fn(),
}));

import { getTask } from "../api";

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
    expect(screen.getByText("💭 промежуточная мысль")).toBeInTheDocument();

    // задача завершена: сервер архивировал лог и прислал очистку
    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "2026-10-30-T1" })));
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
    expect(screen.getByText("🔧 bash: ls")).toBeInTheDocument();

    act(() => ws.onmessage?.(msg({ type: "agent:steps-clear", task_id: "другая-задача" })));
    expect(screen.getByText("🔧 bash: ls")).toBeInTheDocument();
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
    expect(setScrollTop).toHaveBeenCalledWith(1000);

    // читатель отмотал вверх перечитывать (дистанция до низа 800px > 80)
    setScrollTop.mockClear();
    setTop(0);
    act(() => el.dispatchEvent(new Event("scroll")));
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 мысль при чтении сверху" })));
    expect(screen.getByText("💭 мысль при чтении сверху")).toBeInTheDocument();
    expect(setScrollTop).not.toHaveBeenCalled();

    // вернулся к низу (дистанция 50px < 80) — прилипание восстанавливается,
    // в т.ч. на высоком шаге: дистанция меряется ДО его рендера (бага T354)
    setTop(950);
    act(() => el.dispatchEvent(new Event("scroll")));
    act(() => ws.onmessage?.(msg({ type: "agent:step", task_id: "2026-10-30-T1", line: "💭 снова у низа" })));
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
