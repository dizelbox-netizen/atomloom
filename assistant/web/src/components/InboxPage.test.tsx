/** Тесты InboxPage (промпт 08/30, T1507): карточка с классом/источником/
 *  обоснованием, empty/error, ручная классификация, создание задачи,
 *  массовый архив; блоки по источникам и массовое «Прочитано»
 *  (единый центр, уточнение владельца 03.12). */
import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import InboxPage from "./InboxPage";
import type { InboxItem, InboxPage as InboxPageData } from "../api";

const listMock = vi.fn();
const actionMock = vi.fn();
const replyMock = vi.fn();
const bulkMock = vi.fn();
const linksMock = vi.fn();
const sourcesMock = vi.fn();
const threadMock = vi.fn();
const saveSettingsMock = vi.fn();
const automationMock = vi.fn();
const applyRulesMock = vi.fn();

vi.mock("../api", () => {
  return {
    getInboxTriggers: (...a:unknown[]) => automationMock(...a),
    submitTrigger: (...a:unknown[]) => automationMock(...a),
    getInboxSettings: async () => ({settings:{chatzone:{channels:["team"],mention_only_in:[],poll_s:300}},rules:[]}),
    saveInboxSettings: (...a:unknown[]) => saveSettingsMock(...a),
    getInboxItems: (...a: unknown[]) => listMock(...(a as [])),
    inboxAction: (...a: unknown[]) => actionMock(...(a as [])),
    inboxReply: (...a: unknown[]) => replyMock(...a),
    bulkInbox: (...a: unknown[]) => bulkMock(...(a as [])),
    getInboxLinks: (...a: unknown[]) => linksMock(...(a as [])),
    getInboxSources: (...a: unknown[]) => sourcesMock(...(a as [])),
    getInboxThread: (...a: unknown[]) => threadMock(...(a as [])),
    applyInboxRules: (...a: unknown[]) => applyRulesMock(...(a as [])),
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
  automationMock.mockReset().mockResolvedValue({enabled:true,installed:true,rules:[],skills:[],recent:[]});
  saveSettingsMock.mockReset().mockResolvedValue({settings:{chatzone:{}}});
  listMock.mockReset().mockResolvedValue(page([ITEM]));
  actionMock.mockReset().mockResolvedValue({ item: ITEM, repeated: false });
  replyMock.mockReset().mockResolvedValue({});
  bulkMock.mockReset().mockResolvedValue({ ok_count: 1, results: [{ item_id: ITEM.item_id, ok: true }] });
  linksMock.mockReset().mockResolvedValue({ suggestions: [] });
  sourcesMock.mockReset().mockResolvedValue({
    sources: [{ source: "email", ok: true, error: "", at: "", watermark: "" }],
  });
  applyRulesMock.mockReset().mockResolvedValue({ applied: [], queued: [], skipped: [] });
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

  it("кнопка «Обработать по правилам» прогоняет правила и перезагружает список", async () => {
    applyRulesMock.mockResolvedValue({ applied: ["rule-1"], queued: [], skipped: [] });
    render(<InboxPage onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText("Создать задачу")).toBeTruthy());
    fireEvent.click(screen.getAllByRole("button", { name: "Обработать по правилам" })[0]);
    await waitFor(() => expect(applyRulesMock).toHaveBeenCalledWith("inb-abc12345"));
    await waitFor(() => expect(screen.getByText(/Применено правил: 1/)).toBeTruthy());
    expect(listMock.mock.calls.length).toBeGreaterThanOrEqual(2);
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

describe("Новые сообщения в директе", () => {
  const mr = "https://gitlab.ozon.ru/qa/clients/ozoms/-/merge_requests/512";
  const latest: InboxItem = { ...CZ_ITEM, channel_type: "direct", scope: "personal", sender: "a",
    author_name: "Автор", channel: "Автор", item_id: "latest", external_id: "post3", thread_ref: "t3",
    title: "Последнее", body: "Последнее", preview: "Последнее" };
  const earlier: InboxItem = { ...latest, item_id: "earlier", external_id: "post2", thread_ref: "t1",
    title: "(без текста)", body: mr, preview: mr, is_mention: true, author_name: "Старое имя" };
  const first: InboxItem = { ...latest, item_id: "first", external_id: "post1", thread_ref: "t1",
    title: "Первое", body: "Первое", preview: "Первое" };
  const other: InboxItem = { ...latest, item_id: "other", sender: "b", title: "Другой человек" };
  const row = /Директ · Автор · новых сообщений 3 · Последнее/;

  it("открывает ссылку на ранний пост внутри личной группы", async () => {
    const before = location.href;
    try {
      history.replaceState(null, "", "?page=inbox&scope=personal&item=earlier");
      listMock.mockResolvedValue(page([latest, earlier, first]));
      render(<InboxPage onClose={vi.fn()} />);
      expect(await screen.findByRole("heading", {name:"MR !512 · qa/clients/ozoms"})).toBeVisible();
      expect(listMock).toHaveBeenCalledWith("all", "personal");
      expect(screen.getByRole("button", {name:row})).toHaveAttribute("aria-current","true");
      expect(threadMock).toHaveBeenCalledWith("earlier", "");
    } finally {
      history.replaceState(null, "", before);
    }
  });

  it("объединяет разные треды, хранит порядок, выбирает точный пост для ответа и задачи", async () => {
    const onCount = vi.fn();
    listMock.mockResolvedValue(page([latest, other, earlier, first]));
    render(<InboxPage onClose={vi.fn()} onCount={onCount} />);
    await screen.findByRole("button", { name: row });
    expect(screen.getByText("Показано 2")).toBeVisible();
    expect(screen.getByRole("button", { name: "Новые 2" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Чатзон 2" })).toBeVisible();
    expect(onCount).toHaveBeenLastCalledWith(2);
    const panel = within(screen.getByRole("region", { name: "Новые сообщения в директе" }));
    expect(panel.getAllByRole("link").map(link => link.getAttribute("href")?.split("/").pop()))
      .toEqual(["post1", "post2", "post3"]);
    expect(threadMock).toHaveBeenCalledTimes(1);
    fireEvent.click(panel.getByText("MR !512 · qa/clients/ozoms"));
    expect(threadMock).toHaveBeenLastCalledWith("earlier", "");
    expect(screen.getByRole("heading", {name: "MR !512 · qa/clients/ozoms"})).toBeVisible();
    expect(screen.getByRole("link", {name: mr})).toHaveAttribute("href", mr);
    expect(screen.getByText("Открыть тред ↗")).toHaveAttribute("href", "https://chatzone.o3t.ru/ozon/pl/post2");
    fireEvent.click(screen.getByText("Ответить"));
    fireEvent.change(screen.getByLabelText("Текст ответа"), {target: {value:"Проверю"}});
    fireEvent.click(screen.getByText("Отправить"));
    await waitFor(() => expect(replyMock).toHaveBeenCalledWith("earlier", "Проверю"));
    await waitFor(() => expect(screen.getByText("Создать задачу")).toBeEnabled());
    fireEvent.click(screen.getByText("Создать задачу"));
    await waitFor(() => expect(actionMock).toHaveBeenCalledWith("earlier", "create-task", {}));
    expect(bulkMock).not.toHaveBeenCalled();
  });

  it("ищет по раннему сообщению и не архивирует скрытые результаты", async () => {
    listMock.mockResolvedValue(page([latest, other, earlier, first]));
    render(<InboxPage onClose={vi.fn()} />);
    await screen.findByRole("button", { name: row });
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "!512" } });
    expect(screen.getByRole("button", { name: "Открыть MR !512 · qa/clients/ozoms" })).toBeVisible();
    expect(screen.queryByText("(без текста)")).toBeNull();
    expect(screen.queryByText(/Решить все/)).toBeNull();
    fireEvent.click(screen.getByLabelText("Выделить все"));
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["earlier"], "archive", ""));
  });

  it("выделяет целую группу, после обновления не добавляет пришедшее в старое выделение", async () => {
    listMock.mockResolvedValueOnce(page([latest, other, earlier, first]))
      .mockResolvedValue(page([{...latest, item_id:"arrived", title:"Только что"}, latest, other, earlier, first]));
    render(<InboxPage onClose={vi.fn()} />);
    fireEvent.click(await screen.findByRole("checkbox", {name:row}));
    expect(screen.getByText("Выбрано: 3")).toBeVisible();
    fireEvent.click(screen.getByLabelText("Обновить"));
    expect(await screen.findByRole("checkbox", {name:/новых сообщений 4/})).toBePartiallyChecked();
    fireEvent.click(screen.getByText("Архивировать выбранное"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["latest", "earlier", "first"], "archive", ""));
  });

  it("решает группу отдельно от других выделенных строк", async () => {
    listMock.mockResolvedValue(page([latest, other, earlier, first]));
    render(<InboxPage onClose={vi.fn()} />);
    fireEvent.click(await screen.findByLabelText("Выбрать Другой человек"));
    fireEvent.click(screen.getByText("Решить все (3)"));
    await waitFor(() => expect(bulkMock).toHaveBeenCalledWith(["latest", "earlier", "first"], "archive", ""));
  });

  it("не смешивает статусы, аккаунты, каналы и сообщения без идентификатора", async () => {
    const extra = [{sender:""}, {sender:""}, {channel_type:"group" as const}, {account:"other"},
      {scope:"work"}, {channel_type:"private" as const, is_mention:true}, {processing_status:"archived" as const},
      {snoozed_until:"2099-01-01T00:00:00Z"}];
    listMock.mockResolvedValue(page([latest, earlier, ...extra.map((s,i)=>({...latest,...s,item_id:"e"+i}))]));
    render(<InboxPage onClose={vi.fn()} />);
    expect(await screen.findByText("Показано 7")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Все 9" }));
    expect(screen.getByText("Показано 9")).toBeVisible();
    expect(screen.getByText("Решить все (2)")).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name:"Чатзон 9"}));
    fireEvent.change(screen.getByLabelText("Сообщения Чатзона"),{target:{value:"mentions"}});
    expect(screen.getByText("Показано 2")).toBeVisible();
  });
});

