import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import ChiefOfStaffPage from "./ChiefOfStaffPage";
import type { ChiefDayPlan, ChiefEntry } from "../api";

afterEach(() => vi.unstubAllGlobals());

test("approves a proposed task with its revision and opens the linked Task", async () => {
  let entry: ChiefEntry = {
    id: "chief-1", type: "Task", title: "Сверить отчёт", area: "work",
    description: "", source_url: "", assignee: "", priority: "normal", due_at: null,
    next_action: "Проверить исходные строки", task_id: null, project_id: null,
    skill: null, profile: null, source: "note", event_id: "note-1",
    sources: [{ source: "note", event_id: "note-1", url: "https://example.test/source" }],
    action: "internal_task", draft: {}, status: "WAITING_OWNER", revision: 7,
  };
  const fetch = vi.fn(async (path: string, init?: RequestInit) => {
    if (path.includes("/day-plans/")) return Response.json({
      area: "work", day: "2026-11-19", revision: 0, state: "draft", steps: [],
    });
    if (path.endsWith("/decision")) {
      expect(JSON.parse(String(init?.body))).toEqual({ revision: 7, decision: "approve" });
      entry = { ...entry, status: "IN_PROGRESS", task_id: "2026-11-19-T001", revision: 8 };
      return Response.json(entry);
    }
    return Response.json({
      entries: [entry], policy: { paused: true, levels: {}, revision: 0 },
      sources: {}, sync: {}, schedule: {}, now: "2026-11-19T07:00:00Z",
    });
  });
  vi.stubGlobal("fetch", fetch);
  const openTask = vi.fn();
  render(<ChiefOfStaffPage onClose={vi.fn()} onOpenTask={openTask} />);

  fireEvent.click(await screen.findByRole("button", { name: "Подтвердить запуск" }));
  const task = await screen.findByRole("button", { name: /2026-11-19-T001/ });
  fireEvent.click(task);
  await waitFor(() => expect(openTask).toHaveBeenCalledWith("2026-11-19-T001"));
  expect(screen.getByRole("link", { name: "note · note-1" })).toHaveAttribute("href", "https://example.test/source");
});

test("saves and runs a dated plan from Сегодня and opens the current stage", async () => {
  let plan: ChiefDayPlan = { area: "work", day: "2026-11-20", revision: 0, state: "draft", steps: [] };
  const fetch = vi.fn(async (path: string, init?: RequestInit) => {
    if (path.includes("/day-plans/")) {
      expect(path).toBe("/api/chief-of-staff/day-plans/2026-11-20?area=work");
      if (init?.method === "PUT") {
        expect(JSON.parse(String(init.body))).toEqual({
          revision: 0, text: "1. Сверить отчёт\n2. Подготовить сводку",
        });
        plan = { ...plan, revision: 1, steps: ["Сверить отчёт", "Подготовить сводку"].map(
          (text) => ({ text, task_id: null, status: "PLANNED" }),
        ) };
      }
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({ revision: 1, action: "start" });
        plan = { ...plan, revision: 3, state: "running", steps: [
          { ...plan.steps[0], task_id: "2026-11-20-T001", status: "IN_PROGRESS" },
          plan.steps[1],
        ] };
      }
      return Response.json(plan);
    }
    return Response.json({
      entries: [], policy: { paused: true, levels: {}, revision: 0 },
      sources: {}, sync: {}, schedule: {}, now: "2026-11-19T21:10:00Z",
    });
  });
  vi.stubGlobal("fetch", fetch);
  const openTask = vi.fn();
  render(<ChiefOfStaffPage onClose={vi.fn()} onOpenTask={openTask} />);

  const input = await screen.findByRole("textbox", { name: "Пункты плана" });
  expect(screen.getByLabelText("Дата плана")).toHaveValue("2026-11-20");
  expect(screen.getByRole("button", { name: "Запустить план" })).toBeDisabled();
  fireEvent.change(input, { target: { value: "1. Сверить отчёт\n2. Подготовить сводку" } });
  fireEvent.click(screen.getByRole("button", { name: "Сохранить черновик" }));
  await waitFor(() => expect(input).toHaveValue("Сверить отчёт\nПодготовить сводку"));
  fireEvent.click(screen.getByRole("button", { name: "Запустить план" }));

  expect(await screen.findByRole("status")).toHaveTextContent("Выполнено 0 из 2");
  expect(screen.getByText("Ждёт своей очереди")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Открыть задачу 2026-11-20-T001" }));
  expect(openTask).toHaveBeenCalledWith("2026-11-20-T001");
});

test("вопросы из очереди и целей видны сразу, рабочие данные не переходят в личные", async () => {
  vi.stubGlobal("fetch", vi.fn(async (path: string) => {
    if (path.includes("day-plans")) return Response.json({ state: "draft", steps: [] });
    if (path.includes("unlinked-tasks")) return Response.json(path.includes("personal") ? [] :
      [{ id: "t", title: "Уточнить отчёт", status: "WAITING_OWNER", question: "Какой период?" }]);
    if (path === "/api/goals") return Response.json({ goals: [
      { goal_id: "g", title: "Снизить задержку", status: "active",
        run: { stage: "needs_owner", task_ids: ["a"] }, search: { question: "Какую среду выбрать?" } },
    ] });
    return Response.json({ entries: [], schedule: {}, now: "2026-12-16T09:00:00Z" });
  }));
  const openTask = vi.fn(), openGoals = vi.fn();
  render(<ChiefOfStaffPage onClose={vi.fn()} onOpenTask={openTask} onOpenGoals={openGoals} />);
  fireEvent.click(await screen.findByText("Какую среду выбрать?"));
  expect(openGoals).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText(/Какой период/));
  expect(openTask).toHaveBeenCalledWith("t");
  fireEvent.click(screen.getByRole("button", { name: "Личное" }));
  expect(await screen.findByText("Вопросов к вам сейчас нет")).toBeInTheDocument();
  expect(screen.queryByText(/Какой период|Какую среду/)).toBeNull();
});
