import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import ClarifyCard, {
  AnswerNotesContext,
  ClarifyRoundContext,
  clarifyKey,
  composeAnswerText,
  isAnswerNote,
  OTHER,
  parseAnswerNote,
  parseClarifyPayload,
} from "./ClarifyCard";

const JSON_SINGLE = JSON.stringify({
  title: "Нужны уточнения",
  questions: [
    { text: "Какой вариант?", type: "single", options: ["Вариант А", "Вариант Б"] },
  ],
});

const JSON_MIXED = JSON.stringify({
  questions: [
    { text: "Что включить?", type: "multi", options: ["Опция 1", "Опция 2", "Опция 3"] },
    { text: "Комментарий", type: "text" },
  ],
});

beforeEach(() => {
  localStorage.clear();
});

it("раунд определяется содержанием JSON, а не порядком полей финального отчёта", () => {
  const pretty = JSON.stringify({ questions: [
    { options: ["Вариант А", "Вариант Б"], type: "single", text: "Какой вариант?" },
  ], title: "Нужны уточнения" }, null, 2);
  render(
    <AnswerNotesContext.Provider value={["Нужны уточнения\n1. Какой вариант? — Вариант А"]}>
      <ClarifyRoundContext.Provider value={{ id: "new-round", json: pretty }}>
        <ClarifyCard json={JSON_SINGLE} />
      </ClarifyRoundContext.Provider>
    </AnswerNotesContext.Provider>,
  );
  expect(screen.queryByText("✓ Ответ отправлен")).not.toBeInTheDocument();
  expect(screen.getAllByRole("radio")).toHaveLength(2);
});