describe("Директ и упоминания",()=>{
  it("фильтрует личные сообщения и открывает точный ответ в старом треде",async()=>{
    const dm:InboxItem = {...CZ_ITEM,item_id:"dm",channel_type:"direct",channel:"Алекс",scope:"personal",title:"Встреча",author_name:"Алекс"};
    const mention:InboxItem = {...CZ_ITEM,item_id:"ping",channel_type:"private",channel:"project",
      title:"Вопрос",is_mention:true,external_id:"reply",thread_ref:"old",body:"@owner, проверьте"};
    listMock.mockResolvedValue(page([dm,mention,CZ_ITEM]));
    threadMock.mockResolvedValue({root:{id:"old",author:"Автор",text:"Начало"},replies:[],reply_count:31,next_cursor:"more"});
    render(<InboxPage onClose={()=>{}}/>);
    fireEvent.click(await screen.findByRole("button",{name:"Чатзон 3"}));
    const filters=screen.getByLabelText("Сообщения Чатзона");
    fireEvent.change(filters,{target:{value:"direct"}});
    expect(screen.getAllByText("Директ · Алекс").length).toBeGreaterThan(0);
    expect(screen.queryByLabelText("Открыть Вопрос")).toBeNull();
    fireEvent.change(filters,{target:{value:"mentions"}});
    expect(screen.queryByLabelText("Открыть Встреча")).toBeNull();
    expect(await screen.findByText("Вас упомянули")).toBeVisible();
    expect(screen.getByText("Открыть тред ↗")).toHaveAttribute("href","https://chatzone.o3t.ru/ozon/pl/reply");
    threadMock.mockResolvedValue({replies:[{id:"reply",author:"Автор",text:"@owner, проверьте"}],reply_count:31});
    fireEvent.click(screen.getByText("Подгрузить ещё"));
    await waitFor(()=>expect(screen.queryByText("Подгрузить ещё")).toBeNull());
    expect(screen.getAllByText("@owner, проверьте")).toHaveLength(1);
  });

  it("сохраняет переключатели отдельно от разрешения на апрув",async()=>{
    listMock.mockResolvedValue(page([CZ_ITEM]));
    render(<InboxPage onClose={()=>{}}/>);
    fireEvent.click(await screen.findByLabelText("Настройки сбора"));
    const dm=await screen.findByLabelText("Входящие сообщения в директе");
    expect(dm).toBeChecked();
    fireEvent.click(dm);
    fireEvent.click(screen.getByText("Сохранить настройки"));
    await waitFor(()=>expect(saveSettingsMock).toHaveBeenCalledWith(expect.objectContaining({
      chatzone:expect.objectContaining({direct_messages:false,mentions:true,channels:["team"]})})));
    expect(automationMock).not.toHaveBeenCalled();
    const original={id:"one",name:"Проверка команды",source:"chatzone",action:"skill",skill:"oms-mr-approve",
      groups:[[{field:"channel",op:"equals",value:"team"}]],rev:1,enabled:false};
    automationMock.mockResolvedValueOnce({schema:2,skills:[{name:"oms-mr-approve",title:"Апрув MR команды OMS",external:true}],rules:[original],recent:[]});
    fireEvent.click(screen.getByText("Настроить правила входящих →"));
    const enable=await screen.findByText("Включить правило");
    expect(screen.queryByText(/формул|AtomLoom/i)).toBeNull();
    expect(enable).toBeEnabled();
    expect(screen.queryByLabelText(/Разрешаю автоматический/)).toBeNull();
    fireEvent.change(screen.getByLabelText("Значение правила"),{target:{value:"another"}});
    expect(automationMock).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("+ Условие И"));
    fireEvent.change(screen.getAllByLabelText("Значение правила")[1],{target:{value:"author"}});
    fireEvent.click(screen.getByText("Копировать группу"));
    expect(screen.getAllByLabelText("Поле правила")).toHaveLength(4);
    fireEvent.change(screen.getAllByLabelText("Поле правила")[2],{target:{value:"channel_type"}});
    expect(screen.getAllByLabelText("Значение правила")[0]).toHaveValue("another");
    automationMock.mockResolvedValueOnce({source:true,matched:false,checks:[[true,false],[false,null]]});
    fireEvent.change(screen.getByLabelText("Проверка без действий"),{target:{value:CZ_ITEM.item_id}});
    fireEvent.click(screen.getByText("Проверить правило"));
    expect(await screen.findByText(/Условия не совпали/)).toBeVisible();
    expect(automationMock).toHaveBeenLastCalledWith(expect.objectContaining({command:"preview",item_id:CZ_ITEM.item_id}));
    automationMock.mockResolvedValueOnce({...original,rev:2,enabled:true});
    fireEvent.click(enable);
    expect(await screen.findByText("Приостановить правило")).toBeVisible();
    expect(automationMock).toHaveBeenLastCalledWith(expect.objectContaining({authorize:"external",rev:1,
      groups:[[expect.objectContaining({value:"another"}),expect.anything()],[expect.objectContaining({value:"direct"}),expect.anything()]]}));
    automationMock.mockResolvedValueOnce({...original,rev:3});
    fireEvent.click(screen.getByText("Приостановить правило"));
    expect(await screen.findByText("Правило сохранено на паузе.")).toBeVisible();
    expect(automationMock).toHaveBeenLastCalledWith({operation:"pause",rev:2,id:"one"});
    fireEvent.click(screen.getByText("Дублировать"));
    expect(screen.getByText("Включить правило")).toBeEnabled();
    expect(automationMock).toHaveBeenLastCalledWith({operation:"pause",rev:2,id:"one"});
    expect(screen.queryByText("Удалить правило")).toBeNull();
  });
  it("предлагает поля источника и запуск любого скила без технических идентификаторов",async()=>{
    listMock.mockResolvedValue(page([CZ_ITEM]));
    const rule={id:"one",name:"Разбор писем",source:"chatzone",action:"skill",skill:"sort-links",
      groups:[[{field:"channel",op:"equals",value:"team"}]],rev:3,enabled:false};
    automationMock.mockResolvedValueOnce({schema:3,rules:[rule],recent:[],skills:[
      {name:rule.skill,title:"Разобрать ссылки",external:false},
      {name:"other",title:"Записать в календарь",external:true,source:"chatzone",consent:"Скил добавляет встречу."}]});
    render(<InboxPage onClose={()=>{}}/>);
    fireEvent.click(await screen.findByLabelText("Настройки сбора"));
    fireEvent.click(await screen.findByText("Настроить правила входящих →"));
    const field=await screen.findByLabelText("Поле правила");
    expect(field).toHaveTextContent("Имя автора");
    expect(field).toHaveTextContent("Ответ в треде");
    expect(field).not.toHaveTextContent(/ID |GitLab|MR|апрув|Учётная запись/);
    expect(screen.getByLabelText("Действие")).not.toHaveTextContent(/прочита|почте|MR/i);
    fireEvent.change(screen.getByLabelText("Скил"),{target:{value:"other"}});
    expect(screen.getByText("Скил добавляет встречу.")).toBeVisible();
    expect(screen.getByText("Включить правило")).toBeDisabled();
    expect(screen.queryByText(/апрув|approved|GitLab/)).toBeNull();
  });

});
