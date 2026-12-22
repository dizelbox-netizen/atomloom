/** Тесты раздела «Цели» (T3490): loading/empty/error состояния,
 *  карточка с прогрессом «не подтверждено», пауза через API-моки,
 *  живая валидация формы создания и редактирование черновика. */
import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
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

it("разделяет принятый замер, неподтверждённый отчёт и причину остановки",async()=>{
  const task="2026-12-01-T002";
  const onOpenTask=vi.fn();
  continueMock.mockReset();
  listMock.mockResolvedValue({goals:[{...GOAL,run:{...GOAL.run,stage:"needs_owner",
    task_ids:[GOAL.run!.task_ids[0],task],pending:{evaluation:{task_id:task,note:"Предварительно 280 мс"}}},
    last_evaluation:{observed_value:350,passed:false},search:{task_status:"done",used:2,
      warning:"Давно ничего не менялось",latest:"Новая версия",options:["Испытать второй метод"],
      question:"Что выбрать?",reason:"Старая причина",review_reason:"ревью выполнено автором задачи",
      suggestion:"Сменить порог?",plan:[{text:"Проверить выборку",done:true}],unfinished:"Нужен контроль",
      history:[{finding:"Принято 350 мс",task_id:GOAL.run!.task_ids[0],observed:350}],
    }}]});
  render(<GoalsPage onOpenTask={onOpenTask}/>);
  expect(await screen.findByText(/Автор проверил собственный отчёт/)).toBeVisible();
  expect(screen.getByText("Предварительно 280 мс")).toBeVisible();
  expect(screen.getByText("Принято 350 мс")).toBeVisible();
  expect(screen.getByText(/По плану задачи 1 из 1/)).toBeVisible();
  expect(screen.getByText("Нужен контроль")).toBeVisible();
  expect(screen.queryByText(/Давно ничего|Сменить порог|Что выбрать|От вас ничего/)).toBeNull();
  fireEvent.click(screen.getByText("План текущей задачи"));
  expect(screen.getByText("Проверить выборку")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:/Задача T002/}));
  expect(onOpenTask).toHaveBeenCalledWith(task);
  expect(continueMock).not.toHaveBeenCalled();
});

it("показывает запланированный поиск без запроса согласия и отличает его от вопроса в задаче",async()=>{
  const g={...GOAL,run:{...GOAL.run,stage:"planned"},search:{task_status:"done",
    research_reason:"Три проверки подряд не дали однозначного вывода. Ассистент меняет метод.",
    used:1,recorded_count:1,next_research:"Проверить другой источник",history:[],plan:[],options:[]}};
  listMock.mockResolvedValue({goals:[g,{...g,goal_id:"g-other",title:"Другая цель",
    run:{...g.run,stage:"needs_owner"},search:{...g.search,task_status:"waits_owner",next_research:""}}]});
  render(<GoalsPage/>);
  expect(await screen.findByText("От вас ничего не требуется")).toBeVisible();
  expect(screen.getAllByText("Проверить другой источник")[0]).toBeVisible();
  expect(screen.getByText("Почему этот шаг")).toBeVisible();
  expect(screen.getByText(/Три проверки подряд/)).toBeVisible();
  expect(screen.getByText(/Исполнитель оставил вопрос/)).toBeVisible();
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByText(/ждут ответа 1/)).toBeVisible();
});

it("у программы в форме решения нет предложения из передачи предыдущей задачи",async()=>{
  const suggestion="Инструмент проверки по стакану либо решение владельца по норме S1";
  listMock.mockResolvedValue({goals:[{...GOAL,program:{months:6,daily_tasks:4},
    run:{...GOAL.run,stage:"needs_owner"},search:{used:2,history:[],plan:[],options:[],
      reason:"Нет прав на чтение закрытого источника",question:"Разрешить чтение?",
      unfinished:suggestion,suggestion,task_status:"blocked"}}]});
  render(<GoalsPage/>);
  const form=within(await screen.findByTestId("goal-needs-owner"));
  expect(form.getByLabelText("Разрешить чтение?")).toBeVisible();
  expect(form.queryByText(/следующей проверки|Вставить предложение|по норме S1/)).toBeNull();
  expect(screen.getByText(suggestion)).not.toBeVisible();
});

