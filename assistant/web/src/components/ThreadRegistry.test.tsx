import { Profiler } from "react";
import { render, screen, act, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import ThreadRegistry, { humanActionOk, ThreadCard, type CardApi, type DutyThread } from "./ThreadRegistry";

// Регрессия бага 29.10 (T317): при работе скила «дежурство OMS» открытый
// реестр тредов показывал устаревшие данные до перезагрузки страницы.
// ThreadRegistry читал threads.json один раз при монтировании и не реагировал
// ни на репаблиш заметки-реестра (новый json в пропсах), ни на изменения
// threads.json на диске.

const thread = (id: string, title: string) => ({
  id, channel: "~oms-public", link: `https://chatzone.o3t.ru/t/${id}`,
  title, author: "@someone", created: "2026-10-29T09:00:00Z",
  last_at: "2026-10-29T09:30:00Z", last_author: "@user", reply_count: 1,
  status: "active", messages: [],
});

const reg = (threads: unknown[]) =>
  JSON.stringify({ registry: "duty", updated_at: "2026-10-29T09:00:00Z", threads });

vi.mock("../api", () => ({
  bridgeExec: vi.fn(),
}));

import { bridgeExec } from "../api";
const mockedExec = vi.mocked(bridgeExec);

beforeEach(() => {
  mockedExec.mockReset();
});

describe("ThreadRegistry — живое обновление без перезагрузки", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("новый json (репаблиш заметки-реестра) обновляет данные того же экземпляра, даже если мост недоступен", async () => {
    // мост лежит: перечитать threads.json нельзя — остаётся встроенный снимок
    mockedExec.mockRejectedValue(new Error("bridge down"));
    const { rerender } = render(<ThreadRegistry json={reg([thread("t1", "Старый тред")])} />);
    expect(await screen.findByText("Старый тред")).toBeInTheDocument();

    rerender(<ThreadRegistry json={reg([thread("t1", "Старый тред"), thread("t2", "Новый тред")])} />);
    // баг: раньше useState(fallback) не следовал за props — «Новый тред»
    // не появлялся до перезагрузки страницы
    expect(await screen.findByText("Новый тред")).toBeInTheDocument();
  });

  it("мягкий опрос threads.json (20 с) подтягивает свежие данные без новой заметки", async () => {
    vi.useFakeTimers();
    const ok = (stdout: string) => ({
      exit_code: 0, stdout, stderr: "", error: "",
    });
    mockedExec.mockResolvedValue(ok(reg([thread("t1", "Тред из файла")])));
    render(<ThreadRegistry json={reg([])} />);
    // пустой встроенный снимок, но файл уже с данными — подтянется опросом
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    expect(screen.getByText("Тред из файла")).toBeInTheDocument();

    // данные в файле изменились (агент обновил реестр) — опрос их принесёт
    mockedExec.mockResolvedValue(
      ok(reg([thread("t1", "Тред из файла"), thread("t3", "Свежий тред")])));
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    expect(screen.getByText("Свежий тред")).toBeInTheDocument();
  });

  it("у треда с черновиком один блок предпросмотра, а не два (T1188)", async () => {
    mockedExec.mockRejectedValue(new Error("bridge down"));
    const withDraft = {
      ...thread("t1", "Тред с черновиком"),
      draft: "Черновик ответа дежурного",
    };
    render(<ThreadRegistry json={reg([withDraft])} />);
    expect(await screen.findByText("Тред с черновиком")).toBeInTheDocument();
    // дубль убран: отдельного блока «Превью ответа» больше нет,
    // остаётся «Предпросмотр» внутри формы ответа
    expect(screen.queryByText(/Превью ответа — как увидит тред/)).toBeNull();
    expect(screen.getAllByText("Предпросмотр")).toHaveLength(1);
  });

  it("опрос с НЕизменными данными не перерисовывает список (без дёрганья, T1188)", async () => {
    vi.useFakeTimers();
    const ok = (stdout: string) => ({ exit_code: 0, stdout, stderr: "", error: "" });
    const stable = reg([thread("t1", "Стабильный тред"), thread("t2", "Второй тред")]);
    mockedExec.mockResolvedValue(ok(stable));
    let renders = 0;
    render(
      <Profiler id="tr" onRender={() => { renders += 1; }}>
        <ThreadRegistry json={stable} />
      </Profiler>,
    );
    // опросы с тем же содержимым: после первичной загрузки новых коммитов нет
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    const settled = renders;
    await act(async () => { await vi.advanceTimersByTimeAsync(60000); });
    expect(renders).toBe(settled);
    expect(screen.getByText("Стабильный тред")).toBeInTheDocument();
  });

  it("экспорт — memo-компонент: перерендер родителя с тем же json не перерисовывает реестр (T1188)", () => {
    // Панель задачи перерисовывается на каждом WS-событии; без memo ре-рендер
    // тяжёлого списка дёргал макет при прокрутке и сбрасывал высоту textarea.
    // (Profiler в React 18 фиксирует и bailout-рендеры — проверяем сам wrapper.)
    expect((ThreadRegistry as unknown as { $$typeof?: symbol }).$$typeof).toBe(
      Symbol.for("react.memo"),
    );
  });
});

