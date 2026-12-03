/** Тесты InboxPage (промпт 08/30, T1507): карточка с классом/источником/
 *  обоснованием, empty/error, ручная классификация, создание задачи,
 *  массовый архив; блоки по источникам и массовое «Прочитано»
 *  (единый центр, уточнение владельца 03.12). */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import InboxPage from "./InboxPage";
import type { InboxItem, InboxPage as InboxPageData } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();
const bulkMock = vi.fn();
const linksMock = vi.fn();
const sourcesMock = vi.fn();

vi.mock("../api", () => {
  return {
    getInboxItems: (...a: unknown[]) => listMock(...(a as [])),
    inboxAction: (...a: unknown[]) => actionMock(...(a as [])),
    bulkInbox: (...a: unknown[]) => bulkMock(...(a as [])),
    getInboxLinks: (...a: unknown[]) => linksMock(...(a as [])),
    getInboxSources: (...a: unknown[]) => sourcesMock(...(a as [])),
  };
});

const ITEM: InboxItem = {
  item_id: "inb-abc12345",
  schema_version: 1,
  source: "email",
  external_id: "msg-42",
  content_version: "",
  thread_ref: null,
  item_type: "letter",
  sender: "Иванов <ivanov@example.com>",
  received_at: "2026-11-30T12:00:00+00:00",
  title: "Спецификация фичи 08 — до четверга",
  preview: "Обещал прислать спецификацию до четверга.",
  content_ref: "email://msg-42",
  permissions: "owner",
  scope: "work",
  classification: "task",
  confidence: "high",
  rationale: "обещание со сроком",
  evidence: ["обещал", "до четверга"],
  processing_status: "new",
  linked_task_ids: [],
  created_task_id: null,
  created: "2026-11-30T12:00:00+00:00",
  updated: "2026-11-30T12:00:00+00:00",
  version: 1,
  history: [{ at: "2026-11-30T12:00:00+00:00", action: "ingested", by: "agent" }],
  body: "",
};

const SUMMARY = { total: 1, new: 1, triaged: 0, archived: 0, unclassified: 0 };

function page(items: InboxItem[]): InboxPageData {
  const base: InboxPageData = { schema_version: 1, filter: "new", scope: "all", items, count: items.length, summary: SUMMARY };
  return base;
}

beforeEach(() => {
  listMock.mockReset().mockResolvedValue(page([ITEM]));
  actionMock.mockReset().mockResolvedValue({ item: ITEM, repeated: false });
  bulkMock.mockReset().mockResolvedValue({ ok_count: 1, results: [{ item_id: ITEM.item_id, ok: true }] });
  linksMock.mockReset().mockResolvedValue({ suggestions: [] });
  sourcesMock.mockReset().mockResolvedValue({
    sources: [{ source: "email", ok: true, error: "", at: "", watermark: "" }],
  });
});

describe("InboxPage", () => {
  it("показывает карточку с классом, отправителем и первоисточником", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Спецификация фичи 08/)).toBeTruthy());
    expect(screen.getByText(/Иванов/)).toBeTruthy();
    expect(screen.getByText(/msg-42/)).toBeTruthy();
    expect(screen.getByText(/Почему так:/)).toBeTruthy();
  });

  it("empty-состояние", async () => {
    listMock.mockResolvedValue(page([]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/событий с этим фильтром нет/)).toBeTruthy());
  });

  it("error-состояние", async () => {
    listMock.mockRejectedValue(new Error("boom"));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
    expect(screen.getByText(/Не удалось загрузить очередь/)).toBeTruthy();
  });
});

describe("InboxPage действия", () => {
  it("неясное событие классифицируется вручную (автодействий нет)", async () => {
    listMock.mockResolvedValue(page([{ ...ITEM, classification: "unclassified", rationale: "" }]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Неясное событие/)).toBeTruthy());
    fireEvent.click(screen.getByText("Идея"));
    await waitFor(() => expect(actionMock).toHaveBeenCalledWith(
      "inb-abc12345", "classify", { classification: "idea" }));
    expect(screen.getByText("Класс: Идея")).toBeTruthy();
  });

  it("создание задачи вызывает create-task", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Создать задачу")).toBeTruthy());
    fireEvent.click(screen.getAllByRole("button", { name: "Создать задачу" })[0]);
    await waitFor(() => expect(actionMock).toHaveBeenCalledWith(
      "inb-abc12345", "create-task", {}));
    expect(screen.getByText(/Задача создана/)).toBeTruthy();
  });

  it("массовый архив вызывает bulkInbox", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByLabelText("Выбрать Спецификация фичи 08 — до четверга")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Выбрать Спецификация фичи 08 — до четверга"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["inb-abc12345"], "archive", ""));
    expect(screen.getByText(/Массовое действие выполнено/)).toBeTruthy();
  });
});

describe("InboxPage единый центр (уточнение владельца 03.12)", () => {
  it("группирует список в блок по источнику с заголовком и выделением блока", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getAllByText(/Почта/).length).toBeGreaterThan(0));
    fireEvent.click(screen.getByLabelText("Выбрать весь блок Почта"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["inb-abc12345"], "archive", ""));
  });

  it("массовое «Отметить прочитанными» для писем вызывает bulk email-seen", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByLabelText("Выбрать Спецификация фичи 08 — до четверга")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Выбрать Спецификация фичи 08 — до четверга"));
    fireEvent.click(screen.getAllByRole("button", { name: /Отметить прочитанными/ })[0]);
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["inb-abc12345"], "email-seen", ""));
  });

  it("кнопка «Решено» архивирует карточку", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Решено")).toBeTruthy());
    fireEvent.click(screen.getAllByRole("button", { name: "Решено" })[0]);
    await waitFor(() => expect(actionMock).toHaveBeenCalledWith(
      "inb-abc12345", "archive", {}));
    expect(screen.getByText(/Решено — в архиве/)).toBeTruthy();
  });

  it("«Отклонить» ставит класс Игнор и архивирует", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Отклонить")).toBeTruthy());
    fireEvent.click(screen.getAllByRole("button", { name: "Отклонить" })[0]);
    await waitFor(() => expect(actionMock).toHaveBeenNthCalledWith(
      1, "inb-abc12345", "classify", { classification: "ignore" }));
    await waitFor(() => expect(actionMock).toHaveBeenNthCalledWith(
      2, "inb-abc12345", "archive", {}));
    expect(screen.getByText(/Отклонено/)).toBeTruthy();
  });

  it("degraded-источник показывает предупреждение", async () => {
    sourcesMock.mockResolvedValue({
      sources: [{ source: "chatzone", ok: false, error: "таймаут MCP", at: "2026-12-03T12:00:00+00:00", watermark: "" }],
    });
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Источник недоступен/)).toBeTruthy());
    expect(screen.getByText(/таймаут MCP/)).toBeTruthy();
  });
});
