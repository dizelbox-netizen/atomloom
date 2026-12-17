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
const threadMock = vi.fn();

vi.mock("../api", () => {
  return {
    getInboxItems: (...a: unknown[]) => listMock(...(a as [])),
    inboxAction: (...a: unknown[]) => actionMock(...(a as [])),
    bulkInbox: (...a: unknown[]) => bulkMock(...(a as [])),
    getInboxLinks: (...a: unknown[]) => linksMock(...(a as [])),
    getInboxSources: (...a: unknown[]) => sourcesMock(...(a as [])),
    getInboxThread: (...a: unknown[]) => threadMock(...(a as [])),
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

const CZ_ITEM: InboxItem = {
  ...ITEM,
  item_id: "inb-cz00001",
  source: "chatzone",
  thread_ref: "v004abc",
  sender: "5t4sykb8mtbqzx499c9c7qct7w",
  title: "\\[core\\] Фиск автоинкрементных полей <https://gitlab.ozon.ru/x/-/mr/1 · ~oms-mr-approval",
  preview: "\\[core\\] Фиск автоинкрементных полей <https://gitlab.ozon.ru/x/-/mr/1/diffs>",
  body: "",
  channel: "oms-mr-approval",
};

const SUMMARY = { total: 1, new: 1, triaged: 0, archived: 0, snoozed: 0, unclassified: 0 };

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
  threadMock.mockReset().mockResolvedValue({
    item_id: "inb-cz00001", thread_id: "t1", channel: "oms-local",
    reply_count: 0, root: null, replies: [], next_cursor: "",
  });
});

describe("InboxPage", () => {
  it("показывает карточку с классом, отправителем и первоисточником", async () => {
    render(<InboxPage onClose={() => {}} />);
    await screen.findByRole("heading", { name: ITEM.title });
    expect(screen.getByRole("article")).toHaveTextContent(ITEM.sender!);
    fireEvent.click(screen.getByText("Категория и действия"));
    expect(screen.getByText(/msg-42/)).toBeTruthy();
    expect(screen.getByText(/Почему так:/)).toBeTruthy();
  });

  it("чатзон-карточка: без markdown-экранирования, без URL в заголовке, без сырого id", async () => {
    listMock.mockResolvedValue(page([CZ_ITEM]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.queryAllByText(/Фиск автоинкрементных полей/).length).toBeGreaterThan(0));
    const heading = screen.getByText((_, el) =>
      el?.tagName === "SPAN" && el.textContent === "[core] Фиск автоинкрементных полей");
    expect(heading).toBeTruthy();
    expect(screen.queryByText(/\\\[core\\\]/)).toBeNull();
    expect(screen.queryByText(/5t4sykb8mtbqzx499/)).toBeNull();
    expect(screen.queryByText(/<https:\/\//)).toBeNull();
  });

  it("empty-состояние", async () => {
    listMock.mockResolvedValue(page([]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Сообщений нет")).toBeTruthy());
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
    fireEvent.click(screen.getByRole("button", { name: "Идея" }));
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
  it("глобальная галка «Выделить все» выделяет все видимые элементы", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByLabelText("Выделить все")).toBeTruthy());
    fireEvent.click(screen.getByLabelText("Выделить все"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["inb-abc12345"], "archive", ""));
  });

  it("повторный клик «Выделить все» снимает выделение", async () => {
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByLabelText("Выделить все")).toBeTruthy());
    const all = screen.getByLabelText("Выделить все") as HTMLInputElement;
    fireEvent.click(all);
    expect(screen.getByText(/Выбрано: 1/)).toBeTruthy();
    fireEvent.click(all);
    expect(screen.queryByText(/Выбрано:/)).toBeNull();
  });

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

  it("объясняет автоматический повтор при ограничении запросов", async () => {
    sourcesMock.mockResolvedValue({ sources: [{ source: "chatzone", ok: false,
      error: "MCPError: HTTP Error 429: Too Many Requests Retry-After: 1", at: "", watermark: "" }] });
    render(<InboxPage onClose={() => {}} />);
    expect(await screen.findByText(/лимит запросов.*Чатзон.*Повторим автоматически/)).toBeVisible();
    expect(screen.queryByText(/Источник недоступен/)).not.toBeInTheDocument();
  });
});

describe("InboxPage письма и треды (уточнение владельца 03.12 19:33)", () => {
  it("восстанавливает ссылки из старых уведомлений и сохраняет параметры перехода", async () => {
    listMock.mockResolvedValue(page([{ ...ITEM, body:
      "Автор письма](https://example.org/author)\n[Avatar] Команда<https://example.org/a?utm_mid=123&id=4#note>\n" +
      "Запрос !12https://example.org/12 одобрен" }]));
    render(<InboxPage onClose={() => {}} />);
    expect(await screen.findByRole("link", { name: "Автор письма" })).toHaveAttribute("href", "https://example.org/author");
    expect(screen.getByRole("link", { name: "Команда" })).toHaveAttribute("href", "https://example.org/a?id=4#note");
    expect(screen.getByRole("link", { name: "https://example.org/12" }).previousSibling?.textContent).toMatch(/!12 $/);
  });

  it("полный текст письма показывается всегда, без свёртки, с чисткой и ссылками", async () => {
    const withBody: InboxItem = {
      ...ITEM,
      body: "[logo]<https://www.ozon.ru/?utm_mid=1>\n\n\nЗапланированы работы\n"
        + "[MSSQL] Плановое переключение кластера<https://s.ozon.ru/r/abc?utm_source=mail>\n"
        + "[icon-user] Координатор\n[hand-warning]\n[\u2716]\n[GitLab] merge",
    };
    listMock.mockResolvedValue(page([withBody]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Запланированы работы/)).toBeTruthy());
    // свёртки больше нет — текст виден сразу
    expect(screen.queryByText("Показать полный текст")).toBeNull();
    // мусор вычищен, ссылка кликабельная с читаемым текстом и без UTM
    expect(screen.queryByText(/logo/)).toBeNull();
    expect(screen.queryByText(/utm_mid/)).toBeNull();
    expect(screen.queryByText(/icon-user/)).toBeNull();
    expect(screen.queryByText(/hand-warning/)).toBeNull();
    expect(screen.getByText(/Координатор/)).toBeTruthy();
    expect(screen.getByText(/\[GitLab\] merge/)).toBeTruthy();
    const link = screen.getByText("[MSSQL] Плановое переключение кластера");
    expect((link as HTMLAnchorElement).getAttribute("href")).toBe("https://s.ozon.ru/r/abc");
  });

  it("карточка чатзона показывает весь тред: корень, ответы, имена, «Подгрузить ещё»", async () => {
    threadMock.mockResolvedValue({
      item_id: CZ_ITEM.item_id, thread_id: "v004abc", channel: "oms-mr-approval",
      reply_count: 5,
      root: { id: "p1", author: "Иван Иванов", at: "2026-12-03T11:00:00Z", text: "корневой пост" },
      replies: [
        { id: "r1", author: "Пётр Петров", at: "2026-12-03T11:05:00Z", text: "первый ответ" },
      ],
      next_cursor: "cur-2",
    });
    listMock.mockResolvedValue(page([CZ_ITEM]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("корневой пост")).toBeTruthy());
    expect(screen.getByText("Иван Иванов")).toBeTruthy();
    expect(screen.getByText("первый ответ")).toBeTruthy();
    expect(screen.getByText("Пётр Петров")).toBeTruthy();
    expect(screen.getByText(/сообщений треда/)).toBeTruthy();
    const more = screen.getByText("Подгрузить ещё");
    fireEvent.click(more);
    await waitFor(() => expect(threadMock).toHaveBeenCalledWith(CZ_ITEM.item_id, "cur-2"));
  });

  it("сбой треда — фолбэк на полный текст карточки", async () => {
    threadMock.mockRejectedValue(new Error("чатзон недоступен"));
    listMock.mockResolvedValue(page([{ ...CZ_ITEM, body: "корневой пост вручную" }]));
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Тред недоступен/)).toBeTruthy());
    expect(screen.getByText("корневой пост вручную")).toBeTruthy();
  });
});

