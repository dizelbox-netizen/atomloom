import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { waitFor } from "@testing-library/dom";
import SkillsPanel from "./SkillsPanel";

// Регрессия T355 (вопрос владельца 01.11): скил с enabled=false не удаляется,
// а уходит в архив. Раньше панель показывала только активные скилы —
// выключенный скил «исчезал» и его было нельзя найти и вернуть.
// Теперь под списком есть свёрнутая секция «🗄 Архив» с кнопкой «↩».

vi.mock("../api", () => ({
  getSkill: vi.fn(),
  getHealth: vi.fn().mockResolvedValue({ adviser_ready: false }),
  listSkills: vi.fn(),
  patchSkill: vi.fn(),
  previewSkill: vi.fn(),
  renameSkill: vi.fn(),
  runSkill: vi.fn(),
  stopTask: vi.fn(),
  cloneSkill: vi.fn(),
  listSkillVersions: vi.fn(),
  getSkillMetrics: vi.fn(),
  listSkillImprovements: vi.fn(),
  analyzeSkillImprovements: vi.fn(),
  decideSkillImprovement: vi.fn(),
}));

import { listSkills, patchSkill, cloneSkill, getSkill,
  listSkillImprovements, decideSkillImprovement, previewSkill } from "../api";
import type { SkillDoc } from "../api";

const mk = (name: string, enabled: boolean): SkillDoc =>
  ({ name, skill: "шаблон " + name, experience: "", runs: 1, last: "",
     enabled, run_mode: "manual", max_concurrent: 1,
     misfire_policy: "skip" } as SkillDoc);

const ACTIVE = mk("контроль-очереди", true);
const ARCHIVED = mk("авто-трейдинг", false);

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(listSkills).mockResolvedValue([ACTIVE, ARCHIVED]);
});

describe("SkillsPanel — архив выключенных скилов (T355)", () => {
  it("архивный скил не в активном списке, но виден в секции «Архив»", async () => {
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    // активный скил в списке, счётчик архива в шапке
    expect(await screen.findByText(/контроль-очереди/)).toBeInTheDocument();
    expect(screen.getByText(/1 в архиве/)).toBeInTheDocument();
    // архивный скил скрыт из активного списка
    expect(screen.queryByText(/авто-трейдинг/)).not.toBeInTheDocument();
    // ...но секция архива на месте
    expect(screen.getByText(/Архив · 1/)).toBeInTheDocument();
  });

  it("кнопка «↩» возвращает скил из архива (PATCH enabled=true)", async () => {
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    // раскрываем архив
    fireEvent.click(await screen.findByText(/Архив · 1/));
    expect(screen.getByText(/авто-трейдинг/)).toBeInTheDocument();
    // жмём восстановление
    vi.mocked(patchSkill).mockResolvedValue({ ...ARCHIVED, enabled: true });
    vi.mocked(listSkills).mockResolvedValue([ACTIVE, { ...ARCHIVED, enabled: true }]);
    fireEvent.click(screen.getByTitle("Вернуть скил в активные (enabled=true)"));
    expect(patchSkill).toHaveBeenCalledWith("авто-трейдинг", { enabled: true });
    // после восстановления список перечитан: архив пуст, скил стал активным
    expect(await screen.findByText(/0 в архиве/)).toBeInTheDocument();
    expect(screen.queryByText(/Архив · 1/)).not.toBeInTheDocument();
    expect(screen.getByText(/авто-трейдинг/)).toBeInTheDocument();
  });
});

describe("SkillsPanel — клонирование скила (§23.1, T384 проход 14)", () => {
  it("кнопка «⧉ Клонировать» создаёт копию с подставленным именем", async () => {
    vi.mocked(getSkill).mockResolvedValue(ACTIVE);
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByTitle(/Создать копию скила/));
    // поле имени предзаполнено суффиксом «-копия»
    const input = await screen.findByPlaceholderText("имя копии");
    expect(input).toHaveValue("контроль-очереди-копия");
    vi.mocked(cloneSkill).mockResolvedValue({
      ...ACTIVE,
      name: "контроль-очереди-копия",
    });
    vi.mocked(listSkills).mockResolvedValue([
      ACTIVE,
      { ...ACTIVE, name: "контроль-очереди-копия" },
      ARCHIVED,
    ]);
    fireEvent.click(screen.getByTitle("Создать клон с этим именем"));
    expect(cloneSkill).toHaveBeenCalledWith(
      "контроль-очереди",
      "контроль-очереди-копия",
    );
    expect(
      await screen.findByText(/Клон создан: контроль-очереди-копия/),
    ).toBeInTheDocument();
  });
});


