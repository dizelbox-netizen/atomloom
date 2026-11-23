import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import CloneStatusPanel from "./CloneStatusPanel";
import { getCloneStatus, type CloneStatusBoard } from "../api";

vi.mock("../api", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api")>(),
  getCloneStatus: vi.fn(),
}));

const board: CloneStatusBoard = {
  task_id: "2026-11-18-T1159",
  generated_at: "2026-11-18T21:21:48+03:00",
  summary: {
    chats_total: 2,
    chats_waits_owner: 1,
    chats_answered: 1,
    chatzone_status: "ok",
    tasks_open: 29,
    tasks_sampled: 2,
    tasks_by_status: { "In Review": 1, Backlog: 1 },
    jit_live: true,
    jit_error: null,
  },
  chats: [
    {
      channel: "oms-local",
      thread_id: "v1",
      thread_url: "https://chatzone.o3t.ru/ozon/pl/v1",
      last_at: "2026-11-18T15:29:05.864Z",
      last_by_owner: false,
      state: "waits_owner",
      last_text: "покупка дополнительных токенов не компенсируются",
      posts: 6,
      owner_posts: 0,
    },
    {
      channel: "oms-ai-doc",
      thread_id: "v2",
      last_at: "2026-11-16T13:06:34.623Z",
      last_by_owner: true,
      state: "answered",
      last_text: "вопрос закрыт",
      posts: 3,
      owner_posts: 1,
    },
  ],
  tasks: [
    {
      key: "OMS-10149",
      url: "https://jit.o3.ru/browse/OMS-10149",
      summary: "[core-archive] Пагинация и предсказуемая выдача постингов из архива",
      status: "Backlog",
      due: null,
      action: "не начата",
      source: "live",
    },
  ],
};

describe("CloneStatusPanel — табло «Дела»", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("показывает сводку, треды со статусами и задачи JIT", async () => {
    vi.mocked(getCloneStatus).mockResolvedValue({ ok: true, board });
    render(<CloneStatusPanel onClose={() => {}} />);

    const chatsRegion = await screen.findByRole("region", { name: "Треды чатзона" });
    expect(within(chatsRegion).getByText("oms-local")).toBeInTheDocument();
    expect(within(chatsRegion).getByText("Ждёт вашего ответа")).toBeInTheDocument();
    expect(within(chatsRegion).getByText("Отвечено клоном")).toBeInTheDocument();

    const tasksRegion = screen.getByRole("region", { name: "Задачи JIT" });
    expect(within(tasksRegion).getByText("OMS-10149")).toBeInTheDocument();
    expect(within(tasksRegion).getByText("Backlog")).toBeInTheDocument();
    expect(screen.getByText("Ждут вашего ответа")).toBeInTheDocument();
    expect(screen.getByText("Открытых задач")).toBeInTheDocument();
  });

  it("показывает причину, когда табло ещё не собиралось", async () => {
    vi.mocked(getCloneStatus).mockResolvedValue({
      ok: false,
      reason: "Табло ещё не собиралось",
    });
    render(<CloneStatusPanel onClose={() => {}} />);
    expect(await screen.findByText("Табло ещё не собиралось")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Треды чатзона" })).not.toBeInTheDocument();
  });
});
