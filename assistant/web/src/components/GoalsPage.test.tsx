/** Тесты раздела «Цели» (T3490): loading/empty/error состояния,
 *  карточка с прогрессом «не подтверждено», пауза через API-моки,
 *  живая валидация формы создания и редактирование черновика. */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import GoalsPage from "./GoalsPage";
import type { Goal } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();
const continueMock = vi.fn();
const createMock = vi.fn();
const updateMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    goalNextIteration: (...a: unknown[]) => continueMock(...a),
    listGoals: (...a: unknown[]) => listMock(...(a as [])),
    goalAction: (...a: unknown[]) => actionMock(...(a as [])),
    createGoal: (...a: unknown[]) => createMock(...(a as [])),
    updateGoal: (...a: unknown[]) => updateMock(...(a as [])),
  };
});

const GOAL: Goal = {
  schema_version: 1,
  goal_id: "g-abc12345",
  revision: 2,
  title: "Уменьшить p95 latency oms-сервиса на 25%",
  success_metric: { criterion_id: "m1", direction: "decrease", unit: "ms" },
  baseline: 400,
  target: 300,
  max_iterations: 3,
  allowed_actions: ["task.create"],
  status: "active",
  run: {
    run_id: "gr-11111111",
    goal_id: "g-abc12345",
    stage: "executing",
    iteration: 1,
    task_ids: ["2026-12-01-T001"],
    evidence_refs: [],
    last_evaluation: null,
    next_action: "выполнить этап итерации и измерить метрику",
  },
  progress: null,
  last_evaluation: null,
} as unknown as Goal;

const DRAFT: Goal = {
  ...GOAL,
  goal_id: "g-draft001",
  title: "Черновая цель",
  status: "draft",
  run: null,
} as unknown as Goal;

beforeEach(() => {
  listMock.mockReset().mockResolvedValue({ goals: [GOAL] });
  actionMock.mockReset().mockResolvedValue({ ...GOAL, status: "paused" });
  createMock.mockReset().mockResolvedValue(GOAL);
  updateMock.mockReset().mockResolvedValue(DRAFT);
});

describe("GoalsPage", () => {
  it("пустой список — подсказка, а не ошибка", async () => {
    listMock.mockResolvedValue({ goals: [] });
    render(<GoalsPage />);
    await waitFor(() =>
      expect(screen.getByText(/Целей пока нет/i)).toBeTruthy());
  });

  it("ошибка загрузки видна пользователю", async () => {
    listMock.mockRejectedValue(new Error("сеть недоступна"));
    render(<GoalsPage />);
    await waitFor(() =>
      expect(screen.getByText(/сеть недоступна/)).toBeTruthy());
  });

  it("карточка цели: недоступное измерение — «не подтверждено», не проценты", async () => {
    const { container } = render(<GoalsPage />);
    await waitFor(() =>
      expect(container.textContent).toContain("p95 latency"));
    expect(container.textContent).toContain("прогресс: не подтверждено");
    expect(container.textContent).not.toMatch(/прогресс: \d+%/);
    expect(container.textContent).toContain("итерация 1/3");
    expect(container.textContent).toContain("активна");
  });

  it("пауза вызывает goalAction и обновляет статус", async () => {
    render(<GoalsPage />);
    fireEvent.click(await screen.findByText(/p95 latency/i));
    const btn = await screen.findByText("Пауза");
    fireEvent.click(btn);
    await waitFor(() =>
      expect(actionMock).toHaveBeenCalledWith("g-abc12345", "pause"));
    await waitFor(() =>
      expect(screen.getByText(/приостановлена/)).toBeTruthy());
  });

  it("форма создания: живая валидация ловит нечисловой baseline и неверное направление", async () => {
    listMock.mockResolvedValue({ goals: [] });
    render(<GoalsPage />);
    fireEvent.click((await screen.findAllByText("＋ Новая цель"))[0]);
    const title = screen.getByPlaceholderText(/допустить 2 рабочие/i);
    const baseline = screen.getByPlaceholderText("0");
    const target = screen.getByPlaceholderText("2");
    fireEvent.change(title, { target: { value: "Новая цель" } });
    // baseline не число — ошибка, кнопка заблокирована
    fireEvent.change(baseline, { target: { value: "всё хорошо" } });
    fireEvent.change(target, { target: { value: "5" } });
    await waitFor(() =>
      expect(screen.getByText(/baseline — число/i)).toBeTruthy());
    const submit = screen.getByText("Создать цель") as HTMLButtonElement;
    expect(submit.disabled).toBe(true);
    // число, но target меньше baseline при «увеличить до» — ошибка направления
    fireEvent.change(baseline, { target: { value: "10" } });
    await waitFor(() =>
      expect(
        screen.getByText(/target должен быть больше baseline/i),
      ).toBeTruthy());
    fireEvent.change(target, { target: { value: "20" } });
    await waitFor(() => expect(submit.disabled).toBe(false));
    fireEvent.click(submit);
    await waitFor(() =>
      expect(createMock).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Новая цель",
          direction: "increase",
          baseline: 10,
          target: 20,
        }),
      ),
    );
  });

  it("редактирование черновика: форма предзаполнена, сохранение через updateGoal", async () => {
    listMock.mockResolvedValue({ goals: [DRAFT] });
    render(<GoalsPage />);
    fireEvent.click(await screen.findByText(/Черновая цель/i));
    fireEvent.click(await screen.findByText("Редактировать"));
    const title = screen.getByDisplayValue("Черновая цель") as HTMLInputElement;
    expect(title).toBeTruthy();
    fireEvent.change(title, { target: { value: "Обновлённая цель" } });
    fireEvent.click(screen.getByText("Сохранить"));
    await waitFor(() =>
      expect(updateMock).toHaveBeenCalledWith(
        "g-draft001",
        expect.objectContaining({ title: "Обновлённая цель" }),
      ),
    );
    expect(createMock).not.toHaveBeenCalled();
  });

  it("у активной цели нет кнопки «Редактировать» — метрика зафиксирована", async () => {
    render(<GoalsPage />);
    fireEvent.click(await screen.findByText(/p95 latency/i));
    await waitFor(() => expect(screen.getByText("Пауза")).toBeTruthy());
    expect(screen.queryByText("Редактировать")).toBeNull();
  });
});