// Уточнение владельца 19.11 (T1188): кнопки реестра печатали сырой JSON
// duty.mjs в баннере — человекочитаемая строка собирается в humanActionOk.
it("уточнение к ответу уходит в duty.mjs refine и показывает статус у агента (T1188)", async () => {
    const user = userEvent.setup();
    const withDraft = {
      ...thread("t1", "Тред для уточнения"),
      draft: "Подготовленный ответ",
    };
    mockedExec.mockResolvedValue({ exit_code: 0, stdout: reg([withDraft]), stderr: "", error: "" });
    render(<ThreadRegistry json={reg([withDraft])} />);
    expect(await screen.findByText("Тред для уточнения")).toBeInTheDocument();

    await user.type(screen.getByPlaceholderText(/Например: «добавь/), "короче, без пунктов");
    await user.click(screen.getByRole("button", { name: /Переформулировать с уточнением/ }));

    // уточнение ушло в refine (текст передаётся base64-пайпом, команда — duty.mjs refine <id>)
    await waitFor(() => {
      expect(mockedExec.mock.calls.some((c) => String(c[0]).includes("refine 't1'"))).toBe(true);
    });
    expect(await screen.findByText(/Уточнение передано/)).toBeInTheDocument();
  });

describe("humanActionOk — сырой JSON кнопок сворачивается в понятный текст", () => {
  it("JSON resolve -> сообщение о решённом треде", () => {
    expect(humanActionOk("Решено", JSON.stringify({ ok: true, thread: "t1", status: "resolved" })))
      .toBe("✅ Тред помечен решённым");
  });

  it("JSON reopen -> сообщение о возврате в активные", () => {
    expect(humanActionOk("Вернуть", JSON.stringify({ ok: true, thread: "t1", status: "active" })))
      .toBe("Тред возвращён в активные");
  });

  it("JSON send (одна часть) -> сообщение об отправке", () => {
    expect(humanActionOk("Отправка", JSON.stringify({ ok: true, thread: "t1", post: "p1", parts: 1 })))
      .toBe("📤 Ответ отправлен в тред");
  });

  it("JSON send (несколько частей) -> в сообщении число частей", () => {
    expect(humanActionOk("Отправка", JSON.stringify({ ok: true, thread: "t1", parts: 2 })))
      .toBe("📤 Ответ отправлен в тред (частей: 2)");
  });

  it("не-JSON человекочитаемый вывод скрипта (draft/sync) проходит как есть", () => {
    expect(humanActionOk("Черновик", "draft: t1 сохранён (120 симв., статус review)"))
      .toBe("draft: t1 сохранён (120 симв., статус review)");
  });

  it("неуспешный JSON (ok:false) не подменяется успехом", () => {
    const raw = JSON.stringify({ ok: false, error: "тред не найден" });
    expect(humanActionOk("Решено", raw)).toBe(raw);
  });
});

// Умное обновление реестра (уточнение владельца 19.11, T1188): карточка —
// memo по ссылке на тред; ThreadRegistry (mergeThreads) гарантирует, что
// неизменные треды сохраняют прежнюю ссылку при обновлении реестра.
// (Profiler в React 18 фиксирует и bailout-рендеры — проверяем wrapper и
// поведение, как в тесте memo самого реестра выше.)
describe("ThreadCard — перерисовка только при изменении своих данных (T1188)", () => {
  const apiStub: { current: CardApi } = {
    current: {
      toggle: () => {}, onEdit: () => {}, onRefineEdit: () => {},
      resolve: () => {}, reopen: () => {}, copyDraft: () => {},
      send: () => {}, sendAndResolve: () => {}, prepare: () => {},
      refine: () => {}, close: () => {},
    },
  };
  const base = thread("t1", "Карточка треда") as DutyThread;
  const cardUi = (t2: DutyThread, open = false) => (
    <ThreadCard t={t2} open={open} idx={1} busy="" preparingThis={false} refiningThis={false} api={apiStub} />
  );

  it("ThreadCard — memo-компонент: бейлаут по ссылке на тред (T1188)", () => {
    expect((ThreadCard as unknown as { $$typeof?: symbol }).$$typeof).toBe(
      Symbol.for("react.memo"),
    );
  });

  it("новый черновик треда попадает в форму карточки", async () => {
    const { rerender } = render(cardUi(base));
    expect(screen.queryByDisplayValue("новый черновик")).toBeNull();
    rerender(cardUi({ ...base, draft: "новый черновик" }));
    expect(await screen.findByDisplayValue("новый черновик")).toBeInTheDocument();
  });

  it("чип карточки: черновик = «ответ подготовлен», ревью ok = «готов к отправке» (T1188-39)", () => {
    const { rerender } = render(cardUi(base));
    expect(screen.getByText("🔴 нужен ответ")).toBeInTheDocument();
    rerender(cardUi({ ...base, draft: "черновик" }));
    expect(screen.getByText("✅ ответ подготовлен")).toBeInTheDocument();
    rerender(cardUi({ ...base, draft: "черновик", review_verdict: "ok" }));
    expect(screen.getByText("📨 готов к отправке · ревью ok")).toBeInTheDocument();
  });

  it("открытие формы показывает уточнение и кнопки агента", async () => {
    const { rerender } = render(cardUi(base));
    rerender(cardUi(base, true));
    expect(await screen.findByPlaceholderText(/Например: «добавь/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Подготовить ответ/ })).toBeInTheDocument();
  });
});
