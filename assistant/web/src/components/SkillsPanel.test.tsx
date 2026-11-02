import { render, screen, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import SkillsPanel from "./SkillsPanel";

// Регрессия T355 (вопрос владельца 01.11): навык с enabled=false не удаляется,
// а уходит в архив. Раньше панель показывала только активные навыки —
// выключенный навык «исчезал» и его было нельзя найти и вернуть.
// Теперь под списком есть свёрнутая секция «🗄 Архив» с кнопкой «↩».

vi.mock("../api", () => ({
  getSkill: vi.fn(),
  listSkills: vi.fn(),
  patchSkill: vi.fn(),
  previewSkill: vi.fn(),
  renameSkill: vi.fn(),
  runSkill: vi.fn(),
  stopTask: vi.fn(),
}));

import { listSkills, patchSkill } from "../api";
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

describe("SkillsPanel — архив выключенных навыков (T355)", () => {
  it("архивный навык не в активном списке, но виден в секции «Архив»", async () => {
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    // активный навык в списке, счётчик архива в шапке
    expect(await screen.findByText(/контроль-очереди/)).toBeInTheDocument();
    expect(screen.getByText(/1 в архиве/)).toBeInTheDocument();
    // архивный навык скрыт из активного списка
    expect(screen.queryByText(/авто-трейдинг/)).not.toBeInTheDocument();
    // ...но секция архива на месте
    expect(screen.getByText(/Архив · 1/)).toBeInTheDocument();
  });

  it("кнопка «↩» возвращает навык из архива (PATCH enabled=true)", async () => {
    render(<SkillsPanel onClose={() => {}} tasks={[]} />);
    // раскрываем архив
    fireEvent.click(await screen.findByText(/Архив · 1/));
    expect(screen.getByText(/авто-трейдинг/)).toBeInTheDocument();
    // жмём восстановление
    vi.mocked(patchSkill).mockResolvedValue({ ...ARCHIVED, enabled: true });
    vi.mocked(listSkills).mockResolvedValue([ACTIVE, { ...ARCHIVED, enabled: true }]);
    fireEvent.click(screen.getByTitle("Вернуть навык в активные (enabled=true)"));
    expect(patchSkill).toHaveBeenCalledWith("авто-трейдинг", { enabled: true });
    // после восстановления список перечитан: архив пуст, навык стал активным
    expect(await screen.findByText(/0 в архиве/)).toBeInTheDocument();
    expect(screen.queryByText(/Архив · 1/)).not.toBeInTheDocument();
    expect(screen.getByText(/авто-трейдинг/)).toBeInTheDocument();
  });
});
