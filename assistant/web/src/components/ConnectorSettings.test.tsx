import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  addEmailAccount, checkEmailAccount, getEmailAccounts, patchEmailAccount,
  startMicrosoftMailLogin, finishMicrosoftMailLogin,
} from "../api";
import ConnectorSettings from "./ConnectorSettings";

vi.mock("../api", () => ({
  addEmailAccount: vi.fn(), checkEmailAccount: vi.fn(), getEmailAccounts: vi.fn(),
  patchEmailAccount: vi.fn(), startMicrosoftMailLogin: vi.fn(), finishMicrosoftMailLogin: vi.fn(),
}));

const account = {
  id: "first", provider: "custom" as const, login: "home@example.test", label: "Личный ящик",
  imap_host: "imap.example.test", imap_port: 993, smtp_host: "smtp.example.test",
  smtp_port: 465, collect: true, send: true,
};

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getEmailAccounts).mockResolvedValue({ accounts: [
    account, { ...account, label: "Рабочий ящик", id: "second", login: "work@example.test" },
  ] });
});

const change = (label: RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

async function open() {
  const view = render(<ConnectorSettings connector="Исходящие уведомления" kind="smtp" />);
  expect(getEmailAccounts).not.toHaveBeenCalled();
  click("Настроить почту");
  await screen.findByText("Рабочий ящик");
  return view;
}

describe("Настройки коннектора", () => {
  it("загружает аккаунты только по запросу и не даёт читать, удалять или отправлять", async () => {
    const view = await open();
    expect(screen.getByText("Личный ящик")).toBeVisible();
    expect(screen.queryByRole("button", { name: /письма|написать|отправить|удалить/i })).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(getEmailAccounts).toHaveBeenCalledTimes(1);
    expect(checkEmailAccount).not.toHaveBeenCalled();
    change(/^Пароль приложения$/, "hidden-value");
    for (const connector of ["Почта", "ChatZone", "GitLab", "Safari", "Входящие", "Моя система"]) {
      view.rerender(<ConnectorSettings connector={connector} />);
      expect(view.container).toBeEmptyDOMElement();
    }
    view.rerender(<ConnectorSettings connector="Исходящие уведомления" kind="smtp" />);
    expect(screen.queryByDisplayValue("hidden-value")).toBeNull();
    expect(getEmailAccounts).toHaveBeenCalledTimes(1);
  });

  it("сохраняет пользовательские порты TLS и не включает фоновые действия", async () => {
    await open();
    vi.mocked(addEmailAccount).mockResolvedValue({ ok: true, account });
    expect(screen.getByLabelText(/Порт IMAP/)).toHaveValue(993);
    expect(screen.getByLabelText(/Порт SMTP/)).toHaveValue(465);
    change(/Логин/, "custom@example.test");
    change(/^Пароль приложения$/, "hidden-value");
    change(/сервер IMAP/, "read.example.test");
    change(/сервер SMTP/, "write.example.test");
    change(/Порт IMAP/, "0");
    click("Сохранить ящик");
    expect(screen.getByText(/от 1 до 65535/)).toBeVisible();
    expect(addEmailAccount).not.toHaveBeenCalled();
    change(/Порт IMAP/, "1993");
    change(/Порт SMTP/, "1465");
    click("Сохранить ящик");
    await screen.findByText(/Ящик сохранён/);
    expect(addEmailAccount).toHaveBeenCalledWith(expect.objectContaining({
      provider: "custom", imap_host: "read.example.test", imap_port: 1993, smtp_host: "write.example.test",
      smtp_port: 1465, login: "custom@example.test", password: "hidden-value", collect: false, send: false,
    }));
    expect(screen.queryByDisplayValue("hidden-value")).toBeNull();
  });

  it("проверяет и меняет пароль только у выбранного ящика и скрывает ответы серверов", async () => {
    await open();
    vi.mocked(checkEmailAccount).mockResolvedValue({
      ok: false, imap: true, smtp: false, errors: ["raw-private-token"],
    });
    fireEvent.click(screen.getAllByRole("button", { name: "Проверить подключение" })[1]);
    expect(await screen.findByText(/IMAP подключён. Не удалось подключиться к SMTP/)).toBeVisible();
    expect(checkEmailAccount).toHaveBeenCalledWith("second");
    fireEvent.click(screen.getAllByRole("button", { name: "Обновить пароль" })[1]);
    change(/Новый пароль/, "new-password-value");
    vi.mocked(patchEmailAccount).mockRejectedValue(new Error("raw-private-token"));
    click("Сохранить пароль");
    await screen.findByText(/Не удалось сохранить пароль/);
    expect(patchEmailAccount).toHaveBeenCalledWith("second", { password: "new-password-value" });
    expect(screen.queryByText(/raw-private-token/)).toBeNull();
    expect(screen.queryByDisplayValue("new-password-value")).toBeNull();
  });

  it("подключает Exchange и Microsoft 365 через отдельные способы входа", async () => {
    await open();
    vi.mocked(addEmailAccount).mockResolvedValue({ ok: true, account });
    change(/Тип почты/, "exchange");
    change(/Логин/, "work@example.test");
    change(/Адрес Exchange/, "https://example.test/EWS/Exchange.asmx");
    change(/^Пароль приложения$/, "app-value");
    click("Подключить Exchange");
    await screen.findByText(/Входящие доступны/);
    expect(addEmailAccount).toHaveBeenCalledWith(expect.objectContaining({ replace_id: "second", provider: "exchange" }));
    change(/Тип почты/, "microsoft365");
    expect(screen.queryByLabelText(/^Пароль приложения$/)).toBeNull();
    change(/Логин/, "other@example.test");
    vi.mocked(startMicrosoftMailLogin).mockResolvedValue({ login_id: "private-login", user_code: "ABCD", retry_after: 5 });
    vi.mocked(finishMicrosoftMailLogin).mockResolvedValue({ pending: false, account });
    click("Войти через Microsoft");
    expect(await screen.findByText("ABCD")).toBeVisible();
    expect(screen.queryByText("private-login")).toBeNull();
    click("Завершить вход");
    await waitFor(() => expect(finishMicrosoftMailLogin).toHaveBeenCalledWith("private-login"));
  });
});