describe("ClarifyCard (T568: интерактивные уточнения)", () => {
  it("рендерит радиокнопки и блокирует кнопку до ответа", () => {
    render(<ClarifyCard json={JSON_SINGLE} />);
    expect(screen.getByText(/Какой вариант/)).toBeTruthy();
    const radios = screen.getAllByRole("radio");
    expect(radios.length).toBe(2);
    const btn = screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
  });

  it("выбор варианта разблокирует кнопку; событие несёт собранный текст", async () => {
    const user = userEvent.setup();
    let received: { cardKey?: string; text?: string } | null = null;
    const handler = (e: Event) => {
      received = (e as CustomEvent<{ cardKey?: string; text?: string }>).detail;
    };
    window.addEventListener("task:clarify-answer", handler);
    render(<ClarifyCard json={JSON_SINGLE} />);
    await user.click(screen.getByLabelText("Вариант А"));
    const btn = screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(false);
    await user.click(btn);
    expect(received).not.toBeNull();
    // title из блока становится заголовком ответа (без title — «Ответы на уточнения:»)
    expect(received!.text).toContain("Нужны уточнения\n1. Какой вариант? — Вариант А");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("multi-вопрос: несколько чекбоксов склеиваются через «;»", async () => {
    const user = userEvent.setup();
    let text = "";
    const handler = (e: Event) => {
      text = (e as CustomEvent<{ text?: string }>).detail?.text || "";
    };
    window.addEventListener("task:clarify-answer", handler);
    render(<ClarifyCard json={JSON_MIXED} />);
    await user.click(screen.getByLabelText("Опция 1"));
    await user.click(screen.getByLabelText("Опция 3"));
    const ta = screen.getByPlaceholderText("Ваш ответ…") as HTMLTextAreaElement;
    await user.type(ta, "делай аккуратно");
    await user.click(screen.getByRole("button", { name: "Ответить" }));
    expect(text).toContain("1. Что включить? — Опция 1; Опция 3");
    expect(text).toContain("2. Комментарий — делай аккуратно");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("после task:clarify-answered карточка сворачивается в read-only с кнопкой «Редактировать» (T961)", () => {
    const key = clarifyKey(JSON_SINGLE);
    localStorage.setItem(
      "assistant-clarify-answers",
      JSON.stringify({ [key]: "Ответы на уточнения:\n1. Какой вариант? — Вариант А" }),
    );
    render(<ClarifyCard json={JSON_SINGLE} />);
    expect(screen.getByText("✓ Ответ отправлен")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Ответить" })).toBeNull();
    expect(screen.getByRole("button", { name: /Редактировать/ })).toBeTruthy();
  });

  it("T961: «Редактировать» возвращает форму с прежними выборами; повторная отправка помечена «(исправлено)»", async () => {
    const user = userEvent.setup();
    const key = clarifyKey(JSON_SINGLE);
    localStorage.setItem(
      "assistant-clarify-answers",
      JSON.stringify({
        [key]: {
          text: "Ответы на уточнения:\n1. Какой вариант? — Вариант А",
          answers: { 0: "Вариант А" },
          otherText: {},
        },
      }),
    );
    let received: { cardKey?: string; text?: string } | null = null;
    const handler = (e: Event) => {
      received = (e as CustomEvent<{ cardKey?: string; text?: string }>).detail;
    };
    window.addEventListener("task:clarify-answer", handler);
    render(<ClarifyCard json={JSON_SINGLE} />);
    await user.click(screen.getByRole("button", { name: /Редактировать/ }));
    // форма восстановлена: прежний вариант выбран, кнопка — «Отправить исправление»
    const radioA = screen.getByLabelText("Вариант А") as HTMLInputElement;
    expect(radioA.checked).toBe(true);
    const fix = screen.getByRole("button", { name: "Отправить исправление" }) as HTMLButtonElement;
    expect(fix.disabled).toBe(false);
    // меняем ответ на «Вариант Б» и отправляем
    await user.click(screen.getByLabelText("Вариант Б"));
    await user.click(screen.getByRole("button", { name: "Отправить исправление" }));
    expect(received).not.toBeNull();
    expect(received!.text).toContain("Нужны уточнения (исправлено):\n1. Какой вариант? — Вариант Б");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("T961: подтверждение исправления сохраняет новые выборы и сворачивает карточку", async () => {
    const user = userEvent.setup();
    const key = clarifyKey(JSON_SINGLE);
    render(<ClarifyCard json={JSON_SINGLE} />);
    await user.click(screen.getByLabelText("Вариант А"));
    await user.click(screen.getByRole("button", { name: "Ответить" }));
    // TaskDetailPanel подтверждает отправку событием — сохраняются выборы
    await act(async () => {
      window.dispatchEvent(
        new CustomEvent("task:clarify-answered", {
          detail: { cardKey: key, text: "Ответы на уточнения:\n1. Какой вариант? — Вариант А" },
        }),
      );
    });
    expect(screen.getByText("✓ Ответ отправлен")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: /Редактировать/ }));
    // после подтверждения в этой сессии выборы восстановились из состояния
    expect((screen.getByLabelText("Вариант А") as HTMLInputElement).checked).toBe(true);
    // «Отмена» возвращает к read-only без изменений
    await user.click(screen.getByRole("button", { name: "Отмена" }));
    expect(screen.getByText("✓ Ответ отправлен")).toBeTruthy();
    const saved = JSON.parse(localStorage.getItem("assistant-clarify-answers") || "{}");
    expect(saved[key].text).toContain("Вариант А");
    expect(saved[key].answers[0]).toBe("Вариант А");
  });

  it("T961: ответ старого формата (строка) читается, редактирование доступно без восстановленных выборов", async () => {
    const user = userEvent.setup();
    const key = clarifyKey(JSON_SINGLE);
    localStorage.setItem(
      "assistant-clarify-answers",
      JSON.stringify({ [key]: "Ответы на уточнения:\n1. Какой вариант? — Вариант А" }),
    );
    render(<ClarifyCard json={JSON_SINGLE} />);
    await user.click(screen.getByRole("button", { name: /Редактировать/ }));
    expect((screen.getByLabelText("Вариант А") as HTMLInputElement).checked).toBe(false);
    expect(screen.getByRole("button", { name: "Отправить исправление" })).toBeTruthy();
  });

  it("битый JSON — фолбэк с исходным текстом, не падение", () => {
    render(<ClarifyCard json="{не-json" />);
    expect(screen.getByText(/не-json/)).toBeTruthy();
  });

  it.each([
    { questions: [null] },
    { title: 123, questions: [{ text: "Вопрос?" }] },
    { questions: [{ text: null }] },
    { questions: [{ text: "Вопрос?", type: "unsupported" }] },
    { questions: [{ text: "Вопрос?", options: [{}] }] },
    { questions: [{ text: "Вопрос?", options: "yes" }] },
    { questions: [{ text: "Вопрос?", optional: "false" }] },
    { questions: [{ text: "Вопрос?", other: {} }] },
  ])("повреждённые поля %j показываются как исходный текст", (payload) => {
    const json = JSON.stringify(payload);
    render(<ClarifyCard json={json} />);
    expect(screen.getByText(json)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ответить", exact: true })).not.toBeInTheDocument();
  });

  it("необязательный вопрос не блокирует отправку", async () => {
    const user = userEvent.setup();
    render(
      <ClarifyCard
        json={JSON.stringify({
          questions: [{ text: "Добавить деталь?", type: "text", optional: true }],
        })}
      />,
    );
    const btn = screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(false);
    await user.click(btn);
    expect(screen.getByText("отправляется…")).toBeTruthy();
  });

  it("«Пропустить все» отправляет незаполненные вопросы как «—»", async () => {
    const user = userEvent.setup();
    let text = "";
    const handler = (e: Event) => {
      text = (e as CustomEvent<{ text?: string }>).detail?.text || "";
    };
    window.addEventListener("task:clarify-answer", handler);
    render(
      <ClarifyCard
        json={JSON.stringify({
          title: "Уточнения",
          questions: [
            { text: "Какой вариант?", type: "single", options: ["А", "Б"] },
            { text: "Комментарий", type: "text" },
          ],
        })}
      />,
    );
    const btn = screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    await user.click(screen.getByRole("button", { name: "Пропустить все" }));
    expect(text).toContain("1. Какой вариант? — —");
    expect(text).toContain("2. Комментарий — —");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("«Пропустить все» не затирает уже выбранные ответы", async () => {
    const user = userEvent.setup();
    let text = "";
    const handler = (e: Event) => {
      text = (e as CustomEvent<{ text?: string }>).detail?.text || "";
    };
    window.addEventListener("task:clarify-answer", handler);
    render(
      <ClarifyCard
        json={JSON.stringify({
          questions: [
            { text: "Какой вариант?", type: "single", options: ["А", "Б"] },
            { text: "Комментарий", type: "text" },
          ],
        })}
      />,
    );
    await user.click(screen.getByLabelText("Б"));
    await user.click(screen.getByRole("button", { name: "Пропустить все" }));
    expect(text).toContain("1. Какой вариант? — Б");
    expect(text).toContain("2. Комментарий — —");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("other: true добавляет «Другое…» и подставляет введённый текст", async () => {
    const user = userEvent.setup();
    let text = "";
    const handler = (e: Event) => {
      text = (e as CustomEvent<{ text?: string }>).detail?.text || "";
    };
    window.addEventListener("task:clarify-answer", handler);
    render(
      <ClarifyCard
        json={JSON.stringify({
          title: "Формат",
          questions: [
            { text: "Как оформить?", type: "single", options: ["Таблица"], other: true },
          ],
        })}
      />,
    );
    const radios = screen.getAllByRole("radio");
    expect(radios.length).toBe(2); // «Таблица» + «Другое…»
    await user.click(screen.getByLabelText("Другое…"));
    const inp = screen.getByPlaceholderText("Ваш вариант…") as HTMLInputElement;
    // «Ответить» заблокирован, пока текст «Другого» пуст
    expect((screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement).disabled).toBe(true);
    await user.type(inp, "Диаграмма Ганта");
    await user.click(screen.getByRole("button", { name: "Ответить" }));
    expect(text).toContain("1. Как оформить? — Диаграмма Ганта");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("other: true в multi: «Другое…» комбинируется с обычными вариантами", async () => {
    const user = userEvent.setup();
    let text = "";
    const handler = (e: Event) => {
      text = (e as CustomEvent<{ text?: string }>).detail?.text || "";
    };
    window.addEventListener("task:clarify-answer", handler);
    render(
      <ClarifyCard
        json={JSON.stringify({
          questions: [
            { text: "Что включить?", type: "multi", options: ["Таблицу"], other: true },
          ],
        })}
      />,
    );
    await user.click(screen.getByLabelText("Таблицу"));
    await user.click(screen.getByLabelText("Другое…"));
    await user.type(screen.getByPlaceholderText("Ваш вариант…"), "Спарклайн");
    await user.click(screen.getByRole("button", { name: "Ответить" }));
    expect(text).toContain("1. Что включить? — Таблицу; Спарклайн");
    window.removeEventListener("task:clarify-answer", handler);
  });
});

describe("composeAnswerText / clarifyKey", () => {
  it("пустой ответ опционального вопроса — тире", () => {
    const payload = {
      questions: [{ text: "В", type: "text" as const, optional: true }],
    };
    expect(composeAnswerText(payload, {})).toBe("Ответы на уточнения:\n1. В — —");
  });

  it("ключ стабилен при переформатировании JSON", () => {
    expect(clarifyKey(JSON_SINGLE)).toBe(clarifyKey(JSON.stringify(JSON.parse(JSON_SINGLE))));
  });

  it("edited=true добавляет «(исправлено)» к заголовку (T961)", () => {
    const payload = {
      title: "Нужны уточнения",
      questions: [{ text: "В", type: "text" as const }],
    };
    expect(composeAnswerText(payload, { 0: "Да" }, undefined, true)).toBe(
      "Нужны уточнения (исправлено):\n1. В — Да",
    );
    // без title — базовый заголовок тоже помечается
    const noTitle = { questions: [{ text: "В", type: "text" as const }] };
    expect(composeAnswerText(noTitle, { 0: "Да" }, undefined, true)).toBe(
      "Ответы на уточнения (исправлено):\n1. В — Да",
    );
  });
});

describe("ClarifyCard: отвеченность из заметок чата (T961, уточнение владельца 14.11)", () => {
  const ANSWER_NOTE =
    "2026-11-14T09:24:29: Нужны уточнения\n1. Какой вариант? — Вариант А";

  it("без localStorage, но с заметкой-ответом в чате: read-only с кнопкой «Редактировать» (кейс T957)", () => {
    render(
      <AnswerNotesContext.Provider value={[ANSWER_NOTE]}>
        <ClarifyCard json={JSON_SINGLE} />
      </AnswerNotesContext.Provider>,
    );
    expect(screen.getByText("✓ Ответ отправлен")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Ответить" })).toBeNull();
    expect(screen.getByRole("button", { name: /Редактировать/ })).toBeTruthy();
  });

  it("правка восстанавливает выборы из заметки чата (другой браузер/устройство)", async () => {
    const user = userEvent.setup();
    let received: { cardKey?: string; text?: string } | null = null;
    const handler = (e: Event) => {
      received = (e as CustomEvent<{ cardKey?: string; text?: string }>).detail;
    };
    window.addEventListener("task:clarify-answer", handler);
    render(
      <AnswerNotesContext.Provider value={[ANSWER_NOTE]}>
        <ClarifyCard json={JSON_SINGLE} />
      </AnswerNotesContext.Provider>,
    );
    await user.click(screen.getByRole("button", { name: /Редактировать/ }));
    expect((screen.getByLabelText("Вариант А") as HTMLInputElement).checked).toBe(true);
    await user.click(screen.getByLabelText("Вариант Б"));
    await user.click(screen.getByRole("button", { name: "Отправить исправление" }));
    expect(received!.text).toContain("Нужны уточнения (исправлено):\n1. Какой вариант? — Вариант Б");
    window.removeEventListener("task:clarify-answer", handler);
  });

  it("из двух заметок-ответов берётся последняя (исправленная версия)", async () => {
    const user = userEvent.setup();
    render(
      <AnswerNotesContext.Provider
        value={[ANSWER_NOTE, "Нужны уточнения (исправлено):\n1. Какой вариант? — Вариант Б"]}
      >
        <ClarifyCard json={JSON_SINGLE} />
      </AnswerNotesContext.Provider>,
    );
    expect(screen.getByText(/Вариант Б/)).toBeTruthy();
    await user.click(screen.getByRole("button", { name: /Редактировать/ }));
    expect((screen.getByLabelText("Вариант Б") as HTMLInputElement).checked).toBe(true);
    expect((screen.getByLabelText("Вариант А") as HTMLInputElement).checked).toBe(false);
  });

  it("заметка без ответов на вопросы этой карточки не отвечает её", () => {
    render(
      <AnswerNotesContext.Provider value={["Другое уточнение:\n1. Совсем другой вопрос? — Да"]}>
        <ClarifyCard json={JSON_SINGLE} />
      </AnswerNotesContext.Provider>,
    );
    expect(screen.queryByText("✓ Ответ отправлен")).toBeNull();
    expect(screen.getByRole("button", { name: "Ответить" })).toBeTruthy();
  });

  it("в чате заметки-ответа нет — работает прежний localStorage-фолбэк", () => {
    const key = clarifyKey(JSON_SINGLE);
    localStorage.setItem(
      "assistant-clarify-answers",
      JSON.stringify({ [key]: "Ответы на уточнения:\n1. Какой вариант? — Вариант А" }),
    );
    render(
      <AnswerNotesContext.Provider value={[]}>
        <ClarifyCard json={JSON_SINGLE} />
      </AnswerNotesContext.Provider>,
    );
    expect(screen.getByText("✓ Ответ отправлен")).toBeTruthy();
    expect(screen.getByRole("button", { name: /Редактировать/ })).toBeTruthy();
  });
});

describe("parseAnswerNote / isAnswerNote (T961)", () => {
  const MIXED_PAYLOAD = {
    questions: [
      { text: "Что включить?", type: "multi" as const, options: ["Опция 1", "Опция 2"] },
      { text: "Формат?", type: "single" as const, options: ["Таблица"], other: true },
      { text: "Комментарий", type: "text" as const },
    ],
  };

  it("разбирает multi, «Другое…» и «—»", () => {
    const note = "Нужны уточнения:\n1. Что включить? — Опция 1; Опция 2\n2. Формат? — Диаграмма\n3. Комментарий — —";
    const r = parseAnswerNote(note, MIXED_PAYLOAD);
    expect(r.answers[0]).toEqual(["Опция 1", "Опция 2"]);
    expect(r.answers[1]).toBe(OTHER);
    expect(r.otherText[1]).toBe("Диаграмма");
    expect(r.answers[2]).toBeUndefined();
  });

  it("isAnswerNote: true только когда в заметке ответы на все вопросы", () => {
    expect(isAnswerNote("1. Что включить? — Опция 1", MIXED_PAYLOAD)).toBe(false);
    expect(
      isAnswerNote("1. Что включить? — Опция 1\n2. Формат? — Таблица\n3. Комментарий — ок", MIXED_PAYLOAD),
    ).toBe(true);
  });
});

describe("isAnswerNote: сверка заголовка карточки (T1092, уточнение владельца 17.11)", () => {
  // Реальный кейс T788 17.11: карточка 10:02:13 повторяет вопрос «Как поступаем?»
  // карточки ~08:57, но у неё другой заголовок. Старый ответ 09:06 не должен
  // закрывать новую карточку (владелец видел «Ответ отправлен» без опций).
  const T788_CARD = JSON.stringify({
    title: "Ответ ssaygushkin в тред chatzone",
    questions: [
      { text: "Как поступаем?", type: "single", other: true, options: [
        "Отправь в тред короткий ответ со сверкой",
        "Ничего — отвечу в треде сам",
      ] },
    ],
  });
  const T788_OLD_ANSWER =
    "2026-11-17T09:06:38: Ревью MR !1703: план переноса препроверки в валидацию\n1. Как поступаем? — Одобряю план";

  it("ответ старой карточки с тем же вопросом, но другим заголовком, не отвечает новой", () => {
    expect(isAnswerNote(T788_OLD_ANSWER, JSON.parse(T788_CARD))).toBe(false);
  });

  it("ответ с «(исправлено)» в заголовке матчится своей карточке", () => {
    const payload = JSON.parse(T788_CARD);
    const note = "2026-11-17T10:06:39: Ответ ssaygushkin в тред chatzone (исправлено):\n1. Как поступаем? — Добавь тесты в fail";
    expect(isAnswerNote(note, payload)).toBe(true);
  });

  it("карточка с тем же вопросом и другим заголовком в чате — активная форма, не «Ответ отправлен»", () => {
    render(
      <AnswerNotesContext.Provider value={[T788_OLD_ANSWER]}>
        <ClarifyCard json={T788_CARD} />
      </AnswerNotesContext.Provider>,
    );
    expect(screen.queryByText("✓ Ответ отправлен")).toBeNull();
    expect(screen.getByRole("button", { name: "Ответить" })).toBeTruthy();
    expect(screen.getByText("Другое…")).toBeTruthy();
  });
});

describe("ClarifyCard: плашка предлагаемого кода (T1232)", () => {
  const JSON_CODE = JSON.stringify({
    title: "Нужны уточнения",
    questions: [
      {
        text: "Как поступить с правкой?",
        type: "single",
        options: ["Применяем как предложено", "Не применяем"],
        other: true,
        code: "if options.Items && options.ItemAttributes {\n  parseAttributes()\n}",
      },
    ],
  });
  const DLG = { name: "Предлагаемый код" };

  it("вопрос с code показывает плашку; код открывается в окне и закрывается кнопкой", async () => {
    const user = userEvent.setup();
    render(<ClarifyCard json={JSON_CODE} />);
    expect(screen.queryByRole("dialog", DLG)).toBeNull();
    await user.click(screen.getByRole("button", { name: /Показать предлагаемый код/ }));
    const dlg = screen.getByRole("dialog", DLG);
    expect(dlg.textContent).toContain("if options.Items && options.ItemAttributes");
    await user.click(screen.getByRole("button", { name: "✕" }));
    expect(screen.queryByRole("dialog", DLG)).toBeNull();
  });

  it("окно кода закрывается Esc, вопрос после закрытия отвечает штатно", async () => {
    const user = userEvent.setup();
    render(<ClarifyCard json={JSON_CODE} />);
    await user.click(screen.getByRole("button", { name: /Показать предлагаемый код/ }));
    expect(screen.getByRole("dialog", DLG)).toBeTruthy();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog", DLG)).toBeNull();
    // форма не сломана: выбор варианта разблокирует «Ответить»
    await user.click(screen.getByLabelText("Применяем как предложено"));
    const btn = screen.getByRole("button", { name: "Ответить" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(false);
  });

  it("вопрос без code плашки не имеет", () => {
    render(<ClarifyCard json={JSON_SINGLE} />);
    expect(screen.queryByRole("button", { name: /Показать предлагаемый код/ })).toBeNull();
  });

  it("строки «>» в тексте вопроса рендерятся цитатой без маркеров (уточнение 13:35, T2879)", () => {
    const json = JSON.stringify({
      title: "Публикация ответа",
      questions: [{
        text: "Опубликовать текст?\n\n> Первая строка цитаты\n>\n> **Вторая** строка",
        type: "single",
        options: ["Да", "Нет"],
      }],
    });
    render(<ClarifyCard json={json} />);
    expect(screen.getByText(/Первая строка цитаты/)).toBeTruthy();
    expect(screen.getByText(/Вторая/)).toBeTruthy();
    // маркеры цитаты не видны как текст
    expect(screen.queryByText(/^[>≥]/)).toBeNull();
  });

  it("заголовки #/## в тексте вопроса рендерятся заголовками без сырых решёток (T3378)", () => {
    const json = JSON.stringify({
      title: "Публикация",
      questions: [{
        text: "# Кратко\nВопрос: публиковать?\n## Детали\nтекст деталей",
        type: "single",
        options: ["Да", "Нет"],
      }],
    });
    const { container } = render(<ClarifyCard json={json} />);
    expect(screen.getByText("Кратко")).toBeTruthy();
    expect(screen.getByText("Кратко").closest(".font-semibold")?.textContent).toContain("Кратко");
    expect(screen.getByText("Детали").closest(".font-semibold")?.textContent).toContain("Детали");
    expect(screen.getByText("Вопрос: публиковать?")).toBeTruthy();
    // сырые решётки не видны как текст
    expect(container.textContent).not.toContain("# Кратко");
    expect(container.textContent).not.toContain("## Детали");
  });

  it("таблица в тексте вопроса рендерится настоящей таблицей (T3378)", () => {
    const json = JSON.stringify({
      title: "Сравнение",
      questions: [{
        text: "Какой вариант?\n\n| Вариант | Цена |\n|---|---|\n| А | 10 |\n| Б | 20 |",
        type: "single",
        options: ["А", "Б"],
      }],
    });
    const { container } = render(<ClarifyCard json={json} />);
    const tbl = container.querySelector("table");
    expect(tbl).toBeTruthy();
    expect(tbl?.querySelectorAll("thead th").length).toBe(2);
    expect(tbl?.querySelectorAll("tbody tr").length).toBe(2);
    expect(container.textContent).toContain("Цена");
    expect(container.textContent).toContain("20");
    expect(container.textContent).not.toContain("|---|");
  });

  it("списки в тексте вопроса рендерятся пунктами (T3378)", () => {
    const json = JSON.stringify({
      title: "Уточнение",
      questions: [{
        text: "Что сделать?\n- пункт один\n- пункт два\n1. шаг первый\n2. шаг второй",
        type: "text",
      }],
    });
    const { container } = render(<ClarifyCard json={json} />);
    expect(screen.getByText(/пункт один/)).toBeTruthy();
    expect(screen.getByText(/шаг второй/)).toBeTruthy();
    // сырые маркеры «- » не видны как текст пункта
    expect(container.textContent).not.toContain("- пункт один");
  });

  it("радио и чекбоксы фиксированного размера, одинакового во всех строках (T3378)", () => {
    const json = JSON.stringify({
      title: "Выбор",
      questions: [{
        text: "Что включить?",
        type: "multi",
        options: ["Опция 1", "Опция 2", "Опция 3"],
      }],
    });
    const { container } = render(<ClarifyCard json={json} />);
    const inputs = container.querySelectorAll("input");
    expect(inputs.length).toBeGreaterThan(0);
    inputs.forEach((inp) => {
      expect(inp.className).toContain("w-4");
      expect(inp.className).toContain("h-4");
    });
  });

  it("вариант ответа со структурой рендерится тем же рендером (жирный)", () => {
    const json = JSON.stringify({
      title: "Варианты",
      questions: [{
        text: "Как поступить?",
        type: "single",
        options: ["Применяем **как предложено**", "Откладываем"],
      }],
    });
    render(<ClarifyCard json={json} />);
    expect(screen.getByText("как предложено").tagName).toBe("STRONG");
  });

  it("parseClarifyPayload: code принимается строкой, не-строка отбрасывает payload", () => {
    const ok = parseClarifyPayload(JSON_CODE);
    expect(ok?.questions[0].code).toContain("parseAttributes");
    const bad = JSON.stringify({
      title: "Нужны уточнения",
      questions: [{ text: "q", code: 42 }],
    });
    expect(parseClarifyPayload(bad)).toBeNull();
  });
});

/** T1235: всплывающий код форматированный — подсветка и отдельный блок
 *  на каждый файл (маркеры «// file: путь»). */
describe(`ClarifyCard: всплывающий код по файлам (T1235)`, () => {
  const JSON_ONE = JSON.stringify({
    title: `Правки`,
    questions: [
      {
        text: `Правка 1 — как поступить?`,
        type: `single`,
        options: [`Применяем как предложено`, `Не применяем`],
        code: `if options.Items && options.ItemAttributes {\n  parseAttributes()\n}`,
      },
    ],
  });

  const JSON_MULTI = JSON.stringify({
    title: `Правки`,
    questions: [
      {
        text: `Правка 1 — как поступить?`,
        type: `single`,
        options: [`Применяем как предложено`, `Не применяем`],
        code: [
          `// file: internal/app/a.go`,
          `func A() int {`,
          `\treturn 1`,
          `}`,
          ``,
          `// file: internal/app/b.go`,
          `func B() int {`,
          `\treturn 2`,
          `}`,
        ].join(`\n`),
      },
    ],
  });

  it(`код открывается с подсветкой, по блоку на каждый файл`, async () => {
    const user = userEvent.setup();
    render(<ClarifyCard json={JSON_MULTI} />);
    await user.click(screen.getByRole(`button`, { name: /Показать предлагаемый код/ }));
    const dlg = screen.getByRole(`dialog`, { name: `Предлагаемый код` });
    // имя каждого файла — заголовок своего блока
    expect(dlg.textContent).toContain(`internal/app/a.go`);
    expect(dlg.textContent).toContain(`internal/app/b.go`);
    // код виден и разбит на блоки (2 секции)
    expect(dlg.textContent).toContain(`func A() int`);
    expect(dlg.textContent).toContain(`func B() int`);
    const blocks = dlg.querySelectorAll(`.rounded-lg.border`);
    expect(blocks.length).toBeGreaterThanOrEqual(2);
  });

  it(`одиночный фрагмент — один блок, без лишнего заголовка файла`, async () => {
    const user = userEvent.setup();
    render(<ClarifyCard json={JSON_ONE} />);
    await user.click(screen.getByRole(`button`, { name: /Показать предлагаемый код/ }));
    const dlg = screen.getByRole(`dialog`, { name: `Предлагаемый код` });
    expect(dlg.textContent).toContain(`parseAttributes`);
    // ни один файловый заголовок не появился
    expect(dlg.textContent).not.toContain(`// file:`);
  });
});

describe(`рендер текста вопроса с фенсами и inline-кодом (T3277)`, () => {
  const JSON_FENCE = JSON.stringify({
    title: `Публикация треда`,
    questions: [
      {
        text: [
          `Тред 1 — \`internal/app/a.go:130\`.`,
          ``,
          `**Итоговый текст треда — будет опубликован дословно:**`,
          ``,
          `\`\`\`\``,
          `Связка \`hex.Encode(buf[:])\` работает без аллокаций, но читается с трудом.`,
          `Добавь комментарий над строкой:`,
          ``,
          `\`\`\`go`,
          `// Sum дописывает хеш в sum — buf не укорачивать.`,
          `\`\`\``,
          `\`\`\`\``,
          ``,
          `Опубликовать тред в MR?`,
        ].join(`\n`),
        type: `single`,
        options: [`Опубликовать тред`, `Не публиковать`],
      },
    ],
  });

  it(`фенс-обёртка рендерится вложенно: текст читаем, go-блок — код, без сырых бэктиков`, () => {
    render(<ClarifyCard json={JSON_FENCE} />);
    const q = screen.getByText(/Тред 1 —/).closest(`.rounded-md`) as HTMLElement;
    expect(q).toBeTruthy();
    // inline-бэктики стали <code>, сырой фенс не показывается
    expect(q.querySelector(`code`)).toBeTruthy();
    expect(q.textContent).toContain(`hex.Encode(buf[:])`);
    expect(q.textContent).toContain(`Опубликовать тред в MR?`);
    // ```go-блок отрисовался внутри обёртки с подсветкой
    expect(q.textContent).toContain(`Sum дописывает хеш`);
    // сырых закрывающих фенсов в тексте нет
    expect(q.textContent).not.toContain(`\`\`\`\``);
    expect(q.textContent).not.toMatch(/```go/);
  });
});
