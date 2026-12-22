/** Репро владельца 19.12: «Запустить программу с этим ответом» остаётся
 *  неактивной при заполненных полях. Используются реальные поля цели
 *  g-3f9fd74b из ответа GET /api/goals (лимит исчерпан, global_remaining 73). */
import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import GoalsPage from "./GoalsPage";
import type { Goal } from "../api";

const listMock = vi.fn();
const continueMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    listGoals: (...a: unknown[]) => listMock(...(a as [])),
    goalNextIteration: (...a: unknown[]) => continueMock(...a),
  };
});

// Существенные поля реальной цели: search.remaining=0, used=10,
// g.max_iterations=10, search.max_iterations=20, global_remaining=73.
const REAL: Goal = {
  schema_version: 1,
  goal_id: "g-3f9fd74b",
  revision: 24,
  title: "Найти и допустить 2 рабочие торговые стратегии для tradertip",
  success_metric: { criterion_id: "m1", direction: "increase", unit: "шт" },
  baseline: 0,
  target: 2,
  max_iterations: 10,
  allowed_actions: ["task.create"],
  status: "active",
  program: null,
  run: {
    run_id: "gr-real000",
    goal_id: "g-3f9fd74b",
    stage: "needs_owner",
    iteration: 10,
    task_ids: ["2026-12-18-T4045"],
    evidence_refs: [],
    last_evaluation: null,
    next_action: "решение владельца",
  },
  progress: null,
  last_evaluation: null,
  search: {
    global_remaining: 73,
    remaining: 0,
    used: 10,
    max_iterations: 20,
    window_expired: false,
    window_hours: 168,
    question: "Проверить предложенный вариант или выбрать другое направление?",
    reason: "Исчерпан лимит проверок (10).",
    suggestion: "Кандидатов с достаточным числом сделок нет.",
    criteria: ["Стратегия прошла суд S1-S4"],
    options: [],
    history: [],
    pilot: null,
    task_status: null,
    latest: "",
    completed_steps: 0,
    current_step: "",
  },
} as unknown as Goal;

beforeEach(() => {
  listMock.mockReset().mockResolvedValue({ goals: [REAL] });
  continueMock.mockReset().mockResolvedValue({});
});

describe("репро: неактивная кнопка запуска программы", () => {
  it("кнопка активна: ответ + программа по умолчанию", async () => {
    render(<GoalsPage />);
    fireEvent.change(await screen.findByRole("textbox"), {
      target: { value: "Проверяем широкую корзину без лимита позиции" },
    });
    fireEvent.click(screen.getByLabelText("Долгосрочная программа"));
    const btn = screen.getByRole("button", { name: "Запустить программу с этим ответом" });
    expect(btn).not.toBeDisabled();
  });

  it("кнопка НЕактивна: программа заполнена, поле ответа пустое — и причина видна", async () => {
    render(<GoalsPage />);
    fireEvent.click(await screen.findByLabelText("Долгосрочная программа"));
    fireEvent.change(screen.getByLabelText(/Горизонт/), { target: { value: "12" } });
    fireEvent.change(screen.getByLabelText(/Задач за сутки/), { target: { value: "2" } });
    const btn = screen.getByRole("button", { name: "Запустить программу с этим ответом" });
    expect(btn).toBeDisabled();
    // фикс 19.12: причина блокировки должна быть написана рядом с кнопкой
    expect(screen.getByText(/Кнопка неактивна.*заполните поле ответа/i)).toBeTruthy();
  });

  it("задачи за 7 дней вне диапазона — причина видна под кнопкой", async () => {
    render(<GoalsPage />);
    fireEvent.change(await screen.findByRole("textbox"), {
      target: { value: "Проверяем широкую корзину" },
    });
    fireEvent.click(screen.getByLabelText("Долгосрочная программа"));
    fireEvent.change(screen.getByLabelText(/Задач за 7 дней/), { target: { value: "25" } });
    const btn = screen.getByRole("button", { name: "Запустить программу с этим ответом" });
    expect(btn).toBeDisabled();
    expect(screen.getByText(/Кнопка неактивна.*задач за 7 дней/i)).toBeTruthy();
  });

  it("кнопка активна: ответ + программа + прибыль и задачи за 7 дней", async () => {
    render(<GoalsPage />);
    fireEvent.change(await screen.findByRole("textbox"), {
      target: { value: "Проверяем широкую корзину" },
    });
    fireEvent.click(screen.getByLabelText("Долгосрочная программа"));
    fireEvent.change(screen.getByLabelText(/Горизонт/), { target: { value: "12" } });
    fireEvent.change(screen.getByLabelText(/Задач за сутки/), { target: { value: "2" } });
    fireEvent.change(screen.getByLabelText(/Задач за 7 дней/), { target: { value: "10" } });
    fireEvent.change(screen.getByLabelText(/Мин. чистая прибыль/), { target: { value: "100000" } });
    const btn = screen.getByRole("button", { name: "Запустить программу с этим ответом" });
    expect(btn).not.toBeDisabled();
  });
});
