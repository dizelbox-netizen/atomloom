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
  artifactUrl: (task:string, id:string) => "/api/tasks/" + task + "/artifacts/" + id + "?raw=1",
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

  it("репаблиш заметки при живом мосте обновляет из файла, без перерисовки усечённым снимком (T3423)", async () => {
    // вотч репаблит заметку-реестр; встроенный снимок — лёгкая копия
    // (сообщения до 500 знаков, без части полей), файл — полный. Раньше
    // применялись оба по очереди: карточки схлопывались и распахивались
    // на каждом репаблише — реестр «дёргался при отрисовке».
    vi.useFakeTimers();
    const long = "x".repeat(800);
    const full = {
      ...thread("t1", "Тред"),
      messages: [{ id: "m1", author: "@u", author_id: "u1", at: "2026-10-29T09:30:00Z", text: long }],
    };
    mockedExec.mockResolvedValue({ exit_code: 0, stdout: reg([full]), stderr: "", error: "" });
    let renders = 0;
    const { rerender } = render(
      <Profiler id="tr3" onRender={() => { renders += 1; }}>
        <ThreadRegistry json={reg([])} />
      </Profiler>,
    );
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    const settled = renders;
    // репаблиш: снимок в заметке усечён, файл по-прежнему полный
    const lite = { ...full, messages: [{ ...full.messages[0], text: long.slice(0, 100) }] };
    rerender(
      <Profiler id="tr3" onRender={() => { renders += 1; }}>
        <ThreadRegistry json={reg([lite])} />
      </Profiler>,
    );
    await act(async () => {});
    // один коммит по пропсам (новый json) — и ни одного от состояния:
    // усечённый снимок не применялся, данные остались полными из файла
    expect(renders).toBe(settled + 1);
    expect(document.body.textContent).toContain(long);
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

  it("живой опрос — только у последнего реестра в чате; исторический статичен (T3399)", async () => {
    vi.useFakeTimers();
    const ok = (stdout: string) => ({ exit_code: 0, stdout, stderr: "", error: "" });
    mockedExec.mockResolvedValue(ok(reg([thread("t1", "Свежий из файла")])));
    render(
      <div>
        <ThreadRegistry json={reg([thread("t1", "Старый тред")])} />
        <ThreadRegistry json={reg([])} />
      </div>,
    );
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    // данные в файле изменились после монтирования: живой (последний)
    // реестр их подтянет, исторический останется на стартовом снимке
    mockedExec.mockResolvedValue(ok(reg([thread("t1", "Ещё свежее")])));
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    expect(screen.getByText("Ещё свежее")).toBeInTheDocument();
    expect(screen.getByText("Свежий из файла")).toBeInTheDocument();
    expect(screen.getAllByText("Ещё свежее")).toHaveLength(1);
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

  it("снимок с новой датой updated_at, но теми же тредами не перерисовывает шапку (T3399)", async () => {
    // duty.mjs перезаписывает updated_at на каждом шаге; дата «обновлён»
    // в шапке тикает только вместе с реальным изменением списка тредов.
    const mk = (ts: string) => JSON.stringify({ registry: "duty", updated_at: ts, threads: [thread("t1", "Тред")] });
    mockedExec.mockRejectedValue(new Error("bridge down"));
    let renders = 0;
    const { rerender } = render(
      <Profiler id="tr2" onRender={() => { renders += 1; }}>
        <ThreadRegistry json={mk("2026-12-08T09:00:00Z")} />
      </Profiler>,
    );
    expect(await screen.findByText("Тред")).toBeInTheDocument();
    expect(screen.getByText(/обновлён 08.12, 12:00/)).toBeInTheDocument();
    const settled = renders;
    rerender(
      <Profiler id="tr2" onRender={() => { renders += 1; }}>
        <ThreadRegistry json={mk("2026-12-08T09:05:00Z")} />
      </Profiler>,
    );
    await act(async () => {});
    // rerender с новым json даёт один коммит по пропсам; коммита от
    // состояния (новая дата «обновлён») больше нет — шапка не перерисована
    expect(renders).toBe(settled + 1);
    expect(screen.getByText(/обновлён 08.12, 12:00/)).toBeInTheDocument();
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

  it("подставляет уточнение только с согласия владельца и без отправки", async () => {
    const t = { ...base, draft:"старая версия", evidence:{
      task:"t1", question:"Вопрос", request:"Проверить", answer:"Результат", unknown:"Номер", steps:[],
      artifacts:[{id:"a-6", name:"Ответ", reply:true}]
    }};
    const onEdit=vi.fn(), send=vi.fn();
    const fetchReply=vi.fn(async () => new Response("уточнение", {headers:{"Content-Type":"text/plain"}}));
    const ask=vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    vi.stubGlobal("fetch", fetchReply);
    vi.stubGlobal("confirm", ask);
    try {
      const user = userEvent.setup();
      render(<ThreadCard standalone t={t} open={true} text="правки" idx={1} busy="" preparingThis={false}
        refiningThis={false} api={{current:{...apiStub.current, onEdit, send}}} />);
      const insert=screen.getByRole("button", {name:"Вставить уточнённый ответ"});
      await user.click(insert);
      await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
      expect(onEdit).not.toHaveBeenCalled();
      await user.click(insert);
      await waitFor(() => expect(onEdit).toHaveBeenCalledWith(t, "уточнение"));
      expect(send).not.toHaveBeenCalled();
      expect(mockedExec).not.toHaveBeenCalled();
    } finally { vi.unstubAllGlobals(); }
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

it("прошлая отправка не скрывает свежий черновик и не запускает его повторную подготовку", async () => {
  const user = userEvent.setup();
  const followup = { ...thread("t1", "Тред по Твери"), status: "sent",
    sent_at: "2026-12-15T12:52:00Z", drafted_at: "2026-12-15T13:46:00Z",
    draft: "Схема и ссылки", review_verdict: "ok" };
  const posted = { ...followup, id: "t2", title: "Ранее отправленный", sent_at: "2026-12-15T13:50:00Z" };
  mockedExec.mockRejectedValue(new Error("bridge down"));
  render(<ThreadRegistry json={reg([followup, posted])} />);
  expect(await screen.findByText("Тред по Твери")).toBeVisible();
  expect(screen.getByText(/Предыдущий ответ отправлен/)).toBeVisible();
  expect(screen.queryByText("Ранее отправленный")).toBeNull();
  await user.click(screen.getByRole("button", { name: /Редактировать ответ/ }));
  expect(screen.getByDisplayValue("Схема и ссылки")).toBeVisible();
  expect(mockedExec.mock.calls.every(([cmd]) => !cmd.includes("request 't1'") && !cmd.includes("prepare 't1'"))).toBe(true);
  await user.click(screen.getByRole("button", { name: /📤 Отправлено/ }));
  expect(screen.getByText("Ранее отправленный")).toBeVisible();
  expect(screen.queryByDisplayValue("Схема и ссылки")).toBeNull();
});

it("по прямой ссылке открывает только целевой тред и позволяет вернуться ко всем", async () => {
  mockedExec.mockRejectedValue(new Error("bridge down"));
  render(<ThreadRegistry linkedThread="t2" json={reg([thread("t1", "Другой тред"), thread("t2", "Тверь")])} />);
  expect(await screen.findByText("Тверь")).toBeVisible();
  expect(screen.queryByText("Другой тред")).toBeNull();
  await userEvent.setup().click(screen.getByRole("button", { name: /Все 2/ }));
  expect(screen.getByText("Другой тред")).toBeVisible();
});
