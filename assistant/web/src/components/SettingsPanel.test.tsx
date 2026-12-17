import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  addEmailAccount, finishMicrosoftMailLogin, getEmailAccounts, getSettings, startMicrosoftMailLogin,
} from "../api";
import SettingsPanel from "./SettingsPanel";

vi.mock("../api", () => ({
  addEmailAccount: vi.fn(),
  getEmailAccounts: vi.fn(),
  getSettings: vi.fn(),
  startMicrosoftMailLogin: vi.fn(),
  finishMicrosoftMailLogin: vi.fn(),
}));

const existing = {
  id: "old", label: "Рабочая почта", provider: "custom" as const,
  login: "owner@ozon.ru", imap_host: "imap4.o3.ru", imap_port: 993, smtp_host: "",
  smtp_port: 0, collect: true, send: false,
};

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getSettings).mockResolvedValue({
    providers: {},
    roles: {
      exec: { provider: "", model: "", providers: [] },
      adviser: { provider: "", model: "", providers: [] },
    },
    exec: { enabled: false, max_timeout_s: 10, max_bytes: 1000 },
    integrations: [], bridge_tools: [],
  });
  vi.mocked(getEmailAccounts).mockResolvedValue({ accounts: [existing] });
});

describe("Почта Exchange и Microsoft 365", () => {
  it("показывает сервер Ozon и передаёт ID исходной записи для замены", async () => {
    vi.mocked(addEmailAccount).mockResolvedValue({
      ok: true, account: { ...existing, provider: "exchange" },
    });
    render(<SettingsPanel onClose={() => {}} />);
    fireEvent.click(await screen.findByRole("button", { name: "Почта" }));
    fireEvent.change(await screen.findByLabelText("Тип почты"), { target: { value: "exchange" } });
    fireEvent.change(screen.getByPlaceholderText("почтовый адрес"), { target: { value: existing.login } });
    expect(await screen.findByDisplayValue("https://mailsec.o3t.ru/EWS/Exchange.asmx")).toBeTruthy();
    expect(await screen.findByText(/новое подключение заменит существующее/)).toBeTruthy();
    fireEvent.change(screen.getByPlaceholderText("код приложения:доменный пароль"), {
      target: { value: "code:password" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Подключить Exchange" }));
    await waitFor(() => expect(addEmailAccount).toHaveBeenCalledWith(expect.objectContaining({
      provider: "exchange", replace_id: "old", login: existing.login,
      ews_url: "https://mailsec.o3t.ru/EWS/Exchange.asmx", collect: false, send: false,
    })));
  });

  it("показывает код входа Microsoft и завершает подключение без поля пароля", async () => {
    vi.mocked(startMicrosoftMailLogin).mockResolvedValue({ login_id: "flow", user_code: "ABCD", retry_after: 5 });
    vi.mocked(finishMicrosoftMailLogin).mockResolvedValue({
      pending: false, account: { ...existing, provider: "microsoft365" },
    });
    render(<SettingsPanel onClose={() => {}} />);
    fireEvent.click(await screen.findByRole("button", { name: "Почта" }));
    fireEvent.change(await screen.findByLabelText("Тип почты"), { target: { value: "microsoft365" } });
    fireEvent.change(screen.getByPlaceholderText("почтовый адрес"), { target: { value: "person@example.com" } });
    fireEvent.change(screen.getByPlaceholderText("Application (client) ID"), { target: { value: "client-id" } });
    expect(screen.queryByPlaceholderText("пароль приложения")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Войти через Microsoft" }));
    expect(await screen.findByText("ABCD")).toBeTruthy();
    expect(startMicrosoftMailLogin).toHaveBeenCalledWith(expect.objectContaining({
      login: "person@example.com", client_id: "client-id",
    }));
    fireEvent.click(screen.getByRole("button", { name: "Завершить вход" }));
    expect(await screen.findByText(/Microsoft 365 подключён/)).toBeTruthy();
    expect(finishMicrosoftMailLogin).toHaveBeenCalledWith("flow");
    expect(addEmailAccount).not.toHaveBeenCalled();
  });
});
