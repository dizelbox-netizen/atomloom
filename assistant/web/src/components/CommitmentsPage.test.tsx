/** Тесты CommitmentsPage (промпт 07/30, T1506): loading/empty/error,
 *  карточка со сроком/источником, подтверждение, черновик напоминания
 *  (без кнопки отправки), фильтр просрочки. */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import CommitmentsPage from "./CommitmentsPage";
import type { Commitment, CommitmentPage } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    getCommitments: (...a: unknown[]) => listMock(...(a as [])),
    commitAction: (...a: unknown[]) => actionMock(...(a as [])),
  };
});

const ITEM: Commitment = {
  commitment_id: "cm-abc123",
  schema_version: 1,
  subject: "Прислать спецификацию фичи 07",
  owner: "owner",
  other_party: "email:ivanov@example.com",
  due_at: "2026-12-03T18:00:00+03:00",
  time_zone: "Europe/Moscow",
  scope: "global",
  status: "waiting",
  next_check: "2026-12-03T18:00:00+03:00",
  snooze_until: null,
  source_refs: [{ kind: "message", ref: "chat:thread-123", at: "2026-11-30T12:00:00+03:00" }],
  related_task_ids: ["task:2026-11-30-T1"],
  confidence: "high",
  reviewed: true,
  reminder_draft: null,
  created: "2026-11-30T12:00:00+00:00",
  updated: "2026-11-30T12:00:00+00:00",
  version: 2,
  history: [
    { at: "2026-11-30T12:00:00+00:00", action: "proposed", by: "agent" },
    { at: "2026-11-30T13:00:00+00:00", action: "confirmed", by: "owner" },
  ],
  body: "",
};

const SUMMARY = { total: 1, waiting: 1, overdue: 0, proposed: 0 };

function page(items: Commitment[], summary = SUMMARY): CommitmentPage {
  return { schema_version: 1, filter: "waiting", items, count: items.length, summary };
}

beforeEach(() => {
  listMock.mockReset().mockResolvedValue(page([ITEM]));
  actionMock.mockReset().mockResolvedValue({ commitment: ITEM, repeated: false });
});

describe("CommitmentsPage", () => {
  it("показывает карточку с ответственным, сроком и источником", async () => {
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Прислать спецификацию/)).toBeTruthy());
    expect(screen.getByText(/email:ivanov@example.com/)).toBeTruthy();
    expect(screen.getByText(/chat:thread-123/)).toBeTruthy();
    expect(screen.getByText(/срок:/)).toBeTruthy();
  });

  it("empty-состояние", async () => {
    listMock.mockResolvedValue(page([], { total: 0, waiting: 0, overdue: 0, proposed: 0 }));
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/По этому фильтру обязательств нет/)).toBeTruthy());
  });

  it("error-состояние", async () => {
    listMock.mockRejectedValue(new Error("boom"));
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
    expect(screen.getByText(/Не удалось загрузить/)).toBeTruthy();
  });

  it("просроченная карточка помечена", async () => {
    listMock.mockResolvedValue(page([{ ...ITEM, due_at: "2020-01-01T00:00:00+00:00" }]));
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("просрочено")).toBeTruthy());
  });

  it("подтверждение вызывает confirm и показывает уведомление", async () => {
    listMock.mockResolvedValue(page([{ ...ITEM, status: "proposed" }]));
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Подтвердить")).toBeTruthy());
    fireEvent.click(screen.getByText("Подтвердить"));
    await waitFor(() => expect(actionMock).toHaveBeenCalledWith(
      "cm-abc123", "confirm", {}));
    expect(screen.getByText("Подтверждено — ждём")).toBeTruthy();
  });

  it("черновик напоминания: показан целиком, кнопки отправки нет", async () => {
    listMock.mockResolvedValue(page([{
      ...ITEM,
      reminder_draft: {
        to: "email:ivanov@example.com",
        text: "Напоминание: прислать спецификацию",
        reason: "просрочено",
        created_at: "2026-11-30T13:00:00+00:00",
      },
    }]));
    render(<CommitmentsPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Черновик напоминания/)).toBeTruthy());
    expect(screen.getByText(/Напоминание: прислать спецификацию/)).toBeTruthy();
    const buttons = Array.from(document.querySelectorAll("button")).map((b) => b.textContent || "");
    expect(buttons.some((t) => /отправ/i.test(t))).toBe(false);
  });
});