describe("Фильтры и чтение", () => {
  const archived = { ...ITEM, item_id: "old", title: "В архиве", processing_status: "archived" as const };
  const later = { ...ITEM, item_id: "later", title: "На потом", snoozed_until: "2099-04-20T08:00:00Z" };

  it("сочетает статус, источник, категорию и поиск, не прячет источник с нулём", async () => {
    listMock.mockResolvedValue(page([ITEM, CZ_ITEM, archived, later]));
    render(<InboxPage onClose={() => {}} />);
    await screen.findByRole("heading", { name: ITEM.title });
    expect(threadMock).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Чатзон 1" }));
    expect(threadMock).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Архив 0" }));
    expect(screen.getByText("Сообщений нет")).toBeVisible();
    expect(screen.getByRole("button", { name: "Чатзон 0" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Почта 1" }));
    expect(screen.getByRole("heading", { name: archived.title })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Отложенные 1" }));
    expect(screen.getByRole("heading", { name: later.title })).toBeVisible();
    fireEvent.change(screen.getByLabelText("Категория"), { target: { value: "idea" } });
    expect(screen.getByText("Сообщений нет")).toBeVisible();
    fireEvent.click(screen.getByText("Сбросить фильтры"));
    expect(screen.getByRole("button", { name: "Новые 2" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Все 4" })).toBeVisible();
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "  ИВАНОВ  обещал " } });
    expect(screen.getByText("Показано 1")).toBeVisible();
    expect(screen.getByRole("heading", { name: ITEM.title })).toBeVisible();
    expect(listMock).toHaveBeenCalledTimes(1);
  });

  it("запоздалый ответ после смены области не перезаписывает текущую выдачу", async () => {
    let finish!: (value: InboxPageData) => void;
    listMock.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    listMock.mockResolvedValueOnce(page([{ ...ITEM, scope: "personal", title: "Личная заметка" }]));
    render(<InboxPage onClose={() => {}} />);
    expect(screen.getByRole("button", { name: "Новые …" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Новые 0" })).toBeNull();
    fireEvent.change(screen.getByLabelText("Область"), { target: { value: "personal" } });
    await screen.findByRole("heading", { name: "Личная заметка" });
    expect(screen.getByRole("button", { name: "Новые 1" })).toBeVisible();
    expect(listMock).toHaveBeenLastCalledWith("all", "personal");
    finish(page([ITEM]));
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(screen.getByRole("heading", { name: "Личная заметка" })).toBeVisible();
    expect(screen.queryByText(ITEM.title)).toBeNull();
  });

  it("при возврате даёт читать недавние сообщения, разрешает действия после сверки", async () => {
    const snapshot = { current: { items: [ITEM], at: Date.now() } };
    let finish!: (value: InboxPageData) => void;
    listMock.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    const onCount = vi.fn();
    render(<InboxPage onClose={vi.fn()} snapshot={snapshot} onCount={onCount} />);
    expect(screen.getByRole("heading", { name: ITEM.title })).toBeVisible();
    expect(screen.getByRole("button", { name: "Решено" })).toBeDisabled();
    expect(onCount).not.toHaveBeenCalled();
    finish(page([{ ...ITEM, title: "Новая тема" }]));
    await screen.findByRole("heading", { name: "Новая тема" });
    expect(screen.getByRole("button", { name: "Решено" })).toBeEnabled();
    expect(snapshot.current.items[0].title).toBe("Новая тема");
    expect(onCount).toHaveBeenCalledWith(1);
  });

  it("не показывает общий снимок после перехода в личную область", async () => {
    const snapshot = { current: { items: [ITEM], at: Date.now() } };
    listMock.mockReturnValue(new Promise(() => {}));
    render(<InboxPage onClose={vi.fn()} snapshot={snapshot} />);
    expect(screen.getByRole("heading", { name: ITEM.title })).toBeVisible();
    fireEvent.change(screen.getByLabelText("Область"), { target: { value: "personal" } });
    expect(screen.queryByText(ITEM.title)).toBeNull();
    expect(screen.getByText("Загружаю входящие…")).toBeVisible();
  });

  it("не отправляет на сервер скрытые строки и очищает выделение при поиске", async () => {
    listMock.mockResolvedValue(page([ITEM, CZ_ITEM]));
    render(<InboxPage onClose={() => {}} />);
    fireEvent.click(await screen.findByLabelText("Выделить все"));
    expect(screen.getByText("Выбрано: 2")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Свернуть блок Чатзон", expanded: true }));
    expect(screen.getByText("Выбрано: 1")).toBeVisible();
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "спецификация" } });
    expect(screen.queryByText(/Выбрано:/)).toBeNull();
    fireEvent.click(screen.getByLabelText("Выделить все"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await screen.findByText(/Массовое действие выполнено/);
    expect(bulkMock).toHaveBeenCalledWith([ITEM.item_id], "archive", "");
  });

  it("не считает просроченное отложение активным", async () => {
    listMock.mockResolvedValue(page([{ ...ITEM, snoozed_until: "2000-01-01T00:00:00Z" }]));
    render(<InboxPage onClose={() => {}} />);
    await screen.findByRole("heading", { name: ITEM.title });
    expect(screen.queryByText("Вернуть сейчас")).toBeNull();
    expect(screen.getByRole("button", { name: "Отложенные 0" })).toBeVisible();
  });
});

describe("Массовые действия", () => {
  it("при смешанном выборе отмечает прочитанными только письма", async () => {
    listMock.mockResolvedValue(page([ITEM, CZ_ITEM]));
    render(<InboxPage onClose={() => {}} />);
    fireEvent.click(await screen.findByLabelText("Выделить все"));
    fireEvent.click(screen.getByRole("button", { name: /Отметить прочитанными/ }));
    await screen.findByText(/Массовое действие выполнено/);
    expect(bulkMock).toHaveBeenCalledWith([ITEM.item_id], "email-seen", "");
    expect(screen.getByText("Выбрано: 1")).toBeVisible();
  });

  it("разбивает 104 письма на 100 и 4, позволяет повторить только неудавшуюся часть", async () => {
    const letters = Array.from({ length: 104 }, (_, i) => ({ ...ITEM, item_id: "letter-" + i }));
    listMock.mockResolvedValue(page(letters));
    const success = (ids: string[]) => ({ ok_count: ids.length, results: ids.map(item_id => ({ item_id, ok: true })) });
    bulkMock.mockImplementationOnce(success).mockRejectedValueOnce(new Error('{"detail":"Сбой сети"}'))
      .mockImplementationOnce(success);
    render(<InboxPage onClose={() => {}} />);
    fireEvent.click(await screen.findByLabelText("Выделить все"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await screen.findByText(/Обработано 100 из 104. Осталось обработать 4. Сбой сети/);
    expect(bulkMock.mock.calls.map(call => call[0].length)).toEqual([100, 4]);
    expect(bulkMock.mock.calls.flatMap(call => call[0])).toEqual(letters.map(item => item.item_id));
    await waitFor(() => expect(screen.getByText("Архивировать выбранное")).toBeEnabled());
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await screen.findByText(/Массовое действие выполнено/);
    expect(bulkMock.mock.calls[2][0]).toEqual(letters.slice(100).map(item => item.item_id));
    expect(screen.queryByText(/Выбрано:/)).toBeNull();
  });
});

describe("Результат массовой обработки", () => {
  it("показывает, если ящик не подтвердил отметку о прочтении", async () => {
    bulkMock.mockResolvedValueOnce({ results: [{ item_id: ITEM.item_id, ok: true, mailbox_seen: false }] });
    render(<InboxPage onClose={() => {}} />);
    fireEvent.click(await screen.findByLabelText("Выделить все"));
    fireEvent.click(screen.getByRole("button", { name: /Отметить прочитанными/ }));
    await screen.findByText(/Почтовый сервер не подтвердил отметку/);
    expect(screen.queryByText(/Выбрано:/)).toBeNull();
  });

  it("после частичного успеха оставляет отмеченной только строку с ошибкой", async () => {
    listMock.mockResolvedValue(page([ITEM, CZ_ITEM]));
    bulkMock.mockResolvedValueOnce({ results: [
      { item_id: ITEM.item_id, ok: true },
      { item_id: CZ_ITEM.item_id, ok: false, error: "Нет доступа" },
    ] });
    render(<InboxPage onClose={() => {}} />);
    fireEvent.click(await screen.findByLabelText("Выделить все"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Обработано 1 из 2.*Нет доступа/);
    expect(screen.getByText("Выбрано: 1")).toBeVisible();
    expect(screen.getByLabelText("Выбрать весь блок Чатзон")).toBeChecked();
    expect(screen.getByLabelText("Выбрать весь блок Почта")).not.toBeChecked();
  });
});
