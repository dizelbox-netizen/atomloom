// Контакты (Relationship Context, промпт 11/30, T1509): загрузка, пустое
// состояние, карточка с фактами и кнопка split.
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import ContactsPanel from "./ContactsPanel";
import type { Contact, ContactContextCard } from "../api";

vi.mock("../api", () => ({
  listContacts: vi.fn(),
  getContactContext: vi.fn(),
  createContact: vi.fn(),
  splitContact: vi.fn(),
}));

// window.prompt (split-подтверждение) в jsdom всегда null — подменяем.
vi.spyOn(window, "prompt").mockReturnValue("email:anna2@corp.ru");

import {
  listContacts,
  getContactContext,
  splitContact,
} from "../api";

const contact: Contact = {
  id: "c-1",
  scope: "global",
  identifiers: ["email:anna@corp.ru", "email:anna2@corp.ru"],
  display_name: "Анна Смирнова",
  version: 1,
  updated: "2026-11-30T10:00:00+00:00",
};

const card: ContactContextCard = {
  contact,
  commitments: [
    { task_id: "T1", title: "Отправить отчёт", status: "open", updated: "2026-11-30T10:00:00+00:00" },
  ],
  topics: [],
  questions: [],
  facts: [
    {
      fact_id: "f-1",
      kind: "fact",
      text: "Работает в OMS",
      source_ref: "task:T1",
      observed_at: "2026-11-30T10:00:00+00:00",
      status: "active",
      availability: "ok",
    },
  ],
  active_facts: [],
  schema_version: 1,
  generated_at: "2026-11-30T10:00:00+00:00",
  actor: "owner",
};

beforeEach(() => {
  vi.mocked(listContacts).mockResolvedValue({ entries: [contact], enabled: true });
  vi.mocked(getContactContext).mockResolvedValue(card);
  vi.mocked(splitContact).mockReset();
});

describe("ContactsPanel", () => {
  it("загружает список и показывает пустое состояние при отсутствии", async () => {
    vi.mocked(listContacts).mockResolvedValueOnce({ entries: [], enabled: true });
    render(<ContactsPanel onClose={() => {}} />);
    await waitFor(() =>
      expect(screen.getByText(/Контактов нет/)).toBeInTheDocument(),
    );
  });

  it("показывает состояние «выключено»", async () => {
    vi.mocked(listContacts).mockResolvedValueOnce({ entries: [], enabled: false });
    render(<ContactsPanel onClose={() => {}} />);
    await waitFor(() =>
      expect(screen.getByText(/выключены настройкой/)).toBeInTheDocument(),
    );
  });

  it("ошибка загрузки видна как alert", async () => {
    vi.mocked(listContacts).mockRejectedValueOnce(new Error("сеть недоступна"));
    render(<ContactsPanel onClose={() => {}} />);
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(/сеть недоступна/),
    );
  });

  it("карточка контакта: обязательства и факты с источниками", async () => {
    render(<ContactsPanel onClose={() => {}} />);
    fireEvent.click(await screen.findByText("Анна Смирнова"));
    await waitFor(() =>
      expect(screen.getByTestId("contact-card")).toBeInTheDocument(),
    );
    expect(screen.getByText("Обязательства")).toBeInTheDocument();
    expect(screen.getByText("Отправить отчёт")).toBeInTheDocument();
    expect(screen.getByText("Работает в OMS")).toBeInTheDocument();
    expect(screen.getByText("источник")).toBeInTheDocument();
  });

  it("ошибка загрузки карточки — error состояние", async () => {
    vi.mocked(getContactContext).mockRejectedValue(new Error("нет доступа"));
    render(<ContactsPanel onClose={() => {}} />);
    fireEvent.click(await screen.findByText("Анна Смирнова"));
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(/нет доступа/),
    );
  });

  it("split требует подтверждение и вызывает API с confirm", async () => {
    vi.mocked(splitContact).mockResolvedValue({ contact });
    render(<ContactsPanel onClose={() => {}} />);
    fireEvent.click(await screen.findByText("Анна Смирнова"));
    fireEvent.click(await screen.findByText("Этот контакт объединён ошибочно"));
    fireEvent.click(screen.getByText("Этот контакт объединён ошибочно"));
    await waitFor(() => expect(splitContact).toHaveBeenCalled());
    expect(vi.mocked(splitContact).mock.calls[0][1]).toEqual([
      "email:anna2@corp.ru",
    ]);
  });
});