it("отделяет выполненные пункты плана от замера и показывает ближайшие действия",async()=>{
  const plan=["Собрать данные","Сверить показатели","Проверить гипотезу","Сравнить с контролем","Составить отчёт"]
    .map((text,i)=>({text,done:i<2}));
  listMock.mockResolvedValue({goals:[{...GOAL,search:{task_status:"in_progress",assignee:"claude#1",
    used:1,recorded_count:0,history:[],plan,options:[],task_updated:"2026-12-20T15:33:00"}}]});
  render(<GoalsPage/>);
  const box=within(await screen.findByRole("region",{name:"Ход достижения цели"}));
  expect(box.getByText(/Исполнитель · claude#1.*2 из 5/)).toBeVisible();
  expect(box.getByText(/Задача обновлена 20.12 18:33 МСК/)).toBeVisible();
  expect(box.getByText("Первого измерения пока нет.")).toBeVisible();
  for(const step of plan) expect(box.getAllByText(step.text).some(el=>!el.closest(".goal-plan"))).toBe(true);
  expect(box.getByText(/От вас ничего/)).toBeVisible();
  expect(screen.queryByRole("progressbar")).toBeNull();
});

it("показывает исполнителя проверки, отделяет заметки от активного вопроса",async()=>{
  const onOpenTask=vi.fn();
  listMock.mockResolvedValue({goals:[{...GOAL,run:{...GOAL.run,stage:"verifying"},
    search:{task_status:"review",review:{id:"2026-12-01-T009",status:"in_progress",assignee:"opencode"},
      used:1,history:[],plan:[],options:[],unfinished:"Предложено решение владельца по порогу"}}]});
  render(<GoalsPage onOpenTask={onOpenTask}/>);
  expect(await screen.findByText("Проверяет · opencode")).toBeVisible();
  expect(screen.getByText("От вас ничего не требуется")).toBeVisible();
  expect(screen.getByText("Предложено решение владельца по порогу")).not.toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:/Открыть проверку/}));
  expect(onOpenTask).toHaveBeenCalledWith("2026-12-01-T009");
});

it("учитывает вложенные действия, даже если общий пункт ещё не закрыт", async()=>{
  const plan=[{text:"Разбор выборки",done:false,children:[
    {text:"Собрать данные",done:true},{text:"Проверить контроль",done:false}]}];
  listMock.mockResolvedValue({goals:[{...GOAL,search:{task_status:"in_progress",used:1,
    recorded_count:0,history:[],plan,options:[]}}]});
  render(<GoalsPage/>);
  expect(await screen.findByText(/По плану задачи 1 из 3/)).toBeVisible();
  expect(screen.getAllByText("Проверить контроль").some(el=>el.matches(".goal-now > p"))).toBe(true);
  expect(screen.getByText("Первого измерения пока нет.")).toBeVisible();
});

it("показывает выдержку из поручения, пока исполнитель не опубликовал план",async()=>{
  const action="Сравни два периода на независимой выборке.";
  const focus="Сохрани все исходные ограничения. ".repeat(8)+action;
  listMock.mockResolvedValue({goals:[{...GOAL,search:{task_status:"in_progress",used:1,
    history:[],plan:[],options:[],focus,completed_steps:0}}]});
  render(<GoalsPage/>);
  expect(await screen.findByText(action)).toBeVisible();
  expect(screen.getByText(/Подробного плана пока нет/)).toBeVisible();
  fireEvent.click(screen.getByText("Всё поручение"));
  expect(screen.getByText(focus)).toBeVisible();
});