describe("SkillsPanel — Self-Improvement (§36, T384 проход 15)", () => {
  it("вкладка «Улучшения» показывает предложения; «Принять» вызывает API", async () => {
    vi.mocked(getSkill).mockResolvedValue(ACTIVE);
    vi.mocked(listSkillImprovements).mockResolvedValue({
      skill: ACTIVE.name,
      enabled: true,
      proposals: [
        {
          id: "imp-1",
          skill: ACTIVE.name,
          at: "2026-11-04T06:00:00",
          task_id: "2026-11-04-T390",
          kind: "retries",
          severity: "medium",
          title: "Этап «память» исчерпал retry (3/3)",
          facts: ["экземпляр 2026-11-04-T390: blocked после 3 попыток"],
          occurrences: 2,
          status: "proposed",
        },
      ],
    });
    vi.mocked(decideSkillImprovement).mockResolvedValue({
      ok: true, id: "imp-1", status: "accepted", applied: {},
    });
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByText("🔮 Улучшения"));
    expect(await screen.findByText(/исчерпал retry/)).toBeInTheDocument();
    expect(screen.getByText(/повторов: 2/)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("improve-accept"));
    expect(decideSkillImprovement).toHaveBeenCalledWith(
      "контроль-очереди", "imp-1", "accept", "",
    );
    expect(await screen.findByText(/✔ принято/)).toBeInTheDocument();
  });

  it("отклонение запрашивает причину и передаёт её в API", async () => {
    vi.mocked(getSkill).mockResolvedValue(ACTIVE);
    vi.mocked(listSkillImprovements).mockResolvedValue({
      skill: ACTIVE.name,
      enabled: true,
      proposals: [
        {
          id: "imp-2",
          skill: ACTIVE.name,
          at: "2026-11-04T06:00:00",
          kind: "slow",
          severity: "low",
          title: "Запуск t9 занял 600 с",
          facts: [],
          status: "proposed",
        },
      ],
    });
    vi.mocked(decideSkillImprovement).mockResolvedValue({
      ok: true, id: "imp-2", status: "rejected", applied: {},
    });
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByText("🔮 Улучшения"));
    fireEvent.click(await screen.findByTestId("improve-reject"));
    const input = await screen.findByTestId("improve-reject-comment");
    fireEvent.change(input, { target: { value: "норма" } });
    fireEvent.click(screen.getByText("✖"));
    expect(decideSkillImprovement).toHaveBeenCalledWith(
      "контроль-очереди", "imp-2", "reject", "норма",
    );
  });
});

// Регрессия T450: после сохранения настроек (T050 закрывает редактор,
// skillForm=null) вкладка «Настройки» показывала только «Шаблон не загружен»
// и форму было не открыть без перетыкания скила в списке.
describe("SkillsPanel — повторное открытие настроек после сохранения (T450)", () => {
  it("вкладка «Настройки» после сохранения снова загружает форму скила", async () => {
    vi.mocked(getSkill).mockResolvedValue(ACTIVE);
    vi.mocked(patchSkill).mockResolvedValue(ACTIVE);
    vi.mocked(listSkills).mockResolvedValue([ACTIVE, ARCHIVED]);
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByText(/контроль-очереди/));
    // форма настроек открыта по клику на скил
    fireEvent.click(await screen.findByText("⚙ Настройки"));
    expect(
      await screen.findByPlaceholderText(/например «контроль очереди»/),
    ).toBeInTheDocument();
    expect(screen.queryByText("Шаблон не загружен.")).not.toBeInTheDocument();
    // сохранение закрывает редактор и уводит на обзор (T050)
    fireEvent.click(screen.getByText("Сохранить"));
    await waitFor(() => expect(patchSkill).toHaveBeenCalled());
    // регрессия T450: повторный клик по «Настройки» заново загружает шаблон
    fireEvent.click(screen.getByText("⚙ Настройки"));
    expect(
      await screen.findByPlaceholderText(/например «контроль очереди»/),
    ).toBeInTheDocument();
    expect(screen.queryByText("Шаблон не загружен.")).not.toBeInTheDocument();
  });
});

describe("SkillsPanel — параметры запуска", () => {
  it("показывает флажки и передаёт явно снятый флажок в предпросмотр", async () => {
    const skill: SkillDoc = {
      ...ACTIVE,
      name: "мой-клон",
      inputs: [
        { name: "incoming", label: "Входящие для разбора", type: "string" },
        { name: "allow_report", label: "Готовить сводку", type: "boolean", default: true },
      ],
    };
    vi.mocked(listSkills).mockResolvedValue([skill]);
    vi.mocked(getSkill).mockResolvedValue(skill);
    vi.mocked(previewSkill).mockResolvedValue({
      name: skill.name, text: "Предпросмотр", inputs: {}, success_criteria: [],
    });
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByText(/📋 Запуски|🕒 Запуски|Запуски/));
    const report = await screen.findByRole("checkbox", { name: "Готовить сводку" });
    expect(report).toBeChecked();
    fireEvent.click(report);
    fireEvent.change(screen.getByRole("textbox", { name: "Входящие для разбора" }), {
      target: { value: "Письмо E-1" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Предпросмотр/ }));
    expect(previewSkill).toHaveBeenCalledWith(skill.name, {
      incoming: "Письмо E-1",
      allow_report: false,
    });
  });

  it("принимает JSON для шаблонов без подписанных полей", async () => {
    vi.mocked(getSkill).mockResolvedValue(ACTIVE);
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    fireEvent.click(await screen.findByText(/Запуски/));
    const json = await screen.findByDisplayValue("{}");
    fireEvent.change(json, { target: { value: '{"flag":true}' } });
    fireEvent.click(screen.getByRole("button", { name: /Предпросмотр/ }));
    expect(previewSkill).toHaveBeenCalledWith(ACTIVE.name, { flag: true });
  });
});