it("показывает последний отчёт и передаёт ответ вместо слепого повтора", async () => {
  const waiting = { ...GOAL,
    run: { ...GOAL.run!, stage: "needs_owner", iteration: 8, next_action: "observed=0; ASK_OWNER" },
    max_iterations: 10,
    search: {
      used: 7, remaining: 3, window_expired: true, window_hours: 168, max_iterations: 20,
      warning: "", focus: "", current_step: "", completed_steps: 0, history: [], options: [],
      latest: "Новый расчёт изменил знак", suggestion: "Проверить контрольную выборку",
      reason: "Срок работы истёк.", question: "Какую выборку использовать?",
    },
  };
  listMock.mockResolvedValue({ goals: [waiting] });
  render(<GoalsPage />);
  expect(await screen.findByText("Новый расчёт изменил знак")).toBeInTheDocument();
  expect(screen.getByText(/Проверок 7\/10/)).toBeInTheDocument();
  expect(screen.queryByText(/Ещё попытка|ASK_OWNER|1 в работе/)).toBeNull();
  const button = screen.getByRole("button", { name: "Продлить срок и продолжить поиск" });
  expect(button).toBeDisabled();
  fireEvent.change(screen.getByRole("textbox", { name: /Какую выборку/ }), { target: { value: "Данные декабря" } });
  fireEvent.click(button);
  await waitFor(() => expect(continueMock).toHaveBeenCalledWith(GOAL.goal_id,
    { answer: "Данные декабря", revision: 2, renew_window: true }));
});

it("сохраняет параметры программы и лимит за семь дней в черновик", async () => {
  listMock.mockResolvedValue({ goals: [DRAFT] });
  render(<GoalsPage />);
  fireEvent.click(await screen.findByText("Черновая цель"));
  fireEvent.click(await screen.findByText("Редактировать"));
  fireEvent.click(screen.getByLabelText("Долгосрочная программа"));
  fireEvent.change(screen.getByLabelText(/Горизонт/), { target: { value: "121" } });
  expect(screen.getByText("Сохранить")).toBeDisabled();
  fireEvent.change(screen.getByLabelText(/Горизонт/), { target: { value: "36" } });
  fireEvent.change(screen.getByLabelText(/Мин. чистая прибыль/), { target: { value: "1000000" } });
  fireEvent.change(screen.getByLabelText(/Задач за 7 дней/), { target: { value: "8" } });
  fireEvent.click(screen.getByText("Сохранить"));
  await waitFor(() => expect(updateMock).toHaveBeenCalledWith(DRAFT.goal_id, expect.objectContaining({
    program: { months: 36, monthly_profit: 1000000, daily_tasks: 2 }, max_iterations: 8,
  })));
});

it("показывает данные лаборатории и запрашивает явное подтверждение перехода", async () => {
  continueMock.mockReset().mockResolvedValue({});
  listMock.mockResolvedValue({ goals: [{ ...GOAL, run: { ...GOAL.run, stage: "needs_owner" },
    search: { used: 3, remaining: 0, max_iterations: 20, window_expired: true, window_hours: 168,
      history: [], options: [], suggestion: "Сверить два набора данных", question: "Продолжить исследование?",
      pilot: { start: "2026-12-09", end: "2026-12-15", days: 7, empty: true, counts: [0, 0, 0] } } }] });
  render(<GoalsPage />);
  expect(await screen.findByText(/За 7 отчётных дней/)).toBeTruthy();
  fireEvent.click(screen.getByText("Вставить предложение в ответ"));
  fireEvent.click(screen.getByLabelText("Долгосрочная программа"));
  expect(continueMock).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Запустить программу с этим ответом"));
  await waitFor(() => expect(continueMock).toHaveBeenCalledWith(GOAL.goal_id, {
    answer: "Проверьте предложенный вариант. Сверить два набора данных", program: { months: 12, daily_tasks: 2 },
    max_iterations: 3, revision: GOAL.revision,
  }));
});

it("отделяет бэктест от фактической прибыли и ожидание от работы", async () => {
  listMock.mockResolvedValue({ goals: [{ ...GOAL, run: { ...GOAL.run, stage: "planned", waiting_until: "2027-01-22T10:00:00Z" },
    program: { months: 24, daily_tasks: 2 }, portfolio: { stats: { reviewed: 3, rejected: 2 },
      queue: [], roadmap: [], tools: [], summaries: [], window_used: 2, day_used: 2, method: "research",
      economics: { backtest: { net: 150, revenue: 155, costs: 5, month: "2026-10" } } },
    search: { used: 13, history: [], options: [] } }] });
  render(<GoalsPage />);
  expect(await screen.findByText(/ждут по плану 1/)).toBeTruthy();
  expect(screen.queryByText(/1 в работе/)).toBeNull();
  expect(screen.getByText(/Бэктест · 2026-10 · чистый результат 150/)).toBeTruthy();
  expect(screen.getByText(/Фактическая прибыль за закрытый месяц не подтверждена/)).toBeTruthy();
  expect(screen.getByText(/Проверю снова/)).toBeTruthy();
});
