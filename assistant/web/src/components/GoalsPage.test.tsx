/** Тесты раздела «Цели» (T3490): loading/empty/error состояния,
 *  карточка с прогрессом «не подтверждено», пауза через API-моки,
 *  живая валидация формы создания и редактирование черновика. */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import GoalsPage from "./GoalsPage";
import type { Goal } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();
const createMock = vi.fn();
const updateMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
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
