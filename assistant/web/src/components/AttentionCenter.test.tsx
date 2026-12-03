/** Тесты AttentionCenter (промпт 09/30, T1505): loading/empty/error,
 *  карточки по типам источников, действие и snooze через API-моки. */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import AttentionCenter from "./AttentionCenter";
import type { AttentionItem, AttentionCount } from "../api";

const listMock = vi.fn();
const countMock = vi.fn();
const actMock = vi.fn();
const snoozeMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    getAttention: (...a: unknown[]) => listMock(...(a as [])),
    getAttentionCount: () => countMock(),
    attentionAct: (...a: unknown[]) => actMock(...(a as [])),
    attentionSnooze: (...a: unknown[]) => snoozeMock(...(a as [])),
    getAttentionDigest: vi.fn().mockResolvedValue({ text: "", count: 0 }),
  };
});

const ITEM: AttentionItem = {
  schema_version: "1.0",
  attention_id: "a-abc123",
  origin_type: "task_clarify",
  origin_id: "2026-11-30-T1:clarify",
  origin_revision: 5,
  task_id: "2026-11-30-T1",
  title: "Согласовать письмо",
  reason: "Какой вариант письма отправлять?",
  urgency: "high",
  blocking: "high",
  risk: "medium",
  recommended_action: "ответить на вопрос в чате задачи",
  choices: [{ id: "answer", title: "Ответить", requires_text: true }],
  status: "open",
  ranking: {
    score: 57.5,
    base: 30,
    blocking: 20,
    risk: 5,
    wait: 2.5,
    waiting_hours: 1.2,
    explanation: "urgency=high(30) + blocking=high(20) + risk=medium(5) + wait 1.2ч(+2.5)",
  },
};

const COUNT: AttentionCount = { pending: 1, urgent: 1, by_origin: { task_clarify: 1 } };

beforeEach(() => {
  listMock.mockReset().mockResolvedValue({
    schema_version: "1.0",
    filter: "pending",
    items: [ITEM],
    count: 1,
    summary: COUNT,
  });
  countMock.mockReset().mockResolvedValue(COUNT);
  actMock.mockReset().mockResolvedValue({
    decision: { attention_id: ITEM.attention_id, choice: "answer", at: "" },
    repeated: false,
  });
  snoozeMock.mockReset().mockResolvedValue({ attention_id: ITEM.attention_id, until: "" });
});

describe("AttentionCenter", () => {
  it("показывает карточку с вопросом и приоритетом", async () => {
    render(<AttentionCenter onClose={() => {}} onOpenTask={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Какой вариант письма/)).toBeTruthy());
    expect(screen.getByText("Ждёт ответа")).toBeTruthy();
    expect(screen.getByText(/приоритет 57.5/)).toBeTruthy();
  });

  it("empty-состояние: все решения приняты", async () => {
    listMock.mockResolvedValue({
      schema_version: "1.0", filter: "pending", items: [], count: 0,
      summary: { pending: 0, urgent: 0, by_origin: {} },
    });
    render(<AttentionCenter onClose={() => {}} onOpenTask={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Пусто — все решения приняты/)).toBeTruthy());
  });

  it("error-состояние при сбое загрузки", async () => {
    listMock.mockRejectedValue(new Error("boom"));
    render(<AttentionCenter onClose={() => {}} onOpenTask={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Не удалось загрузить центр/)).toBeTruthy());
  });

  it("ответ с текстом уходит в act с ревизией источника", async () => {
    render(<AttentionCenter onClose={() => {}} onOpenTask={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Ответить…/)).toBeTruthy());
    fireEvent.click(screen.getByText(/Ответить…/));
    const area = await screen.findByLabelText("Ответить");
    fireEvent.change(area, { target: { value: "Вариант Б" } });
    fireEvent.click(screen.getByRole("button", { name: "Ответить" }));
    await waitFor(() =>
      expect(actMock).toHaveBeenCalledWith("a-abc123", "answer", "Вариант Б", 5));
  });

  it("snooze прячет пункт и обновляет список", async () => {
    render(<AttentionCenter onClose={() => {}} onOpenTask={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Отложить на час/)).toBeTruthy());
    fireEvent.click(screen.getByText(/Отложить на час/));
    await waitFor(() => expect(snoozeMock).toHaveBeenCalledWith("a-abc123", 3600));
    expect(listMock).toHaveBeenCalledTimes(2);
  });
});
